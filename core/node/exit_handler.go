package node

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/iRavenIO/MESHX/core/dataplane"
	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/node/dataplane_adapter"
	"github.com/iRavenIO/MESHX/core/proto"
	"go.uber.org/zap"
	protobuf "google.golang.org/protobuf/proto"
)

// ExitHandler manages flows terminating at this exit node
type ExitHandler struct {
	nodeID gossip.NodeID

	// Hop decryption (shared across all flows on this node)
	hopKey [32]byte

	// Debug mode (Phase 5.6 Sprint 4)
	debugMode bool

	// Active flows: FlowID -> FlowContext
	flows sync.Map

	// Flow receive handlers
	flowHandlers sync.Map // FlowID -> func([]byte)

	// Bounded flow management (Phase 5.6 Sprint 2)
	flowsMu          sync.RWMutex
	flowCount        int                      // Total active flows
	clientFlowCounts map[gossip.NodeID]int    // Per-client flow counts
	maxFlows         int                      // Max total flows (1024)
	maxFlowsPerClient int                     // Max flows per client (16)
	flowTTL          time.Duration            // Flow TTL (5 minutes)
	gcStopChan       chan struct{}            // GC stop signal
	gcWg             sync.WaitGroup           // GC goroutine tracking

	// Metrics
	evictedFlows uint64 // Total evicted flows
	totalFlowsSeen uint64 // Total flows seen

	logger *zap.Logger
}

// FlowContext holds state for an active flow at the exit
type FlowContext struct {
	Flow         *dataplane.Flow
	SessionIO    dataplane_adapter.SessionIO
	ClientNodeID gossip.NodeID // Node ID to send responses to (relay or client)
	PendingAck   *proto.FlowSetupAck // Pending FlowSetupAck to send
	LastSeen     time.Time     // Last activity timestamp (Phase 5.6 Sprint 2)

	// TCP forwarding (Phase 5.7)
	DestConn     net.Conn    // Connection to destination server
	DestEndpoint string      // Destination host:port

	cancel context.CancelFunc
}

// NewExitHandler creates a new exit handler
func NewExitHandler(nodeID gossip.NodeID, hopKey [32]byte, debugMode bool, logger *zap.Logger) *ExitHandler {
	eh := &ExitHandler{
		nodeID:            nodeID,
		hopKey:            hopKey,
		debugMode:         debugMode, // Phase 5.6 Sprint 4
		clientFlowCounts:  make(map[gossip.NodeID]int),
		maxFlows:          1024, // Phase 5.6 Sprint 2
		maxFlowsPerClient: 16,   // Phase 5.6 Sprint 2
		flowTTL:           5 * time.Minute, // Phase 5.6 Sprint 2
		gcStopChan:        make(chan struct{}),
		logger:            logger,
	}

	// Start GC goroutine (Phase 5.6 Sprint 2)
	eh.gcWg.Add(1)
	go eh.gcLoop()

	return eh
}

// ProcessFlowSetup handles a flow setup request and returns the FlowSetupAck to send
func (eh *ExitHandler) ProcessFlowSetup(setup *proto.FlowSetup, from gossip.NodeID, sessionIO dataplane_adapter.SessionIO) (*proto.FlowSetupAck, error) {
	// Convert to dataplane FlowID
	var flowID dataplane.FlowID
	copy(flowID[:], setup.FlowId)

	// Phase 5.6 Sprint 2: Check flow limits before accepting
	eh.flowsMu.Lock()
	// Check total flow limit
	if eh.flowCount >= eh.maxFlows {
		// Evict oldest flow to make room
		eh.evictOldestFlow()
	}
	// Check per-client limit
	clientFlowCount := eh.clientFlowCounts[from]
	if clientFlowCount >= eh.maxFlowsPerClient {
		eh.flowsMu.Unlock()
		eh.logger.Warn("Client flow limit exceeded",
			zap.String("client", hex.EncodeToString(from[:8])),
			zap.Int("count", clientFlowCount))
		return nil, fmt.Errorf("client flow limit exceeded")
	}
	// Increment counts
	eh.flowCount++
	eh.clientFlowCounts[from]++
	atomic.AddUint64(&eh.totalFlowsSeen, 1)
	eh.flowsMu.Unlock()

	eh.logger.Info("Accepting flow setup",
		zap.String("flow_id", hex.EncodeToString(flowID[:])),
		zap.String("dest_endpoint", string(setup.DestEndpoint)))

	// Convert nodeID to dataplane NodeID
	var exitNodeID dataplane.NodeID
	copy(exitNodeID[:], eh.nodeID[:])

	// Create flow
	flow := dataplane.NewFlow(flowID, exitNodeID, proto.FlowMode_FLOW_MODE_OST)

	// Initialize receiver for uplink (Client -> Exit)
	recvCfg := dataplane.DefaultReceiverConfig()
	flow.Receiver = &dataplane.ReceiverState{
		RecvBuffer:   dataplane.NewReassemblyBuffer(recvCfg, 0),
		AckGen:       dataplane.NewAckGenerator(flowID, recvCfg),
		RecvWindow:   recvCfg.MaxBufferedChunks,
		ReplayWindow: dataplane.NewReplayWindow(recvCfg.ReplayWindowSize, 0),
	}

	// Initialize sender for downlink (Exit -> Client)
	sendWindow := uint32(256) // Initial send window
	flow.Sender = dataplane.NewSenderState(sendWindow)

	// Set flow as established
	flow.SetEstablished()

	ctx, cancel := context.WithCancel(context.Background())

	// Parse destination endpoint
	destEndpoint := string(setup.DestEndpoint)

	flowCtx := &FlowContext{
		Flow:         flow,
		SessionIO:    sessionIO,
		ClientNodeID: from, // Store the node ID to send responses to (relay in 3-node topology)
		LastSeen:     time.Now(), // Phase 5.6 Sprint 2
		DestEndpoint: destEndpoint,
		cancel:       cancel,
	}

	// Store flow BEFORE dialing to avoid race with chunk processing
	eh.flows.Store(flowID, flowCtx)

	// Connect to destination and set up TCP forwarding
	if destEndpoint != "" && destEndpoint != "echo:0" {
		// Register placeholder handler that buffers data until connection is ready
		pendingData := make(chan []byte, 100) // Buffer pending data
		var destConnReady atomic.Bool

		eh.flowHandlers.Store(flowID, func(payload []byte) {
			if destConnReady.Load() && flowCtx.DestConn != nil {
				eh.handleTCPPayload(flowCtx, payload)
			} else {
				// Buffer data until connection is ready
				select {
				case pendingData <- payload:
				default:
					eh.logger.Warn("Pending data buffer full, dropping",
						zap.String("flow_id", hex.EncodeToString(flowID[:8])))
				}
			}
		})

		// Dial destination asynchronously
		go func() {
			dialer := &net.Dialer{Timeout: 10 * time.Second}
			destConn, err := dialer.DialContext(ctx, "tcp", destEndpoint)
			if err != nil {
				eh.logger.Warn("Failed to connect to destination",
					zap.String("dest", destEndpoint),
					zap.Error(err))
				close(pendingData)
				return
			}

			flowCtx.DestConn = destConn
			destConnReady.Store(true)

			eh.logger.Info("Connected to destination",
				zap.String("flow_id", hex.EncodeToString(flowID[:8])),
				zap.String("dest", destEndpoint))

			// Flush pending data
			for {
				select {
				case data, ok := <-pendingData:
					if !ok {
						return // Channel closed
					}
					eh.handleTCPPayload(flowCtx, data)
				default:
					// No more pending data
					goto done
				}
			}
		done:

			// Start goroutine to read from destination and send to client
			go eh.readFromDestination(ctx, flowCtx)
		}()
	} else {
		// Echo mode for testing
		eh.flowHandlers.Store(flowID, func(payload []byte) {
			eh.handleEchoPayload(flowCtx, payload)
		})
	}

	// Create FlowSetupAck to send back to client
	// (In full implementation, this would include E2E key exchange)
	ack := &proto.FlowSetupAck{
		FlowId:           setup.FlowId,
		RecvWindowChunks: sendWindow, // Tell client our receive window
		Proto:            setup.Proto,
		Timestamp:        setup.Timestamp,
		// Ephemeral keys, etc. would go here in full implementation
	}

	eh.logger.Info("Flow established",
		zap.String("flow_id", hex.EncodeToString(flowID[:8])))

	return ack, nil
}

// ProcessChunk handles an incoming chunk for an established flow
func (eh *ExitHandler) ProcessChunk(chunk *proto.Chunk, from gossip.NodeID, sessionIO dataplane_adapter.SessionIO) error {
	// 1. Decrypt hop header with exit's hop key
	hopCrypto, err := dataplane.NewHopCrypto(eh.hopKey)
	if err != nil {
		return fmt.Errorf("failed to create hop crypto: %w", err)
	}

	hopHeaderBytes, err := hopCrypto.DecryptHopHeader(chunk.HopHeaderCiphertext)
	if err != nil {
		eh.logger.Debug("Failed to decrypt hop header", zap.Error(err))
		return fmt.Errorf("failed to decrypt hop header: %w", err)
	}

	// 2. Unmarshal hop header to extract FlowID, seq, flags
	var hopHeader proto.HopHeader
	if err := protobuf.Unmarshal(hopHeaderBytes, &hopHeader); err != nil {
		return fmt.Errorf("failed to unmarshal hop header: %w", err)
	}

	// 3. Look up flow context by FlowID (auto-create for echo service in Phase 5.5 MVP)
	var flowID dataplane.FlowID
	copy(flowID[:], hopHeader.LocalFlowId)

	flowCtxVal, ok := eh.flows.Load(flowID)
	if !ok {
		// Auto-create flow for echo service (Phase 5.5 MVP)
		// Phase 5.6 Sprint 2: Check flow limits before auto-creating
		eh.flowsMu.Lock()
		// Check total flow limit
		if eh.flowCount >= eh.maxFlows {
			eh.evictOldestFlow()
		}
		// Check per-client limit
		clientFlowCount := eh.clientFlowCounts[from]
		if clientFlowCount >= eh.maxFlowsPerClient {
			eh.flowsMu.Unlock()
			eh.logger.Warn("Client flow limit exceeded (auto-create)",
				zap.String("client", hex.EncodeToString(from[:8])))
			return fmt.Errorf("client flow limit exceeded")
		}
		// Increment counts
		eh.flowCount++
		eh.clientFlowCounts[from]++
		atomic.AddUint64(&eh.totalFlowsSeen, 1)
		eh.flowsMu.Unlock()

		eh.logger.Debug("Auto-creating flow for first chunk (echo service)",
			zap.String("flow_id", hex.EncodeToString(flowID[:8])))

		// Create new flow context
		var exitNodeID dataplane.NodeID
		copy(exitNodeID[:], eh.nodeID[:])

		flow := dataplane.NewFlow(flowID, exitNodeID, proto.FlowMode_FLOW_MODE_OST)

		// Initialize receiver for uplink (Client -> Exit)
		recvCfg := dataplane.DefaultReceiverConfig()
		flow.Receiver = &dataplane.ReceiverState{
			RecvBuffer:   dataplane.NewReassemblyBuffer(recvCfg, 0),
			AckGen:       dataplane.NewAckGenerator(flowID, recvCfg),
			RecvWindow:   recvCfg.MaxBufferedChunks,
			ReplayWindow: dataplane.NewReplayWindow(recvCfg.ReplayWindowSize, 0),
		}

		// Initialize sender for downlink (Exit -> Client)
		sendWindow := uint32(256)
		flow.Sender = dataplane.NewSenderState(sendWindow)
		flow.SetEstablished()

		newFlowCtx := &FlowContext{
			Flow:         flow,
			SessionIO:    sessionIO,
			ClientNodeID: from, // Store the node ID to send responses to (relay in 3-node topology)
			LastSeen:     time.Now(), // Phase 5.6 Sprint 2
		}

		eh.flows.Store(flowID, newFlowCtx)

		// Register echo handler (capture newFlowCtx in closure)
		eh.flowHandlers.Store(flowID, func(payload []byte) {
			eh.handleEchoPayload(newFlowCtx, payload)
		})

		flowCtxVal = newFlowCtx
	}

	// flowCtx from earlier lookup or new creation
	flowCtx, ok := flowCtxVal.(*FlowContext)
	if !ok {
		return fmt.Errorf("invalid flow context type")
	}

	// Phase 5.6 Sprint 2: Update LastSeen on every chunk
	flowCtx.LastSeen = time.Now()

	// 4. Decrypt E2E payload with flow's chain key
	// For Phase 5.5 MVP: use placeholder key derived from FlowID
	var chainKey [32]byte
	copy(chainKey[:], flowID[:])

	e2eCrypto, err := dataplane.NewChunkCrypto(flowID, dataplane.DirectionUplink, chainKey)
	if err != nil {
		return fmt.Errorf("failed to create E2E crypto: %w", err)
	}

	payloadBytes, err := e2eCrypto.Decrypt(hopHeader.ChunkSeq, chunk.E2ECiphertext, nil)
	if err != nil {
		eh.logger.Debug("Failed to decrypt E2E payload", zap.Error(err))
		return fmt.Errorf("failed to decrypt E2E payload: %w", err)
	}

	// 5. Unmarshal ChunkPayload proto
	var chunkPayload proto.ChunkPayload
	if err := protobuf.Unmarshal(payloadBytes, &chunkPayload); err != nil {
		return fmt.Errorf("failed to unmarshal chunk payload: %w", err)
	}

	eh.logger.Debug("Received chunk",
		zap.String("flow_id", hex.EncodeToString(flowID[:8])),
		zap.Uint64("seq", hopHeader.ChunkSeq),
		zap.Int("payload_len", len(chunkPayload.Payload)))

	// 6. Pass to flow.Receiver.OnChunk() for reassembly
	// For Phase 5.5 MVP: simplified - assume in-order delivery
	// In production: use ReassemblyBuffer with OnChunk()

	// 7. Deliver to application handler (echo service)
	handlerVal, ok := eh.flowHandlers.Load(flowID)
	if ok {
		if handler, ok := handlerVal.(func([]byte)); ok {
			handler(chunkPayload.Payload)
		}
	}

	// 8. Generate ACK (simplified for Phase 5.5 MVP)
	// In production: use AckGenerator with SACK ranges
	// For MVP: skip ACK generation (assume reliable QUIC streams)

	return nil
}

// handleEchoPayload implements a simple echo service for testing
func (eh *ExitHandler) handleEchoPayload(flowCtx *FlowContext, payload []byte) {
	// Echo payload back to client
	eh.logger.Debug("Echoing payload",
		zap.String("flow_id", hex.EncodeToString(flowCtx.Flow.FlowID[:8])),
		zap.Int("size", len(payload)))

	// 1. Get next sequence number for downlink
	seq := flowCtx.Flow.Sender.NextSeq
	flowCtx.Flow.Sender.NextSeq++

	// 2. Create ChunkPayload proto
	chunkPayload := &proto.ChunkPayload{
		Seq:     seq,
		Offset:  0,
		Payload: payload,
		Flags:   0,
	}

	payloadBytes, err := protobuf.Marshal(chunkPayload)
	if err != nil {
		eh.logger.Error("Failed to marshal chunk payload", zap.Error(err))
		return
	}

	// 3. Encrypt E2E payload with downlink chain key (CK_down)
	// For Phase 5.5 MVP: use placeholder key (same as uplink for simplicity)
	var chainKey [32]byte
	copy(chainKey[:], flowCtx.Flow.FlowID[:])

	e2eCrypto, err := dataplane.NewChunkCrypto(flowCtx.Flow.FlowID, dataplane.DirectionDownlink, chainKey)
	if err != nil {
		eh.logger.Error("Failed to create E2E crypto", zap.Error(err))
		return
	}

	e2eCiphertext, err := e2eCrypto.Encrypt(seq, payloadBytes, nil)
	if err != nil {
		eh.logger.Error("Failed to encrypt E2E payload", zap.Error(err))
		return
	}

	// 4. Build hop header for return path
	hopHeader := &proto.HopHeader{
		LocalFlowId:  flowCtx.Flow.FlowID[:], // Full 16 bytes for Phase 5.5 MVP
		PathId:       0,                       // Single path for MVP
		ChunkSeq:     seq,
		Ttl:          10,
		Flags:        0,
		NextHopToken: flowCtx.ClientNodeID[:16], // Send back to the node we received from (relay in 3-node topology)
		E2ELen:       uint32(len(e2eCiphertext)),
	}

	hopHeaderBytes, err := protobuf.Marshal(hopHeader)
	if err != nil {
		eh.logger.Error("Failed to marshal hop header", zap.Error(err))
		return
	}

	// 5. Encrypt hop header with exit's hop key
	hopCrypto, err := dataplane.NewHopCrypto(eh.hopKey)
	if err != nil {
		eh.logger.Error("Failed to create hop crypto", zap.Error(err))
		return
	}

	hopHeaderCiphertext, err := hopCrypto.EncryptHopHeader(hopHeaderBytes)
	if err != nil {
		eh.logger.Error("Failed to encrypt hop header", zap.Error(err))
		return
	}

	// 6. Create proto.Chunk and send
	chunk := &proto.Chunk{
		HopHeaderCiphertext: hopHeaderCiphertext,
		E2ECiphertext:       e2eCiphertext,
	}

	if err := flowCtx.SessionIO.SendChunk(nil, chunk); err != nil {
		eh.logger.Error("Failed to send echo chunk", zap.Error(err))
		return
	}

	eh.logger.Debug("Sent echo response",
		zap.String("flow_id", hex.EncodeToString(flowCtx.Flow.FlowID[:8])),
		zap.Uint64("seq", seq),
		zap.Int("size", len(payload)))
}

// handleTCPPayload forwards payload to the destination TCP connection
func (eh *ExitHandler) handleTCPPayload(flowCtx *FlowContext, payload []byte) {
	if flowCtx.DestConn == nil {
		eh.logger.Warn("No destination connection for flow",
			zap.String("flow_id", hex.EncodeToString(flowCtx.Flow.FlowID[:8])))
		return
	}

	// Set write deadline
	flowCtx.DestConn.SetWriteDeadline(time.Now().Add(30 * time.Second))

	// Write to destination
	n, err := flowCtx.DestConn.Write(payload)
	if err != nil {
		eh.logger.Debug("Failed to write to destination",
			zap.String("flow_id", hex.EncodeToString(flowCtx.Flow.FlowID[:8])),
			zap.Error(err))
		return
	}

	eh.logger.Debug("Forwarded to destination",
		zap.String("flow_id", hex.EncodeToString(flowCtx.Flow.FlowID[:8])),
		zap.Int("bytes", n))
}

// readFromDestination reads from destination and sends to client
func (eh *ExitHandler) readFromDestination(ctx context.Context, flowCtx *FlowContext) {
	defer func() {
		if flowCtx.DestConn != nil {
			flowCtx.DestConn.Close()
		}
	}()

	buf := make([]byte, 16*1024) // 16KB buffer

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		// Set read deadline
		flowCtx.DestConn.SetReadDeadline(time.Now().Add(60 * time.Second))

		n, err := flowCtx.DestConn.Read(buf)
		if err != nil {
			if err == io.EOF {
				eh.logger.Debug("Destination connection closed",
					zap.String("flow_id", hex.EncodeToString(flowCtx.Flow.FlowID[:8])))
			} else if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				// Timeout - check if context is done
				select {
				case <-ctx.Done():
					return
				default:
					continue
				}
			} else {
				eh.logger.Debug("Error reading from destination",
					zap.String("flow_id", hex.EncodeToString(flowCtx.Flow.FlowID[:8])),
					zap.Error(err))
			}
			return
		}

		if n == 0 {
			continue
		}

		// Update last seen
		flowCtx.LastSeen = time.Now()

		// Send data back to client
		eh.sendToClient(flowCtx, buf[:n])
	}
}

// sendToClient sends data from destination back to client
func (eh *ExitHandler) sendToClient(flowCtx *FlowContext, data []byte) {
	// 1. Get next sequence number for downlink
	seq := flowCtx.Flow.Sender.NextSeq
	flowCtx.Flow.Sender.NextSeq++

	// 2. Create ChunkPayload proto
	chunkPayload := &proto.ChunkPayload{
		Seq:     seq,
		Offset:  0,
		Payload: data,
		Flags:   0,
	}

	payloadBytes, err := protobuf.Marshal(chunkPayload)
	if err != nil {
		eh.logger.Error("Failed to marshal chunk payload", zap.Error(err))
		return
	}

	// 3. Encrypt E2E payload with downlink chain key
	var chainKey [32]byte
	copy(chainKey[:], flowCtx.Flow.FlowID[:])

	e2eCrypto, err := dataplane.NewChunkCrypto(flowCtx.Flow.FlowID, dataplane.DirectionDownlink, chainKey)
	if err != nil {
		eh.logger.Error("Failed to create E2E crypto", zap.Error(err))
		return
	}

	e2eCiphertext, err := e2eCrypto.Encrypt(seq, payloadBytes, nil)
	if err != nil {
		eh.logger.Error("Failed to encrypt E2E payload", zap.Error(err))
		return
	}

	// 4. Build hop header for return path
	hopHeader := &proto.HopHeader{
		LocalFlowId:  flowCtx.Flow.FlowID[:],
		PathId:       0,
		ChunkSeq:     seq,
		Ttl:          10,
		Flags:        0,
		NextHopToken: flowCtx.ClientNodeID[:16],
		E2ELen:       uint32(len(e2eCiphertext)),
	}

	hopHeaderBytes, err := protobuf.Marshal(hopHeader)
	if err != nil {
		eh.logger.Error("Failed to marshal hop header", zap.Error(err))
		return
	}

	// 5. Encrypt hop header
	hopCrypto, err := dataplane.NewHopCrypto(eh.hopKey)
	if err != nil {
		eh.logger.Error("Failed to create hop crypto", zap.Error(err))
		return
	}

	hopHeaderCiphertext, err := hopCrypto.EncryptHopHeader(hopHeaderBytes)
	if err != nil {
		eh.logger.Error("Failed to encrypt hop header", zap.Error(err))
		return
	}

	// 6. Create and send chunk
	chunk := &proto.Chunk{
		HopHeaderCiphertext: hopHeaderCiphertext,
		E2ECiphertext:       e2eCiphertext,
	}

	if err := flowCtx.SessionIO.SendChunk(nil, chunk); err != nil {
		eh.logger.Debug("Failed to send chunk to client", zap.Error(err))
		return
	}

	eh.logger.Debug("Sent response to client",
		zap.String("flow_id", hex.EncodeToString(flowCtx.Flow.FlowID[:8])),
		zap.Uint64("seq", seq),
		zap.Int("size", len(data)))
}

// CloseFlow closes a flow and releases resources
func (eh *ExitHandler) CloseFlow(flowID dataplane.FlowID) {
	flowCtxVal, ok := eh.flows.Load(flowID)
	if !ok {
		// Phase 5.6 Sprint 4: Assert flow was tracked in debug mode
		if eh.debugMode {
			eh.logger.Error("INVARIANT VIOLATION: Attempted to close untracked flow",
				zap.String("flow_id", hex.EncodeToString(flowID[:8])))
		}
		return
	}

	flowCtx, ok := flowCtxVal.(*FlowContext)
	if !ok {
		return
	}

	flowCtx.cancel()

	// Close destination connection if any (Phase 5.7)
	if flowCtx.DestConn != nil {
		flowCtx.DestConn.Close()
	}

	eh.flows.Delete(flowID)
	eh.flowHandlers.Delete(flowID)

	// Decrement flow counts (Phase 5.6 Sprint 2)
	eh.flowsMu.Lock()
	eh.flowCount--
	eh.clientFlowCounts[flowCtx.ClientNodeID]--
	if eh.clientFlowCounts[flowCtx.ClientNodeID] == 0 {
		delete(eh.clientFlowCounts, flowCtx.ClientNodeID)
	}
	eh.flowsMu.Unlock()

	eh.logger.Info("Flow closed",
		zap.String("flow_id", hex.EncodeToString(flowID[:8])))
}

// GetStats returns exit handler statistics
func (eh *ExitHandler) GetStats() ExitStats {
	eh.flowsMu.RLock()
	activeFlows := eh.flowCount
	eh.flowsMu.RUnlock()

	return ExitStats{
		ActiveFlows:    activeFlows,
		EvictedFlows:   atomic.LoadUint64(&eh.evictedFlows),
		TotalFlowsSeen: atomic.LoadUint64(&eh.totalFlowsSeen),
	}
}

// ExitStats holds statistics for the exit handler
type ExitStats struct {
	ActiveFlows    int
	EvictedFlows   uint64 // Phase 5.6 Sprint 2
	TotalFlowsSeen uint64 // Phase 5.6 Sprint 2
}

// Stop stops the exit handler and cleans up resources (Phase 5.6 Sprint 2)
func (eh *ExitHandler) Stop() {
	close(eh.gcStopChan)
	eh.gcWg.Wait()
}

// gcLoop periodically garbage collects stale flows (Phase 5.6 Sprint 2)
func (eh *ExitHandler) gcLoop() {
	defer eh.gcWg.Done()

	ticker := time.NewTicker(60 * time.Second) // 60-second GC interval
	defer ticker.Stop()

	for {
		select {
		case <-eh.gcStopChan:
			return
		case <-ticker.C:
			eh.collectStaleFlows()
		}
	}
}

// collectStaleFlows removes flows that haven't been active for > flowTTL (Phase 5.6 Sprint 2)
func (eh *ExitHandler) collectStaleFlows() {
	now := time.Now()
	toDelete := make([]dataplane.FlowID, 0)

	// Find stale flows
	eh.flows.Range(func(key, value interface{}) bool {
		flowID := key.(dataplane.FlowID)
		flowCtx, ok := value.(*FlowContext)
		if !ok {
			return true
		}

		if now.Sub(flowCtx.LastSeen) > eh.flowTTL {
			toDelete = append(toDelete, flowID)
		}
		return true
	})

	// Delete stale flows
	for _, flowID := range toDelete {
		eh.CloseFlow(flowID)
		atomic.AddUint64(&eh.evictedFlows, 1)
	}

	if len(toDelete) > 0 {
		eh.logger.Debug("Garbage collected stale flows",
			zap.Int("count", len(toDelete)))
	}
}

// evictOldestFlow evicts the oldest flow when at capacity (Phase 5.6 Sprint 2)
// Must be called with flowsMu held
func (eh *ExitHandler) evictOldestFlow() {
	var oldestFlowID dataplane.FlowID
	var oldestTime time.Time
	found := false

	// Find oldest flow
	eh.flows.Range(func(key, value interface{}) bool {
		flowID := key.(dataplane.FlowID)
		flowCtx, ok := value.(*FlowContext)
		if !ok {
			return true
		}

		if !found || flowCtx.LastSeen.Before(oldestTime) {
			oldestFlowID = flowID
			oldestTime = flowCtx.LastSeen
			found = true
		}
		return true
	})

	if found {
		eh.logger.Debug("Evicting oldest flow (at capacity)",
			zap.String("flow_id", hex.EncodeToString(oldestFlowID[:8])))
		eh.CloseFlow(oldestFlowID) // This will decrement counts
		atomic.AddUint64(&eh.evictedFlows, 1)
	}
}
