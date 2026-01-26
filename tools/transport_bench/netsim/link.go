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
	rng          *DeterministicRNG

	queue      *packetQueue
	queueMu    sync.Mutex
	stopCh     chan struct{}
	deliveryCh chan []byte
	droppedPkt uint64
	sentPkt    uint64
}

// NewLink creates a new network link with the given parameters.
func NewLink(name string, oneWayDelay time.Duration, jitterPct float64, maxQueueSize int, rng *DeterministicRNG) *Link {
	return &Link{
		Name:         name,
		OneWayDelay:  oneWayDelay,
		JitterPct:    jitterPct,
		MaxQueueSize: maxQueueSize,
		rng:          rng,
		queue:        newPacketQueue(),
		stopCh:       make(chan struct{}),
		deliveryCh:   make(chan []byte, maxQueueSize),
	}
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

	// Check queue capacity
	if l.queue.Len() >= l.MaxQueueSize {
		l.droppedPkt++
		return nil // Drop silently (tracked in stats)
	}

	// Calculate delivery time with optional jitter
	delay := l.OneWayDelay
	if l.JitterPct > 0 {
		delayMs := float64(delay.Milliseconds())
		jitteredMs := l.rng.Jitter(delayMs, l.JitterPct)
		delay = time.Duration(jitteredMs) * time.Millisecond
	}

	deliverAt := time.Now().Add(delay)
	pkt := &Packet{
		Data:      data,
		DeliverAt: deliverAt,
	}

	heap.Push(l.queue, pkt)
	l.sentPkt++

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
