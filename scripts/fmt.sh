#!/usr/bin/env bash
# Formatting for hand-written Go and the Terraform blocks inside acceptance tests.
#
#   fmt.sh check [file...]   list files whose format differs and exit 1 (fmt-check)
#   fmt.sh fix   [file...]   rewrite them (fmt)
#
# With no file, every hand-written .go file is covered (not vendor/ or third_party/). With files
# (the pre-commit hook passes the staged ones), only those, so it takes a few seconds. Go files
# are checked with gofmt -s and gofumpt; terrafmt covers the *_test.go files under azuredevops/.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
export PATH="$ROOT/bin:$PATH"
cd "$ROOT"

mode="${1:-}"
[[ $mode == check || $mode == fix ]] || { echo "usage: fmt.sh check|fix [file...]" >&2; exit 2; }
shift

for tool in gofmt gofumpt terrafmt; do
  command -v "$tool" >/dev/null 2>&1 || { echo "fmt: $tool is not on PATH: run 'make tools'" >&2; exit 2; }
done

go_files=()
if (($# > 0)); then
  for f in "$@"; do
    f="${f#./}"
    [[ $f == *.go && -f $f ]] || continue
    case "$f" in vendor/* | third_party/* | bin/*) continue ;; esac
    go_files+=("$f")
  done
else
  while IFS= read -r f; do go_files+=("$f"); done < <(
    find . -name '*.go' -not -path './vendor/*' -not -path './third_party/*' -not -path './.git/*' -not -path './bin/*' | sed 's#^\./##' | sort
  )
fi

tf_files=()
for f in "${go_files[@]}"; do
  [[ $f == azuredevops/*_test.go ]] && tf_files+=("$f")
done

if [[ $mode == fix ]]; then
  ((${#go_files[@]} == 0)) || { gofmt -s -w "${go_files[@]}"; gofumpt -w "${go_files[@]}"; }
  ((${#tf_files[@]} == 0)) || printf '%s\0' "${tf_files[@]}" | xargs -0 -n 40 -P "$(nproc 2>/dev/null || echo 4)" terrafmt fmt -f
  echo "fmt: formatted ${#go_files[@]} Go files"
  exit 0
fi

bad=0
if ((${#go_files[@]} > 0)); then
  listed="$( (gofmt -s -l "${go_files[@]}"; gofumpt -l "${go_files[@]}") | sort -u)"
  if [[ -n $listed ]]; then
    echo "fmt-check: gofmt -s / gofumpt would change:" >&2
    printf '  %s\n' "$listed" >&2
    bad=1
  fi
fi
if ((${#tf_files[@]} > 0)); then
  # shellcheck disable=SC2016 # $1 belongs to the inner sh
  failed="$(printf '%s\0' "${tf_files[@]}" | xargs -0 -n 1 -P "$(nproc 2>/dev/null || echo 4)" sh -c 'terrafmt diff -c -q -f "$1" >/dev/null 2>&1 || echo "$1"' _ | sort)"
  if [[ -n $failed ]]; then
    echo "fmt-check: terrafmt would change the Terraform blocks in:" >&2
    printf '  %s\n' "$failed" >&2
    bad=1
  fi
fi
if ((bad)); then
  echo "fmt-check: run 'make fmt' to fix" >&2
  exit 1
fi
echo "fmt-check: ${#go_files[@]} Go files formatted"
