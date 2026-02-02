#!/bin/bash
# MESHX S3 Uploader
# Uploads binaries to Supabase S3 storage

set -e

# Colors
GREEN='\033[0;32m'
YELLOW='\033[0;33m'
BLUE='\033[0;34m'
RED='\033[0;31m'
NC='\033[0m'

# Default values
DIST_DIR="dist"
TARGET=""
DRY_RUN=false

# Parse arguments
while [[ $# -gt 0 ]]; do
    case $1 in
        --target)
            TARGET="$2"
            shift 2
            ;;
        --dist)
            DIST_DIR="$2"
            shift 2
            ;;
        --dry-run)
            DRY_RUN=true
            shift
            ;;
        -h|--help)
            echo "Usage: $0 --target <dev|latest|vX.Y.Z> [--dist <dir>] [--dry-run]"
            echo ""
            echo "Options:"
            echo "  --target    Upload destination (dev, latest, or version tag)"
            echo "  --dist      Distribution directory (default: dist)"
            echo "  --dry-run   Show what would be uploaded without uploading"
            exit 0
            ;;
        *)
            echo -e "${RED}Unknown option: $1${NC}"
            exit 1
            ;;
    esac
done

if [ -z "$TARGET" ]; then
    echo -e "${RED}Error: --target is required${NC}"
    exit 1
fi

# Load S3 credentials
ENV_FILE=".env.s3"
if [ -f "$ENV_FILE" ]; then
    source "$ENV_FILE"
elif [ -f "../$ENV_FILE" ]; then
    source "../$ENV_FILE"
else
    echo -e "${RED}Error: $ENV_FILE not found${NC}"
    echo "Create .env.s3 from .env.s3.example with your Supabase S3 credentials"
    exit 1
fi

# Validate required env vars
if [ -z "$S3_ENDPOINT" ] || [ -z "$S3_ACCESS_KEY" ] || [ -z "$S3_SECRET_KEY" ] || [ -z "$S3_BUCKET" ]; then
    echo -e "${RED}Error: Missing S3 credentials in $ENV_FILE${NC}"
    echo "Required: S3_ENDPOINT, S3_ACCESS_KEY, S3_SECRET_KEY, S3_BUCKET"
    exit 1
fi

# Check if aws cli is installed
if ! command -v aws >/dev/null 2>&1; then
    echo -e "${RED}Error: AWS CLI not installed${NC}"
    echo "Install with: brew install awscli (macOS) or pip install awscli"
    exit 1
fi

# Check dist directory
if [ ! -d "$DIST_DIR" ]; then
    echo -e "${RED}Error: $DIST_DIR directory not found${NC}"
    exit 1
fi

# Configure AWS CLI for Supabase S3
export AWS_ACCESS_KEY_ID="$S3_ACCESS_KEY"
export AWS_SECRET_ACCESS_KEY="$S3_SECRET_KEY"
export AWS_DEFAULT_REGION="${S3_REGION:-auto}"

echo -e "${BLUE}MESHX S3 Uploader${NC}"
echo "  Target:   $TARGET"
echo "  Bucket:   $S3_BUCKET"
echo "  Endpoint: $S3_ENDPOINT"
echo ""

# Count files
file_count=$(ls -1 "$DIST_DIR"/ 2>/dev/null | wc -l | tr -d ' ')
echo -e "Uploading ${GREEN}$file_count${NC} files to ${BLUE}$S3_BUCKET/binaries/$TARGET/${NC}"
echo ""

# Upload each file
uploaded=0
failed=0

for file in "$DIST_DIR"/*; do
    if [ -f "$file" ]; then
        filename=$(basename "$file")
        s3_path="binaries/$TARGET/$filename"

        # Determine content type
        content_type="application/octet-stream"
        if [[ "$filename" == *.json ]]; then
            content_type="application/json"
        fi

        if [ "$DRY_RUN" = true ]; then
            echo -e "  ${YELLOW}[DRY-RUN]${NC} Would upload: $filename -> s3://$S3_BUCKET/$s3_path"
        else
            echo -n "  Uploading $filename... "

            if aws s3 cp "$file" "s3://$S3_BUCKET/$s3_path" \
                --endpoint-url "$S3_ENDPOINT" \
                --content-type "$content_type" \
                --acl public-read \
                2>/dev/null; then
                echo -e "${GREEN}OK${NC}"
                ((uploaded++))
            else
                echo -e "${RED}FAILED${NC}"
                ((failed++))
            fi
        fi
    fi
done

echo ""
if [ "$DRY_RUN" = true ]; then
    echo -e "${YELLOW}Dry run complete. No files were uploaded.${NC}"
else
    echo -e "${GREEN}Upload complete!${NC}"
    echo "  Uploaded: $uploaded"
    if [ $failed -gt 0 ]; then
        echo -e "  ${RED}Failed: $failed${NC}"
        exit 1
    fi
fi

# Print public URLs
echo ""
echo "Public URLs:"
PUBLIC_URL="${S3_PUBLIC_URL:-$S3_ENDPOINT}"
for file in "$DIST_DIR"/meshx-*; do
    if [ -f "$file" ]; then
        filename=$(basename "$file")
        echo "  $PUBLIC_URL/$S3_BUCKET/binaries/$TARGET/$filename"
    fi
done

echo ""
echo "Manifest URL:"
echo "  $PUBLIC_URL/$S3_BUCKET/binaries/$TARGET/manifest.json"
