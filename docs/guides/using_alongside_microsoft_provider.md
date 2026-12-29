---
page_title: "Guide: Using betterado alongside microsoft/azuredevops - betterado"
description: |-
  How to run betterado next to the Microsoft Azure DevOps provider and use it only for classic release pipelines and task groups.
---

# betterado Provider: Using it alongside microsoft/azuredevops

You do not have to replace the Microsoft provider to use betterado. Both can be declared in one configuration: keep [microsoft/azuredevops](https://registry.terraform.io/providers/microsoft/azuredevops/latest) for what it already manages, and use betterado for the types it does not have:

- release definitions (classic release pipelines): `betterado_release_definition`
- task groups: `betterado_task_group`
- release folders: `betterado_release_folder`
- permissions on them: `betterado_release_definition_permissions`, `betterado_release_folder_permissions` and `betterado_task_group_permissions`

Version 1.16.0 of the Microsoft provider has none of these. The resource names do not clash, because one provider uses the prefix `azuredevops_` and the other `betterado_`.

## Authentication

The two providers take the same provider block arguments and both read `AZDO_ORG_SERVICE_URL` and `AZDO_PERSONAL_ACCESS_TOKEN`, so one pair of variables configures both:

```sh
export AZDO_ORG_SERVICE_URL=https://dev.azure.com/<Your Org Name>
export AZDO_PERSONAL_ACCESS_TOKEN=<Personal Access Token>
```

The `ARM_*` variables for service principals, OIDC and managed identities are shared as well. There is one difference: the Microsoft provider also accepts `AZURE_TENANT_ID` and `AZURE_CLIENT_SECRET`, and betterado does not. Use `ARM_TENANT_ID` and `ARM_CLIENT_SECRET`, which both read.

To give each provider its own credentials, set the arguments in the provider blocks instead. An argument in the block takes precedence over the environment variable:

```hcl
provider "azuredevops" {
  org_service_url       = "https://dev.azure.com/my-org"
  personal_access_token = var.azuredevops_token
}

provider "betterado" {
  org_service_url       = "https://dev.azure.com/my-org"
  personal_access_token = var.betterado_token
}
```

## Example

The project, repository and build definition belong to `microsoft/azuredevops`. The task group, the release folder and its permissions, and the release definition belong to betterado and refer to the first group by ID.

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

# Managed by microsoft/azuredevops.
resource "azuredevops_project" "example" {
  name               = "Example Project"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}

resource "azuredevops_git_repository" "example" {
  project_id = azuredevops_project.example.id
  name       = "example-app"

  initialization {
    init_type = "Clean"
  }
}

resource "azuredevops_build_definition" "example" {
  project_id = azuredevops_project.example.id
  name       = "example-app-build"

  repository {
    repo_type   = "TfsGit"
    repo_id     = azuredevops_git_repository.example.id
    branch_name = azuredevops_git_repository.example.default_branch
    yml_path    = "azure-pipelines.yml"
  }
}

# Managed by betterado.
resource "betterado_task_group" "deploy" {
  project_id    = azuredevops_project.example.id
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

resource "betterado_release_folder" "example" {
  project_id = azuredevops_project.example.id
  path       = "\\Example"
}

resource "betterado_release_definition" "example" {
  project_id = azuredevops_project.example.id
  name       = "example-app-release"
  path       = betterado_release_folder.example.path

  artifact = [{
    alias      = "_build"
    type       = "Build"
    is_primary = true
    definition_reference = {
      definition = azuredevops_build_definition.example.id
      project    = azuredevops_project.example.id
    }
  }]

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"

      workflow_task = [{
        display_name    = "Deploy"
        task_id         = betterado_task_group.deploy.id
        definition_type = "metaTask"
        version_spec    = "1.*"
      }]
    }]

    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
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

# A group read by microsoft/azuredevops, given permissions by betterado.
data "azuredevops_group" "readers" {
  project_id = azuredevops_project.example.id
  name       = "Readers"
}

resource "betterado_release_folder_permissions" "readers" {
  project_id = azuredevops_project.example.id
  path       = betterado_release_folder.example.path
  principal  = data.azuredevops_group.readers.descriptor
  replace    = false

  permissions = {
    ViewReleaseDefinition = "allow"
    ViewReleases          = "allow"
  }
}
```

The deploy phase sets no agent queue. Add `deployment_input` with a `queue_id` to choose one; see the `betterado_release_definition` page.

`replace = false` keeps permissions the group already has on the folder. With the default, `true`, every permission the group holds on that folder that `permissions` does not name is cleared.

## One provider per object

Manage each Azure DevOps object with only one of the two providers. betterado also has its own versions of types such as `azuredevops_project` and `azuredevops_build_definition`. If `azuredevops_project` and `betterado_project` both describe the same project, neither provider knows about the other, each apply can undo what the other set, and destroying either one deletes the project. This applies to permissions too: set one principal's permissions on one object in one place.

If betterado only needs to look at an object the Microsoft provider manages, reference that resource's attributes, as the example does, or read it with a data source.

## `moved` blocks do not work between the two providers

betterado does not take over state from `microsoft/azuredevops` through a `moved` block. Its three resources that accept a move from another type accept only a type that betterado itself removed in 3.0.0. A block such as this one fails at plan time with "Unable to Move Resource State":

```hcl
moved {
  from = azuredevops_project.example
  to   = betterado_project.example
}
```

Nothing needs to move to use betterado for releases and task groups. Existing ones that were made in the portal can be imported. Read [Importing Existing Classic Release Pipelines](./importing_release_pipelines.md) first: in 3.0.0, the first change after an import can blank secret variables.
