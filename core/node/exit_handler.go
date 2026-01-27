package node

import (
	"context"
	"encoding/hex"
	"sync"

	"github.com/iRavenIO/MESHX/core/dataplane"
	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/node/dataplane_adapter"
	"github.com/iRavenIO/MESHX/core/proto"
	"go.uber.org/zap"
)

// ExitHandler manages flows terminating at this exit node
type ExitHandler struct {
	nodeID gossip.NodeID

	// Active flows: FlowID -> FlowContext
	flows sync.Map

	// Flow receive handlers
	flowHandlers sync.Map // FlowID -> func([]byte)

	logger *zap.Logger
}

// FlowContext holds state for an active flow at the exit
type FlowContext struct {
	Flow       *dataplane.Flow
	SessionIO  dataplane_adapter.SessionIO
	PendingAck *proto.FlowSetupAck // Pending FlowSetupAck to send

	cancel context.CancelFunc
}

// NewExitHandler creates a new exit handler
func NewExitHandler(nodeID gossip.NodeID, logger *zap.Logger) *ExitHandler {
	return &ExitHandler{
		nodeID: nodeID,
		logger: logger,
	}
}

// ProcessFlowSetup handles a flow setup request and returns the FlowSetupAck to send
func (eh *ExitHandler) ProcessFlowSetup(setup *proto.FlowSetup, sessionIO dataplane_adapter.SessionIO) (*proto.FlowSetupAck, error) {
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
		Flow:      flow,
		SessionIO: sessionIO,
		cancel:    cancel,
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
func (eh *ExitHandler) ProcessChunk(chunk *proto.Chunk, sessionIO dataplane_adapter.SessionIO) error {
	// TODO: In full implementation, decrypt hop header to get FlowID
	// For Phase 5.3, we assume FlowID is passed separately or embedded in E2E plaintext
	// This is a simplified placeholder that won't work without proper hop decryption

	// For Phase 5.3 testing, skip actual processing
	// Real implementation would:
	// 1. Decrypt hop header with node's hop key
	// 2. Extract FlowID, seq, flags
	// 3. Look up flow context
	// 4. Pass to flow.Receiver.OnChunk()
	// 5. Deliver contiguous payloads to application handler
	// 6. Send ACKs via sessionIO

	eh.logger.Debug("ProcessChunk called (simplified Phase 5.3)",
		zap.Int("hop_header_len", len(chunk.HopHeaderCiphertext)),
		zap.Int("e2e_len", len(chunk.E2ECiphertext)))

	return nil
}

// handleEchoPayload implements a simple echo service for testing
func (eh *ExitHandler) handleEchoPayload(flowCtx *FlowContext, payload []byte) {
	// Echo payload back to client
	eh.logger.Debug("Echoing payload",
		zap.String("flow_id", hex.EncodeToString(flowCtx.Flow.FlowID[:8])),
		zap.Int("size", len(payload)))

	// In production implementation:
	// 1. Use flowCtx.Flow.Sender.SendChunk() to enqueue
	// 2. Encrypt with E2E key (flowCtx.Flow.CK_down)
	// 3. Wrap in hop AEAD
	// 4. Send via flowCtx.SessionIO.SendChunk()

	// For Phase 5.3 testing, we'll implement this in the actual E2E tests
	// For now, this is a placeholder that demonstrates the echo concept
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
