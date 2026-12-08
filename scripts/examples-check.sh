#!/usr/bin/env bash
# Provider rule 8: every example validates alone.
#
# Builds the provider from this checkout, points Terraform at it with a
# development override, and runs `terraform validate` on a copy of every folder
# under examples/resources and examples/data-sources. Offline: validate never
# configures the provider, so no credentials are read and no network is used.
#
# Types that are built but not served (azuredevops/internal/provider/held_back.go)
# are skipped. The list is read from that file's own functions at run time, never
# kept a second time here.
#
# Prints one line per failing folder with its first error, then a summary, and
# exits 1 if any folder failed. Needs: go, terraform, jq.
#   EXAMPLES_CHECK_JOBS   parallel validations (default: number of CPUs)
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
JOBS="${EXAMPLES_CHECK_JOBS:-$(nproc 2>/dev/null || echo 4)}"
PROVIDER_SOURCE="parsoFish/betterado"
HELD_BACK_TEST="TestExamplesCheckHeldBackTypeNames"
START="$(date +%s)"

for tool in go terraform jq; do
  command -v "$tool" >/dev/null 2>&1 || { echo "examples-check: '$tool' is required" >&2; exit 2; }
done

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
mkdir -p "$WORK/bin" "$WORK/cases" "$WORK/results"

echo "==> Building the provider"
(cd "$ROOT" && go build -o "$WORK/bin/terraform-provider-betterado" .)

cat >"$WORK/cli.tfrc" <<EOF
provider_installation {
  dev_overrides {
    "$PROVIDER_SOURCE" = "$WORK/bin"
  }
  direct {}
}
EOF

# Ask the provider package which types it holds back. A throwaway test is
# compiled into the package through `go test -overlay`; nothing is written to
# the working tree.
echo "==> Reading the held-back types from azuredevops/internal/provider/held_back.go"
HELD_TEST_FILE="$ROOT/azuredevops/internal/provider/zz_examples_check_held_back_test.go"
cat >"$WORK/held_back_test.go" <<EOF
package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

func $HELD_BACK_TEST(t *testing.T) {
	ctx := context.Background()
	for _, newResource := range heldBackResources() {
		var resp resource.MetadataResponse
		newResource().Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		fmt.Printf("HELD_BACK resources/%s\n", resp.TypeName)
	}
	for _, newDataSource := range heldBackDataSources() {
		var resp datasource.MetadataResponse
		newDataSource().Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		fmt.Printf("HELD_BACK data-sources/%s\n", resp.TypeName)
	}
}
EOF
printf '{"Replace": {"%s": "%s"}}\n' "$HELD_TEST_FILE" "$WORK/held_back_test.go" >"$WORK/overlay.json"
(cd "$ROOT" && go test -count=1 -v -overlay="$WORK/overlay.json" -run "^$HELD_BACK_TEST\$" ./azuredevops/internal/provider/ >"$WORK/held_back.out" 2>&1) \
  || { cat "$WORK/held_back.out" >&2; echo "examples-check: could not read the held-back types" >&2; exit 2; }
sed -n 's/^HELD_BACK //p' "$WORK/held_back.out" | sort -u >"$WORK/held_back.txt"
[ -s "$WORK/held_back.txt" ] || { echo "examples-check: held_back.go yielded no types" >&2; exit 2; }

# validate_one <examples/resources/betterado_x>: writes results/<name> as
# "ok", or "FAIL <dir>: <first error>".
validate_one() {
  local rel="$1" name dir
  name="$(echo "$rel" | tr '/' '_')"
  dir="$WORK/cases/$name"
  mkdir -p "$dir"
  cp "$ROOT/$rel"/*.tf "$dir"/ 2>/dev/null || { echo "FAIL $rel: no .tf file" >"$WORK/results/$name"; return 0; }
  grep -qs 'required_providers' "$dir"/*.tf || cat >"$dir/zz_required_provider.tf" <<EOT
terraform {
  required_providers {
    betterado = { source = "$PROVIDER_SOURCE" }
  }
}
EOT
  local out first
  out="$(cd "$dir" && terraform validate -json -no-color 2>&1 || true)"
  if ! first="$(printf '%s' "$out" | jq -r '
        if .valid then "ok"
        else ([.diagnostics[] | select(.severity == "error")][0]
              | "\(.summary): \((.detail // "") | gsub("\\s+"; " ") | .[0:200])")
        end' 2>/dev/null)"; then
    first="validate output unreadable: $(printf '%s' "$out" | head -c 200 | tr '\n' ' ')"
  fi
  if [ "$first" = "ok" ]; then echo ok >"$WORK/results/$name"; else echo "FAIL $rel: $first" >"$WORK/results/$name"; fi
}
export -f validate_one
export ROOT WORK PROVIDER_SOURCE TF_CLI_CONFIG_FILE="$WORK/cli.tfrc" TF_IN_AUTOMATION=1 CHECKPOINT_DISABLE=1

: >"$WORK/folders.txt"
SKIPPED=0
for kind in resources data-sources; do
  for d in "$ROOT/examples/$kind"/*/; do
    [ -d "$d" ] || continue
    rel="examples/$kind/$(basename "$d")"
    if grep -qxF "$kind/$(basename "$d")" "$WORK/held_back.txt"; then
      SKIPPED=$((SKIPPED + 1))
      continue
    fi
    echo "$rel" >>"$WORK/folders.txt"
  done
done

TOTAL="$(wc -l <"$WORK/folders.txt")"
echo "==> Validating $TOTAL example folders ($SKIPPED held back skipped) with $JOBS jobs"
xargs -P "$JOBS" -I{} bash -c 'validate_one "$1"' _ {} <"$WORK/folders.txt"

cat "$WORK"/results/* | { grep '^FAIL ' || true; } | sort >"$WORK/failures.txt"
FAILED="$(wc -l <"$WORK/failures.txt")"
if [ "$(ls "$WORK/results" | wc -l)" -ne "$TOTAL" ]; then
  echo "examples-check: only $(ls "$WORK/results" | wc -l) of $TOTAL folders reported a result" >&2
  FAILED=$((FAILED + 1))
fi

sed 's/^FAIL /  /' "$WORK/failures.txt"
echo "examples-check: $TOTAL folders, $((TOTAL - FAILED)) valid, $FAILED failed, $SKIPPED held back skipped, $(($(date +%s) - START))s"
[ "$FAILED" -eq 0 ]
