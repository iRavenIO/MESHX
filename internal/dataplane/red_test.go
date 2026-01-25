package dataplane

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewREDQueue(t *testing.T) {
	queue := NewREDQueue(100)
	assert.NotNil(t, queue)
	assert.Equal(t, 100, queue.maxSize)
	assert.Equal(t, 0, queue.Size())
}

func TestREDQueueEnqueueBelowMinThreshold(t *testing.T) {
	queue := NewREDQueue(100)

	// Enqueue below min threshold (should always succeed)
	for i := 0; i < REDMinThreshold-1; i++ {
		chunk := &Chunk{
			HopHeaderCiphertext: []byte{byte(i)},
		}
		err := queue.Enqueue(chunk)
		require.NoError(t, err)
	}

	assert.Equal(t, REDMinThreshold-1, queue.Size())

	enqueued, dropped, _ := queue.GetStats()
	assert.Equal(t, uint64(REDMinThreshold-1), enqueued)
	assert.Equal(t, uint64(0), dropped)
}

func TestREDQueueEnqueueAboveMaxThreshold(t *testing.T) {
	queue := NewREDQueue(100)

	// Force average queue above max threshold
	queue.mu.Lock()
	queue.avgQueue = float64(REDMaxThreshold + 10)
	queue.mu.Unlock()

	chunk := &Chunk{
		HopHeaderCiphertext: []byte{1},
	}

	err := queue.Enqueue(chunk)
	assert.ErrorIs(t, err, ErrQueueFull)

	_, dropped, _ := queue.GetStats()
	assert.Equal(t, uint64(1), dropped)
}

func TestREDQueueDequeue(t *testing.T) {
	queue := NewREDQueue(100)

	chunk1 := &Chunk{
		HopHeaderCiphertext: []byte{1},
	}

	err := queue.Enqueue(chunk1)
	require.NoError(t, err)

	dequeued, ok := queue.Dequeue()
	assert.True(t, ok)
	assert.Equal(t, chunk1, dequeued)
	assert.Equal(t, 0, queue.Size())
}

func TestREDQueueDequeueEmpty(t *testing.T) {
	queue := NewREDQueue(100)

	chunk, ok := queue.Dequeue()
	assert.False(t, ok)
	assert.Nil(t, chunk)
}

func TestREDQueueCalculateDropProbability(t *testing.T) {
	queue := NewREDQueue(100)

	// Below min: 0
	queue.mu.Lock()
	queue.avgQueue = float64(REDMinThreshold - 1)
	queue.mu.Unlock()

	prob := queue.GetDropProbability()
	assert.Equal(t, 0.0, prob)

	// At midpoint: 0.05 (half of maxP=0.1)
	queue.mu.Lock()
	queue.avgQueue = float64(REDMinThreshold+REDMaxThreshold) / 2.0
	queue.mu.Unlock()

	prob = queue.GetDropProbability()
	assert.InDelta(t, 0.05, prob, 0.01)

	// Above max: 1.0
	queue.mu.Lock()
	queue.avgQueue = float64(REDMaxThreshold + 1)
	queue.mu.Unlock()

	prob = queue.GetDropProbability()
	assert.Equal(t, 1.0, prob)
}

func TestREDQueueAvgSize(t *testing.T) {
	queue := NewREDQueue(100)

	assert.Equal(t, 0.0, queue.AvgSize())

	// Enqueue several chunks
	for i := 0; i < 5; i++ {
		chunk := &Chunk{
			HopHeaderCiphertext: []byte{byte(i)},
		}
		queue.Enqueue(chunk)
	}

	// Average should be updated (EWMA)
	avgSize := queue.AvgSize()
	assert.Greater(t, avgSize, 0.0)
	assert.Less(t, avgSize, 5.0) // Should be less than actual due to EWMA
}

func TestREDQueueSetParameters(t *testing.T) {
	queue := NewREDQueue(100)

	queue.SetParameters(5, 25, 0.2, 0.005)

	minTh, maxTh, maxP, wq := queue.GetParameters()
	assert.Equal(t, 5, minTh)
	assert.Equal(t, 25, maxTh)
	assert.Equal(t, 0.2, maxP)
	assert.Equal(t, 0.005, wq)
}

func TestREDQueueClear(t *testing.T) {
	queue := NewREDQueue(100)

	// Enqueue several chunks
	for i := 0; i < 10; i++ {
		chunk := &Chunk{
			HopHeaderCiphertext: []byte{byte(i)},
		}
		queue.Enqueue(chunk)
	}

	assert.Greater(t, queue.Size(), 0)

	queue.Clear()

	assert.Equal(t, 0, queue.Size())
	assert.Equal(t, 0.0, queue.AvgSize())
}

func TestREDQueueGetUtilization(t *testing.T) {
	queue := NewREDQueue(100)

	assert.Equal(t, 0.0, queue.GetUtilization())

	// Fill to 50%
	for i := 0; i < 50; i++ {
		chunk := &Chunk{
			HopHeaderCiphertext: []byte{byte(i)},
		}
		queue.Enqueue(chunk)
	}

	utilization := queue.GetUtilization()
	assert.InDelta(t, 0.5, utilization, 0.01)
}

func TestREDQueueFull(t *testing.T) {
	queue := NewREDQueue(10)

	// Fill queue
	for i := 0; i < 10; i++ {
		chunk := &Chunk{
			HopHeaderCiphertext: []byte{byte(i)},
		}
		err := queue.Enqueue(chunk)
		require.NoError(t, err)
	}

	// Next enqueue should fail
	chunk := &Chunk{
		HopHeaderCiphertext: []byte{99},
	}

	err := queue.Enqueue(chunk)
	assert.ErrorIs(t, err, ErrQueueFull)
}

func TestNewAdaptiveREDQueue(t *testing.T) {
	queue := NewAdaptiveREDQueue(100)
	assert.NotNil(t, queue)
	assert.NotNil(t, queue.REDQueue)
	assert.Greater(t, queue.targetAvg, 0.0)
}

func TestAdaptiveREDQueueEnqueue(t *testing.T) {
	queue := NewAdaptiveREDQueue(100)

	// Enqueue several chunks
	for i := 0; i < 50; i++ {
		chunk := &Chunk{
			HopHeaderCiphertext: []byte{byte(i)},
		}
		queue.Enqueue(chunk)
	}

	assert.Greater(t, queue.Size(), 0)
}

func TestAdaptiveREDQueueAdaptMaxP(t *testing.T) {
	queue := NewAdaptiveREDQueue(100)

	initialMaxP := queue.maxP

	// Force high average queue
	queue.mu.Lock()
	queue.avgQueue = queue.targetAvg + 10
	queue.count = queue.interval // Trigger adaptation
	queue.mu.Unlock()

	// Enqueue to trigger adaptation
	chunk := &Chunk{
		HopHeaderCiphertext: []byte{1},
	}
	queue.Enqueue(chunk)

	// maxP should have increased
	assert.Greater(t, queue.maxP, initialMaxP)
}

func TestREDQueueECNMarking(t *testing.T) {
	queue := NewREDQueue(100)

	// Force into marking region
	queue.mu.Lock()
	queue.avgQueue = float64(REDMinThreshold+REDMaxThreshold) / 2.0
	queue.mu.Unlock()

	// Enqueue many chunks, some should be marked
	for i := 0; i < 100; i++ {
		chunk := &Chunk{
			HopHeaderCiphertext: []byte{byte(i)},
		}
		queue.Enqueue(chunk)
	}

	_, _, marked := queue.GetStats()
	// With avgQueue at midpoint and maxP=0.1, expect ~10% marking
	assert.Greater(t, marked, uint64(0))
}
