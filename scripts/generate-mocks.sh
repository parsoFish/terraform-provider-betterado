#!/usr/bin/env bash
# Regenerates azdosdkmocks/: one gomock mock of the Client interface of every Azure DevOps SDK
# package the provider uses. Uses the mockgen that `make tools` pins into ./bin.
#
#   scripts/generate-mocks.sh
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
export PATH="$ROOT/bin:$PATH"
MOCK_PKG_NAME="azdosdkmocks"
OUTPUT_DIR="$ROOT/$MOCK_PKG_NAME"

info() { echo "[INFO] $*"; }

command -v mockgen >/dev/null 2>&1 || { echo "generate-mocks: mockgen is not on PATH: run 'make tools'" >&2; exit 2; }

# generate_single_mock_client <package> <interface>
generate_single_mock_client() {
  local package="$1" interface="$2" simple prefix mock_name
  simple="${package##*/}"
  prefix="$(tr '[:lower:]' '[:upper:]' <<<"${simple:0:1}")${simple:1}"
  mock_name="Mock${prefix}${interface}"

  info "Generating mock client: $mock_name"
  if mockgen \
    -package "$MOCK_PKG_NAME" \
    -destination "$OUTPUT_DIR/${simple}_sdk_mock.go" \
    -mock_names "$interface=$mock_name" \
    -write_command_comment=false \
    --build_flags=--mod=mod \
    "$package" "$interface"; then
    info "$mock_name generated successfully"
  else
    info "$mock_name not generated. This is expected if the package only contains API models and no API SDKs"
  fi
}

cd "$ROOT"
mkdir -p "$OUTPUT_DIR"
info "Discovering all Azure DevOps Go SDK packages..."
# 'go list all' can exit non-zero before the mocks exist; the packages it lists are still valid.
packages="$( (go list all || true) | grep 'azure-devops-go-api/azuredevops/v7\|terraform-provider-betterado/azdosdk/' || true)"
info "Found $(printf '%s\n' "$packages" | wc -l | tr -d '[:space:]') packages that may need mocking..."
for package in $packages; do
  # every SDK interface is named Client
  generate_single_mock_client "$package" "Client" || true
done
info "Mocks generated successfully"
