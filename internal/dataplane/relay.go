package dataplane

import (
	"errors"
	"sync"

	"github.com/iRavenIO/MESHX/internal/membership"
	"go.uber.org/zap"
)

var (
	ErrTTLExpired       = errors.New("TTL expired")
	ErrNoNextHop        = errors.New("no next hop found")
	ErrQueueFull        = errors.New("relay queue full")
)

// RelayQueue holds chunks waiting to be forwarded
type RelayQueue struct {
	mu     sync.Mutex
	chunks chan *Chunk
	maxSize int
}

// NewRelayQueue creates a new relay queue
func NewRelayQueue(maxSize int) *RelayQueue {
	return &RelayQueue{
		chunks:  make(chan *Chunk, maxSize),
		maxSize: maxSize,
	}
}

// Enqueue adds a chunk to the queue
func (rq *RelayQueue) Enqueue(chunk *Chunk) error {
	select {
	case rq.chunks <- chunk:
		return nil
	default:
		return ErrQueueFull
	}
}

// Dequeue removes a chunk from the queue
func (rq *RelayQueue) Dequeue() (*Chunk, bool) {
	select {
	case chunk := <-rq.chunks:
		return chunk, true
	default:
		return nil, false
	}
}

// Size returns the current queue size
func (rq *RelayQueue) Size() int {
	return len(rq.chunks)
}

// RelayForwarder handles chunk forwarding for relay nodes
type RelayForwarder struct {
	mu sync.RWMutex

	neighborManager *membership.NeighborManager
	hopKey          []byte // This relay's hop key
	queues          map[[16]byte]*RelayQueue // Per next-hop queues
	logger          *zap.Logger

	// Statistics
	chunksForwarded uint64
	chunksDropped   uint64
}

// NewRelayForwarder creates a new relay forwarder
func NewRelayForwarder(neighborManager *membership.NeighborManager, hopKey []byte, logger *zap.Logger) *RelayForwarder {
	return &RelayForwarder{
		neighborManager: neighborManager,
		hopKey:          hopKey,
		queues:          make(map[[16]byte]*RelayQueue),
		logger:          logger,
	}
}

// ForwardChunk processes and forwards a chunk
func (rf *RelayForwarder) ForwardChunk(chunk *Chunk, fromNeighbor *membership.Neighbor) error {
	// Decrypt hop header
	header, err := DecryptChunkHop(rf.hopKey, chunk)
	if err != nil {
		rf.logger.Warn("failed to decrypt hop header",
			zap.Error(err),
		)
		rf.incrementDropped()
		return err
	}

	// Check TTL
	if header.TTL == 0 {
		rf.logger.Debug("chunk TTL expired",
			zap.Uint64("seq", header.ChunkSeq),
		)
		rf.incrementDropped()
		return ErrTTLExpired
	}

	// Decrement TTL
	header.TTL--

	// Look up next hop using NextHopToken
	nextHop, err := rf.findNextHop(header.NextHopToken)
	if err != nil {
		rf.logger.Warn("no next hop found",
			zap.Error(err),
		)
		rf.incrementDropped()
		return err
	}

	// Re-encrypt hop header with next hop's key
	// (In production, would use onion-style layer removal)
	newHopCiphertext, err := EncryptHopHeader(rf.hopKey, header)
	if err != nil {
		return err
	}

	newChunk := &Chunk{
		HopHeaderCiphertext: newHopCiphertext,
		E2ECiphertext:       chunk.E2ECiphertext, // E2E payload unchanged
	}

	// Enqueue for forwarding
	if err := rf.enqueueForNextHop(header.NextHopToken, newChunk); err != nil {
		rf.incrementDropped()
		return err
	}

	// Send to next hop
	if err := rf.sendToNextHop(nextHop, newChunk); err != nil {
		rf.logger.Warn("failed to send to next hop",
			zap.String("next_hop", nextHop.NodeID.String()),
			zap.Error(err),
		)
		rf.incrementDropped()
		return err
	}

	rf.incrementForwarded()

	rf.logger.Debug("chunk forwarded",
		zap.Uint64("seq", header.ChunkSeq),
		zap.Uint8("ttl", header.TTL),
		zap.String("next_hop", nextHop.NodeID.String()),
	)

	return nil
}

// findNextHop finds the next hop neighbor using the token
func (rf *RelayForwarder) findNextHop(token [16]byte) (*membership.Neighbor, error) {
	// In a real implementation, the token would map to a specific neighbor
	// For now, select a random healthy neighbor
	neighbors := rf.neighborManager.GetHealthyNeighbors()
	if len(neighbors) == 0 {
		return nil, ErrNoNextHop
	}

	// Simple selection (in production, would use token lookup)
	return neighbors[0], nil
}

// enqueueForNextHop adds a chunk to the next hop's queue
func (rf *RelayForwarder) enqueueForNextHop(token [16]byte, chunk *Chunk) error {
	rf.mu.Lock()
	defer rf.mu.Unlock()

	queue, exists := rf.queues[token]
	if !exists {
		queue = NewRelayQueue(1000)
		rf.queues[token] = queue
	}

	return queue.Enqueue(chunk)
}

// sendToNextHop sends a chunk to the next hop neighbor
func (rf *RelayForwarder) sendToNextHop(neighbor *membership.Neighbor, chunk *Chunk) error {
	// Serialize chunk
	data := SerializeChunk(chunk)

	// Send via session
	return neighbor.Session.SendMessage(data)
}

// incrementForwarded increments the forwarded counter
func (rf *RelayForwarder) incrementForwarded() {
	rf.mu.Lock()
	defer rf.mu.Unlock()
	rf.chunksForwarded++
}

// incrementDropped increments the dropped counter
func (rf *RelayForwarder) incrementDropped() {
	rf.mu.Lock()
	defer rf.mu.Unlock()
	rf.chunksDropped++
}

// GetStats returns forwarding statistics
func (rf *RelayForwarder) GetStats() (forwarded, dropped uint64) {
	rf.mu.RLock()
	defer rf.mu.RUnlock()
	return rf.chunksForwarded, rf.chunksDropped
}

// CleanupQueues removes empty queues
func (rf *RelayForwarder) CleanupQueues() {
	rf.mu.Lock()
	defer rf.mu.Unlock()

	for token, queue := range rf.queues {
		if queue.Size() == 0 {
			delete(rf.queues, token)
		}
	}
}
