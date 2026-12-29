# Better ADO — Terraform Provider for Azure DevOps

`betterado` is a Terraform provider for Azure DevOps with first-class support for
**classic release pipelines** (`betterado_release_definition`) and **task groups**
(`betterado_task_group`), backed by the Azure DevOps Release Management REST API
(`vsrm.dev.azure.com`), alongside the full set of core Azure DevOps resources.

Version 3.0.0 serves **296 resources and 520 data sources**, one documented page and one
example each. Upgrading from 2.0.2: read "Upgrading from 2.0.2" in
[`CHANGELOG.md`](./CHANGELOG.md) first.

> betterado began as a fork of the official Microsoft Azure DevOps provider and adds
> the classic release pipeline resources the Microsoft provider does not have (as of its 1.16.0).

## Use it alongside microsoft/azuredevops

You do not need to replace the Microsoft provider. Keep it for what it already manages and
add betterado only for release definitions, task groups, and release folders and permissions:

```hcl
terraform {
  required_providers {
    azuredevops = {
      source  = "microsoft/azuredevops"
      version = "~> 1.0"
    }
    betterado = {
      source  = "parsoFish/betterado"
      version = "~> 3.0"
    }
  }
}

# Both providers read AZDO_ORG_SERVICE_URL and AZDO_PERSONAL_ACCESS_TOKEN.
provider "azuredevops" {}

provider "betterado" {}

data "azuredevops_project" "example" {
  name = "Example Project"
}

resource "betterado_task_group" "deploy" {
  project_id    = data.azuredevops_project.example.id
  name          = "deploy-example-app"
  friendly_name = "Deploy example app"
  category      = "Deploy"

  version = [{
    major = 1
    minor = 0
    patch = 0
  }]

  task = [{
    display_name = "Run deploy script"
    task_id      = "d9bafed4-0b18-4f58-968d-86655b4d2ce9" # Command line task
    task_version = "2.*"

    inputs = {
      script = "echo Deploying"
    }
  }]
}
```

Manage each object with only one of the two providers. betterado does not take over
`microsoft/azuredevops` state through `moved` blocks.

* [Using betterado alongside microsoft/azuredevops](./docs/guides/using_alongside_microsoft_provider.md):
  a full example, with a build definition feeding a release definition.
* [Importing existing release pipelines](./docs/guides/importing_release_pipelines.md):
  **read this before importing.** In 3.0.0, the first change after an import can blank secret variables.
* Token permissions: see [the scopes the token needs](./docs/guides/importing_release_pipelines.md#token-permissions).

## Links

* [Terraform Website](https://www.terraform.io)
* [Azure DevOps Website](https://azure.microsoft.com/en-us/services/devops/)
* [Provider Documentation](./docs/) (generated with `make docs`)
* [Usage Examples](./examples/)
* [Releasing](./docs/RELEASING.md)

## Usage Example

betterado on its own, managing the project as well:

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

## Known limits

* Importing a release definition and then changing it can lose data in 3.0.0: secret variables are
  sent empty unless you supply their values, and an artifact's default version is dropped. Follow the
  [import guide](./docs/guides/importing_release_pipelines.md).
* About one in five of the items built for 3.0.0 (790 of 3,958) has offline unit tests only and
  has not been run against a live Azure DevOps organisation. [`CHANGELOG.md`](./CHANGELOG.md#not-verified-against-a-live-organisation)
  lists the groups, and the parity records in [`docs/`](./docs/) mark each item.
* The permissions resources default to `replace = true`, which clears every permission the
  principal holds on that object that `permissions` does not name, including ones set in the
  portal. Set `replace = false` to keep them, and read the warnings in the plan. This is a change
  from 2.0.2: see [`CHANGELOG.md`](./CHANGELOG.md#upgrading-from-202).
* Other limits are listed under [Known limits](./CHANGELOG.md#known-limits) in the changelog.

## Status and support

* One person maintains betterado, on a best-effort basis. Only the latest release gets security fixes.
* It is not affiliated with or endorsed by Microsoft.
* Report bugs as [issues on this repository](https://github.com/parsoFish/terraform-provider-betterado/issues),
  not to Microsoft. Report security problems privately, as [`SECURITY.md`](./SECURITY.md) describes.
* For official support for release definitions, watch Microsoft's pull request
  [microsoft/terraform-provider-azuredevops#1590](https://github.com/microsoft/terraform-provider-azuredevops/pull/1590).
* If you can move to YAML pipelines, that is the better choice. betterado is for classic release
  pipelines that have to stay.
* betterado was built with heavy use of Claude, Anthropic's AI model.

## Contributing

* [Terraform](https://www.terraform.io/downloads.html) 1.0 or later is needed to use the provider (1.8 or later to carry state between types with a `moved` block).
* To work on the provider, read [`CONTRIBUTING.md`](./CONTRIBUTING.md): the Go and Terraform versions
  (`.go-version`, `.terraform-version`), the three test tiers and `make help`, which lists every target.
  `make build` builds into `./bin`.
