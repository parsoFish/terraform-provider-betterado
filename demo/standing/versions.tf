# Standing demo — provider + version pin.
#
# Published use: Terraform downloads parsoFish/betterado >= 3.0.0 from the
# registry. Local/dev use: a dev_overrides block in a CLI config file points the
# same source at a locally-built binary (see README.md) — skip `terraform init`
# and run `terraform validate` / `plan` / `apply` directly.
terraform {
  required_version = ">= 1.5"
  required_providers {
    betterado = {
      source  = "parsoFish/betterado"
      version = ">= 3.0.0" # the release this configuration's syntax matches
    }
  }
}

# The provider reads AZDO_ORG_SERVICE_URL and AZDO_PERSONAL_ACCESS_TOKEN from
# the environment; neither is set here, so no token sits in a file.
provider "betterado" {}
