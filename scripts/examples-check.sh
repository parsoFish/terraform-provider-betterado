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
# A folder fails on any error or warning (the development-override notice
# aside), and when it lacks the file name the docs generator embeds
# (resource.tf, data-source.tf) or holds any other .tf file. Every served type
# must also have an example folder and a generated page under docs/ with an
# "Example Usage" section.
#
# Prints one line per failure with its first diagnostic, then a summary, and
# exits 1 on any failure. Needs: go, terraform, jq.
#   EXAMPLES_CHECK_JOBS   parallel validations (default: number of CPUs)
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
JOBS="${EXAMPLES_CHECK_JOBS:-$(nproc 2>/dev/null || echo 4)}"
PROVIDER_SOURCE="parsoFish/betterado"
HELD_BACK_TEST="TestExamplesCheckHeldBackTypeNames"
# Types removed in 3.0.0 by another lane; their folder is skipped until that lane
# lands, and this entry is deleted with it.
REMOVED_IN_3_0_0="resources/betterado_extension_install"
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

# expected_file <kind>: the file name tfplugindocs embeds for the kind.
expected_file() { if [ "$1" = resources ]; then echo resource.tf; else echo data-source.tf; fi; }

# validate_one <examples/<kind>/betterado_x>: writes results/<name> as "ok", or
# "FAIL <dir>: <first diagnostic>".
validate_one() {
  local rel="$1" name dir kind want f
  name="$(echo "$rel" | tr '/' '_')"
  kind="$(echo "$rel" | cut -d/ -f2)"
  want="$(expected_file "$kind")"
  dir="$WORK/cases/$name"
  mkdir -p "$dir"
  if [ ! -f "$ROOT/$rel/$want" ]; then
    echo "FAIL $rel: no $want (the docs generator embeds only that file name)" >"$WORK/results/$name"; return 0
  fi
  for f in "$ROOT/$rel"/*.tf; do
    [ "$(basename "$f")" = "$want" ] || { echo "FAIL $rel: extra $(basename "$f") beside $want; keep one file" >"$WORK/results/$name"; return 0; }
  done
  cp "$ROOT/$rel/$want" "$dir"/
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
        [.diagnostics[] | select((.summary | test("development overrides"; "i")) | not)]
        | sort_by(if .severity == "error" then 0 else 1 end)
        | if length == 0 then "ok"
          else .[0] | "\(.severity): \(.summary): \((.detail // "") | gsub("\\s+"; " ") | .[0:200])"
          end' 2>/dev/null)"; then
    first="validate output unreadable: $(printf '%s' "$out" | head -c 200 | tr '\n' ' ')"
  fi
  if [ "$first" = "ok" ]; then echo ok >"$WORK/results/$name"; else echo "FAIL $rel: $first" >"$WORK/results/$name"; fi
}
export -f validate_one expected_file
export ROOT WORK PROVIDER_SOURCE TF_CLI_CONFIG_FILE="$WORK/cli.tfrc" TF_IN_AUTOMATION=1 CHECKPOINT_DISABLE=1

# Served types: what the built provider registers.
mkdir -p "$WORK/schema"
printf 'terraform {\n  required_providers {\n    betterado = { source = "%s" }\n  }\n}\n' "$PROVIDER_SOURCE" >"$WORK/schema/main.tf"
(cd "$WORK/schema" && TF_CLI_CONFIG_FILE="$WORK/cli.tfrc" terraform providers schema -json >schema.json) \
  || { echo "examples-check: could not read the provider schema" >&2; exit 2; }
jq -r '.provider_schemas | to_entries[0].value
       | ((.resource_schemas // {} | keys | map("resources/" + .)[]), (.data_source_schemas // {} | keys | map("data-sources/" + .)[]))' \
  "$WORK/schema/schema.json" | sort >"$WORK/served.txt"
[ -s "$WORK/served.txt" ] || { echo "examples-check: the provider serves no types" >&2; exit 2; }

: >"$WORK/folders.txt"
SKIPPED=0
for kind in resources data-sources; do
  for d in "$ROOT/examples/$kind"/*/; do
    [ -d "$d" ] || continue
    type="$kind/$(basename "$d")"
    if grep -qxF "$type" "$WORK/held_back.txt" || [ "$type" = "$REMOVED_IN_3_0_0" ]; then
      SKIPPED=$((SKIPPED + 1))
      continue
    fi
    echo "examples/$type" >>"$WORK/folders.txt"
  done
done

TOTAL="$(wc -l <"$WORK/folders.txt")"
echo "==> Validating $TOTAL example folders ($SKIPPED skipped) with $JOBS jobs"
xargs -P "$JOBS" -I{} bash -c 'validate_one "$1"' _ {} <"$WORK/folders.txt"

cat "$WORK"/results/* | { grep '^FAIL ' || true; } | sort >"$WORK/failures.txt"
if [ "$(ls "$WORK/results" | wc -l)" -ne "$TOTAL" ]; then
  echo "FAIL examples: only $(ls "$WORK/results" | wc -l) of $TOTAL folders reported a result" >>"$WORK/failures.txt"
fi

# Every served type has an example folder and a docs page that shows an example.
while IFS= read -r type; do
  kind="${type%%/*}"; name="${type#*/}"
  [ -d "$ROOT/examples/$type" ] || echo "FAIL examples/$type: served type without an example folder" >>"$WORK/failures.txt"
  page="docs/$kind/${name#betterado_}.md"
  if [ ! -f "$ROOT/$page" ]; then
    echo "FAIL $page: no generated page for $type (run make docs)" >>"$WORK/failures.txt"
  elif ! grep -q '^## Example Usage' "$ROOT/$page"; then
    echo "FAIL $page: no Example Usage section" >>"$WORK/failures.txt"
  fi
done <"$WORK/served.txt"

sort -o "$WORK/failures.txt" "$WORK/failures.txt"
FAILED="$(wc -l <"$WORK/failures.txt")"
sed 's/^FAIL /  /' "$WORK/failures.txt"
echo "examples-check: $TOTAL folders, $FAILED failures, $SKIPPED skipped (held back or removed), $(wc -l <"$WORK/served.txt") served types, $(($(date +%s) - START))s"
[ "$FAILED" -eq 0 ]
