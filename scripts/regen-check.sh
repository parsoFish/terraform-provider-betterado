#!/usr/bin/env bash
# Prove that a generator leaves its output as it found it.
#
#   regen-check.sh <label> <path>... -- <command> [arg...]
#
# Takes a checksum of every file under the paths, runs the command, takes them again and fails when a
# file changed, appeared or vanished. The comparison is with the tree as it was before the command, not
# with the git index, so `make check` after `make docs` (or `go mod vendor`) passes before the result is
# staged, exactly as it does on a clean CI checkout of the same commit. Used by docs-check and deps-check.
set -euo pipefail

usage() { echo "usage: regen-check.sh <label> <path>... -- <command> [arg...]" >&2; exit 2; }

(($# >= 4)) || usage
label="$1"
shift
paths=()
while (($# > 0)) && [[ $1 != -- ]]; do
  paths+=("$1")
  shift
done
(($# >= 2)) || usage
shift

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

if command -v sha256sum >/dev/null 2>&1; then hasher=(sha256sum); else hasher=(shasum -a 256); fi

# snapshot: "<checksum>  <file>" per file under the paths, sorted by name. A missing path is empty.
snapshot() {
  local existing=() p
  for p in "${paths[@]}"; do [[ -e $p ]] && existing+=("$p"); done
  ((${#existing[@]} > 0)) || return 0
  find "${existing[@]}" -type f -print0 | LC_ALL=C sort -z | xargs -0 "${hasher[@]}"
}

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
snapshot >"$work/before"
"$@"
snapshot >"$work/after"

if cmp -s "$work/before" "$work/after"; then
  exit 0
fi
echo
echo "$label: the command changed these files (they were out of date; the tree now has the new content, commit it):" >&2
{ diff "$work/before" "$work/after" || true; } | sed -n 's/^[<>] [^ ]*  //p' | LC_ALL=C sort -u | sed 's/^/  /' >&2
exit 1
