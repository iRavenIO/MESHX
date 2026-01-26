package dataplane

import (
	"math/rand"
	"time"
)

// TestChunk represents a test chunk for harness operations
type TestChunk struct {
	Seq          uint64
	Payload      []byte
	IsRetransmit bool
	HasECN       bool
	Delay        time.Duration
}

// ReorderChunks reorders a slice of chunks using Fisher-Yates shuffle
func ReorderChunks(chunks []*TestChunk, seed int64) []*TestChunk {
	r := rand.New(rand.NewSource(seed))
	reordered := make([]*TestChunk, len(chunks))
	copy(reordered, chunks)

	r.Shuffle(len(reordered), func(i, j int) {
		reordered[i], reordered[j] = reordered[j], reordered[i]
	})

	return reordered
}

// DropChunks randomly drops a percentage of chunks
func DropChunks(chunks []*TestChunk, dropPercent float64, seed int64) []*TestChunk {
	r := rand.New(rand.NewSource(seed))
	kept := make([]*TestChunk, 0, len(chunks))

	for _, chunk := range chunks {
		if r.Float64() >= dropPercent {
			kept = append(kept, chunk)
		}
	}

	return kept
}

// DelayChunks adds random delays to chunks
// distribution: "uniform" or "exponential"
func DelayChunks(chunks []*TestChunk, maxDelay time.Duration, distribution string, seed int64) []*TestChunk {
	r := rand.New(rand.NewSource(seed))
	delayed := make([]*TestChunk, len(chunks))

	for i, chunk := range chunks {
		delayed[i] = &TestChunk{
			Seq:          chunk.Seq,
			Payload:      chunk.Payload,
			IsRetransmit: chunk.IsRetransmit,
			HasECN:       chunk.HasECN,
		}

		switch distribution {
		case "uniform":
			delayed[i].Delay = time.Duration(r.Int63n(int64(maxDelay)))
		case "exponential":
			// Exponential distribution with mean = maxDelay/2
			lambda := 2.0 / float64(maxDelay)
			delayed[i].Delay = time.Duration(r.ExpFloat64() / lambda)
			if delayed[i].Delay > maxDelay {
				delayed[i].Delay = maxDelay
			}
		default:
			delayed[i].Delay = 0
		}
	}

	return delayed
}

// CreateTestChunks creates a sequence of test chunks
func CreateTestChunks(startSeq, count uint64, payloadSize int) []*TestChunk {
	chunks := make([]*TestChunk, count)

	for i := uint64(0); i < count; i++ {
		payload := make([]byte, payloadSize)
		// Fill with seq number for verification
		for j := range payload {
			payload[j] = byte((startSeq + i) & 0xFF)
		}

		chunks[i] = &TestChunk{
			Seq:     startSeq + i,
			Payload: payload,
		}
	}

	return chunks
}

// VerifyDeliveredOrder checks if delivered chunks are in order
func VerifyDeliveredOrder(delivered []*DeliveredChunk, expectedStart uint64) bool {
	for i, chunk := range delivered {
		if chunk.Seq != expectedStart+uint64(i) {
			return false
		}
	}
	return true
}

// ExtractSeqs extracts sequence numbers from test chunks
func ExtractSeqs(chunks []*TestChunk) []uint64 {
	seqs := make([]uint64, len(chunks))
	for i, chunk := range chunks {
		seqs[i] = chunk.Seq
	}
	return seqs
}

// ExtractDeliveredSeqs extracts sequence numbers from delivered chunks
func ExtractDeliveredSeqs(delivered []*DeliveredChunk) []uint64 {
	seqs := make([]uint64, len(delivered))
	for i, chunk := range delivered {
		seqs[i] = chunk.Seq
	}
	return seqs
}

// CreateGapPattern creates chunks with specified gaps
// Example: CreateGapPattern(0, 10, []int{3, 7}) creates chunks [0,1,2,4,5,6,8,9]
func CreateGapPattern(startSeq uint64, count int, gaps []int, payloadSize int) []*TestChunk {
	gapSet := make(map[int]bool)
	for _, g := range gaps {
		gapSet[g] = true
	}

	chunks := make([]*TestChunk, 0, count)
	for i := 0; i < count; i++ {
		if gapSet[i] {
			continue
		}

		payload := make([]byte, payloadSize)
		for j := range payload {
			payload[j] = byte((startSeq + uint64(i)) & 0xFF)
		}

		chunks = append(chunks, &TestChunk{
			Seq:     startSeq + uint64(i),
			Payload: payload,
		})
	}

	return chunks
}

// FillGaps creates chunks to fill specific gaps
func FillGaps(startSeq uint64, gaps []int, payloadSize int) []*TestChunk {
	chunks := make([]*TestChunk, len(gaps))

	for i, g := range gaps {
		payload := make([]byte, payloadSize)
		seq := startSeq + uint64(g)
		for j := range payload {
			payload[j] = byte(seq & 0xFF)
		}

		chunks[i] = &TestChunk{
			Seq:     seq,
			Payload: payload,
		}
	}

	return chunks
}

// CreateOutOfOrderPattern creates a specific out-of-order pattern for testing
// Pattern types: "reverse", "half-reverse", "interleaved"
func CreateOutOfOrderPattern(startSeq, count uint64, pattern string, payloadSize int) []*TestChunk {
	chunks := CreateTestChunks(startSeq, count, payloadSize)

	switch pattern {
	case "reverse":
		// Reverse entire sequence
		for i, j := 0, len(chunks)-1; i < j; i, j = i+1, j-1 {
			chunks[i], chunks[j] = chunks[j], chunks[i]
		}
	case "half-reverse":
		// Reverse first half, then second half
		mid := len(chunks) / 2
		for i, j := 0, mid-1; i < j; i, j = i+1, j-1 {
			chunks[i], chunks[j] = chunks[j], chunks[i]
		}
		for i, j := mid, len(chunks)-1; i < j; i, j = i+1, j-1 {
			chunks[i], chunks[j] = chunks[j], chunks[i]
		}
	case "interleaved":
		// Split into odd/even and interleave
		result := make([]*TestChunk, 0, len(chunks))
		for i := 1; i < len(chunks); i += 2 {
			result = append(result, chunks[i])
		}
		for i := 0; i < len(chunks); i += 2 {
			result = append(result, chunks[i])
		}
		return result
	}

	return chunks
}
