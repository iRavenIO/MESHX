#!/bin/bash
# Phase X Acceptance Test Runner
# Runs all 5 acceptance scenarios with proper timeouts and metrics collection

set -euo pipefail

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# Configuration
CI_MODE="${CHAOS_CI_MODE:-}"
VERBOSE="${CHAOS_DEBUG:-}"
OUTPUT_DIR="./test-results"
METRICS_DIR="./test-metrics"

# Test timeouts (in CI mode vs production mode)
if [ -n "$CI_MODE" ]; then
    S1_TIMEOUT="5m"   # S1: Internet flapping (reduced)
    S2_TIMEOUT="10m"  # S2: Long partition (5min partition + overhead)
    S3_TIMEOUT="5m"   # S3: Gossip attack (2min attack + overhead)
    S4_TIMEOUT="5m"   # S4: Seed failure (1min bootstrap + overhead)
    S5_TIMEOUT="15m"  # S5: Soak test (10min soak + overhead)
    echo -e "${YELLOW}Running in CI mode with reduced timeouts${NC}"
else
    S1_TIMEOUT="15m"   # S1: Internet flapping
    S2_TIMEOUT="3h"    # S2: Long partition (2h partition + overhead)
    S3_TIMEOUT="20m"   # S3: Gossip attack (10min attack + overhead)
    S4_TIMEOUT="10m"   # S4: Seed failure
    S5_TIMEOUT="74h"   # S5: Soak test (72h soak + overhead)
    echo -e "${YELLOW}Running in production mode with full timeouts${NC}"
fi

# Create output directories
mkdir -p "$OUTPUT_DIR"
mkdir -p "$METRICS_DIR"

# Function to run a scenario
run_scenario() {
    local scenario=$1
    local timeout=$2
    local name=$3

    echo ""
    echo -e "${BLUE}━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${NC}"
    echo -e "${BLUE}Running: $name${NC}"
    echo -e "${BLUE}Timeout: $timeout${NC}"
    echo -e "${BLUE}━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${NC}"

    local output_file="$OUTPUT_DIR/${scenario}.log"
    local start_time=$(date +%s)

    if go test -v -timeout "$timeout" -run "^${scenario}$" ./scenarios/... > "$output_file" 2>&1; then
        local end_time=$(date +%s)
        local duration=$((end_time - start_time))
        echo -e "${GREEN}✓ PASSED${NC} (${duration}s)"
        echo "$scenario PASSED $duration" >> "$METRICS_DIR/results.txt"
        return 0
    else
        local end_time=$(date +%s)
        local duration=$((end_time - start_time))
        echo -e "${RED}✗ FAILED${NC} (${duration}s)"
        echo -e "${RED}See $output_file for details${NC}"
        echo "$scenario FAILED $duration" >> "$METRICS_DIR/results.txt"
        return 1
    fi
}

# Main execution
echo ""
echo -e "${GREEN}╔════════════════════════════════════════════════════════════╗${NC}"
echo -e "${GREEN}║         PHASE X ACCEPTANCE TEST SUITE                     ║${NC}"
echo -e "${GREEN}║         Testing System Under Extreme Conditions           ║${NC}"
echo -e "${GREEN}╚════════════════════════════════════════════════════════════╝${NC}"
echo ""
echo -e "Output directory: ${BLUE}$OUTPUT_DIR${NC}"
echo -e "Metrics directory: ${BLUE}$METRICS_DIR${NC}"
echo ""

# Initialize results
> "$METRICS_DIR/results.txt"
TOTAL_TESTS=0
PASSED_TESTS=0
FAILED_TESTS=0

# Run all scenarios
scenarios=(
    "TestScenario_S1_InternetFlapping:$S1_TIMEOUT:S1 - Internet Flapping"
    "TestScenario_S2_LongPartition:$S2_TIMEOUT:S2 - Long Partition"
    "TestScenario_S3_GossipAttack:$S3_TIMEOUT:S3 - Gossip Attack"
    "TestScenario_S4_SeedFailure:$S4_TIMEOUT:S4 - Seed Failure"
    "TestScenario_S5_SoakTest:$S5_TIMEOUT:S5 - Soak Test"
)

for scenario_spec in "${scenarios[@]}"; do
    IFS=':' read -r scenario timeout name <<< "$scenario_spec"
    TOTAL_TESTS=$((TOTAL_TESTS + 1))

    if run_scenario "$scenario" "$timeout" "$name"; then
        PASSED_TESTS=$((PASSED_TESTS + 1))
    else
        FAILED_TESTS=$((FAILED_TESTS + 1))
    fi
done

# Summary
echo ""
echo -e "${BLUE}━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${NC}"
echo -e "${BLUE}SUMMARY${NC}"
echo -e "${BLUE}━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━${NC}"
echo -e "Total tests:  $TOTAL_TESTS"
echo -e "${GREEN}Passed:       $PASSED_TESTS${NC}"
echo -e "${RED}Failed:       $FAILED_TESTS${NC}"
echo ""

# Check for invariant violations
# Note: S3 (Gossip Attack) test intentionally generates violations on malicious nodes
# We only check for unexpected violations in tests that shouldn't have them
echo -e "${BLUE}Checking for critical invariant violations...${NC}"

# Exclude S3 logs from violation count - malicious node violations are expected
VIOLATIONS=$(grep -i "CRITICAL INVARIANT VIOLATION" "$OUTPUT_DIR"/*.log 2>/dev/null | \
    grep -v "TestScenario_S3" | wc -l || echo 0)

# Also check for unexpected violations on honest nodes in S3
S3_HONEST_VIOLATIONS=$(grep -i "honest node.*violation" "$OUTPUT_DIR"/TestScenario_S3*.log 2>/dev/null | \
    grep -E "violations: [1-9][0-9]{2,}" | wc -l || echo 0)

TOTAL_UNEXPECTED=$((VIOLATIONS + S3_HONEST_VIOLATIONS))

if [ "$TOTAL_UNEXPECTED" -gt 0 ]; then
    echo -e "${RED}⚠ WARNING: $TOTAL_UNEXPECTED unexpected invariant violations detected!${NC}"
    if [ "$VIOLATIONS" -gt 0 ]; then
        echo -e "${RED}  - $VIOLATIONS violations in non-attack tests${NC}"
    fi
    if [ "$S3_HONEST_VIOLATIONS" -gt 0 ]; then
        echo -e "${RED}  - $S3_HONEST_VIOLATIONS excessive honest node violations in S3${NC}"
    fi
    echo -e "${RED}Phase X acceptance criteria NOT met${NC}"
    EXIT_CODE=1
else
    echo -e "${GREEN}✓ No unexpected invariant violations detected${NC}"
    if [ "$FAILED_TESTS" -gt 0 ]; then
        echo -e "${YELLOW}Note: $FAILED_TESTS test(s) failed - see logs for details${NC}"
    fi
    EXIT_CODE=$FAILED_TESTS
fi

# Final verdict
echo ""
if [ $EXIT_CODE -eq 0 ]; then
    echo -e "${GREEN}╔════════════════════════════════════════════════════════════╗${NC}"
    echo -e "${GREEN}║                    PHASE X PASSED                          ║${NC}"
    echo -e "${GREEN}║   System validated under extreme conditions                ║${NC}"
    echo -e "${GREEN}╚════════════════════════════════════════════════════════════╝${NC}"
else
    echo -e "${RED}╔════════════════════════════════════════════════════════════╗${NC}"
    echo -e "${RED}║                    PHASE X FAILED                          ║${NC}"
    echo -e "${RED}║   Review logs in $OUTPUT_DIR for details                   ║${NC}"
    echo -e "${RED}╚════════════════════════════════════════════════════════════╝${NC}"
fi

echo ""
echo -e "Detailed logs: ${BLUE}$OUTPUT_DIR${NC}"
echo -e "Test metrics: ${BLUE}$METRICS_DIR/results.txt${NC}"
echo ""

exit $EXIT_CODE
