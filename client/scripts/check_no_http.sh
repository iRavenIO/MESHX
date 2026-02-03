#!/usr/bin/env bash
# check_no_http.sh — CI guard that ensures the macOS Manager app contains
# zero HTTP/network client references. The embedded-core architecture
# communicates with the Go library via dlopen; no URLSession, loopback
# addresses, or HTTP port numbers are permitted in the Swift source.
#
# Usage:  scripts/check_no_http.sh
# Exit:   0 if clean, 1 if violations found.

set -euo pipefail

SWIFT_SRC="${1:-manager_app/macos/Sources}"
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="${SCRIPT_DIR}/.."
FULL_SRC="${REPO_ROOT}/${SWIFT_SRC}"

FORBIDDEN_PATTERNS=(
    'URLSession'
    'BackendProcessManager'
    'LocalAPIClient'
    'processManager'
    'LogsView'
    '127\.0\.0\.1'
    'localhost'
    ':9090'
    'loopbackAddress'
    'binaryPath'
)

violations=0

for pattern in "${FORBIDDEN_PATTERNS[@]}"; do
    matches=$(grep -rn --include='*.swift' -E "$pattern" "${FULL_SRC}" 2>/dev/null || true)
    if [[ -n "$matches" ]]; then
        echo "VIOLATION — pattern '$pattern' found:"
        echo "$matches" | while read -r line; do
            echo "  $line"
        done
        violations=$((violations + 1))
    fi
done

if [[ $violations -eq 0 ]]; then
    echo "OK — no HTTP/network client references found in ${SWIFT_SRC}."
    exit 0
else
    echo ""
    echo "FAIL — $violations forbidden pattern(s) detected."
    echo "The macOS Manager must use only the embedded CoreBridge (dlopen)."
    exit 1
fi
