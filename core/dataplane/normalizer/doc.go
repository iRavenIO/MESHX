// Package normalizer implements traffic normalization for stealth and censorship resistance.
//
// The normalizer sits between the dataplane sender and QUIC SessionIO, applying:
//   - Packet size randomization (log-normal distribution)
//   - Burst-based sending patterns (human-like)
//   - Inter-packet timing jitter
//   - Intentional idle gaps
//   - Rate limiting and backpressure
//   - Exponential backoff with silence periods
//
// # Design Principles
//
// 1. Survivability > Performance
//    The normalizer intentionally sacrifices throughput for stealth.
//
// 2. Variability > Optimization
//    No fixed patterns, all parameters are probabilistic.
//
// 3. Silence is a Feature
//    Under censorship signals (RST, curtain, throttling), the normalizer
//    enters intentional silence periods to avoid detection.
//
// 4. Human-Like Behavior
//    Traffic patterns mimic human browsing: bursty, variable, with pauses.
//
// # Usage
//
// Wrap an existing SessionIO with the normalizer:
//
//	cfg := normalizer.DefaultConfig()
//	norm, err := normalizer.New(sessionIO, remoteID, cfg, logger)
//	if err != nil {
//	    return err
//	}
//	defer norm.Close()
//
//	// Use norm as drop-in replacement for sessionIO
//	err = norm.SendChunk(ctx, chunk)
//
// # Configuration Profiles
//
// The package provides four configuration profiles:
//
//   - DefaultConfig(): Balanced normalization for normal conditions
//   - AggressiveConfig(): Higher throughput when conditions are good
//   - ConservativeConfig(): Cautious behavior for hostile networks
//   - StealthConfig(): Maximum stealth, minimum throughput
//
// # Observability
//
// The normalizer collects local metrics without centralization:
//
//	stats := norm.GetNormalizerMetrics()
//	fmt.Printf("Loss rate: %.2f%%\n", stats.LossRate*100)
//	fmt.Printf("Mean RTT: %v\n", stats.MeanRTT)
//	fmt.Printf("Throughput: %d bytes/sec\n", stats.RecentThroughput)
//
// # Failure Handling
//
// The normalizer responds to censorship signals:
//
//	norm.RecordFailure(normalizer.FailureCurtain)  // Enter silence
//	norm.RecordFailure(normalizer.FailureRST)      // Backoff
//	norm.RecordHandshake(false)                    // Track failures
//
// After repeated failures, the normalizer automatically enters silence periods
// ranging from seconds to minutes, avoiding retry storms and detection.
//
// # Thread Safety
//
// All methods are thread-safe and can be called concurrently.
// The normalizer manages its own goroutines and lifecycle.
package normalizer
