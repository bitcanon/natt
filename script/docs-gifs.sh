#!/usr/bin/env bash
# Builds the README/wiki demo GIFs from docs/gifs/*.conf and *.txt using
# bitcanon/autotyper. Every GIF is previewed and checked as a text recording
# first, so broken demos (paging, unknown commands) never reach the slow render.
set -euo pipefail

PROJDIR="$(cd "$(dirname "$0")/.." && pwd)"
GIF_DIR="${PROJDIR}/docs/gifs"
OUT_DIR="${OUT_DIR:-${PROJDIR}/docs/img}"
WORK_DIR="${WORK_DIR:-${PROJDIR}/.docs-build}"
AUTOTYPER_VERSION="${AUTOTYPER_VERSION:-v1.1.0}"
DEMO_PASSWORD="${DEMO_PASSWORD:-demo-only-Password1}"
DEFAULT_FORBID='--More--|unknown command|(\\n|\\r|m)% [a-z]|usage:|panic'

usage() {
  cat <<'EOF'
Usage: script/docs-gifs.sh [--list] [--preview] [--force] [name...]

  (default)  Check each GIF as a fast text recording, then render it if the
             check passes and its inputs changed.
  --list     List the GIFs and what they show.
  --preview  Only run the fast check; print the recorded terminal text.
  --force    Render even when inputs are unchanged.

GIFs are defined by docs/gifs/<name>.conf (settings) and <name>.txt
(commands). Output goes to docs/img/<name>.gif. Set AUTOTYPER to use an
existing autotyper binary and OUT_DIR/WORK_DIR to change locations.
EOF
}

preview=0 force=0 list=0 names=()
for arg in "$@"; do
  case "$arg" in
    --preview) preview=1 ;;
    --force) force=1 ;;
    --list) list=1 ;;
    -h|--help) usage; exit 0 ;;
    -*) echo "Unknown option: $arg" >&2; usage >&2; exit 2 ;;
    *) names+=("$arg") ;;
  esac
done

if [[ ${#names[@]} -eq 0 ]]; then
  for f in "$GIF_DIR"/*.conf; do
    [[ -e "$f" ]] || continue
    names+=("$(basename "$f" .conf)")
  done
fi
[[ ${#names[@]} -gt 0 ]] || { echo "No GIFs defined in ${GIF_DIR}." >&2; exit 1; }

load_conf() {
  TITLE="" EXEC="natt shell" COLS=100 ROWS=36 CHAR_DELAY=45 PRE_DELAY=500
  POST_DELAY=2500 FRAME=macos FORBID="$DEFAULT_FORBID" DESC=""
  [[ -f "$GIF_DIR/$1.conf" && -f "$GIF_DIR/$1.txt" ]] ||
    { echo "Missing $1.conf or $1.txt in ${GIF_DIR}." >&2; exit 1; }
  # The .conf files are trusted, repo-owned shell snippets.
  # shellcheck disable=SC1090
  source "$GIF_DIR/$1.conf"
  TITLE="${TITLE:-${EXEC%% *}}"
}

if [[ $list -eq 1 ]]; then
  for n in "${names[@]}"; do
    load_conf "$n"
    printf '%-12s %s\n' "$n" "$DESC"
  done
  exit 0
fi

mkdir -p "$WORK_DIR/bin" "$OUT_DIR"

if [[ -z "${AUTOTYPER:-}" ]]; then
  AUTOTYPER="$(command -v autotyper || true)"
fi
if [[ -z "$AUTOTYPER" ]]; then
  echo "Installing autotyper ${AUTOTYPER_VERSION}..."
  GOBIN="$WORK_DIR/bin" go install "github.com/bitcanon/autotyper@${AUTOTYPER_VERSION}"
  AUTOTYPER="$WORK_DIR/bin/autotyper"
fi

(cd "$PROJDIR" && go build -trimpath -o "$WORK_DIR/bin/natt" .)
natt_hash="$(sha256sum "$WORK_DIR/bin/natt" | cut -c1-16)"

# A bash session with a short prompt for demos that show the natt command line.
printf '%s\n' "PS1='\$ '" "export PATH=\"$WORK_DIR/bin:\$PATH\"" > "$WORK_DIR/bashrc"

# Seed state: demo data with a changed admin password, rebuilt when natt changes.
seed="$WORK_DIR/seed"
if [[ ! -f "$seed/.hash" || "$(cat "$seed/.hash")" != "$natt_hash" ]]; then
  rm -rf "$seed"
  mkdir -p "$seed"
  (
    export HOME="$seed"
    "$WORK_DIR/bin/natt" generate exampleconfig >/dev/null
    "$WORK_DIR/bin/natt" --yes -c "copy flash:demo.config running-config" >/dev/null
    printf '%s\n' "$DEMO_PASSWORD" | "$WORK_DIR/bin/natt" set-password admin >/dev/null
  )
  echo "$natt_hash" > "$seed/.hash"
fi

# Runs autotyper against a fresh copy of the seed so runs never affect each other.
run_autotyper() {
  local name="$1"; shift
  local run_home="$WORK_DIR/home-$name" exec_cmd="$EXEC"
  rm -rf "$run_home"
  cp -r "$seed" "$run_home"
  [[ "$EXEC" == "bash" ]] && exec_cmd="bash --noprofile --rcfile $WORK_DIR/bashrc"
  HOME="$run_home" PATH="$WORK_DIR/bin:$PATH" "$AUTOTYPER" \
    -i "$GIF_DIR/$name.txt" --exec "$exec_cmd" --title "$TITLE" \
    --cols "$COLS" --rows "$ROWS" --no-cls "$@" >/dev/null 2>&1
  rm -rf "$run_home"
}

failed=0
for name in "${names[@]}"; do
  load_conf "$name"
  gif="$OUT_DIR/$name.gif"
  stamp="$WORK_DIR/$name.stamp"
  input_hash="$(cat "$GIF_DIR/$name.conf" "$GIF_DIR/$name.txt" | sha256sum | cut -c1-16)-$natt_hash-$AUTOTYPER_VERSION-$FRAME"

  cast="$WORK_DIR/$name.cast"
  if ! run_autotyper "$name" --record "$cast" --char-delay 5 --pre-delay 100 --post-delay 1000; then
    echo "FAIL  $name: autotyper failed" >&2; failed=1; continue
  fi
  if grep -Eq -e "$FORBID" "$cast"; then
    echo "FAIL  $name: recording matches '$FORBID':" >&2
    grep -Eo -e ".{0,40}($FORBID).{0,40}" "$cast" | head -5 >&2
    failed=1; continue
  fi
  if [[ $preview -eq 1 ]]; then
    echo "OK    $name (preview only): $cast"
    continue
  fi
  if [[ $force -eq 0 && -f "$gif" && -f "$stamp" && "$(cat "$stamp")" == "$input_hash" ]]; then
    echo "SKIP  $name (unchanged)"
    continue
  fi
  run_autotyper "$name" --gif "$gif" --frame "$FRAME" --char-delay "$CHAR_DELAY" \
    --pre-delay "$PRE_DELAY" --post-delay "$POST_DELAY" ||
    { echo "FAIL  $name: render failed" >&2; failed=1; continue; }
  echo "$input_hash" > "$stamp"
  echo "DONE  $name -> ${gif#"$PROJDIR"/}"
done
exit "$failed"
