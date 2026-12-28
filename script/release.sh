#!/usr/bin/env bash
set -euo pipefail

PROJDIR="$(cd "$(dirname "$0")/.." && pwd)"
cd "$PROJDIR"
source "${PROJDIR}/script/version.sh"

lock_version
load_version
require_clean() {
  local status
  status="$(git status --porcelain --untracked-files=normal)"
  if [[ -n "$status" ]]; then
    echo "$1" >&2
    exit 1
  fi
}
require_clean "release requires a clean Git worktree; commit or remove pending changes first"

TAG="v${VERSION}"
if git show-ref --verify --quiet "refs/tags/${TAG}"; then
  echo "release tag ${TAG} already exists" >&2
  exit 1
else
  result=$?
  if (( result != 1 )); then
    echo "failed to check release tag ${TAG}" >&2
    exit "$result"
  fi
fi
MODULE_PATH="$(go list -m)"
BINARY_NAME="${BINARY_NAME:-${MODULE_PATH##*/}}"
OUTPUT_DIR="${OUTPUT_DIR:-${PROJDIR}/dist}"
GO_LDFLAGS="-s -w"
GITHUB_REPOSITORY="${GITHUB_REPOSITORY:-$(gh repo view --json nameWithOwner --jq .nameWithOwner)}"

echo "Release version: ${VERSION} (tag: ${TAG})"
echo "Executable: ${BINARY_NAME}"

echo "Running tests..."
go test ./...

require_clean "worktree changed during tests; release aborted"
increment_build
echo "Committing ${VERSION} (build ${BUILD_NUMBER})..."
git add -- version
git commit -m "Release ${TAG} (build ${BUILD_NUMBER})"
COMMITTED_VERSION="$(git show HEAD:version)"
WORKTREE_VERSION="$(< version)"
if [[ "$COMMITTED_VERSION" != "$VERSION $BUILD_NUMBER" || "$WORKTREE_VERSION" != "$VERSION $BUILD_NUMBER" ]]; then
  echo "release commit or version file does not match the selected build; no tag was created" >&2
  exit 1
fi
require_clean "worktree changed during the release commit; no tag was created"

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

require_clean "worktree changed during the release build; no tag was created"
echo "Creating Git tag ${TAG}..."
git tag -a "$TAG" -m "Release ${TAG}"
git push --follow-tags

echo "Publishing GitHub release for ${GITHUB_REPOSITORY}..."
gh release create "$TAG" "${FILES[@]}" --repo "$GITHUB_REPOSITORY"

echo "Done. Binaries embed ${VERSION} (build ${BUILD_NUMBER}); archives are in ${OUTPUT_DIR}."
