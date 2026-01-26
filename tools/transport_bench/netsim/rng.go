package netsim

import (
	"math/bits"
)

// DeterministicRNG provides a simple, fast, deterministic PRNG based on PCG.
// This ensures reproducible network simulations across runs.
type DeterministicRNG struct {
	state uint64
	inc   uint64
}

// NewRNG creates a new deterministic RNG with the given seed.
func NewRNG(seed uint64) *DeterministicRNG {
	rng := &DeterministicRNG{
		state: 0,
		inc:   (seed << 1) | 1, // Must be odd
	}
	// Warm up the RNG
	rng.Uint32()
	rng.state += seed
	rng.Uint32()
	return rng
}

// Uint32 returns a pseudo-random uint32.
func (r *DeterministicRNG) Uint32() uint32 {
	oldState := r.state
	// Advance internal state (LCG)
	r.state = oldState*6364136223846793005 + r.inc
	// Calculate output function (XSH-RR)
	xorshifted := uint32(((oldState >> 18) ^ oldState) >> 27)
	rot := uint32(oldState >> 59)
	return bits.RotateLeft32(xorshifted, -int(rot))
}

// Uint64 returns a pseudo-random uint64.
func (r *DeterministicRNG) Uint64() uint64 {
	return uint64(r.Uint32())<<32 | uint64(r.Uint32())
}

// Float64 returns a pseudo-random float64 in [0.0, 1.0).
func (r *DeterministicRNG) Float64() float64 {
	return float64(r.Uint32()) / (1 << 32)
}

// IntN returns a pseudo-random int in [0, n).
func (r *DeterministicRNG) IntN(n int) int {
	if n <= 0 {
		panic("IntN: invalid argument")
	}
	return int(r.Uint32() % uint32(n))
}

// Jitter returns a value in the range [base - jitterPct*base, base + jitterPct*base].
// jitterPct should be in [0.0, 1.0].
func (r *DeterministicRNG) Jitter(base float64, jitterPct float64) float64 {
	if jitterPct <= 0 {
		return base
	}
	// Random value in [-jitterPct, +jitterPct]
	delta := (r.Float64()*2 - 1) * jitterPct
	return base * (1 + delta)
}
