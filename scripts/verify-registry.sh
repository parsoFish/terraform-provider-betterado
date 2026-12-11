#!/usr/bin/env bash
# Proves a published version reached the Terraform Registry: polls the registry's versions API
# until it lists the version (up to REGISTRY_WAIT_MINUTES, default 30), then runs `terraform init`
# against it in an empty folder, which downloads the archive and checks the signature.
#
#   scripts/verify-registry.sh X.Y.Z
# Environment: REGISTRY_NAMESPACE (default parsoFish), REGISTRY_PROVIDER (default betterado),
# REGISTRY_WAIT_MINUTES, REGISTRY_POLL_SECONDS (default 30). Needs curl, jq and terraform.
set -euo pipefail

version="${1:-}"
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "usage: verify-registry.sh X.Y.Z" >&2; exit 2; }
namespace="${REGISTRY_NAMESPACE:-parsoFish}"
provider="${REGISTRY_PROVIDER:-betterado}"
wait_minutes="${REGISTRY_WAIT_MINUTES:-30}"
poll_seconds="${REGISTRY_POLL_SECONDS:-30}"
for tool in curl jq terraform; do
  command -v "$tool" >/dev/null 2>&1 || { echo "verify-registry: $tool is required" >&2; exit 2; }
done

url="https://registry.terraform.io/v1/providers/$namespace/$provider/versions"
deadline=$((SECONDS + wait_minutes * 60))
while :; do
  if curl -fsS --max-time 30 "$url" 2>/dev/null | jq -e --arg v "$version" '.versions | any(.version == $v)' >/dev/null 2>&1; then
    echo "verify-registry: the registry lists $namespace/$provider $version"
    break
  fi
  if ((SECONDS >= deadline)); then
    echo "verify-registry: $namespace/$provider $version is not in the registry after $wait_minutes minutes: check the registry's webhook for the repository, then re-run this job" >&2
    exit 1
  fi
  echo "verify-registry: $version not listed yet; next look in ${poll_seconds}s"
  sleep "$poll_seconds"
done

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
cat >"$work/main.tf" <<TF
terraform {
  required_providers {
    betterado = {
      source  = "registry.terraform.io/$namespace/$provider"
      version = "= $version"
    }
  }
}
TF
(cd "$work" && TF_IN_AUTOMATION=1 CHECKPOINT_DISABLE=1 terraform init -no-color -input=false)
(cd "$work" && terraform version -no-color) | grep -i "$provider v$version" ||
  { echo "verify-registry: terraform did not install $provider $version" >&2; exit 1; }
echo "verify-registry: terraform init installed $namespace/$provider $version from the registry"
