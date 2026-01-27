package client

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/dataplane"
	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/node/dataplane_adapter"
	"github.com/iRavenIO/MESHX/core/proto"
	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/iRavenIO/MESHX/internal/transport"
	"github.com/quic-go/quic-go"
	"go.uber.org/zap"
	protobuf "google.golang.org/protobuf/proto"
)

// Client represents a MESHX client for creating flows through the overlay
type Client struct {
	identityKey *crypto.IdentityKey
	nodeID      gossip.NodeID

	// Entry relay connection
	entrySession *transport.Session
	entryNodeID  gossip.NodeID
	sessionIO    dataplane_adapter.SessionIO

	// Active flows
	flows sync.Map // FlowID -> *ClientFlow

	// Events
	events chan Event

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	logger *zap.Logger
}

// Config holds client configuration
type Config struct {
	IdentityKey *crypto.IdentityKey
	EntryRelay  string // "host:port" of entry relay
	Logger      *zap.Logger
}

// Event represents a client event
type Event struct {
	Type EventType
	Flow *FlowConn
	Err  error
}

// EventType represents event types
type EventType int

const (
	EventFlowEstablished EventType = iota
	EventFlowClosed
	EventError
)

// New creates a new MESHX client
func New(cfg *Config) (*Client, error) {
	if cfg == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}

	if cfg.IdentityKey == nil {
		return nil, fmt.Errorf("identity key is required")
	}

	if cfg.Logger == nil {
		var err error
		cfg.Logger, err = zap.NewProduction()
		if err != nil {
			return nil, fmt.Errorf("failed to create logger: %w", err)
		}
	}

	// Derive node ID
	cryptoNodeID := crypto.DeriveNodeID(cfg.IdentityKey.PublicKey)
	var nodeID gossip.NodeID
	copy(nodeID[:], cryptoNodeID[:])

	ctx, cancel := context.WithCancel(context.Background())

	client := &Client{
		identityKey: cfg.IdentityKey,
		nodeID:      nodeID,
		events:      make(chan Event, 16),
		ctx:         ctx,
		cancel:      cancel,
		logger:      cfg.Logger,
	}

	return client, nil
}

// Connect establishes a session with the entry relay
func (c *Client) Connect(ctx context.Context, entryRelay string) error {
	c.logger.Info("Connecting to entry relay",
		zap.String("relay", entryRelay))

	// Create QUIC transport
	tlsConfig, err := transport.GenerateTLSConfig()
	if err != nil {
		return fmt.Errorf("failed to create TLS config: %w", err)
	}

	quicTransport := transport.NewQUICTransport(tlsConfig)

	// Dial entry relay
	connRaw, err := quicTransport.Dial(ctx, entryRelay)
	if err != nil {
		return fmt.Errorf("failed to dial entry relay: %w", err)
	}

	// Create session from connection
	// Convert gossip.NodeID to crypto.NodeID
	var cryptoNodeID crypto.NodeID
	copy(cryptoNodeID[:], c.nodeID[:])
	sess := transport.NewSession(connRaw, cryptoNodeID, c.logger)

	// Perform handshake
	// TODO: Implement proper handshake with identity proof
	// For Phase 5.3, simplified handshake
	c.entrySession = sess
	c.entryNodeID = gossip.NodeID{} // TODO: Get from handshake

	// Create session adapter
	c.sessionIO = dataplane_adapter.NewQUICSessionIO(sess, c.entryNodeID, 256, c.logger)

	// Register chunk handler
	c.sessionIO.OnChunk(func(from gossip.NodeID, chunk *proto.Chunk) {
		c.handleIncomingChunk(from, chunk)
	})

	// Start receive loop
	c.wg.Add(1)
	go c.receiveLoop()

	c.logger.Info("Connected to entry relay",
		zap.String("relay", entryRelay))

	return nil
}

// OpenFlow creates a new flow to the specified exit node and destination
func (c *Client) OpenFlow(ctx context.Context, exitNodeID []byte, dest string) (*FlowConn, error) {
	if c.entrySession == nil {
		return nil, fmt.Errorf("not connected to entry relay")
	}

	// Generate FlowID
	var flowID dataplane.FlowID
	if _, err := rand.Read(flowID[:]); err != nil {
		return nil, fmt.Errorf("failed to generate flow ID: %w", err)
	}

	c.logger.Info("Opening flow",
		zap.String("flow_id", hex.EncodeToString(flowID[:8])),
		zap.String("dest", dest))

	// Convert exit node ID
	var exitID dataplane.NodeID
	copy(exitID[:], exitNodeID)

	// Create flow
	flow := dataplane.NewFlow(flowID, exitID, proto.FlowMode_FLOW_MODE_OST)

	// Initialize sender for uplink (Client -> Exit)
	sendWindow := uint32(256)
	flow.Sender = dataplane.NewSenderState(sendWindow)

	// Initialize receiver for downlink (Exit -> Client)
	recvCfg := dataplane.DefaultReceiverConfig()
	flow.Receiver = &dataplane.ReceiverState{
		RecvBuffer:   dataplane.NewReassemblyBuffer(recvCfg, 0),
		AckGen:       dataplane.NewAckGenerator(flowID, recvCfg),
		RecvWindow:   recvCfg.MaxBufferedChunks,
		ReplayWindow: dataplane.NewReplayWindow(recvCfg.ReplayWindowSize, 0),
	}

	// Create FlowConn
	flowConn := &FlowConn{
		client:   c,
		flow:     flow,
		readBuf:  make([]byte, 0, 64*1024),
		readCond: sync.NewCond(&sync.Mutex{}),
		logger:   c.logger,
	}

	// Store flow
	c.flows.Store(flowID, flowConn)

	// Send FlowSetup message
	setup := &proto.FlowSetup{
		Proto:        2,
		FlowId:       flowID[:],
		ExitNodeId:   exitNodeID,
		DestEndpoint: []byte(dest),
		Mode:         proto.FlowMode_FLOW_MODE_OST,
		// TODO: Add client ephemeral key and signature
		Timestamp: time.Now().Unix(),
	}

	// Serialize and send
	setupBytes, err := protobuf.Marshal(setup)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal FlowSetup: %w", err)
	}

	// Wrap in gossip envelope
	envelope := gossip.NewMessageEnvelope(
		gossip.MessageTypeFlowSetup,
		c.nodeID,
		5,
		setupBytes,
	)
	envBytes, err := envelope.Encode()
	if err != nil {
		return nil, fmt.Errorf("failed to encode envelope: %w", err)
	}

	if err := c.entrySession.SendMessage(envBytes); err != nil {
		return nil, fmt.Errorf("failed to send FlowSetup: %w", err)
	}

	// Set flow as established (in production, wait for FlowSetupAck)
	flow.SetEstablished()

	c.logger.Info("Flow opened",
		zap.String("flow_id", hex.EncodeToString(flowID[:8])))

	// Send event
	c.events <- Event{
		Type: EventFlowEstablished,
		Flow: flowConn,
	}

	return flowConn, nil
}

// receiveLoop receives and processes messages from entry relay
func (c *Client) receiveLoop() {
	defer c.wg.Done()

	c.logger.Info("Receive loop started")

	conn := c.entrySession.GetConnection()

	for {
		select {
		case <-c.ctx.Done():
			return
		default:
		}

		// Accept stream
		stream, err := conn.AcceptStream(c.ctx)
		if err != nil {
			if c.ctx.Err() != nil {
				return
			}
			c.logger.Debug("Failed to accept stream", zap.Error(err))
			continue
		}

		// Handle stream
		go c.handleStream(stream)
	}
}

// handleStream processes a single stream
func (c *Client) handleStream(streamRaw interface{}) {
	// Type assert to quic.Stream
	stream, ok := streamRaw.(quic.Stream)
	if !ok {
		c.logger.Error("Failed to type assert stream to quic.Stream")
		return
	}
	defer stream.Close()

	// Receive message
	msgBytes, err := c.entrySession.ReceiveMessage(stream)
	if err != nil {
		c.logger.Debug("Failed to receive message", zap.Error(err))
		return
	}

	// Decode envelope
	envelope, err := gossip.Decode(msgBytes)
	if err != nil {
		c.logger.Debug("Failed to decode message", zap.Error(err))
		return
	}

	// Process message
	switch envelope.Type {
	case gossip.MessageTypeFlowSetupAck:
		var ack proto.FlowSetupAck
		if err := protobuf.Unmarshal(envelope.Payload, &ack); err != nil {
			c.logger.Debug("Failed to unmarshal FlowSetupAck", zap.Error(err))
			return
		}
		c.handleFlowSetupAck(&ack)
	case gossip.MessageTypeChunk:
		var chunk proto.Chunk
		if err := protobuf.Unmarshal(envelope.Payload, &chunk); err != nil {
			c.logger.Debug("Failed to unmarshal chunk", zap.Error(err))
			return
		}
		// Type assert to QUICSessionIO to access HandleIncomingChunk
		if qsio, ok := c.sessionIO.(*dataplane_adapter.QUICSessionIO); ok {
			qsio.HandleIncomingChunk(&chunk)
		}
	default:
		c.logger.Debug("Unknown message type", zap.Uint8("type", uint8(envelope.Type)))
	}
}

// handleFlowSetupAck processes a FlowSetupAck from the exit node
func (c *Client) handleFlowSetupAck(ack *proto.FlowSetupAck) {
	var flowID dataplane.FlowID
	copy(flowID[:], ack.FlowId)

	c.logger.Info("Received FlowSetupAck",
		zap.String("flow_id", hex.EncodeToString(flowID[:8])),
		zap.Uint32("recv_window", ack.RecvWindowChunks))

	// Look up flow
	flowVal, ok := c.flows.Load(flowID)
	if !ok {
		c.logger.Debug("FlowSetupAck for unknown flow", zap.String("flow_id", hex.EncodeToString(flowID[:8])))
		return
	}

	flowConn, ok := flowVal.(*FlowConn)
	if !ok {
		c.logger.Error("Invalid flow type in map")
		return
	}

	// Update flow state
	// In full implementation: verify signature, derive E2E keys from ephemeral keys
	// For Phase 5.5: just mark as established
	if !flowConn.flow.IsEstablished() {
		flowConn.flow.SetEstablished()
		c.logger.Info("Flow fully established",
			zap.String("flow_id", hex.EncodeToString(flowID[:8])))
	}
}

// handleIncomingChunk processes incoming chunks for established flows
func (c *Client) handleIncomingChunk(from gossip.NodeID, chunk *proto.Chunk) {
	// TODO: Decrypt hop header to get FlowID and seq
	// For Phase 5.3, simplified implementation

	c.logger.Debug("Received chunk",
		zap.Int("hop_header_len", len(chunk.HopHeaderCiphertext)),
		zap.Int("e2e_len", len(chunk.E2ECiphertext)))

	// In production:
	// 1. Decrypt hop header
	// 2. Extract FlowID, seq
	// 3. Look up flow
	// 4. Pass to flow.Receiver.OnChunk()
	// 5. Deliver to FlowConn read buffer
}

// Close closes the client and all flows
func (c *Client) Close() error {
	c.cancel()

	// Close all flows
	c.flows.Range(func(key, value interface{}) bool {
		if flowConn, ok := value.(*FlowConn); ok {
			flowConn.Close()
		}
		return true
	})

	// Close session
	if c.sessionIO != nil {
		c.sessionIO.Close()
	}
	if c.entrySession != nil {
		c.entrySession.Close()
	}

	c.wg.Wait()

	c.logger.Info("Client closed")
	return nil
}

// Events returns the event channel
func (c *Client) Events() <-chan Event {
	return c.events
}

// Status returns client status
type Status struct {
	Connected  bool
	EntryRelay string
	ActiveFlows int
}

// GetStatus returns current client status
func (c *Client) GetStatus() Status {
	activeFlows := 0
	c.flows.Range(func(key, value interface{}) bool {
		activeFlows++
		return true
	})

	return Status{
		Connected:   c.entrySession != nil && !c.entrySession.IsClosed(),
		EntryRelay:  "", // TODO: Store entry relay address
		ActiveFlows: activeFlows,
	}
}
