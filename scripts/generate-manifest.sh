#!/bin/bash
# MESHX Manifest Generator
# Generates manifest.json with checksums for all binaries in dist/

set -e

DIST_DIR="${1:-dist}"
VERSION="${2:-dev}"
COMMIT="${3:-unknown}"
BUILD_TIME="${4:-$(date -u +"%Y-%m-%dT%H:%M:%SZ")}"

# Colors
GREEN='\033[0;32m'
YELLOW='\033[0;33m'
NC='\033[0m'

if [ ! -d "$DIST_DIR" ]; then
    echo -e "${YELLOW}Warning: $DIST_DIR does not exist${NC}"
    exit 1
fi

MANIFEST="$DIST_DIR/manifest.json"

# Start JSON
cat > "$MANIFEST" << EOF
{
  "version": "$VERSION",
  "commit": "$COMMIT",
  "build_time": "$BUILD_TIME",
  "binaries": {
EOF

# Generate checksums for each binary
first=true
for binary in "$DIST_DIR"/meshx-*; do
    if [ -f "$binary" ]; then
        filename=$(basename "$binary")

        # Skip manifest itself
        if [ "$filename" = "manifest.json" ]; then
            continue
        fi

        # Calculate SHA256
        if command -v sha256sum >/dev/null 2>&1; then
            checksum=$(sha256sum "$binary" | cut -d' ' -f1)
        elif command -v shasum >/dev/null 2>&1; then
            checksum=$(shasum -a 256 "$binary" | cut -d' ' -f1)
        else
            echo "Error: No sha256sum or shasum available"
            exit 1
        fi

        # Get file size
        size=$(stat -f%z "$binary" 2>/dev/null || stat -c%s "$binary" 2>/dev/null)

        # Parse binary name: meshx-{component}-{os}-{arch}[.exe]
        # Example: meshx-exit-linux-amd64
        component=$(echo "$filename" | sed 's/meshx-//' | cut -d'-' -f1)
        os=$(echo "$filename" | sed 's/meshx-//' | cut -d'-' -f2)
        arch=$(echo "$filename" | sed 's/meshx-//' | cut -d'-' -f3 | sed 's/\.exe$//')

        # Add comma for previous entry
        if [ "$first" = true ]; then
            first=false
        else
            echo "," >> "$MANIFEST"
        fi

        # Write entry (no trailing newline for comma handling)
        printf '    "%s": {\n' "$filename" >> "$MANIFEST"
        printf '      "component": "%s",\n' "$component" >> "$MANIFEST"
        printf '      "os": "%s",\n' "$os" >> "$MANIFEST"
        printf '      "arch": "%s",\n' "$arch" >> "$MANIFEST"
        printf '      "size": %s,\n' "$size" >> "$MANIFEST"
        printf '      "sha256": "%s"\n' "$checksum" >> "$MANIFEST"
        printf '    }' >> "$MANIFEST"
    fi
done

# Close JSON
cat >> "$MANIFEST" << EOF

  }
}
EOF

echo -e "${GREEN}Generated $MANIFEST${NC}"

# Pretty print summary
echo ""
echo "Manifest Summary:"
echo "  Version:    $VERSION"
echo "  Commit:     $COMMIT"
echo "  Build Time: $BUILD_TIME"
echo "  Binaries:   $(ls -1 "$DIST_DIR"/meshx-* 2>/dev/null | wc -l | tr -d ' ')"
