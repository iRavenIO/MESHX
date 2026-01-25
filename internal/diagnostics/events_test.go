package diagnostics

import (
	"context"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestEventTimeline_Record(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}
	logger := zap.NewNop()

	timeline := NewEventTimeline(nodeID, 100, nil, logger)

	// Record an event
	timeline.Record(
		EventTypeDegradation,
		"multipath",
		"Healthy",
		"Mild",
		"Primary path RTT >200ms",
		map[string]interface{}{"rtt_ms": 250},
	)

	// Retrieve recent events
	events := timeline.GetRecent(10)
	require.Len(t, events, 1)

	event := events[0]
	assert.Equal(t, EventTypeDegradation, event.Type)
	assert.Equal(t, "multipath", event.Component)
	assert.Equal(t, "Healthy", event.FromState)
	assert.Equal(t, "Mild", event.ToState)
	assert.Equal(t, "Primary path RTT >200ms", event.Reason)
	assert.Equal(t, 250, event.Context["rtt_ms"])
}

func TestEventTimeline_CircularBuffer(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}
	logger := zap.NewNop()

	// Small capacity for testing
	timeline := NewEventTimeline(nodeID, 5, nil, logger)

	// Record more events than capacity
	for i := 0; i < 10; i++ {
		timeline.Record(
			EventTypeDegradation,
			"test",
			"stateA",
			"stateB",
			"test reason",
			map[string]interface{}{"index": i},
		)
	}

	// Should only have last 5 events
	events := timeline.GetRecent(10)
	require.Len(t, events, 5)

	// Should be most recent events (indices 9, 8, 7, 6, 5)
	assert.Equal(t, 9, events[0].Context["index"])
	assert.Equal(t, 8, events[1].Context["index"])
	assert.Equal(t, 5, events[4].Context["index"])
}

func TestEventTimeline_GetByType(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}
	logger := zap.NewNop()

	timeline := NewEventTimeline(nodeID, 100, nil, logger)

	// Record different types
	timeline.Record(EventTypeDegradation, "comp1", "a", "b", "reason1", nil)
	timeline.Record(EventTypePathChange, "comp2", "c", "d", "reason2", nil)
	timeline.Record(EventTypeDegradation, "comp3", "e", "f", "reason3", nil)
	timeline.Record(EventTypeFlowSetup, "comp4", "g", "h", "reason4", nil)

	// Get only degradation events
	degradEvents := timeline.GetByType(EventTypeDegradation, 10)
	require.Len(t, degradEvents, 2)
	assert.Equal(t, EventTypeDegradation, degradEvents[0].Type)
	assert.Equal(t, EventTypeDegradation, degradEvents[1].Type)

	// Get path change events
	pathEvents := timeline.GetByType(EventTypePathChange, 10)
	require.Len(t, pathEvents, 1)
}

func TestEventTimeline_GetByComponent(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}
	logger := zap.NewNop()

	timeline := NewEventTimeline(nodeID, 100, nil, logger)

	timeline.Record(EventTypeDegradation, "multipath", "a", "b", "reason1", nil)
	timeline.Record(EventTypePathChange, "dataplane", "c", "d", "reason2", nil)
	timeline.Record(EventTypeDegradation, "multipath", "e", "f", "reason3", nil)

	multipathEvents := timeline.GetByComponent("multipath", 10)
	require.Len(t, multipathEvents, 2)
	assert.Equal(t, "multipath", multipathEvents[0].Component)
}

func TestEventTimeline_Subscriber(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}
	logger := zap.NewNop()

	timeline := NewEventTimeline(nodeID, 100, nil, logger)

	received := make(chan Event, 10)

	// Subscribe to events
	timeline.Subscribe(func(event *Event) {
		received <- *event
	})

	// Record event
	timeline.Record(EventTypeDegradation, "test", "a", "b", "test reason", nil)

	// Should receive event
	select {
	case event := <-received:
		assert.Equal(t, EventTypeDegradation, event.Type)
	case <-time.After(1 * time.Second):
		t.Fatal("did not receive event")
	}
}

func TestEventTimeline_Stats(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}
	logger := zap.NewNop()

	timeline := NewEventTimeline(nodeID, 100, nil, logger)

	timeline.Record(EventTypeDegradation, "comp1", "a", "b", "reason1", nil)
	timeline.Record(EventTypeDegradation, "comp1", "c", "d", "reason2", nil)
	timeline.Record(EventTypePathChange, "comp2", "e", "f", "reason3", nil)

	stats := timeline.GetStats()

	assert.Equal(t, uint64(3), stats.TotalSeen)
	assert.Equal(t, uint64(3), stats.TotalStored)
	assert.Equal(t, 2, stats.ByType[EventTypeDegradation])
	assert.Equal(t, 1, stats.ByType[EventTypePathChange])
	assert.Equal(t, 2, stats.ByComponent["comp1"])
	assert.Equal(t, 1, stats.ByComponent["comp2"])
}

func TestRateLimitingSampler(t *testing.T) {
	sampler := NewRateLimitingSampler(3, 10*time.Second)

	event := &Event{
		Type:      EventTypeDegradation,
		Component: "test",
	}

	// First 3 events should be sampled
	assert.True(t, sampler.ShouldSample(event))
	assert.True(t, sampler.ShouldSample(event))
	assert.True(t, sampler.ShouldSample(event))

	// 4th event should not be sampled (exceeded limit)
	assert.False(t, sampler.ShouldSample(event))

	// Different component should still be sampled
	event2 := &Event{
		Type:      EventTypeDegradation,
		Component: "other",
	}
	assert.True(t, sampler.ShouldSample(event2))
}

func TestEventTimeline_WhyDegraded(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}
	logger := zap.NewNop()

	timeline := NewEventTimeline(nodeID, 100, nil, logger)

	// Record degradation event
	timeline.Record(
		EventTypeDegradation,
		"multipath",
		"Healthy",
		"Mild",
		"Primary path RTT >200ms for 30s",
		map[string]interface{}{"rtt_ms": 250},
	)

	explanation := timeline.WhyDegraded(context.Background())

	assert.Contains(t, explanation, "Degraded to Mild")
	assert.Contains(t, explanation, "Primary path RTT >200ms for 30s")
}

func TestEventTimeline_WhyPathDied(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}
	logger := zap.NewNop()

	timeline := NewEventTimeline(nodeID, 100, nil, logger)

	// Record path failure
	timeline.Record(
		EventTypePathChange,
		"multipath",
		"active",
		"failed",
		"Excessive packet loss (15%)",
		map[string]interface{}{"path_id": "path-123", "loss_percent": 15},
	)

	explanation := timeline.WhyPathDied(context.Background(), "path-123")

	assert.Contains(t, explanation, "Path path-123 failed")
	assert.Contains(t, explanation, "Excessive packet loss")
	assert.Contains(t, explanation, "loss_percent: 15")
}

func TestEventTimeline_Clear(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}
	logger := zap.NewNop()

	timeline := NewEventTimeline(nodeID, 100, nil, logger)

	timeline.Record(EventTypeDegradation, "test", "a", "b", "reason", nil)

	events := timeline.GetRecent(10)
	require.Len(t, events, 1)

	timeline.Clear()

	events = timeline.GetRecent(10)
	assert.Len(t, events, 0)

	stats := timeline.GetStats()
	assert.Equal(t, uint64(0), stats.TotalSeen)
}
