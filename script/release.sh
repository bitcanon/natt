#!/usr/bin/env bash
set -euo pipefail

PROJDIR="$(cd "$(dirname "$0")/.." && pwd)"
cd "$PROJDIR"

RAW_VERSION="$(tr -d '[:space:]' < version)"
if [[ ! "$RAW_VERSION" =~ ^v?[0-9]+\.[0-9]+\.[0-9]+([.-][0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$ ]]; then
  echo "invalid version in version file: ${RAW_VERSION:-<empty>}" >&2
  exit 1
fi

VERSION="${RAW_VERSION#v}"
TAG="v${VERSION}"
MODULE_PATH="$(go list -m)"
BINARY_NAME="${BINARY_NAME:-${MODULE_PATH##*/}}"
OUTPUT_DIR="${OUTPUT_DIR:-${PROJDIR}/dist}"
LD_PKG="${MODULE_PATH}/cmd"
GO_LDFLAGS="-s -w -X ${LD_PKG}.buildVersion=${TAG}"

echo "Release version: ${VERSION} (tag: ${TAG})"
echo "Executable: ${BINARY_NAME}"

echo "Running tests..."
go test ./...

mkdir -p "$OUTPUT_DIR"
FILES=()

for ARCH in amd64 386 arm64; do
  for OS in darwin linux windows freebsd; do
    if [[ "$OS" == "darwin" && "$ARCH" == "386" ]]; then
      continue
    fi

    BIN_NAME="$BINARY_NAME"
    if [[ "$OS" == "windows" ]]; then
      BIN_NAME="${BIN_NAME}.exe"
    fi
    BIN_PATH="${OUTPUT_DIR}/${BIN_NAME}"

    echo "Building ${OS}/${ARCH}..."
    GOOS="$OS" GOARCH="$ARCH" CGO_ENABLED=0 \
      go build -trimpath -ldflags "$GO_LDFLAGS" -o "$BIN_PATH" .

    if [[ "$OS" == "windows" ]]; then
      ARCHIVE="${OUTPUT_DIR}/${BINARY_NAME}-${OS}-${ARCH}-${VERSION}.zip"
      rm -f "$ARCHIVE"
      zip -q -j "$ARCHIVE" "$BIN_PATH"
    else
      ARCHIVE="${OUTPUT_DIR}/${BINARY_NAME}-${OS}-${ARCH}-${VERSION}.tgz"
      tar -czf "$ARCHIVE" -C "$OUTPUT_DIR" "$BIN_NAME"
    fi
    FILES+=("$ARCHIVE")
    rm -f "$BIN_PATH"
  done
done

GITHUB_REPOSITORY="${GITHUB_REPOSITORY:-$(gh repo view --json nameWithOwner --jq .nameWithOwner)}"
echo "Creating Git tag ${TAG}..."
git tag -a "$TAG" -m "Release ${TAG}"
git push --follow-tags

echo "Publishing GitHub release for ${GITHUB_REPOSITORY}..."
gh release create "$TAG" "${FILES[@]}" --repo "$GITHUB_REPOSITORY"

echo "Done. Binaries embed version ${TAG}; archives are in ${OUTPUT_DIR}."
