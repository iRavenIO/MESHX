package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/iRavenIO/MESHX/tools/transport_bench/bench"
)

func main() {
	var (
		resultPath   string
		baselinePath string
		baselineDir  string
		verbose      bool
	)

	flag.StringVar(&resultPath, "result", "", "Path to result JSON file")
	flag.StringVar(&baselinePath, "baseline", "", "Path to baseline JSON file (overrides auto-detection)")
	flag.StringVar(&baselineDir, "baseline-dir", "baselines", "Directory containing baseline files")
	flag.BoolVar(&verbose, "verbose", false, "Verbose output")
	flag.Parse()

	if resultPath == "" {
		fmt.Fprintf(os.Stderr, "Error: --result flag is required\n")
		flag.Usage()
		os.Exit(1)
	}

	// Load result
	result, err := bench.LoadJSON(resultPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading result: %v\n", err)
		os.Exit(1)
	}

	// Validate result
	if err := result.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: result validation failed: %v\n", err)
		os.Exit(1)
	}

	// Determine baseline path
	if baselinePath == "" {
		// Auto-detect based on scenario name
		baselinePath = filepath.Join(baselineDir, scenarioToBaselineFile(result.Scenario))
	}

	// Load baseline
	baseline, err := bench.LoadJSON(baselinePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading baseline: %v\n", err)
		os.Exit(1)
	}

	// Validate baseline
	if err := baseline.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: baseline validation failed: %v\n", err)
		os.Exit(1)
	}

	// Compare
	thresholds := bench.DefaultThresholds()
	cr := bench.CompareResults(result, baseline, thresholds)

	// Print results
	if verbose {
		fmt.Printf("Comparing: %s\n", resultPath)
		fmt.Printf("Baseline: %s\n", baselinePath)
		fmt.Printf("Thresholds: TTFB ±%.1f%%, Goodput >-%.1f%%, Failover ±%.1f%%, Reorder ±%.1f%%\n\n",
			thresholds.TTFBPct, thresholds.GoodputPct, thresholds.FailoverPct, thresholds.ReorderPct)
	}

	fmt.Print(bench.FormatComparisonResult(cr))

	if !cr.Pass {
		os.Exit(1)
	}
}

// scenarioToBaselineFile maps scenario names to baseline filenames.
func scenarioToBaselineFile(scenario string) string {
	switch scenario {
	case "S0":
		return "s0_baseline.json"
	case "S1":
		return "s1_hetero_rtt.json"
	case "S2":
		return "s2_random_loss.json"
	case "S3":
		return "s3_burst_loss.json"
	case "S4":
		return "s4_failover.json"
	case "S5":
		return "s5_reorder.json"
	case "S6":
		return "s6_soak.json"
	case "S6-short":
		return "s6_short.json"
	default:
		return fmt.Sprintf("%s.json", scenario)
	}
}
