#!/usr/bin/env bash

VERSION_LOCK="${PROJDIR}/.natt-build.lock"

lock_version() {
  if ! mkdir "$VERSION_LOCK"; then
    echo "cannot acquire build lock ${VERSION_LOCK}; another build may be running" >&2
    exit 1
  fi
  trap 'rmdir "$VERSION_LOCK"' EXIT
}

load_version() {
  local metadata
  metadata="$(< "${PROJDIR}/version")"
  if [[ ! "$metadata" =~ ^([0-9]{2}\.(0[1-9]|1[0-2])\.[1-9][0-9]*)[[:space:]]+(0|[1-9][0-9]*)$ ]]; then
    echo "invalid version file: expected YY.MM.release build-number" >&2
    exit 1
  fi
  VERSION="${BASH_REMATCH[1]}"
  BUILD_NUMBER="${BASH_REMATCH[3]}"
  if [[ ${#BUILD_NUMBER} -gt 10 ]] || (( BUILD_NUMBER > 2147483647 )); then
    echo "build number exceeds 2147483647" >&2
    exit 1
  fi
}

increment_build() {
  if (( BUILD_NUMBER >= 2147483647 )); then
    echo "build number exhausted" >&2
    exit 1
  fi
  BUILD_NUMBER=$((BUILD_NUMBER + 1))
  local temporary
  temporary="$(mktemp "${PROJDIR}/.natt-version.XXXXXXXX")"
  if ! printf '%s %s\n' "$VERSION" "$BUILD_NUMBER" > "$temporary" ||
     ! chmod 644 "$temporary" ||
     ! mv -f "$temporary" "${PROJDIR}/version"; then
    rm -f "$temporary"
    echo "failed to update version file" >&2
    exit 1
  fi
}
