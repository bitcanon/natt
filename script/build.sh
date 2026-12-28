#!/usr/bin/env bash
set -euo pipefail

PROJDIR="$(cd "$(dirname "$0")/.." && pwd)"
cd "$PROJDIR"
source "${PROJDIR}/script/version.sh"

lock_version
load_version
MODULE_PATH="$(go list -m)"
BINARY_NAME="${BINARY_NAME:-${MODULE_PATH##*/}}"
OUTPUT_DIR="${OUTPUT_DIR:-${PROJDIR}/dist}"
if [[ "$(go env GOOS)" == "windows" ]]; then
  BINARY_NAME="${BINARY_NAME}.exe"
fi
mkdir -p "$OUTPUT_DIR"
increment_build
echo "Building ${VERSION} (build ${BUILD_NUMBER})..."
go build -trimpath -o "${OUTPUT_DIR}/${BINARY_NAME}" .
echo "Built ${OUTPUT_DIR}/${BINARY_NAME}."
