package common

import (
	"net/http"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/zap"
)

// Metrics contains Prometheus metrics for the node
type Metrics struct {
	mu sync.RWMutex

	// Flow metrics
	FlowsActive     prometheus.Gauge
	FlowsTotal      prometheus.Counter
	ChunksSent      prometheus.Counter
	ChunksReceived  prometheus.Counter
	BytesSent       prometheus.Counter
	BytesReceived   prometheus.Counter

	// Queue metrics
	QueueSize       prometheus.Gauge
	QueueDrops      prometheus.Counter
	QueueMarks      prometheus.Counter

	// Path metrics
	PathsActive     prometheus.Gauge
	PathProbes      prometheus.Counter

	// Neighbor metrics
	NeighborsActive prometheus.Gauge
	NeighborsTotal  prometheus.Counter

	// Control plane metrics
	UpdatesReceived prometheus.Counter
	UpdatesApplied  prometheus.Counter
	GossipMessages  prometheus.Counter

	registry *prometheus.Registry
	logger   *zap.Logger
}

// NewMetrics creates a new metrics instance
func NewMetrics(logger *zap.Logger) *Metrics {
	registry := prometheus.NewRegistry()

	m := &Metrics{
		FlowsActive: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "meshx_flows_active",
			Help: "Number of active flows",
		}),
		FlowsTotal: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "meshx_flows_total",
			Help: "Total number of flows created",
		}),
		ChunksSent: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "meshx_chunks_sent_total",
			Help: "Total number of chunks sent",
		}),
		ChunksReceived: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "meshx_chunks_received_total",
			Help: "Total number of chunks received",
		}),
		BytesSent: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "meshx_bytes_sent_total",
			Help: "Total bytes sent",
		}),
		BytesReceived: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "meshx_bytes_received_total",
			Help: "Total bytes received",
		}),
		QueueSize: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "meshx_queue_size",
			Help: "Current queue size",
		}),
		QueueDrops: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "meshx_queue_drops_total",
			Help: "Total queue drops",
		}),
		QueueMarks: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "meshx_queue_marks_total",
			Help: "Total ECN marks",
		}),
		PathsActive: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "meshx_paths_active",
			Help: "Number of active paths",
		}),
		PathProbes: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "meshx_path_probes_total",
			Help: "Total path probes sent",
		}),
		NeighborsActive: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "meshx_neighbors_active",
			Help: "Number of active neighbors",
		}),
		NeighborsTotal: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "meshx_neighbors_total",
			Help: "Total number of neighbors seen",
		}),
		UpdatesReceived: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "meshx_updates_received_total",
			Help: "Total admin updates received",
		}),
		UpdatesApplied: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "meshx_updates_applied_total",
			Help: "Total admin updates applied",
		}),
		GossipMessages: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "meshx_gossip_messages_total",
			Help: "Total gossip messages sent",
		}),
		registry: registry,
		logger:   logger,
	}

	// Register metrics
	registry.MustRegister(
		m.FlowsActive,
		m.FlowsTotal,
		m.ChunksSent,
		m.ChunksReceived,
		m.BytesSent,
		m.BytesReceived,
		m.QueueSize,
		m.QueueDrops,
		m.QueueMarks,
		m.PathsActive,
		m.PathProbes,
		m.NeighborsActive,
		m.NeighborsTotal,
		m.UpdatesReceived,
		m.UpdatesApplied,
		m.GossipMessages,
	)

	return m
}

// Handler returns an HTTP handler for metrics
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{
		Registry: m.registry,
	})
}

// RecordFlowCreated records a new flow
func (m *Metrics) RecordFlowCreated() {
	m.FlowsActive.Inc()
	m.FlowsTotal.Inc()
}

// RecordFlowClosed records a flow closure
func (m *Metrics) RecordFlowClosed() {
	m.FlowsActive.Dec()
}

// RecordChunkSent records a chunk sent
func (m *Metrics) RecordChunkSent(bytes uint64) {
	m.ChunksSent.Inc()
	m.BytesSent.Add(float64(bytes))
}

// RecordChunkReceived records a chunk received
func (m *Metrics) RecordChunkReceived(bytes uint64) {
	m.ChunksReceived.Inc()
	m.BytesReceived.Add(float64(bytes))
}

// UpdateQueueSize updates the queue size gauge
func (m *Metrics) UpdateQueueSize(size int) {
	m.QueueSize.Set(float64(size))
}

// RecordQueueDrop records a queue drop
func (m *Metrics) RecordQueueDrop() {
	m.QueueDrops.Inc()
}

// RecordQueueMark records an ECN mark
func (m *Metrics) RecordQueueMark() {
	m.QueueMarks.Inc()
}

// UpdatePathsActive updates the active paths gauge
func (m *Metrics) UpdatePathsActive(count int) {
	m.PathsActive.Set(float64(count))
}

// RecordPathProbe records a path probe
func (m *Metrics) RecordPathProbe() {
	m.PathProbes.Inc()
}

// RecordNeighborAdded records a neighbor addition
func (m *Metrics) RecordNeighborAdded() {
	m.NeighborsActive.Inc()
	m.NeighborsTotal.Inc()
}

// RecordNeighborRemoved records a neighbor removal
func (m *Metrics) RecordNeighborRemoved() {
	m.NeighborsActive.Dec()
}

// RecordUpdateReceived records an admin update received
func (m *Metrics) RecordUpdateReceived() {
	m.UpdatesReceived.Inc()
}

// RecordUpdateApplied records an admin update applied
func (m *Metrics) RecordUpdateApplied() {
	m.UpdatesApplied.Inc()
}

// RecordGossipMessage records a gossip message sent
func (m *Metrics) RecordGossipMessage() {
	m.GossipMessages.Inc()
}

// StartServer starts the metrics HTTP server
func (m *Metrics) StartServer(addr string) error {
	m.logger.Info("starting metrics server",
		zap.String("address", addr),
	)

	http.Handle("/metrics", m.Handler())
	return http.ListenAndServe(addr, nil)
}
