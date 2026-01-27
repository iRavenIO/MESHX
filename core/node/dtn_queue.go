package node

import (
	"container/list"
	"sync"
	"time"

	"go.uber.org/zap"
)

// DTNMessage represents a queued message in DTN mode
type DTNMessage struct {
	ID           string
	Payload      []byte
	Destination  string
	Priority     int
	EnqueueTime  time.Time
	LastAttempt  time.Time
	RetryCount   int
	MaxRetries   int
	NextRetry    time.Time
}

// DTNQueue manages store-and-forward message queue for Mode D
type DTNQueue struct {
	mu sync.RWMutex

	// Queue storage (bounded)
	messages  *list.List // List of *DTNMessage
	messageMap map[string]*list.Element // For O(1) lookup
	maxSize   int // Max messages (1000)
	maxMsgSize int // Max message size (10KB for text-only)

	// GC parameters
	maxAge time.Duration // Max message age (24 hours)
	gcInterval time.Duration // GC runs every 10 minutes

	// Retry backoff (exponential with long delays)
	baseRetryDelay time.Duration // 10 minutes
	maxRetryDelay  time.Duration // 60 minutes

	// Metrics
	totalEnqueued  uint64
	totalDequeued  uint64
	totalDropped   uint64
	totalExpired   uint64

	stopChan chan struct{}
	wg       sync.WaitGroup

	logger *zap.Logger
}

// NewDTNQueue creates a new DTN message queue
func NewDTNQueue(logger *zap.Logger) *DTNQueue {
	dq := &DTNQueue{
		messages:       list.New(),
		messageMap:     make(map[string]*list.Element),
		maxSize:        1000, // Bounded queue
		maxMsgSize:     10 * 1024, // 10KB max (text-only)
		maxAge:         24 * time.Hour,
		gcInterval:     10 * time.Minute,
		baseRetryDelay: 10 * time.Minute,
		maxRetryDelay:  60 * time.Minute,
		stopChan:       make(chan struct{}),
		logger:         logger,
	}

	// Start GC loop
	dq.wg.Add(1)
	go dq.gcLoop()

	return dq
}

// Enqueue adds a message to the queue
// Returns error if queue is full or message too large
func (dq *DTNQueue) Enqueue(msg *DTNMessage) error {
	dq.mu.Lock()
	defer dq.mu.Unlock()

	// Check message size
	if len(msg.Payload) > dq.maxMsgSize {
		dq.totalDropped++
		return ErrMessageTooLarge
	}

	// Check queue capacity
	if dq.messages.Len() >= dq.maxSize {
		// Evict oldest low-priority message
		dq.evictOldestLocked()
	}

	// Add to queue
	msg.EnqueueTime = time.Now()
	msg.NextRetry = time.Now() // Can be sent immediately
	elem := dq.messages.PushBack(msg)
	dq.messageMap[msg.ID] = elem
	dq.totalEnqueued++

	dq.logger.Debug("Message enqueued (DTN mode)",
		zap.String("msg_id", msg.ID[:16]),
		zap.Int("queue_len", dq.messages.Len()))

	return nil
}

// Dequeue returns the next message ready for delivery
// Returns nil if no messages are ready (respects NextRetry backoff)
func (dq *DTNQueue) Dequeue() *DTNMessage {
	dq.mu.Lock()
	defer dq.mu.Unlock()

	now := time.Now()

	// Find first message ready for retry
	for elem := dq.messages.Front(); elem != nil; elem = elem.Next() {
		msg := elem.Value.(*DTNMessage)
		if now.After(msg.NextRetry) || now.Equal(msg.NextRetry) {
			// Remove from queue
			dq.messages.Remove(elem)
			delete(dq.messageMap, msg.ID)
			dq.totalDequeued++
			return msg
		}
	}

	return nil
}

// RecordDeliverySuccess marks a message as successfully delivered
func (dq *DTNQueue) RecordDeliverySuccess(msgID string) {
	dq.mu.Lock()
	defer dq.mu.Unlock()

	// Message already dequeued, nothing to do
	dq.logger.Debug("Message delivered successfully",
		zap.String("msg_id", msgID[:16]))
}

// RecordDeliveryFailure re-enqueues a message with exponential backoff
func (dq *DTNQueue) RecordDeliveryFailure(msg *DTNMessage) {
	dq.mu.Lock()
	defer dq.mu.Unlock()

	msg.RetryCount++
	msg.LastAttempt = time.Now()

	// Calculate next retry with exponential backoff
	retryDelay := dq.baseRetryDelay * time.Duration(1<<uint(msg.RetryCount))
	if retryDelay > dq.maxRetryDelay {
		retryDelay = dq.maxRetryDelay
	}
	msg.NextRetry = time.Now().Add(retryDelay)

	// Check if max retries exceeded
	if msg.MaxRetries > 0 && msg.RetryCount >= msg.MaxRetries {
		dq.totalDropped++
		dq.logger.Warn("Message dropped after max retries",
			zap.String("msg_id", msg.ID[:16]),
			zap.Int("retries", msg.RetryCount))
		return
	}

	// Re-enqueue
	elem := dq.messages.PushBack(msg)
	dq.messageMap[msg.ID] = elem

	dq.logger.Debug("Message re-enqueued with backoff",
		zap.String("msg_id", msg.ID[:16]),
		zap.Duration("next_retry", retryDelay),
		zap.Int("retry_count", msg.RetryCount))
}

// evictOldestLocked removes the oldest low-priority message (must hold lock)
func (dq *DTNQueue) evictOldestLocked() {
	if dq.messages.Len() == 0 {
		return
	}

	// Find oldest low-priority message
	var oldestElem *list.Element
	var oldestTime time.Time
	first := true

	for elem := dq.messages.Front(); elem != nil; elem = elem.Next() {
		msg := elem.Value.(*DTNMessage)
		if msg.Priority <= 1 { // Only evict low-priority
			if first || msg.EnqueueTime.Before(oldestTime) {
				oldestElem = elem
				oldestTime = msg.EnqueueTime
				first = false
			}
		}
	}

	if oldestElem != nil {
		msg := oldestElem.Value.(*DTNMessage)
		dq.messages.Remove(oldestElem)
		delete(dq.messageMap, msg.ID)
		dq.totalDropped++

		dq.logger.Debug("Evicted oldest message (queue full)",
			zap.String("msg_id", msg.ID[:16]))
	} else {
		// No low-priority messages, evict oldest regardless
		elem := dq.messages.Front()
		if elem != nil {
			msg := elem.Value.(*DTNMessage)
			dq.messages.Remove(elem)
			delete(dq.messageMap, msg.ID)
			dq.totalDropped++
		}
	}
}

// gcLoop periodically removes expired messages
func (dq *DTNQueue) gcLoop() {
	defer dq.wg.Done()

	ticker := time.NewTicker(dq.gcInterval)
	defer ticker.Stop()

	for {
		select {
		case <-dq.stopChan:
			return
		case <-ticker.C:
			dq.collectExpired()
		}
	}
}

// collectExpired removes messages older than maxAge
func (dq *DTNQueue) collectExpired() {
	dq.mu.Lock()
	defer dq.mu.Unlock()

	now := time.Now()
	toDelete := make([]*list.Element, 0)

	// Find expired messages
	for elem := dq.messages.Front(); elem != nil; elem = elem.Next() {
		msg := elem.Value.(*DTNMessage)
		if now.Sub(msg.EnqueueTime) > dq.maxAge {
			toDelete = append(toDelete, elem)
		}
	}

	// Delete expired
	for _, elem := range toDelete {
		msg := elem.Value.(*DTNMessage)
		dq.messages.Remove(elem)
		delete(dq.messageMap, msg.ID)
		dq.totalExpired++
	}

	if len(toDelete) > 0 {
		dq.logger.Debug("Garbage collected expired DTN messages",
			zap.Int("count", len(toDelete)))
	}
}

// Stop stops the GC loop
func (dq *DTNQueue) Stop() {
	close(dq.stopChan)
	dq.wg.Wait()
}

// GetStats returns queue statistics
func (dq *DTNQueue) GetStats() DTNQueueStats {
	dq.mu.RLock()
	defer dq.mu.RUnlock()

	return DTNQueueStats{
		QueueLength:    dq.messages.Len(),
		TotalEnqueued:  dq.totalEnqueued,
		TotalDequeued:  dq.totalDequeued,
		TotalDropped:   dq.totalDropped,
		TotalExpired:   dq.totalExpired,
	}
}

// DTNQueueStats holds statistics for the DTN queue
type DTNQueueStats struct {
	QueueLength   int
	TotalEnqueued uint64
	TotalDequeued uint64
	TotalDropped  uint64
	TotalExpired  uint64
}

var (
	ErrMessageTooLarge = &nodeError{"message exceeds 10KB limit (DTN text-only)"}
	ErrQueueFull       = &nodeError{"DTN queue full"}
)

type nodeError struct {
	msg string
}

func (e *nodeError) Error() string {
	return e.msg
}
