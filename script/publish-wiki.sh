#!/usr/bin/env bash
# Publishes docs/wiki/*.md to the GitHub wiki. docs/wiki is the source of truth;
# pages deleted there are deleted from the wiki. The wiki repository exists only
# after its first page is created in the GitHub web UI.
set -euo pipefail

PROJDIR="$(cd "$(dirname "$0")/.." && pwd)"
WIKI_URL="${WIKI_URL:-https://github.com/bitcanon/natt.wiki.git}"
DRY_RUN=0
[[ "${1:-}" == "--dry-run" ]] && DRY_RUN=1

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

git clone --quiet "$WIKI_URL" "$tmp/wiki" ||
  { echo "Cannot clone ${WIKI_URL}. Create a first wiki page in the GitHub UI." >&2; exit 1; }

find "$tmp/wiki" -maxdepth 1 -name '*.md' -delete
cp "$PROJDIR"/docs/wiki/*.md "$tmp/wiki/"

cd "$tmp/wiki"
git add -A
if git diff --cached --quiet; then
  echo "Wiki is already up to date."
  exit 0
fi
git --no-pager diff --cached --stat
if [[ $DRY_RUN -eq 1 ]]; then
  echo "Dry run: nothing pushed."
  exit 0
fi
git commit --quiet -m "Update wiki from docs/wiki"
git push --quiet
echo "Wiki updated."
