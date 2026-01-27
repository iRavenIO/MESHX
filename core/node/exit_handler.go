package node

import (
	"context"
	"encoding/hex"
	"fmt"
	"sync"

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

	// Active flows: FlowID -> FlowContext
	flows sync.Map

	// Flow receive handlers
	flowHandlers sync.Map // FlowID -> func([]byte)

	logger *zap.Logger
}

// FlowContext holds state for an active flow at the exit
type FlowContext struct {
	Flow         *dataplane.Flow
	SessionIO    dataplane_adapter.SessionIO
	ClientNodeID gossip.NodeID // Node ID to send responses to (relay or client)
	PendingAck   *proto.FlowSetupAck // Pending FlowSetupAck to send

	cancel context.CancelFunc
}

// NewExitHandler creates a new exit handler
func NewExitHandler(nodeID gossip.NodeID, hopKey [32]byte, logger *zap.Logger) *ExitHandler {
	return &ExitHandler{
		nodeID: nodeID,
		hopKey: hopKey,
		logger: logger,
	}
}

// ProcessFlowSetup handles a flow setup request and returns the FlowSetupAck to send
func (eh *ExitHandler) ProcessFlowSetup(setup *proto.FlowSetup, from gossip.NodeID, sessionIO dataplane_adapter.SessionIO) (*proto.FlowSetupAck, error) {
	// Convert to dataplane FlowID
	var flowID dataplane.FlowID
	copy(flowID[:], setup.FlowId)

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

	_, cancel := context.WithCancel(context.Background())

	flowCtx := &FlowContext{
		Flow:         flow,
		SessionIO:    sessionIO,
		ClientNodeID: from, // Store the node ID to send responses to (relay in 3-node topology)
		cancel:       cancel,
	}

	eh.flows.Store(flowID, flowCtx)

	// For Phase 5.3, implement simple echo service
	eh.flowHandlers.Store(flowID, func(payload []byte) {
		eh.handleEchoPayload(flowCtx, payload)
	})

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
		}

		eh.flows.Store(flowID, newFlowCtx)

		// Register echo handler (capture newFlowCtx in closure)
		eh.flowHandlers.Store(flowID, func(payload []byte) {
			eh.handleEchoPayload(newFlowCtx, payload)
		})

		flowCtxVal = newFlowCtx
	}

	// flowCtx from earlier lookup or new creation
	_, ok = flowCtxVal.(*FlowContext)
	if !ok {
		return fmt.Errorf("invalid flow context type")
	}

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

// CloseFlow closes a flow and releases resources
func (eh *ExitHandler) CloseFlow(flowID dataplane.FlowID) {
	flowCtxVal, ok := eh.flows.Load(flowID)
	if !ok {
		return
	}

	flowCtx, ok := flowCtxVal.(*FlowContext)
	if !ok {
		return
	}

	flowCtx.cancel()
	eh.flows.Delete(flowID)
	eh.flowHandlers.Delete(flowID)

	eh.logger.Info("Flow closed",
		zap.String("flow_id", hex.EncodeToString(flowID[:8])))
}

// GetStats returns exit handler statistics
func (eh *ExitHandler) GetStats() ExitStats {
	activeFlows := 0
	eh.flows.Range(func(key, value interface{}) bool {
		activeFlows++
		return true
	})

	return ExitStats{
		ActiveFlows: activeFlows,
	}
}

// ExitStats holds statistics for the exit handler
type ExitStats struct {
	ActiveFlows int
}
