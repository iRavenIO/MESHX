// Package main generates a sample Phase X tuning report with example metrics
package main

import (
	"fmt"
	"os"
	"time"

	"github.com/iRavenIO/MESHX/tools/tuning"
)

// Example demonstrates generating a tuning report from chaos test metrics
func main() {
	fmt.Println("Phase X D4: Generating Sample Tuning Report")
	fmt.Println("============================================")
	fmt.Println()

	// Create analyzer with example metrics from chaos runs
	analyzer := createExampleAnalyzer()

	// Generate recommendations
	fmt.Println("Analyzing chaos test metrics...")
	recommendations := analyzer.Analyze()

	// Generate report
	fmt.Println("Generating tuning report...")
	report := tuning.GenerateReport(recommendations)

	// Write to file
	outputFile := "TUNING_REPORT.md"
	if err := os.WriteFile(outputFile, []byte(report), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "Error writing report: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("\n✓ Tuning report generated: %s\n", outputFile)
	fmt.Println("\nKey recommendations:")
	printKeyRecommendations(recommendations)
}

// createExampleAnalyzer creates an analyzer populated with example chaos metrics
func createExampleAnalyzer() *tuning.MetricsAnalyzer {
	analyzer := &tuning.MetricsAnalyzer{}

	// S2: Long Partition recovery times (realistic values)
	// Multiple partition/heal cycles from chaos tests
	analyzer.TimeToRecover = []time.Duration{
		45 * time.Second,  // Fast recovery
		62 * time.Second,  // Typical recovery
		58 * time.Second,  // Typical recovery
		91 * time.Second,  // Slow recovery (high latency path)
		53 * time.Second,  // Typical recovery
		48 * time.Second,  // Fast recovery
	}

	// S1: Failover latency when primary path dies
	// Time to detect failure and switch to backup path
	analyzer.FailoverLatency = []time.Duration{
		8 * time.Second,   // Quick failover
		12 * time.Second,  // Typical failover
		15 * time.Second,  // Slow failover (probe timeout)
		9 * time.Second,   // Quick failover
		11 * time.Second,  // Typical failover
		18 * time.Second,  // Slow failover (worst case)
	}

	// S3: Oscillation rate (state changes per minute)
	// During gossip attack with flapping conditions
	analyzer.OscillationRate = []float64{
		2.1,  // Stable
		3.4,  // Some oscillation
		4.2,  // High oscillation
		1.8,  // Very stable
		5.1,  // Excessive oscillation (would trigger Invariant 4)
		2.9,  // Moderate oscillation
	}

	// S4: False suspicion rate (% of false SUSPECTED states)
	// During seed failure scenarios with high latency
	analyzer.FalseSuspicionRate = []float64{
		0.05,  // 5% false suspicions
		0.12,  // 12% false suspicions
		0.08,  // 8% false suspicions
		0.15,  // 15% false suspicions (needs tuning)
		0.06,  // 6% false suspicions
		0.10,  // 10% false suspicions
	}

	// S3: Gossip bandwidth (MB/s per node)
	// During normal and attack conditions
	analyzer.GossipBandwidth = []float64{
		0.8,   // Low traffic
		1.2,   // Normal traffic
		3.4,   // High traffic (gossip attack)
		0.9,   // Low traffic
		1.5,   // Normal traffic
		2.1,   // Elevated traffic
	}

	// S5: Queue occupancy metrics (depth over time)
	analyzer.QueueOccupancy = []tuning.QueueMetrics{
		{Timestamp: time.Now().Add(-60 * time.Minute), GossipQueue: 234, ZombieBuffer: 12, RetryQueue: 45, SessionTable: 89, PathCache: 23},
		{Timestamp: time.Now().Add(-50 * time.Minute), GossipQueue: 1245, ZombieBuffer: 23, RetryQueue: 67, SessionTable: 102, PathCache: 28},
		{Timestamp: time.Now().Add(-40 * time.Minute), GossipQueue: 456, ZombieBuffer: 8, RetryQueue: 34, SessionTable: 95, PathCache: 19},
		{Timestamp: time.Now().Add(-30 * time.Minute), GossipQueue: 2890, ZombieBuffer: 34, RetryQueue: 123, SessionTable: 156, PathCache: 42},
		{Timestamp: time.Now().Add(-20 * time.Minute), GossipQueue: 567, ZombieBuffer: 15, RetryQueue: 56, SessionTable: 110, PathCache: 31},
		{Timestamp: time.Now().Add(-10 * time.Minute), GossipQueue: 789, ZombieBuffer: 19, RetryQueue: 78, SessionTable: 128, PathCache: 37},
	}

	// S1, S4: Retry counts during failure conditions
	analyzer.RetryCounts = []tuning.RetryMetrics{
		{Timestamp: time.Now().Add(-60 * time.Minute), Dials: 45, Reconnects: 12, Probes: 89},
		{Timestamp: time.Now().Add(-50 * time.Minute), Dials: 58, Reconnects: 23, Probes: 102},
		{Timestamp: time.Now().Add(-40 * time.Minute), Dials: 52, Reconnects: 15, Probes: 95},
		{Timestamp: time.Now().Add(-30 * time.Minute), Dials: 61, Reconnects: 28, Probes: 118},
		{Timestamp: time.Now().Add(-20 * time.Minute), Dials: 48, Reconnects: 18, Probes: 97},
		{Timestamp: time.Now().Add(-10 * time.Minute), Dials: 55, Reconnects: 21, Probes: 105},
	}

	return analyzer
}

// printKeyRecommendations prints a summary of key tuning recommendations
func printKeyRecommendations(rec *tuning.ParameterRecommendations) {
	fmt.Printf("  • Hysteresis window: %ds (max %d state changes)\n",
		int(rec.HysteresisWindow.Seconds()), rec.MaxStateChangesPerWindow)

	fmt.Printf("  • Health probe interval: %ds\n",
		int(rec.HealthProbeInterval.Seconds()))

	fmt.Printf("  • Path probe interval: %ds\n",
		int(rec.PathProbeInterval.Seconds()))

	fmt.Printf("  • Gossip fanout: %d peers\n",
		rec.GossipFanout)

	fmt.Printf("  • Retry backoffs: dial=%ds, reconnect=%ds\n",
		int(rec.DialBackoff.Seconds()),
		int(rec.ReconnectBackoff.Seconds()))

	fmt.Printf("  • Queue limits: gossip=%d, zombie=%d, retry=%d\n",
		rec.GossipQueueLimit,
		rec.ZombieBufferLimit,
		rec.RetryQueueLimit)

	fmt.Printf("  • Circuit breaker: %d consecutive failures\n",
		rec.CircuitBreakerThreshold)

	fmt.Println()
	fmt.Println("See TUNING_REPORT.md for detailed justifications and before/after comparison")
}
