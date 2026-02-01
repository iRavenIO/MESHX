package client

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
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
	events        chan Event
	eventsDropped uint64 // Phase 5.6 Sprint 3: atomic counter for dropped events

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

	// Perform handshake: send Hello message to relay
	// For Phase 5.5 MVP: simplified handshake without full identity verification
	stream, err := connRaw.OpenStreamSync(ctx)
	if err != nil {
		return fmt.Errorf("failed to open handshake stream: %w", err)
	}

	// Send Hello message
	hello := &gossip.HelloMessage{
		Magic:     gossip.HelloMagic,
		Version:   gossip.HelloVersion,
		Role:      "client",
		Timestamp: time.Now().Unix(),
	}
	copy(hello.NodeID[:], c.nodeID[:])
	hello.PublicKey = c.identityKey.PublicKey

	// Sign the hello message (signature over message without signature field)
	signData := gossip.SerializeHello(&gossip.HelloMessage{
		Magic:     hello.Magic,
		Version:   hello.Version,
		NodeID:    hello.NodeID,
		PublicKey: hello.PublicKey,
		Role:      hello.Role,
		Timestamp: hello.Timestamp,
	})
	hello.Signature = ed25519.Sign(c.identityKey.PrivateKey, signData)

	// Send serialized hello (includes signature)
	helloBytes := gossip.SerializeHello(hello)

	length := uint32(len(helloBytes))
	if err := binary.Write(stream, binary.BigEndian, length); err != nil {
		stream.Close()
		return fmt.Errorf("failed to write hello length: %w", err)
	}
	if _, err := stream.Write(helloBytes); err != nil {
		stream.Close()
		return fmt.Errorf("failed to write hello: %w", err)
	}
	stream.Close()

	// Receive relay's Hello response
	// The relay will send its Hello on a separate stream as part of the handshake protocol
	responseStream, err := connRaw.AcceptStream(ctx)
	if err != nil {
		return fmt.Errorf("failed to accept relay hello stream: %w", err)
	}
	defer responseStream.Close()

	// Read message length
	var relayHelloLen uint32
	if err := binary.Read(responseStream, binary.BigEndian, &relayHelloLen); err != nil {
		return fmt.Errorf("failed to read relay hello length: %w", err)
	}

	// Sanity check
	if relayHelloLen > 10*1024*1024 {
		return fmt.Errorf("relay hello too large: %d", relayHelloLen)
	}

	// Read relay hello
	relayHelloBytes := make([]byte, relayHelloLen)
	if _, err := io.ReadFull(responseStream, relayHelloBytes); err != nil {
		return fmt.Errorf("failed to read relay hello: %w", err)
	}

	// Deserialize relay hello
	relayHello, err := gossip.DeserializeHello(relayHelloBytes)
	if err != nil {
		return fmt.Errorf("failed to deserialize relay hello: %w", err)
	}

	// For Phase 5.5 MVP: basic validation only
	// Production: full signature verification
	if relayHello.Magic != gossip.HelloMagic {
		return fmt.Errorf("invalid relay hello magic: %x", relayHello.Magic)
	}

	c.logger.Debug("Received relay hello",
		zap.String("relay_node_id", hex.EncodeToString(relayHello.NodeID[:8])),
		zap.String("role", relayHello.Role))

	// Mark session as established
	sess.MarkEstablished()
	c.entrySession = sess
	copy(c.entryNodeID[:], relayHello.NodeID[:]) // Set relay node ID from handshake

	// Create session adapter with default workers (4)
	c.sessionIO = dataplane_adapter.NewQUICSessionIO(sess, c.nodeID, c.entryNodeID, 256, 0, c.logger)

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

	// Create FlowReceiver for proper reassembly (Phase 5.8)
	flowReceiver := dataplane.NewFlowReceiver(flowID, dataplane.DirectionDownlink, 0, recvCfg)

	// Create FlowConn
	flowConn := &FlowConn{
		client:       c,
		flow:         flow,
		readBuf:      make([]byte, 0, 64*1024),
		readCond:     sync.NewCond(&sync.Mutex{}),
		flowReceiver: flowReceiver,
		logger:       c.logger,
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

	// Send event (Phase 5.6 Sprint 3: non-blocking send with backpressure)
	select {
	case c.events <- Event{
		Type: EventFlowEstablished,
		Flow: flowConn,
	}:
		// Event sent successfully
	default:
		// Event channel full - drop event and count
		atomic.AddUint64(&c.eventsDropped, 1)
		c.logger.Debug("Dropped FlowEstablished event (channel full)")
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
	// 1. Decrypt hop header with placeholder hop key (same as relay nodes use)
	// For Phase 5.5 MVP: use same placeholder hop key as nodes
	var hopKey [32]byte
	copy(hopKey[:], []byte("placeholder-hop-key-for-testing-only"))

	hopCrypto, err := dataplane.NewHopCrypto(hopKey)
	if err != nil {
		c.logger.Debug("Failed to create hop crypto", zap.Error(err))
		return
	}

	hopHeaderBytes, err := hopCrypto.DecryptHopHeader(chunk.HopHeaderCiphertext)
	if err != nil {
		c.logger.Debug("Failed to decrypt hop header", zap.Error(err))
		return
	}

	// 2. Unmarshal hop header to extract FlowID, seq
	var hopHeader proto.HopHeader
	if err := protobuf.Unmarshal(hopHeaderBytes, &hopHeader); err != nil {
		c.logger.Debug("Failed to unmarshal hop header", zap.Error(err))
		return
	}

	// 3. Look up FlowConn by FlowID
	var flowID dataplane.FlowID
	copy(flowID[:], hopHeader.LocalFlowId)

	flowVal, ok := c.flows.Load(flowID)
	if !ok {
		c.logger.Debug("Chunk for unknown flow",
			zap.String("flow_id", hex.EncodeToString(flowID[:8])))
		return
	}

	flowConn, ok := flowVal.(*FlowConn)
	if !ok {
		c.logger.Error("Invalid flow type in map")
		return
	}

	// 4. Decrypt E2E payload with downlink chain key
	// For Phase 5.5 MVP: use FlowID as chain key (same as uplink for simplicity)
	var chainKey [32]byte
	copy(chainKey[:], flowID[:])

	e2eCrypto, err := dataplane.NewChunkCrypto(flowID, dataplane.DirectionDownlink, chainKey)
	if err != nil {
		c.logger.Debug("Failed to create E2E crypto", zap.Error(err))
		return
	}

	payloadBytes, err := e2eCrypto.Decrypt(hopHeader.ChunkSeq, chunk.E2ECiphertext, nil)
	if err != nil {
		c.logger.Debug("Failed to decrypt E2E payload", zap.Error(err))
		return
	}

	// 5. Unmarshal ChunkPayload proto
	var chunkPayload proto.ChunkPayload
	if err := protobuf.Unmarshal(payloadBytes, &chunkPayload); err != nil {
		c.logger.Debug("Failed to unmarshal chunk payload", zap.Error(err))
		return
	}

	c.logger.Debug("Received chunk",
		zap.String("flow_id", hex.EncodeToString(flowID[:8])),
		zap.Uint64("seq", hopHeader.ChunkSeq),
		zap.Int("payload_len", len(chunkPayload.Payload)))

	// 6. Pass to FlowReceiver.OnChunk() for proper reassembly (Phase 5.8)
	// This handles out-of-order chunks and delivers them in correct order
	delivered, _, err := flowConn.flowReceiver.OnChunk(
		hopHeader.ChunkSeq,
		chunkPayload.Payload,
		false, // isRetransmit
		false, // hasECN
	)
	if err != nil {
		c.logger.Debug("Chunk processing error",
			zap.String("flow_id", hex.EncodeToString(flowID[:8])),
			zap.Error(err))
		return
	}

	// 7. Deliver reassembled (in-order) chunks to FlowConn read buffer
	for _, chunk := range delivered {
		flowConn.appendToReadBuffer(chunk.Payload)
	}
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
	Connected     bool
	EntryRelay    string
	ActiveFlows   int
	EventsDropped uint64 // Phase 5.6 Sprint 3
}

// GetStatus returns current client status
func (c *Client) GetStatus() Status {
	activeFlows := 0
	c.flows.Range(func(key, value interface{}) bool {
		activeFlows++
		return true
	})

	return Status{
		Connected:     c.entrySession != nil && !c.entrySession.IsClosed(),
		EntryRelay:    "", // TODO: Store entry relay address
		ActiveFlows:   activeFlows,
		EventsDropped: atomic.LoadUint64(&c.eventsDropped),
	}
}
