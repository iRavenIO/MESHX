package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/iRavenIO/MESHX/tools/transport_bench/bench"
)

func main() {
	// Parse flags
	scenario := flag.String("scenario", "", "Scenario to run (S0, S1)")
	seed := flag.Uint64("seed", 1, "Random seed for determinism")
	payloadMB := flag.Int("payload_mb", 16, "Payload size in MB")
	durationS := flag.Int("duration_s", 30, "Duration in seconds")
	jsonOut := flag.String("json_out", "", "Output JSON file path")
	verbose := flag.Bool("verbose", false, "Verbose output")
	listScenarios := flag.Bool("list", false, "List available scenarios")

	flag.Parse()

	// List scenarios
	if *listScenarios {
		fmt.Println("Available scenarios:")
		for _, s := range bench.AvailableScenarios() {
			fmt.Printf("  - %s\n", s)
		}
		os.Exit(0)
	}

	// Validate required flags
	if *scenario == "" {
		fmt.Fprintf(os.Stderr, "Error: --scenario is required\n")
		flag.Usage()
		os.Exit(1)
	}

	if *jsonOut == "" {
		fmt.Fprintf(os.Stderr, "Error: --json_out is required\n")
		flag.Usage()
		os.Exit(1)
	}

	// Get scenario configuration
	config, err := bench.GetScenario(*scenario, *seed, *payloadMB, *durationS)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	// Create and run benchmark
	runner := bench.NewRunner(config, *verbose)
	result, err := runner.Run()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error running benchmark: %v\n", err)
		os.Exit(1)
	}

	// Validate result
	if err := result.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: invalid result: %v\n", err)
		os.Exit(1)
	}

	// Write JSON output
	if err := result.WriteJSON(*jsonOut); err != nil {
		fmt.Fprintf(os.Stderr, "Error writing JSON: %v\n", err)
		os.Exit(1)
	}

	if *verbose {
		fmt.Printf("\nResults written to: %s\n", *jsonOut)
	}

	// Print summary
	fmt.Printf("Scenario: %s, Seed: %d\n", result.Scenario, result.Seed)
	fmt.Printf("TTFB P95: %.2fms, Goodput: %.2f Mbps\n", result.TTFB.P95, result.Goodput)
	fmt.Printf("Reorder: %.4f, Retransmit: %.4f\n", result.Reorder, result.Retransmit)
}
