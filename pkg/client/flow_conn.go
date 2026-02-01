package client

import (
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/dataplane"
	"github.com/iRavenIO/MESHX/core/proto"
	"go.uber.org/zap"
)

// FlowConn implements io.ReadWriteCloser for a MESHX flow
type FlowConn struct {
	client       *Client
	flow         *dataplane.Flow
	chunkBuilder *dataplane.ChunkBuilder // Lazy-initialized chunk builder

	// Read buffer
	readBuf  []byte
	readCond *sync.Cond
	readMu   sync.Mutex

	// Flow receiver for reassembly (Phase 5.8: proper out-of-order handling)
	flowReceiver *dataplane.FlowReceiver

	// Write state
	writeMu sync.Mutex

	closed bool
	logger *zap.Logger
}

// Read reads data from the flow (implements io.Reader)
func (fc *FlowConn) Read(p []byte) (int, error) {
	fc.readCond.L.Lock()
	defer fc.readCond.L.Unlock()

	// Wait for data
	for len(fc.readBuf) == 0 && !fc.closed {
		fc.readCond.Wait()
	}

	if fc.closed && len(fc.readBuf) == 0 {
		return 0, io.EOF
	}

	// Copy from read buffer
	n := copy(p, fc.readBuf)
	fc.readBuf = fc.readBuf[n:]

	return n, nil
}

// Write writes data to the flow (implements io.Writer)
func (fc *FlowConn) Write(p []byte) (int, error) {
	fc.writeMu.Lock()
	defer fc.writeMu.Unlock()

	fc.logger.Debug("FlowConn.Write called",
		zap.Int("data_len", len(p)),
		zap.Bool("closed", fc.closed),
		zap.Bool("established", fc.flow.IsEstablished()))

	if fc.closed {
		fc.logger.Debug("FlowConn.Write: flow is closed")
		return 0, fmt.Errorf("flow closed")
	}

	if !fc.flow.IsEstablished() {
		fc.logger.Debug("FlowConn.Write: flow not established")
		return 0, fmt.Errorf("flow not established")
	}

	// Get chunk builder (create if needed)
	builder, err := fc.getOrCreateChunkBuilder()
	if err != nil {
		return 0, fmt.Errorf("failed to get chunk builder: %w", err)
	}

	// Chunk payload into MTU-sized pieces (max 16KB per chunk)
	totalWritten := 0
	offset := uint64(0)

	for len(p) > 0 {
		// Determine chunk size (max 16KB)
		chunkSize := len(p)
		if chunkSize > dataplane.MaxChunkPayloadSize {
			chunkSize = dataplane.MaxChunkPayloadSize
		}

		chunkData := p[:chunkSize]
		p = p[chunkSize:]

		// Get next sequence number from sender
		// For Phase 5.5 MVP: use simple counter (full window management in Phase 5.6)
		seq := fc.flow.Sender.NextSeq
		fc.flow.Sender.NextSeq++

		// Build hop parameters (simplified for single-hop MVP)
		// For Phase 5.5 MVP: use full 16-byte flow ID as local flow ID
		hopParams := &dataplane.HopParams{
			LocalFlowID:  fc.flow.FlowID[:], // Full 16 bytes for MVP (production uses per-hop mapping)
			PathID:       0,                  // Single path for MVP
			TTL:          10,
			Flags:        0,
			NextHopToken: fc.flow.ExitNodeID[:16], // Use exit node ID as next-hop token
		}

		// Build encrypted chunk
		encChunk, err := builder.BuildChunk(seq, offset, chunkData, 0, hopParams)
		if err != nil {
			return totalWritten, fmt.Errorf("failed to build chunk: %w", err)
		}

		// Convert to proto.Chunk
		protoChunk := &proto.Chunk{
			HopHeaderCiphertext: encChunk.HopHeaderCiphertext,
			E2ECiphertext:       encChunk.E2ECiphertext,
		}

		// Send via session IO (which wraps normalizer if enabled)
		fc.logger.Debug("FlowConn.Write: sending chunk via sessionIO",
			zap.Uint64("seq", seq),
			zap.Int("chunk_size", chunkSize))
		if err := fc.client.sessionIO.SendChunk(nil, protoChunk); err != nil {
			fc.logger.Error("FlowConn.Write: SendChunk failed", zap.Error(err))
			return totalWritten, fmt.Errorf("failed to send chunk: %w", err)
		}
		fc.logger.Debug("FlowConn.Write: chunk sent successfully", zap.Uint64("seq", seq))

		totalWritten += chunkSize
		offset += uint64(chunkSize)

		fc.logger.Debug("Sent chunk",
			zap.Uint64("seq", seq),
			zap.Int("size", chunkSize),
			zap.Uint64("offset", offset))
	}

	return totalWritten, nil
}

// getOrCreateChunkBuilder creates or returns existing chunk builder for this flow
func (fc *FlowConn) getOrCreateChunkBuilder() (*dataplane.ChunkBuilder, error) {
	if fc.chunkBuilder != nil {
		return fc.chunkBuilder, nil
	}

	// For Phase 5.5 MVP: use placeholder keys (must match node's placeholder keys)
	// In production (Phase 5.6): derive from DH key exchange in FlowSetup
	var chainKey [32]byte
	var hopKey [32]byte

	// Use flow ID as seed for E2E encryption (simplified)
	copy(chainKey[:], fc.flow.FlowID[:])
	// Use same placeholder hop key as relay nodes
	copy(hopKey[:], []byte("placeholder-hop-key-for-testing-only"))

	builder, err := dataplane.NewChunkBuilder(
		fc.flow.FlowID,
		dataplane.DirectionUplink, // Client -> Exit
		chainKey,
		hopKey,
	)
	if err != nil {
		return nil, err
	}

	fc.chunkBuilder = builder
	return builder, nil
}

// Close closes the flow (implements io.Closer)
func (fc *FlowConn) Close() error {
	fc.readCond.L.Lock()
	fc.closed = true
	fc.readCond.L.Unlock()
	fc.readCond.Broadcast()

	// Set flow as closing
	fc.flow.SetClosing()

	// Remove from client's flow map
	fc.client.flows.Delete(fc.flow.FlowID)

	fc.logger.Info("Flow closed")

	// Send event
	fc.client.events <- Event{
		Type: EventFlowClosed,
		Flow: fc,
	}

	return nil
}

// SetDeadline sets read and write deadlines (implements net.Conn interface)
func (fc *FlowConn) SetDeadline(t time.Time) error {
	// TODO: Implement deadline support
	return nil
}

// SetReadDeadline sets read deadline (implements net.Conn interface)
func (fc *FlowConn) SetReadDeadline(t time.Time) error {
	// TODO: Implement read deadline support
	return nil
}

// SetWriteDeadline sets write deadline (implements net.Conn interface)
func (fc *FlowConn) SetWriteDeadline(t time.Time) error {
	// TODO: Implement write deadline support
	return nil
}

// appendToReadBuffer appends data to the read buffer (called by Client)
func (fc *FlowConn) appendToReadBuffer(data []byte) {
	fc.readCond.L.Lock()
	fc.readBuf = append(fc.readBuf, data...)
	fc.readCond.L.Unlock()
	fc.readCond.Signal()
}
