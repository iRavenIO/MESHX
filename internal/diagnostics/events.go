// Package diagnostics implements Phase X D3: Local Observability & Diagnostics
// Enables debugging without central dependencies through structured events and local state inspection
package diagnostics

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"go.uber.org/zap"
)

// EventTimeline maintains a bounded, sampled timeline of state transitions
type EventTimeline struct {
	mu sync.RWMutex

	nodeID crypto.NodeID
	logger *zap.Logger

	// Bounded circular buffer
	events    []Event
	capacity  int
	writeIdx  int
	totalSeen atomic.Uint64

	// Sampling configuration
	sampler Sampler

	// Subscriptions
	subscribers []EventSubscriber
}

// Event represents a state transition or significant occurrence
type Event struct {
	Timestamp   time.Time
	NodeID      crypto.NodeID
	Type        EventType
	Component   string
	FromState   string
	ToState     string
	Reason      string
	Context     map[string]interface{}
	Sampled     bool // If true, event was sampled (not all similar events recorded)
}

// EventType categorizes events for filtering and analysis
type EventType int

const (
	EventTypeDegradation EventType = iota
	EventTypePathChange
	EventTypeFlowSetup
	EventTypeControlPlane
	EventTypeMembership
	EventTypeInvariantViolation
	EventTypeRecovery
)

var eventTypeNames = map[EventType]string{
	EventTypeDegradation:        "DEGRADATION",
	EventTypePathChange:         "PATH_CHANGE",
	EventTypeFlowSetup:          "FLOW_SETUP",
	EventTypeControlPlane:       "CONTROL_PLANE",
	EventTypeMembership:         "MEMBERSHIP",
	EventTypeInvariantViolation: "INVARIANT_VIOLATION",
	EventTypeRecovery:           "RECOVERY",
}

func (et EventType) String() string {
	if name, ok := eventTypeNames[et]; ok {
		return name
	}
	return fmt.Sprintf("UNKNOWN(%d)", et)
}

// Sampler determines if an event should be recorded
type Sampler interface {
	ShouldSample(event *Event) bool
}

// RateLimitingSampler limits events per component per time window
type RateLimitingSampler struct {
	mu sync.Mutex

	maxEventsPerWindow int
	window             time.Duration

	// Track recent events per component
	recentEvents map[string][]time.Time
}

// NewRateLimitingSampler creates a sampler that limits events per component
func NewRateLimitingSampler(maxEventsPerWindow int, window time.Duration) *RateLimitingSampler {
	return &RateLimitingSampler{
		maxEventsPerWindow: maxEventsPerWindow,
		window:             window,
		recentEvents:       make(map[string][]time.Time),
	}
}

// ShouldSample returns true if event should be recorded
func (rls *RateLimitingSampler) ShouldSample(event *Event) bool {
	rls.mu.Lock()
	defer rls.mu.Unlock()

	key := fmt.Sprintf("%s:%s", event.Component, event.Type)
	now := time.Now()

	// Get recent events for this component:type
	recent, exists := rls.recentEvents[key]
	if !exists {
		recent = make([]time.Time, 0)
	}

	// Filter to events within window
	filtered := make([]time.Time, 0)
	for _, t := range recent {
		if now.Sub(t) < rls.window {
			filtered = append(filtered, t)
		}
	}

	// Check if we're under the limit
	if len(filtered) >= rls.maxEventsPerWindow {
		// Over limit - don't sample
		return false
	}

	// Add this event and store
	filtered = append(filtered, now)
	rls.recentEvents[key] = filtered

	return true
}

// EventSubscriber receives events as they occur
type EventSubscriber func(event *Event)

// NewEventTimeline creates a new event timeline
func NewEventTimeline(nodeID crypto.NodeID, capacity int, sampler Sampler, logger *zap.Logger) *EventTimeline {
	return &EventTimeline{
		nodeID:      nodeID,
		logger:      logger,
		events:      make([]Event, capacity),
		capacity:    capacity,
		writeIdx:    0,
		sampler:     sampler,
		subscribers: make([]EventSubscriber, 0),
	}
}

// Record adds an event to the timeline
func (et *EventTimeline) Record(eventType EventType, component, fromState, toState, reason string, context map[string]interface{}) {
	event := Event{
		Timestamp: time.Now(),
		NodeID:    et.nodeID,
		Type:      eventType,
		Component: component,
		FromState: fromState,
		ToState:   toState,
		Reason:    reason,
		Context:   context,
		Sampled:   false,
	}

	et.totalSeen.Add(1)

	// Check if we should sample
	if et.sampler != nil && !et.sampler.ShouldSample(&event) {
		event.Sampled = true
		// Still record, but mark as sampled
		// In a real implementation, might skip recording entirely for extreme load
	}

	// Add to circular buffer
	et.mu.Lock()
	et.events[et.writeIdx] = event
	et.writeIdx = (et.writeIdx + 1) % et.capacity
	et.mu.Unlock()

	// Log structured event
	et.logger.Info("event",
		zap.String("type", eventType.String()),
		zap.String("component", component),
		zap.String("from", fromState),
		zap.String("to", toState),
		zap.String("reason", reason),
		zap.Bool("sampled", event.Sampled),
	)

	// Notify subscribers
	et.mu.RLock()
	subs := et.subscribers
	et.mu.RUnlock()

	for _, sub := range subs {
		// Run in goroutine to avoid blocking
		go sub(&event)
	}
}

// Subscribe adds an event subscriber
func (et *EventTimeline) Subscribe(subscriber EventSubscriber) {
	et.mu.Lock()
	defer et.mu.Unlock()
	et.subscribers = append(et.subscribers, subscriber)
}

// GetRecent returns the N most recent events
func (et *EventTimeline) GetRecent(n int) []Event {
	et.mu.RLock()
	defer et.mu.RUnlock()

	if n > et.capacity {
		n = et.capacity
	}

	result := make([]Event, 0, n)

	// Read backwards from write index
	for i := 0; i < n; i++ {
		idx := (et.writeIdx - 1 - i + et.capacity) % et.capacity
		event := et.events[idx]

		// Stop if we hit an uninitialized slot (zero timestamp)
		if event.Timestamp.IsZero() {
			break
		}

		result = append(result, event)
	}

	return result
}

// GetByType returns events of a specific type
func (et *EventTimeline) GetByType(eventType EventType, limit int) []Event {
	et.mu.RLock()
	defer et.mu.RUnlock()

	result := make([]Event, 0)

	// Scan entire buffer (most recent first)
	for i := 0; i < et.capacity && len(result) < limit; i++ {
		idx := (et.writeIdx - 1 - i + et.capacity) % et.capacity
		event := et.events[idx]

		if event.Timestamp.IsZero() {
			break
		}

		if event.Type == eventType {
			result = append(result, event)
		}
	}

	return result
}

// GetByComponent returns events from a specific component
func (et *EventTimeline) GetByComponent(component string, limit int) []Event {
	et.mu.RLock()
	defer et.mu.RUnlock()

	result := make([]Event, 0)

	for i := 0; i < et.capacity && len(result) < limit; i++ {
		idx := (et.writeIdx - 1 - i + et.capacity) % et.capacity
		event := et.events[idx]

		if event.Timestamp.IsZero() {
			break
		}

		if event.Component == component {
			result = append(result, event)
		}
	}

	return result
}

// GetStats returns timeline statistics
func (et *EventTimeline) GetStats() TimelineStats {
	et.mu.RLock()
	defer et.mu.RUnlock()

	// Count events by type
	byType := make(map[EventType]int)
	byComponent := make(map[string]int)
	sampledCount := 0
	actualCount := 0

	for i := 0; i < et.capacity; i++ {
		event := et.events[i]
		if event.Timestamp.IsZero() {
			continue
		}

		actualCount++
		byType[event.Type]++
		byComponent[event.Component]++

		if event.Sampled {
			sampledCount++
		}
	}

	return TimelineStats{
		TotalSeen:    et.totalSeen.Load(),
		TotalStored:  uint64(actualCount),
		SampledCount: uint64(sampledCount),
		ByType:       byType,
		ByComponent:  byComponent,
		Capacity:     et.capacity,
	}
}

// TimelineStats holds timeline statistics
type TimelineStats struct {
	TotalSeen    uint64
	TotalStored  uint64
	SampledCount uint64
	ByType       map[EventType]int
	ByComponent  map[string]int
	Capacity     int
}

// Clear removes all events (for testing)
func (et *EventTimeline) Clear() {
	et.mu.Lock()
	defer et.mu.Unlock()

	et.events = make([]Event, et.capacity)
	et.writeIdx = 0
	et.totalSeen.Store(0)
}

// WhyDegraded analyzes recent events to explain degradation state
func (et *EventTimeline) WhyDegraded(ctx context.Context) string {
	events := et.GetByType(EventTypeDegradation, 10)

	if len(events) == 0 {
		return "No degradation events found"
	}

	// Most recent degradation
	latest := events[0]

	explanation := fmt.Sprintf("Degraded to %s at %s\nReason: %s\n",
		latest.ToState,
		latest.Timestamp.Format(time.RFC3339),
		latest.Reason,
	)

	if len(events) > 1 {
		explanation += fmt.Sprintf("\nRecent degradation history (%d events):\n", len(events))
		for i, e := range events {
			explanation += fmt.Sprintf("  %d. %s -> %s: %s (%s ago)\n",
				i+1,
				e.FromState,
				e.ToState,
				e.Reason,
				time.Since(e.Timestamp).Round(time.Second),
			)
		}
	}

	return explanation
}

// WhyPathDied analyzes why a specific path failed
func (et *EventTimeline) WhyPathDied(ctx context.Context, pathID string) string {
	events := et.GetByComponent("multipath", 50)

	pathEvents := make([]Event, 0)
	for _, e := range events {
		if pathIDStr, ok := e.Context["path_id"].(string); ok && pathIDStr == pathID {
			pathEvents = append(pathEvents, e)
		}
	}

	if len(pathEvents) == 0 {
		return fmt.Sprintf("No events found for path %s", pathID)
	}

	// Find the failure event
	var failureEvent *Event
	for i := range pathEvents {
		e := &pathEvents[i]
		if e.ToState == "failed" || e.ToState == "dead" {
			failureEvent = e
			break
		}
	}

	if failureEvent == nil {
		return fmt.Sprintf("Path %s has %d events but no failure recorded", pathID, len(pathEvents))
	}

	explanation := fmt.Sprintf("Path %s failed at %s\nReason: %s\n",
		pathID,
		failureEvent.Timestamp.Format(time.RFC3339),
		failureEvent.Reason,
	)

	// Add context details
	if len(failureEvent.Context) > 0 {
		explanation += "\nContext:\n"
		for k, v := range failureEvent.Context {
			explanation += fmt.Sprintf("  %s: %v\n", k, v)
		}
	}

	return explanation
}
