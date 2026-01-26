package netsim

import (
	"container/heap"
	"sync"
	"time"
)

// Packet represents a network packet in transit.
type Packet struct {
	Data      []byte
	DeliverAt time.Time
}

// Link represents a unidirectional network link with impairments.
type Link struct {
	Name         string
	OneWayDelay  time.Duration
	JitterPct    float64 // Jitter as percentage of base delay (0.0 = no jitter)
	MaxQueueSize int
	LossModel    LossModel    // Loss model (nil = no loss)
	ReorderModel ReorderModel // Reorder model (nil = no reordering)
	rng          *DeterministicRNG

	queue      *packetQueue
	queueMu    sync.Mutex
	stopCh     chan struct{}
	deliveryCh chan []byte

	// Statistics
	sentPkt          uint64 // Packets successfully queued
	droppedPkt       uint64 // Packets dropped (loss + queue full)
	lossDroppedPkt   uint64 // Packets dropped due to loss model
	blackholeDropped uint64 // Packets dropped due to blackhole (subset of lossDroppedPkt)
	reorderedPkt     uint64 // Packets that were reordered
	sentBytes        uint64 // Bytes sent
	droppedBytes     uint64 // Bytes dropped
}

// NewLink creates a new network link with the given parameters.
func NewLink(name string, oneWayDelay time.Duration, jitterPct float64, maxQueueSize int, rng *DeterministicRNG) *Link {
	return &Link{
		Name:         name,
		OneWayDelay:  oneWayDelay,
		JitterPct:    jitterPct,
		MaxQueueSize: maxQueueSize,
		LossModel:    &NoLoss{}, // Default: no loss
		rng:          rng,
		queue:        newPacketQueue(),
		stopCh:       make(chan struct{}),
		deliveryCh:   make(chan []byte, maxQueueSize),
	}
}

// NewLinkWithLoss creates a new network link with a loss model.
func NewLinkWithLoss(name string, oneWayDelay time.Duration, jitterPct float64, maxQueueSize int, lossModel LossModel, rng *DeterministicRNG) *Link {
	link := NewLink(name, oneWayDelay, jitterPct, maxQueueSize, rng)
	if lossModel != nil {
		link.LossModel = lossModel
	}
	return link
}

// NewLinkWithImpairments creates a new network link with loss and reorder models.
func NewLinkWithImpairments(name string, oneWayDelay time.Duration, jitterPct float64, maxQueueSize int, lossModel LossModel, reorderModel ReorderModel, rng *DeterministicRNG) *Link {
	link := NewLink(name, oneWayDelay, jitterPct, maxQueueSize, rng)
	if lossModel != nil {
		link.LossModel = lossModel
	}
	if reorderModel != nil {
		link.ReorderModel = reorderModel
	}
	return link
}

// Start begins processing packets on this link.
func (l *Link) Start() {
	go l.deliveryLoop()
}

// Stop halts the link.
func (l *Link) Stop() {
	close(l.stopCh)
}

// Send enqueues a packet for delayed delivery.
func (l *Link) Send(data []byte) error {
	l.queueMu.Lock()
	defer l.queueMu.Unlock()

	pktSize := len(data)
	now := time.Now()

	// Apply loss model first
	if l.LossModel != nil && l.LossModel.ShouldDrop(now, pktSize, l.rng) {
		l.droppedPkt++
		l.lossDroppedPkt++
		l.droppedBytes += uint64(pktSize)

		// Check if this was a blackhole drop
		if _, ok := l.LossModel.(*BlackholeLoss); ok {
			l.blackholeDropped++
		}

		return nil // Drop due to loss model
	}

	// Check queue capacity
	if l.queue.Len() >= l.MaxQueueSize {
		l.droppedPkt++
		l.droppedBytes += uint64(pktSize)
		return nil // Drop silently (tracked in stats)
	}

	// Calculate delivery time with optional jitter
	delay := l.OneWayDelay
	if l.JitterPct > 0 {
		delayMs := float64(delay.Milliseconds())
		jitteredMs := l.rng.Jitter(delayMs, l.JitterPct)
		delay = time.Duration(jitteredMs) * time.Millisecond
	}

	// Apply reordering if enabled
	if l.ReorderModel != nil && l.ReorderModel.ShouldReorder(now, pktSize, l.rng) {
		// Add additional delay to reorder this packet
		reorderDelay := l.ReorderModel.ReorderDelay(now, pktSize, l.rng)
		delay += reorderDelay
		l.reorderedPkt++
	}

	deliverAt := now.Add(delay)
	pkt := &Packet{
		Data:      data,
		DeliverAt: deliverAt,
	}

	heap.Push(l.queue, pkt)
	l.sentPkt++
	l.sentBytes += uint64(pktSize)

	return nil
}

// Recv returns the next delivered packet.
func (l *Link) Recv() <-chan []byte {
	return l.deliveryCh
}

// deliveryLoop processes the packet queue and delivers packets at the scheduled time.
func (l *Link) deliveryLoop() {
	ticker := time.NewTicker(1 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-l.stopCh:
			return
		case now := <-ticker.C:
			l.deliverReadyPackets(now)
		}
	}
}

// deliverReadyPackets checks the queue and delivers packets whose time has come.
func (l *Link) deliverReadyPackets(now time.Time) {
	l.queueMu.Lock()
	defer l.queueMu.Unlock()

	for l.queue.Len() > 0 {
		pkt := l.queue.Peek()
		if pkt.DeliverAt.After(now) {
			break // Not ready yet
		}

		// Deliver this packet
		heap.Pop(l.queue)
		select {
		case l.deliveryCh <- pkt.Data:
		default:
			// Delivery channel full, should not happen if sized correctly
			l.droppedPkt++
		}
	}
}

// Stats returns link statistics.
func (l *Link) Stats() (sent uint64, dropped uint64) {
	l.queueMu.Lock()
	defer l.queueMu.Unlock()
	return l.sentPkt, l.droppedPkt
}

// DetailedStats returns detailed link statistics.
type LinkStats struct {
	SentPkt          uint64
	DroppedPkt       uint64
	LossDroppedPkt   uint64
	BlackholeDropped uint64
	ReorderedPkt     uint64
	SentBytes        uint64
	DroppedBytes     uint64
}

// GetDetailedStats returns detailed statistics.
func (l *Link) GetDetailedStats() LinkStats {
	l.queueMu.Lock()
	defer l.queueMu.Unlock()
	return LinkStats{
		SentPkt:          l.sentPkt,
		DroppedPkt:       l.droppedPkt,
		LossDroppedPkt:   l.lossDroppedPkt,
		BlackholeDropped: l.blackholeDropped,
		ReorderedPkt:     l.reorderedPkt,
		SentBytes:        l.sentBytes,
		DroppedBytes:     l.droppedBytes,
	}
}

// packetQueue is a min-heap of packets ordered by delivery time.
type packetQueue struct {
	packets []*Packet
}

func newPacketQueue() *packetQueue {
	pq := &packetQueue{
		packets: make([]*Packet, 0, 128),
	}
	heap.Init(pq)
	return pq
}

func (pq *packetQueue) Len() int { return len(pq.packets) }

func (pq *packetQueue) Less(i, j int) bool {
	return pq.packets[i].DeliverAt.Before(pq.packets[j].DeliverAt)
}

func (pq *packetQueue) Swap(i, j int) {
	pq.packets[i], pq.packets[j] = pq.packets[j], pq.packets[i]
}

func (pq *packetQueue) Push(x interface{}) {
	pq.packets = append(pq.packets, x.(*Packet))
}

func (pq *packetQueue) Pop() interface{} {
	old := pq.packets
	n := len(old)
	item := old[n-1]
	pq.packets = old[0 : n-1]
	return item
}

func (pq *packetQueue) Peek() *Packet {
	if len(pq.packets) == 0 {
		return nil
	}
	return pq.packets[0]
}
