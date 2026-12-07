#!/usr/bin/env bash
# Refresh the standing demo's LIVE evidence.
#
# Applies the showcase against real Azure DevOps, then GETs each created resource
# from the live REST API and writes the responses to ./evidence/, each one passed
# through scrub-evidence.py first so no person or organisation detail is written.
# Leave the demo standing for review; destroy only on your go-ahead
# (`terraform destroy`).
#
# Prereqs: AZDO_ORG_SERVICE_URL and AZDO_PERSONAL_ACCESS_TOKEN in the environment, or in a
# secrets.env at the repository root, plus a terraform.tfvars (copy
# terraform.tfvars.example). Run from this directory.
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
REPO="$(cd "$HERE/../.." && pwd)"
SCRUB="$HERE/scrub-evidence.py"
cd "$REPO"

[ -f "$SCRUB" ] || { echo "FATAL: $SCRUB not found" >&2; exit 1; }
command -v python3 >/dev/null || { echo "FATAL: python3 not found" >&2; exit 1; }

# 1. Credentials (the provider and the REST calls below read them from the environment).
#    Values already in the environment win; secrets.env is read only when one is missing.
if [ -z "${AZDO_ORG_SERVICE_URL:-}" ] || [ -z "${AZDO_PERSONAL_ACCESS_TOKEN:-}" ]; then
  [ -f secrets.env ] || { echo "FATAL: credentials are not in the environment and secrets.env is not at the repo root" >&2; exit 1; }
  set -a
  # shellcheck source=/dev/null
  . ./secrets.env
  set +a
fi
: "${AZDO_ORG_SERVICE_URL:?set it in the environment or in secrets.env}"
: "${AZDO_PERSONAL_ACCESS_TOKEN:?set it in the environment or in secrets.env}"
export AZDO_ORG_SERVICE_URL AZDO_PERSONAL_ACCESS_TOKEN

# 2. Build the provider + point Terraform at it via dev_overrides.
echo "==> building provider"
go build -mod=vendor -o /tmp/tf-betterado-devbin/terraform-provider-betterado .
TFRC="$(mktemp)"
trap 'rm -f "$TFRC"' EXIT
cat > "$TFRC" <<EOF
provider_installation {
  dev_overrides { "parsoFish/betterado" = "/tmp/tf-betterado-devbin" }
  direct {}
}
EOF
export TF_CLI_CONFIG_FILE="$TFRC"

cd "$HERE"
mkdir -p evidence

# 3. Apply, then prove idempotency (a clean re-plan = round-trip is honest).
echo "==> terraform apply"
terraform apply -auto-approve
echo "==> idempotency re-plan (must be: No changes)"
plan_rc=0
terraform plan -detailed-exitcode || plan_rc=$?
if [ "$plan_rc" -eq 2 ]; then
  echo "FAIL: perpetual diff — a flatten path does not round-trip" >&2
  exit 1
elif [ "$plan_rc" -ne 0 ]; then
  echo "FAIL: terraform plan exited $plan_rc" >&2
  exit 1
fi

# 4. Capture live REST evidence (the round-trip proof, not a test-name table).
ORG="${AZDO_ORG_SERVICE_URL%/}"
VSRM="${ORG/https:\/\/dev.azure.com/https://vsrm.dev.azure.com}"
PROJECT="$(terraform output -raw release_definition_portal_path | sed -E 's#.*/([^/]+)/_release.*#\1#')"
RDID="$(terraform output -raw release_definition_id)"
TGID="$(terraform output -raw task_group_id)"

# GET <url> <evidence file>: the response goes straight into the scrub and only the
# scrubbed text is written (to a temp file first, then moved into place), so a failed
# call or a failed scrub leaves the previous evidence untouched and stops the script.
# The token is handed to curl on a config pipe, not on its command line.
fetch_scrubbed() {
  local url="$1" out="$2" tmp
  tmp="$(mktemp "${out}.XXXXXX")"
  if curl -sf --config <(printf 'user = ":%s"\n' "$AZDO_PERSONAL_ACCESS_TOKEN") "$url" \
    | python3 -I "$SCRUB" > "$tmp"; then
    mv "$tmp" "$out"
  else
    rm -f "$tmp"
    echo "FAIL: could not fetch and scrub evidence for ${out}" >&2
    return 1
  fi
}

echo "==> GET release definition $RDID (vsrm host)"
fetch_scrubbed "${VSRM}/${PROJECT}/_apis/release/definitions/${RDID}?api-version=7.1" \
  evidence/release-definition.json
echo "==> GET release folders"
fetch_scrubbed "${VSRM}/${PROJECT}/_apis/release/folders?api-version=7.1" \
  evidence/release-folder.json
echo "==> GET task group $TGID (core host)"
fetch_scrubbed "${ORG}/${PROJECT}/_apis/distributedtask/taskgroups/${TGID}?api-version=7.1" \
  evidence/task-group.json

echo
echo "Scrubbed evidence written to demo/standing/evidence/. The resources are left in"
echo "ADO — review them in the portal, then 'terraform destroy' when done."
