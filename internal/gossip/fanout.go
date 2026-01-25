package gossip

import (
	"context"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/internal/membership"
	"go.uber.org/zap"
)

// Priority levels for gossip messages
type Priority int

const (
	PriorityP0 Priority = 0 // Critical (new updates, burst for 30s)
	PriorityP1 Priority = 1 // High (periodic anti-entropy)
	PriorityP2 Priority = 2 // Normal (claims, metrics)
)

// GossipItem represents an item to be gossiped
type GossipItem struct {
	Message  *GossipMessage
	Priority Priority
	Deadline time.Time
}

// GossipQueue manages priority queues for gossip messages
type GossipQueue struct {
	mu sync.Mutex

	p0 chan *GossipItem
	p1 chan *GossipItem
	p2 chan *GossipItem

	closeChan chan struct{}
	closeOnce sync.Once
}

// NewGossipQueue creates a new gossip queue
func NewGossipQueue(p0Size, p1Size, p2Size int) *GossipQueue {
	return &GossipQueue{
		p0:        make(chan *GossipItem, p0Size),
		p1:        make(chan *GossipItem, p1Size),
		p2:        make(chan *GossipItem, p2Size),
		closeChan: make(chan struct{}),
	}
}

// Enqueue adds a message to the appropriate priority queue
func (gq *GossipQueue) Enqueue(item *GossipItem) error {
	select {
	case <-gq.closeChan:
		return ErrQueueClosed
	default:
	}

	switch item.Priority {
	case PriorityP0:
		select {
		case gq.p0 <- item:
			return nil
		default:
			return ErrQueueFull
		}
	case PriorityP1:
		select {
		case gq.p1 <- item:
			return nil
		default:
			return ErrQueueFull
		}
	case PriorityP2:
		select {
		case gq.p2 <- item:
			return nil
		default:
			return ErrQueueFull
		}
	default:
		return ErrInvalidPriority
	}
}

// Dequeue retrieves the next message respecting priority
func (gq *GossipQueue) Dequeue(ctx context.Context) (*GossipItem, error) {
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-gq.closeChan:
			return nil, ErrQueueClosed
		case item := <-gq.p0:
			// Check deadline
			if time.Now().Before(item.Deadline) {
				return item, nil
			}
			// Expired, continue to next
		case item := <-gq.p1:
			// Only process P1 if P0 is empty
			select {
			case p0Item := <-gq.p0:
				// Put P1 back and return P0
				gq.p1 <- item
				if time.Now().Before(p0Item.Deadline) {
					return p0Item, nil
				}
			default:
				if time.Now().Before(item.Deadline) {
					return item, nil
				}
			}
		case item := <-gq.p2:
			// Only process P2 if P0 and P1 are empty
			select {
			case p0Item := <-gq.p0:
				gq.p2 <- item
				if time.Now().Before(p0Item.Deadline) {
					return p0Item, nil
				}
			case p1Item := <-gq.p1:
				gq.p2 <- item
				if time.Now().Before(p1Item.Deadline) {
					return p1Item, nil
				}
			default:
				if time.Now().Before(item.Deadline) {
					return item, nil
				}
			}
		}
	}
}

// Close closes the queue
func (gq *GossipQueue) Close() {
	gq.closeOnce.Do(func() {
		close(gq.closeChan)
	})
}

// Size returns the current size of each priority queue
func (gq *GossipQueue) Size() (int, int, int) {
	return len(gq.p0), len(gq.p1), len(gq.p2)
}

// FanoutScheduler manages gossip fanout to neighbors
type FanoutScheduler struct {
	mu sync.Mutex

	queue           *GossipQueue
	neighborManager *membership.NeighborManager
	fanoutCount     int
	interval        time.Duration
	logger          *zap.Logger

	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
}

// NewFanoutScheduler creates a new fanout scheduler
func NewFanoutScheduler(
	neighborManager *membership.NeighborManager,
	fanoutCount int,
	interval time.Duration,
	logger *zap.Logger,
) *FanoutScheduler {
	ctx, cancel := context.WithCancel(context.Background())

	return &FanoutScheduler{
		queue:           NewGossipQueue(100, 500, 1000),
		neighborManager: neighborManager,
		fanoutCount:     fanoutCount,
		interval:        interval,
		logger:          logger,
		ctx:             ctx,
		cancel:          cancel,
	}
}

// Start starts the fanout scheduler
func (fs *FanoutScheduler) Start() {
	fs.wg.Add(1)
	go fs.run()
}

// Stop stops the fanout scheduler
func (fs *FanoutScheduler) Stop() {
	fs.cancel()
	fs.queue.Close()
	fs.wg.Wait()
}

// run is the main fanout loop
func (fs *FanoutScheduler) run() {
	defer fs.wg.Done()

	ticker := time.NewTicker(fs.interval)
	defer ticker.Stop()

	for {
		select {
		case <-fs.ctx.Done():
			return
		case <-ticker.C:
			fs.processFanout()
		}
	}
}

// processFanout processes pending gossip messages
func (fs *FanoutScheduler) processFanout() {
	// Dequeue and send messages
	for i := 0; i < 10; i++ { // Process up to 10 messages per interval
		select {
		case <-fs.ctx.Done():
			return
		default:
		}

		item, err := fs.queue.Dequeue(fs.ctx)
		if err != nil {
			return
		}

		fs.sendToNeighbors(item.Message)
	}
}

// sendToNeighbors sends a message to random neighbors
func (fs *FanoutScheduler) sendToNeighbors(msg *GossipMessage) {
	neighbors := fs.neighborManager.GetHealthyNeighbors()
	if len(neighbors) == 0 {
		return
	}

	// Select random neighbors (fanout)
	count := fs.fanoutCount
	if count > len(neighbors) {
		count = len(neighbors)
	}

	// Simple random selection (could be improved with proper shuffling)
	for i := 0; i < count && i < len(neighbors); i++ {
		neighbor := neighbors[i]
		if err := fs.sendMessage(neighbor, msg); err != nil {
			fs.logger.Warn("failed to send gossip message",
				zap.String("neighbor", neighbor.NodeID.String()),
				zap.Error(err),
			)
		}
	}
}

// sendMessage sends a message to a specific neighbor
func (fs *FanoutScheduler) sendMessage(neighbor *membership.Neighbor, msg *GossipMessage) error {
	// Serialize message
	data, err := EncodePayload(msg)
	if err != nil {
		return err
	}

	// Send via session
	return neighbor.Session.SendMessage(data)
}

// Gossip adds a message to the gossip queue
func (fs *FanoutScheduler) Gossip(msg *GossipMessage, priority Priority, ttl time.Duration) error {
	item := &GossipItem{
		Message:  msg,
		Priority: priority,
		Deadline: time.Now().Add(ttl),
	}

	return fs.queue.Enqueue(item)
}

// BurstP0 bursts a P0 message to all neighbors for a duration
func (fs *FanoutScheduler) BurstP0(msg *GossipMessage, duration time.Duration) {
	fs.wg.Add(1)
	go func() {
		defer fs.wg.Done()

		deadline := time.Now().Add(duration)
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()

		for time.Now().Before(deadline) {
			select {
			case <-fs.ctx.Done():
				return
			case <-ticker.C:
				neighbors := fs.neighborManager.GetAllNeighbors()
				for _, neighbor := range neighbors {
					if err := fs.sendMessage(neighbor, msg); err != nil {
						fs.logger.Debug("burst send failed",
							zap.String("neighbor", neighbor.NodeID.String()),
							zap.Error(err),
						)
					}
				}
			}
		}

		fs.logger.Info("P0 burst completed",
			zap.String("msg_type", string(msg.Type)),
			zap.Duration("duration", duration),
		)
	}()
}

var (
	ErrQueueClosed     = &GossipError{Message: "queue closed"}
	ErrQueueFull       = &GossipError{Message: "queue full"}
	ErrInvalidPriority = &GossipError{Message: "invalid priority"}
)

// GossipError represents a gossip error
type GossipError struct {
	Message string
}

func (e *GossipError) Error() string {
	return e.Message
}
