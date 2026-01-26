// +build soak

package dataplane

import (
	"crypto/rand"
	"fmt"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/core/proto"
	"github.com/stretchr/testify/assert"
)

// ===========================
// PR-10 Soak Tests
// ===========================

// TestSoak_MemoryLeaks runs continuous flow operations and validates memory stability
// Run with: go test -tags=soak -v -timeout=5m ./core/dataplane/... -run TestSoak
func TestSoak_MemoryLeaks(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping soak test in short mode")
	}

	duration := 120 * time.Second
	t.Logf("Starting soak test for %v", duration)

	// Baseline measurements
	var initialStats runtime.MemStats
	runtime.ReadMemStats(&initialStats)
	initialGoroutines := runtime.NumGoroutine()

	t.Logf("Initial state:")
	t.Logf("  Goroutines: %d", initialGoroutines)
	t.Logf("  Heap Alloc: %d MB", initialStats.HeapAlloc/(1024*1024))
	t.Logf("  Heap Sys: %d MB", initialStats.HeapSys/(1024*1024))

	// Run continuous operations
	stopCh := make(chan struct{})
	var wg sync.WaitGroup

	// Worker 1: Create and destroy flows continuously
	wg.Add(1)
	go func() {
		defer wg.Done()
		soakFlowOperations(t, stopCh)
	}()

	// Worker 2: Simulate chunk processing
	wg.Add(1)
	go func() {
		defer wg.Done()
		soakChunkProcessing(t, stopCh)
	}()

	// Worker 3: Path operations (add/remove)
	wg.Add(1)
	go func() {
		defer wg.Done()
		soakPathOperations(t, stopCh)
	}()

	// Sample metrics periodically
	sampleInterval := 10 * time.Second
	sampleTicker := time.NewTicker(sampleInterval)
	defer sampleTicker.Stop()

	samples := make([]MemorySample, 0)
	goroutineSamples := make([]int, 0)

	endTime := time.Now().Add(duration)
	for time.Now().Before(endTime) {
		select {
		case <-sampleTicker.C:
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			goroutines := runtime.NumGoroutine()

			sample := MemorySample{
				Timestamp:   time.Now(),
				HeapAlloc:   m.HeapAlloc,
				HeapSys:     m.HeapSys,
				NumGC:       m.NumGC,
				Goroutines:  goroutines,
			}
			samples = append(samples, sample)
			goroutineSamples = append(goroutineSamples, goroutines)

			t.Logf("Sample %d: HeapAlloc=%d MB, HeapSys=%d MB, Goroutines=%d, NumGC=%d",
				len(samples),
				m.HeapAlloc/(1024*1024),
				m.HeapSys/(1024*1024),
				goroutines,
				m.NumGC,
			)
		}
	}

	// Stop workers
	close(stopCh)
	wg.Wait()

	// Final measurements
	runtime.GC() // Force GC before final measurement
	time.Sleep(100 * time.Millisecond)

	var finalStats runtime.MemStats
	runtime.ReadMemStats(&finalStats)
	finalGoroutines := runtime.NumGoroutine()

	t.Logf("\nFinal state:")
	t.Logf("  Goroutines: %d (initial: %d)", finalGoroutines, initialGoroutines)
	t.Logf("  Heap Alloc: %d MB (initial: %d MB)", finalStats.HeapAlloc/(1024*1024), initialStats.HeapAlloc/(1024*1024))
	t.Logf("  Heap Sys: %d MB (initial: %d MB)", finalStats.HeapSys/(1024*1024), initialStats.HeapSys/(1024*1024))
	t.Logf("  Total GC runs: %d", finalStats.NumGC-initialStats.NumGC)

	// Validate stability
	if len(samples) >= 3 {
		// Check last 3 samples for stability
		last3 := samples[len(samples)-3:]
		maxHeap := last3[0].HeapAlloc
		minHeap := last3[0].HeapAlloc
		for _, s := range last3 {
			if s.HeapAlloc > maxHeap {
				maxHeap = s.HeapAlloc
			}
			if s.HeapAlloc < minHeap {
				minHeap = s.HeapAlloc
			}
		}

		heapGrowth := float64(maxHeap-minHeap) / float64(minHeap) * 100
		t.Logf("  Heap stability (last 3 samples): %.2f%% variation", heapGrowth)

		// Heap should not grow more than 50% in final samples
		assert.Less(t, heapGrowth, 50.0, "Heap should stabilize")
	}

	// Goroutines should plateau (within 20% of initial)
	goroutineDelta := float64(finalGoroutines-initialGoroutines) / float64(initialGoroutines) * 100
	t.Logf("  Goroutine delta: %.2f%%", goroutineDelta)
	assert.Less(t, goroutineDelta, 20.0, "Goroutine count should plateau")

	t.Log("✓ Soak test passed: memory stable, goroutines plateau")
}

// MemorySample represents a memory measurement at a point in time
type MemorySample struct {
	Timestamp  time.Time
	HeapAlloc  uint64
	HeapSys    uint64
	NumGC      uint32
	Goroutines int
}

// soakFlowOperations creates and destroys flows continuously
func soakFlowOperations(t *testing.T, stopCh <-chan struct{}) {
	var exitNodeID NodeID
	rand.Read(exitNodeID[:])

	count := 0
	for {
		select {
		case <-stopCh:
			t.Logf("Flow operations: created %d flows", count)
			return
		default:
			// Create flow
			var flowID FlowID
			rand.Read(flowID[:])

			flow := NewFlow(flowID, exitNodeID, proto.FlowMode_FLOW_MODE_OST)
			flow.Lifecycle.Establish()

			// Simulate some activity
			flow.Lifecycle.Touch()
			time.Sleep(1 * time.Millisecond)

			// Close flow
			flow.Lifecycle.BeginDrain()
			flow.Lifecycle.Close()

			count++

			// Throttle to avoid CPU saturation
			time.Sleep(5 * time.Millisecond)
		}
	}
}

// soakChunkProcessing simulates continuous chunk processing
func soakChunkProcessing(t *testing.T, stopCh <-chan struct{}) {
	var flowID FlowID
	rand.Read(flowID[:])

	cfg := DefaultReceiverConfig()
	receiver := NewFlowReceiver(flowID, DirectionUplink, 0, cfg)

	count := uint64(0)
	seq := uint64(0)

	for {
		select {
		case <-stopCh:
			t.Logf("Chunk processing: processed %d chunks", count)
			return
		default:
			// Process chunk
			testPayload := make([]byte, 1400)
			_, _, err := receiver.OnChunk(seq, testPayload, false, false)
			if err != nil && err != ErrDuplicate {
				// Ignore errors (just testing for leaks)
			}

			seq++
			count++

			// Throttle
			if count%100 == 0 {
				time.Sleep(10 * time.Millisecond)
			}
		}
	}
}

// soakPathOperations simulates continuous path add/remove operations
func soakPathOperations(t *testing.T, stopCh <-chan struct{}) {
	var flowID FlowID
	rand.Read(flowID[:])

	var exitNodeID NodeID
	rand.Read(exitNodeID[:])

	pathSet := NewPathSet(flowID, exitNodeID)

	count := 0
	nextPathID := uint32(1)

	for {
		select {
		case <-stopCh:
			t.Logf("Path operations: %d add/remove cycles", count)
			return
		default:
			// Add path
			pathSet.AddPath(nextPathID)
			nextPathID++

			// Keep max 3 paths
			paths := pathSet.GetActivePaths()
			if len(paths) > 3 {
				// Remove oldest path
				pathSet.RemovePath(paths[0].PathID)
			}

			count++

			// Throttle
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// TestSoak_ConcurrentFlows tests high concurrency stability
func TestSoak_ConcurrentFlows(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping soak test in short mode")
	}

	duration := 90 * time.Second
	numWorkers := 20
	t.Logf("Starting concurrent flows soak test: %d workers for %v", numWorkers, duration)

	var exitNodeID NodeID
	rand.Read(exitNodeID[:])

	stopCh := make(chan struct{})
	var wg sync.WaitGroup

	totalFlows := uint64(0)
	var totalFlowsMu sync.Mutex

	// Spawn workers
	for i := 0; i < numWorkers; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()

			localCount := uint64(0)
			for {
				select {
				case <-stopCh:
					totalFlowsMu.Lock()
					totalFlows += localCount
					totalFlowsMu.Unlock()
					return
				default:
					// Create flow
					var flowID FlowID
					rand.Read(flowID[:])

					flow := NewFlow(flowID, exitNodeID, proto.FlowMode_FLOW_MODE_OST)
					flow.Lifecycle.Establish()

					// Simulate activity
					for j := 0; j < 10; j++ {
						flow.Lifecycle.Touch()
						time.Sleep(1 * time.Millisecond)
					}

					// Close
					flow.Lifecycle.BeginDrain()
					flow.Lifecycle.Close()

					localCount++

					// Throttle
					time.Sleep(10 * time.Millisecond)
				}
			}
		}(i)
	}

	// Run for duration
	time.Sleep(duration)
	close(stopCh)
	wg.Wait()

	t.Logf("Concurrent flows soak: %d workers created %d total flows", numWorkers, totalFlows)
	t.Log("✓ Concurrent flows soak test passed: no crashes, no deadlocks")
}

// TestSoak_BBRStability tests BBR state machine under continuous load
func TestSoak_BBRStability(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping soak test in short mode")
	}

	duration := 60 * time.Second
	t.Logf("Starting BBR stability soak test for %v", duration)

	bbr := NewBBRState()

	stopCh := make(chan struct{})
	var wg sync.WaitGroup

	// Worker: continuous ACK processing
	wg.Add(1)
	ackCount := uint64(0)
	go func() {
		defer wg.Done()

		seq := uint64(0)
		for {
			select {
			case <-stopCh:
				return
			default:
				// Simulate ACK
				rtt := 50*time.Millisecond + time.Duration(seq%50)*time.Millisecond
				delivered := uint32(1400)
				bbr.OnAck(delivered, rtt, time.Now())

				seq++
				ackCount++

				// Occasional loss
				if seq%100 == 0 {
					bbr.OnLoss(1, 100)
				}

				time.Sleep(1 * time.Millisecond)
			}
		}
	}()

	// Sample BBR state
	sampleInterval := 5 * time.Second
	sampleTicker := time.NewTicker(sampleInterval)
	defer sampleTicker.Stop()

	endTime := time.Now().Add(duration)
	sampleCount := 0
	for time.Now().Before(endTime) {
		select {
		case <-sampleTicker.C:
			sampleCount++
			mode := bbr.GetMode()
			cwnd := bbr.GetCwnd()
			pacingRate := bbr.GetPacingRate()

			t.Logf("BBR Sample %d: Mode=%s, Cwnd=%d, PacingRate=%.2f bps, ACKs=%d",
				sampleCount, mode, cwnd, pacingRate, ackCount)

			// Validate BBR invariants
			assert.Greater(t, cwnd, uint32(0), "Cwnd should be > 0")
			assert.Greater(t, pacingRate, 0.0, "Pacing rate should be > 0")
		}
	}

	close(stopCh)
	wg.Wait()

	t.Logf("BBR stability soak: processed %d ACKs, %d samples", ackCount, sampleCount)
	t.Log("✓ BBR stability soak test passed: no panics, invariants held")
}

// TestSoak_BackpressureCycles tests backpressure activation/deactivation cycles
func TestSoak_BackpressureCycles(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping soak test in short mode")
	}

	duration := 60 * time.Second
	t.Logf("Starting backpressure cycles soak test for %v", duration)

	bpm := NewBackpressureManager(100)

	stopCh := make(chan struct{})
	var wg sync.WaitGroup

	// Worker: oscillate buffer pressure
	wg.Add(1)
	cycleCount := 0
	go func() {
		defer wg.Done()

		pressure := 0.0
		increasing := true

		for {
			select {
			case <-stopCh:
				return
			default:
				// Oscillate pressure 0% -> 100% -> 0%
				if increasing {
					pressure += 5.0
					if pressure >= 100.0 {
						pressure = 100.0
						increasing = false
						cycleCount++
					}
				} else {
					pressure -= 5.0
					if pressure <= 0.0 {
						pressure = 0.0
						increasing = true
					}
				}

				bpm.UpdateBufferPressure(pressure)

				// Check backoff state
				_ = bpm.ShouldBackoff()
				_ = bpm.ComputePacingRateWithBackoff(1000000.0)

				time.Sleep(20 * time.Millisecond)
			}
		}
	}()

	// Run for duration
	time.Sleep(duration)
	close(stopCh)
	wg.Wait()

	t.Logf("Backpressure cycles soak: completed %d full cycles (0%% -> 100%% -> 0%%)", cycleCount)
	t.Log("✓ Backpressure cycles soak test passed: no crashes")
}

// Helper: formatBytes converts bytes to human-readable string
func formatBytes(bytes uint64) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	}
	if bytes < 1024*1024 {
		return fmt.Sprintf("%.2f KB", float64(bytes)/1024)
	}
	if bytes < 1024*1024*1024 {
		return fmt.Sprintf("%.2f MB", float64(bytes)/(1024*1024))
	}
	return fmt.Sprintf("%.2f GB", float64(bytes)/(1024*1024*1024))
}
