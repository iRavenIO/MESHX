package dataplane_adapter

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"

	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/proto"
	"github.com/iRavenIO/MESHX/internal/transport"
	"go.uber.org/zap"
	protobuf "google.golang.org/protobuf/proto"
)

var (
	ErrQueueFull      = errors.New("dataplane_adapter: queue full")
	ErrSessionClosed  = errors.New("dataplane_adapter: session closed")
	ErrAdapterStopped = errors.New("dataplane_adapter: adapter stopped")
)

// SessionIO provides dataplane I/O over a QUIC session
type SessionIO interface {
	// SendControl sends a control message (gossip)
	SendControl(ctx context.Context, msg *gossip.MessageEnvelope) error

	// SendChunk sends a dataplane chunk
	SendChunk(ctx context.Context, chunk *proto.Chunk) error

	// OnChunk registers a callback for incoming chunks
	OnChunk(handler func(from gossip.NodeID, chunk *proto.Chunk))

	// Close closes the session I/O
	Close() error

	// IsClosed returns whether the session is closed
	IsClosed() bool

	// GetStats returns session statistics
	GetStats() SessionIOStats
}

// SessionIOStats holds statistics for a session
type SessionIOStats struct {
	ChunksSent     uint64
	ChunksReceived uint64
	ChunksDropped  uint64
	QueueSize      int
}

// QUICSessionIO implements SessionIO over a QUIC session
type QUICSessionIO struct {
	sess         *transport.Session
	remoteNodeID gossip.NodeID

	// Outbound chunk queue (bounded)
	chunkQueue    chan *proto.Chunk
	maxQueueSize  int
	chunksDropped uint64

	// Chunk handler
	chunkHandler func(from gossip.NodeID, chunk *proto.Chunk)
	handlerMu    sync.RWMutex

	// Metrics
	chunksSent     uint64
	chunksReceived uint64

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	logger *zap.Logger
}

// NewQUICSessionIO creates a new QUIC session I/O adapter
func NewQUICSessionIO(sess *transport.Session, remoteNodeID gossip.NodeID, maxQueueSize int, logger *zap.Logger) *QUICSessionIO {
	ctx, cancel := context.WithCancel(context.Background())

	sio := &QUICSessionIO{
		sess:         sess,
		remoteNodeID: remoteNodeID,
		chunkQueue:   make(chan *proto.Chunk, maxQueueSize),
		maxQueueSize: maxQueueSize,
		ctx:          ctx,
		cancel:       cancel,
		logger:       logger,
	}

	// Start send worker
	sio.wg.Add(1)
	go sio.sendWorker()

	return sio
}

// SendControl sends a control message (gossip)
func (sio *QUICSessionIO) SendControl(ctx context.Context, msg *gossip.MessageEnvelope) error {
	if sio.IsClosed() {
		return ErrSessionClosed
	}

	// Encode message
	msgBytes, err := msg.Encode()
	if err != nil {
		return err
	}

	// Send via session
	return sio.sess.SendMessage(msgBytes)
}

// SendChunk sends a dataplane chunk
func (sio *QUICSessionIO) SendChunk(ctx context.Context, chunk *proto.Chunk) error {
	if sio.IsClosed() {
		return ErrSessionClosed
	}

	// Non-blocking send to queue
	select {
	case sio.chunkQueue <- chunk:
		return nil
	default:
		// Queue full - tail drop
		atomic.AddUint64(&sio.chunksDropped, 1)
		return ErrQueueFull
	}
}

// OnChunk registers a callback for incoming chunks
func (sio *QUICSessionIO) OnChunk(handler func(from gossip.NodeID, chunk *proto.Chunk)) {
	sio.handlerMu.Lock()
	defer sio.handlerMu.Unlock()
	sio.chunkHandler = handler
}

// HandleIncomingChunk processes an incoming chunk
func (sio *QUICSessionIO) HandleIncomingChunk(chunk *proto.Chunk) {
	atomic.AddUint64(&sio.chunksReceived, 1)

	sio.handlerMu.RLock()
	handler := sio.chunkHandler
	sio.handlerMu.RUnlock()

	if handler != nil {
		// Call handler asynchronously to avoid blocking receive loop
		go handler(sio.remoteNodeID, chunk)
	}
}

// sendWorker sends chunks from the queue
func (sio *QUICSessionIO) sendWorker() {
	defer sio.wg.Done()

	for {
		select {
		case <-sio.ctx.Done():
			return
		case chunk := <-sio.chunkQueue:
			if err := sio.sendChunkDirect(chunk); err != nil {
				sio.logger.Debug("Failed to send chunk",
					zap.Error(err),
					zap.String("remote", string(sio.remoteNodeID[:])))
			} else {
				atomic.AddUint64(&sio.chunksSent, 1)
			}
		}
	}
}

// sendChunkDirect sends a chunk directly over the session
func (sio *QUICSessionIO) sendChunkDirect(chunk *proto.Chunk) error {
	// Serialize chunk as protobuf
	chunkBytes, err := protobuf.Marshal(chunk)
	if err != nil {
		return err
	}

	// Wrap in MessageEnvelope with type Chunk
	envelope := gossip.NewMessageEnvelope(
		gossip.MessageTypeChunk,
		sio.remoteNodeID,
		5, // TTL (not used for chunks, but required for envelope)
		chunkBytes,
	)

	// Encode envelope
	envBytes, err := envelope.Encode()
	if err != nil {
		return err
	}

	// Send via session
	return sio.sess.SendMessage(envBytes)
}

// Close closes the session I/O
func (sio *QUICSessionIO) Close() error {
	sio.cancel()
	sio.wg.Wait()
	close(sio.chunkQueue)
	return nil
}

// IsClosed returns whether the session is closed
func (sio *QUICSessionIO) IsClosed() bool {
	select {
	case <-sio.ctx.Done():
		return true
	default:
		return sio.sess.IsClosed()
	}
}

// GetStats returns session statistics
func (sio *QUICSessionIO) GetStats() SessionIOStats {
	return SessionIOStats{
		ChunksSent:     atomic.LoadUint64(&sio.chunksSent),
		ChunksReceived: atomic.LoadUint64(&sio.chunksReceived),
		ChunksDropped:  atomic.LoadUint64(&sio.chunksDropped),
		QueueSize:      len(sio.chunkQueue),
	}
}
