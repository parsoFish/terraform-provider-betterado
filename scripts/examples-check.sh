#!/usr/bin/env bash
# Provider rule 8: every example validates alone.
#
# Builds the provider from this checkout, points Terraform at it with a
# development override, and runs `terraform validate` on a copy of every folder
# under examples/resources and examples/data-sources. Offline: validate never
# configures the provider, so no credentials are read and no network is used.
# The top-level folders (examples/<name>/, whole configurations) validate the same
# way, with all of their .tf files.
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
  if [ "$kind" = resources ] || [ "$kind" = data-sources ]; then
    if [ ! -f "$ROOT/$rel/$want" ]; then
      echo "FAIL $rel: no $want (the docs generator embeds only that file name)" >"$WORK/results/$name"; return 0
    fi
    for f in "$ROOT/$rel"/*.tf; do
      [ "$(basename "$f")" = "$want" ] || { echo "FAIL $rel: extra $(basename "$f") beside $want; keep one file" >"$WORK/results/$name"; return 0; }
    done
    cp "$ROOT/$rel/$want" "$dir"/
  else
    cp "$ROOT/$rel"/*.tf "$dir"/
  fi
  grep -qs 'required_providers' "$dir"/*.tf || cat >"$dir/zz_required_provider.tf" <<EOT
terraform {
  required_providers {
    betterado = { source = "$PROVIDER_SOURCE" }
  }
}
EOT
  local out first
  out="$( (cd "$dir" && terraform validate -json -no-color 2>&1) || true)"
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
for d in "$ROOT"/examples/*/; do
  case "$(basename "$d")" in resources | data-sources) ;; *) echo "examples/$(basename "$d")" >>"$WORK/folders.txt" ;; esac
done
for kind in resources data-sources; do
  for d in "$ROOT/examples/$kind"/*/; do
    [ -d "$d" ] || continue
    type="$kind/$(basename "$d")"
    echo "examples/$type" >>"$WORK/folders.txt"
  done
done

TOTAL="$(wc -l <"$WORK/folders.txt")"
echo "==> Validating $TOTAL example folders with $JOBS jobs"
# shellcheck disable=SC2016 # $1 belongs to the inner bash
xargs -P "$JOBS" -I{} bash -c 'validate_one "$1"' _ {} <"$WORK/folders.txt"

cat "$WORK"/results/* | { grep '^FAIL ' || true; } | sort >"$WORK/failures.txt"
REPORTED="$(find "$WORK/results" -type f | wc -l)"
if [ "$REPORTED" -ne "$TOTAL" ]; then
  echo "FAIL examples: only $REPORTED of $TOTAL folders reported a result" >>"$WORK/failures.txt"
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
echo "examples-check: $TOTAL folders, $FAILED failures, $(wc -l <"$WORK/served.txt") served types, $(($(date +%s) - START))s"
[ "$FAILED" -eq 0 ]
