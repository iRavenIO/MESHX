package client

import (
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/dataplane"
	"go.uber.org/zap"
)

// FlowConn implements io.ReadWriteCloser for a MESHX flow
type FlowConn struct {
	client *Client
	flow   *dataplane.Flow

	// Read buffer
	readBuf  []byte
	readCond *sync.Cond
	readMu   sync.Mutex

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

	if fc.closed {
		return 0, fmt.Errorf("flow closed")
	}

	if !fc.flow.IsEstablished() {
		return 0, fmt.Errorf("flow not established")
	}

	// For Phase 5.3, simplified write implementation
	// In production:
	// 1. Chunk payload into MTU-sized pieces
	// 2. For each chunk:
	//    a. Call flow.Sender.SendChunk() to get seq and pathID
	//    b. Encrypt with E2E key (flow.CK_up)
	//    c. Wrap in hop AEAD
	//    d. Send via client.sessionIO.SendChunk()

	// For now, just log the write
	fc.logger.Debug("Write called",
		zap.Int("len", len(p)))

	// TODO: Implement actual chunking and encryption
	// For Phase 5.3 testing, we'll skip this and rely on integration tests

	return len(p), nil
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
