package probing

import (
	"sync"
	"time"
)

// PathProbeScheduler manages probing schedule for multiple paths
type PathProbeScheduler struct {
	// Configuration
	activePathInterval   time.Duration // 1s for client, 2s for exit
	idlePathInterval     time.Duration // 5s
	isClient             bool

	// Per-path state
	pathSchedule map[uint32]*pathScheduleEntry

	// Probe manager
	probeManager *ProbeManager

	// Callbacks
	onProbeResult func(*ProbeResult)

	mu sync.Mutex
}

type pathScheduleEntry struct {
	pathID       uint32
	isActive     bool
	lastProbe    time.Time
	nextProbe    time.Time
	consecutiveTimeouts int
	srtt         time.Duration
}

// NewPathProbeScheduler creates a new path probe scheduler
func NewPathProbeScheduler(isClient bool) *PathProbeScheduler {
	activeInterval := 2 * time.Second
	if isClient {
		activeInterval = 1 * time.Second
	}

	return &PathProbeScheduler{
		activePathInterval:  activeInterval,
		idlePathInterval:    5 * time.Second,
		isClient:            isClient,
		pathSchedule:        make(map[uint32]*pathScheduleEntry),
		probeManager:        NewProbeManager(),
	}
}

// AddPath adds a path to the probe schedule
func (pps *PathProbeScheduler) AddPath(pathID uint32, isActive bool, srtt time.Duration) {
	pps.mu.Lock()
	defer pps.mu.Unlock()

	now := time.Now()
	interval := pps.idlePathInterval
	if isActive {
		interval = pps.activePathInterval
	}

	pps.pathSchedule[pathID] = &pathScheduleEntry{
		pathID:    pathID,
		isActive:  isActive,
		lastProbe: now,
		nextProbe: now.Add(interval),
		srtt:      srtt,
	}
}

// RemovePath removes a path from the probe schedule
func (pps *PathProbeScheduler) RemovePath(pathID uint32) {
	pps.mu.Lock()
	defer pps.mu.Unlock()

	delete(pps.pathSchedule, pathID)
}

// UpdatePathActivity updates whether a path is active
func (pps *PathProbeScheduler) UpdatePathActivity(pathID uint32, isActive bool) {
	pps.mu.Lock()
	defer pps.mu.Unlock()

	entry, ok := pps.pathSchedule[pathID]
	if !ok {
		return
	}

	entry.isActive = isActive
	// Update next probe time
	interval := pps.idlePathInterval
	if isActive {
		interval = pps.activePathInterval
	}
	entry.nextProbe = time.Now().Add(interval)
}

// GetDueProbes returns paths that should be probed now
func (pps *PathProbeScheduler) GetDueProbes(now time.Time) []uint32 {
	pps.mu.Lock()
	defer pps.mu.Unlock()

	var duePaths []uint32

	for pathID, entry := range pps.pathSchedule {
		if now.After(entry.nextProbe) {
			// Check if budget allows
			if pps.probeManager.CanProbe(pathID) {
				duePaths = append(duePaths, pathID)
			}
		}
	}

	return duePaths
}

// SendProbe sends a probe on a path
func (pps *PathProbeScheduler) SendProbe(flowID [16]byte, pathID uint32) (*ProbePacket, error) {
	pps.mu.Lock()
	entry, ok := pps.pathSchedule[pathID]
	if !ok {
		pps.mu.Unlock()
		return nil, &ProbeError{"path not found in schedule"}
	}

	srtt := entry.srtt
	pps.mu.Unlock()

	// Send probe (uses ProbeManager)
	probe, err := pps.probeManager.SendProbe(flowID, pathID, srtt)
	if err != nil {
		return nil, err
	}

	// Update schedule
	pps.mu.Lock()
	entry.lastProbe = time.Now()
	interval := pps.idlePathInterval
	if entry.isActive {
		interval = pps.activePathInterval
	}
	entry.nextProbe = time.Now().Add(interval)
	pps.mu.Unlock()

	return probe, nil
}

// OnProbeAck processes probe acknowledgment
func (pps *PathProbeScheduler) OnProbeAck(ack *ProbeAck) {
	result := pps.probeManager.OnProbeAck(ack)
	if result == nil {
		return
	}

	// Update path state
	pps.mu.Lock()
	entry, ok := pps.pathSchedule[result.PathID]
	if ok {
		entry.srtt = result.RTT
		entry.consecutiveTimeouts = 0 // Reset timeout counter on success
	}
	pps.mu.Unlock()

	// Callback with result
	if pps.onProbeResult != nil {
		pps.onProbeResult(result)
	}
}

// CheckTimeouts checks for probe timeouts
func (pps *PathProbeScheduler) CheckTimeouts(now time.Time) []*ProbeResult {
	timeouts := pps.probeManager.CheckTimeouts(now)

	// Update path state for timeouts
	pps.mu.Lock()
	for _, result := range timeouts {
		entry, ok := pps.pathSchedule[result.PathID]
		if ok {
			entry.consecutiveTimeouts++
		}
	}
	pps.mu.Unlock()

	// Callback with results
	if pps.onProbeResult != nil {
		for _, result := range timeouts {
			pps.onProbeResult(result)
		}
	}

	return timeouts
}

// GetPathHealth returns health status based on probe results
func (pps *PathProbeScheduler) GetPathHealth(pathID uint32) PathHealthStatus {
	pps.mu.Lock()
	defer pps.mu.Unlock()

	entry, ok := pps.pathSchedule[pathID]
	if !ok {
		return PathHealthUnknown
	}

	// Health degradation logic
	if entry.consecutiveTimeouts >= 3 {
		return PathHealthDegraded
	} else if entry.consecutiveTimeouts >= 2 {
		return PathHealthWarning
	}

	return PathHealthHealthy
}

// SetProbeResultCallback sets callback for probe results
func (pps *PathProbeScheduler) SetProbeResultCallback(callback func(*ProbeResult)) {
	pps.mu.Lock()
	defer pps.mu.Unlock()

	pps.onProbeResult = callback
}

// GetInflightProbeCount returns number of inflight probes
func (pps *PathProbeScheduler) GetInflightProbeCount() int {
	return pps.probeManager.GetInflightCount()
}

// PathHealthStatus represents path health state
type PathHealthStatus int

const (
	PathHealthUnknown PathHealthStatus = iota
	PathHealthHealthy
	PathHealthWarning
	PathHealthDegraded
)

// String returns string representation of PathHealthStatus
func (phs PathHealthStatus) String() string {
	switch phs {
	case PathHealthUnknown:
		return "Unknown"
	case PathHealthHealthy:
		return "Healthy"
	case PathHealthWarning:
		return "Warning"
	case PathHealthDegraded:
		return "Degraded"
	default:
		return "Invalid"
	}
}
