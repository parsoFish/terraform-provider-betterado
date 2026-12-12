#!/usr/bin/env bash
# Terraform on PATH must be the version in .terraform-version (tfenv reads the same file), so
# docs generation and the example validation give the same answer here as in CI. A different
# version is a warning on a developer machine and an error in CI (CI is set by GitHub Actions).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
want="$(tr -d '[:space:]' <"$ROOT/.terraform-version")"

command -v terraform >/dev/null 2>&1 || { echo "terraform is not on PATH: install $want (see .terraform-version)" >&2; exit 1; }
have="$(terraform version | sed -n '1s/^Terraform v//p')"
[[ -n $have ]] || { echo "cannot read the version from the output of 'terraform version'" >&2; exit 1; }
if [[ $have != "$want" ]]; then
  echo "terraform is $have but .terraform-version pins $want" >&2
  [[ -z ${CI:-} ]] || exit 1
fi
