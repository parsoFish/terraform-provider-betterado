# Better ADO — Terraform Provider for Azure DevOps

`betterado` is a Terraform provider for Azure DevOps with first-class support for
**classic release pipelines** (`betterado_release_definition`) and **task groups**
(`betterado_task_group`), backed by the Azure DevOps Release Management REST API
(`vsrm.dev.azure.com`), alongside the full set of core Azure DevOps resources.

Version 3.0.0 serves **296 resources and 520 data sources**, one documented page and one
example each. Upgrading from 2.0.2: read "Upgrading from 2.0.2" in
[`CHANGELOG.md`](./CHANGELOG.md) first.

> betterado began as a fork of the official Microsoft Azure DevOps provider and adds
> the classic release pipeline resources Microsoft never shipped.

* [Terraform Website](https://www.terraform.io)
* [Azure DevOps Website](https://azure.microsoft.com/en-us/services/devops/)
* [Provider Documentation](./docs/) (generated with `make docs`)
* [Usage Examples](./examples/)
* [Releasing](./docs/RELEASING.md)

## Usage Example

```hcl
# Make sure to set the following environment variables:
#   AZDO_PERSONAL_ACCESS_TOKEN
#   AZDO_ORG_SERVICE_URL
terraform {
  required_providers {
    betterado = {
      source  = "parsoFish/betterado"
      version = "~> 3.0"
    }
  }
}

resource "betterado_project" "project" {
  name        = "My Awesome Project"
  description = "All of my awesome things"
}

resource "betterado_release_definition" "release" {
  name       = "My Awesome Release Pipeline"
  project_id = betterado_project.project.id

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"
    }]

    # Azure DevOps requires both approvals on every stage, even automated ones.
    pre_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]
    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]
  }]
}
```

## Contributing

* [Terraform](https://www.terraform.io/downloads.html) 1.0 or later is needed to use the provider (1.8 or later to carry state between types with a `moved` block).
* To work on the provider, read [`CONTRIBUTING.md`](./CONTRIBUTING.md): the Go and Terraform versions
  (`.go-version`, `.terraform-version`), the three test tiers and `make help`, which lists every target.
  `make build` builds into `./bin`.
