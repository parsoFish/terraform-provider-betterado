---
page_title: "Guide: Importing Existing Classic Release Pipelines - betterado"
description: |-
  How to bring an existing classic release pipeline under Terraform without losing secrets or settings, how to back out, and the token scopes needed.
---

# betterado Provider: Importing Existing Classic Release Pipelines

Importing only reads the pipeline. The risk is the first apply that changes something: the provider then saves the **whole** definition, built from your configuration and state. What that save can lose depends on the version:

| | 3.0.0 | After 3.0.0 |
|---|---|---|
| **Secret variables** without a value in your configuration | Sent as an empty string. The plan says nothing. | Sent without a value. The plan names them. Azure DevOps kept the stored secret in a [live check](#6-add-the-secret-values). |
| **Plain variables** without a value, as in generated configuration | Emptied. | Emptied. The plan names them. |
| **An artifact's default version** | Dropped. The plan says nothing. | Kept, unless the artifact is pointed at another source. |
| **Stage IDs** | Not sent, so stages may be taken for new ones. | Sent, matched by stage name. |

"After 3.0.0" means the first release after 3.0.0. Check that it is in the [changelog](https://github.com/parsoFish/terraform-provider-betterado/blob/main/CHANGELOG.md) under a version number, and set `version` in step 2 to at least that one. With 3.0.0, follow every step below in full.

Try the steps on a copy of a pipeline first. The behaviour of both was read from the provider's code and checked with Terraform 1.16.1 against a local stand-in for the Azure DevOps API. After 3.0.0, an import followed by an update was also checked against a live organisation.

## 1. Before you start

In the portal, write down:

* every variable marked secret, on the pipeline and on each stage;
* the values of the plain variables;
* the default version of each artifact.

For each secret, either have the value to hand, or move it to a variable group and remove it from the pipeline. The pipeline refers to variable groups by ID, so their contents are not part of its definition. If you can do neither, do not let Terraform change that pipeline until the secret has been replaced.

## 2. Find the IDs

```terraform
terraform {
  required_providers {
    betterado = {
      source  = "parsoFish/betterado"
      version = "~> 3.0"
    }
  }
}

provider "betterado" {
  org_service_url = "https://dev.azure.com/my-organization"
}

data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_release_definition" "app" {
  project_id = data.betterado_project.example.id
  name       = "app-release"
}

output "import_id" {
  value = "${data.betterado_project.example.id}/${data.betterado_release_definition.app.id}"
}
```

Set the token in `AZDO_PERSONAL_ACCESS_TOKEN`, then run `terraform init` and `terraform apply`. This only reads. If two folders hold a pipeline of the same name, add `path`.

!> **Use the project's ID, not its name.** 3.0.0 accepts `MyProject/12` and stores the name. If your configuration has the project's ID, the next plan is to destroy the pipeline and create a new one. Later versions store the ID, and do not replace a pipeline because `project_id` is written in the other way.

## 3. Generate the configuration

Add an import block (Terraform 1.5 or later):

```terraform
import {
  to       = betterado_release_definition.app
  provider = betterado
  id       = "00000000-0000-0000-0000-000000000000/12"
}
```

```shell
terraform plan -generate-config-out=generated.tf
```

The file must not exist yet. Once it has been written, **delete the `provider` line from the import block**: Terraform rejects it when the resource block exists. Without that line, the first plan may look for `hashicorp/betterado` and fail.

If the pipeline has a continuous deployment trigger, this command ends with `Invalid Attribute Combination`. The file is still written, and the next step fixes it.

Alternatively, write the resource block yourself and run `terraform import betterado_release_definition.app 00000000-0000-0000-0000-000000000000/12`. The same cautions apply.

## 4. Clean up the generated file

| What you see | What to do |
|---|---|
| `value = null # sensitive` on a plain variable | Put the real value back. Every variable value is marked sensitive, so Terraform leaves them all out. If you skip this, the apply empties the variable. After 3.0.0, the plan warns and names each one. |
| A variable with `is_secret = true` and no `value` | Leave it for now. See [step 6](#6-add-the-secret-values). |
| `trigger_conditions` beside `branch_filters`, `tag_filter`, `use_build_definition_branch` and `create_release_on_build_tagging` in a `cd_artifact_trigger` | Keep `trigger_conditions` and delete the other four. They conflict, and only `trigger_conditions` can differ by branch. |
| Empty lists and maps such as `schedule = []` | Harmless. Leaving a list out keeps what is in state; `[]` says there are none. To remove existing entries later, write `[]` rather than deleting the line. |
| `pre_deploy_approval` and `post_deploy_approval` | Keep both on every stage, even when automated. Azure DevOps rejects a stage without them (`VS402877`). |

Read-only attributes such as `revision` and stage `id` are not generated. Do not add them.

Protect the pipeline from being destroyed, which also blocks a replacement:

```terraform
resource "betterado_release_definition" "app" {
  # ... generated arguments ...

  lifecycle {
    prevent_destroy = true
  }
}
```

## 5. Plan until nothing changes, then import

Run `terraform plan` until it ends with:

```text
Plan: 1 to import, 0 to add, 0 to change, 0 to destroy.
```

Do not apply while it says `1 to change`. An emptied plain variable shows as `value = (sensitive value) -> null`. When the plan is clean, run `terraform apply`. It records the pipeline in state and saves nothing to Azure DevOps.

## 6. Add the secret values

Azure DevOps does not return secret values, so after an import the state holds an empty string for each secret. While your configuration has no value either, the two match and **the plan reports no difference**. The next change to anything else in the pipeline, even its description, saves every such secret too:

* **3.0.0** sends `value = ""`, with nothing in the plan. Assume that this erases the stored secret.
* **Later versions** send no value and warn in the plan, naming each secret. In a live check of one pipeline with one stage, Azure DevOps kept both the pipeline's and the stage's stored secret when only the description changed. Renaming or reordering stages was not part of that check.

What 3.0.0 does has not been tested against the live service. These do not help in any version:

* leaving `value` out, or setting it to `null` or `""`;
* `ignore_changes = [variables]`: what is in state is sent instead;
* deleting the variable from the `variables` map: the save then leaves the variable out, which deletes it.

Before any other change, give every secret its real value, on the pipeline and on each stage:

```terraform
variable "signing_key" {
  type      = string
  sensitive = true
}
```

```terraform
variables = {
  SIGNING_KEY = {
    value     = var.signing_key
    is_secret = true
  }
}
```

With 3.0.0, deal with artifact default versions first (see the next section), because this apply saves the whole definition. The plan should show `+ value = (sensitive value)` for each secret. If one is missing from the plan, or a warning names one, stop. After applying, `terraform plan` should report no changes.

Secret values are stored in plain text in Terraform state, so restrict who can read it.

A pipeline that is **replaced** is a new one, with no stored secret: only the values in your configuration are in it. After 3.0.0, the plan warns about this, but Terraform does not show the warning when you force the replacement with `-replace` or the resource is tainted.

## What the plan does not show

* **Portal edits to variable values.** 3.0.0 keeps the value in state for every variable, so an edit made in the portal does not show and the next save undoes it. Later versions show it for plain variables. No version can show it for a secret: change secrets in Terraform only.
* **Artifact default versions.** These are the `defaultVersionType`, `defaultVersionBranch`, `defaultVersionSpecific` and `defaultVersionTags` keys. 3.0.0 leaves them out of a save with no warning; if you set them in `definition_reference` they are sent, but every later plan shows them being added again. If an artifact is pinned to a version or branch, test on a copy first. Later versions keep what the pipeline has, still without showing it. If you set the keys they are managed, with no repeated difference. If you point the artifact at another project or definition they are dropped, and the apply says so.
* **Some trigger filters.** For a pull request trigger, only the first set of tags is read, and a save applies it to every target branch. For a container image trigger, only the first tag filter is read. If yours have more, a save changes them.
* **Stage IDs.** 3.0.0 does not send them, and whether Azure DevOps then keeps them has not been confirmed. Later versions send each stage's ID, matched by name. A stage counts as renamed, and keeps its ID, when it is the only one with a new name and only one name is gone. If you remove one stage and add another, the new one therefore inherits the ID, secrets and permissions of the old one: do that in two applies. If you rename more than one, they are saved as new stages. On your copy, compare `stages[*].id` before and after the first change, particularly if you set permissions on individual stages.

## Other things to know

* **Edits in the portal while you apply.** If the pipeline changed after Terraform read it, Azure DevOps rejects the save as an old copy. 3.0.0 then fetches the new revision number and saves your configuration once more, overwriting that edit. Later versions stop with an error that names what changed and save nothing: plan again. Either way, agree that nobody edits in the portal, and plan again just before you apply.
* **Tags.** Generated configuration lists the pipeline's tags. While `tags` is set, tags added in the portal are removed on the next apply. If you leave `tags` out, the provider keeps the ones that are there.
* **`rollbackRedeploy` triggers.** Azure DevOps accepts one only on a stage that has already had a successful deployment, and otherwise returns `TF400898`. This matters when you reuse the generated configuration for a new pipeline: add the trigger after the first deployment.

## Backing out

To stop managing the pipeline without deleting it, delete its resource and import blocks and add a `removed` block (Terraform 1.7 or later):

```terraform
removed {
  from = betterado_release_definition.app

  lifecycle {
    destroy = false
  }
}
```

The plan should say that Terraform will discard its tracking information but not delete the object. Alternatively, run `terraform state rm betterado_release_definition.app` and delete both blocks.

Do not just delete the resource block: Terraform would then plan to delete the pipeline. Backing out does not undo changes you have already applied.

## Task groups and release folders

The steps are the same, with these import IDs:

| Resource | Import ID |
|---|---|
| `betterado_release_definition` | `projectID/definitionID` (after 3.0.0, a project name also works) |
| `betterado_task_group` | `projectID/taskGroupID` (a project name also works, and is resolved to its ID) |
| `betterado_release_folder` | `projectID/\Folder\Subfolder` |

```terraform
import {
  to       = betterado_release_folder.payments
  provider = betterado
  id       = "00000000-0000-0000-0000-000000000000/\\Payments"
}
```

Write the folder's `path` with its leading backslash, as `"\\Payments"`. With `"Payments"`, Terraform plans to replace the folder. Deleting a folder in Azure DevOps deletes the pipelines in it, so the provider refuses to destroy one that is not empty unless `force_destroy = true`. Leave that at `false`.

## Token permissions

These scopes come from Microsoft's documentation, matched to the calls in the provider's code. **They have not been tested with a live token.** The names are those in Microsoft's [scope list](https://learn.microsoft.com/en-us/azure/devops/integrate/get-started/authentication/oauth?view=azure-devops); the wording on the token page may differ slightly.

| To do this | Least scope | Source |
|---|---|---|
| Plan or import a pipeline or folder; look up a pipeline | Release (read), `vso.release` | [Get](https://learn.microsoft.com/en-us/rest/api/azure/devops/release/definitions/get?view=azure-devops-rest-7.1), [list folders](https://learn.microsoft.com/en-us/rest/api/azure/devops/release/folders/list?view=azure-devops-rest-7.1) |
| Change a pipeline or folder | Release (read, write, and execute), `vso.release_execute` | [Update](https://learn.microsoft.com/en-us/rest/api/azure/devops/release/definitions/update?view=azure-devops-rest-7.1), [update folder](https://learn.microsoft.com/en-us/rest/api/azure/devops/release/folders/update?view=azure-devops-rest-7.1) |
| Delete a pipeline or folder | Release (read, write, execute, and manage), `vso.release_manage` | [Delete](https://learn.microsoft.com/en-us/rest/api/azure/devops/release/definitions/delete?view=azure-devops-rest-7.1), [delete folder](https://learn.microsoft.com/en-us/rest/api/azure/devops/release/folders/delete?view=azure-devops-rest-7.1) |
| Plan or import a task group | Task groups (read), `vso.taskgroups_read` | [List](https://learn.microsoft.com/en-us/rest/api/azure/devops/distributedtask/taskgroups/list?view=azure-devops-rest-7.1) |
| Create a task group | Task groups (read and create), `vso.taskgroups_write` | [Add](https://learn.microsoft.com/en-us/rest/api/azure/devops/distributedtask/taskgroups/add?view=azure-devops-rest-7.1) |
| Change or delete a task group | Task groups (read, create, and manage), `vso.taskgroups_manage` | [Update](https://learn.microsoft.com/en-us/rest/api/azure/devops/distributedtask/taskgroups/update?view=azure-devops-rest-7.1), [delete](https://learn.microsoft.com/en-us/rest/api/azure/devops/distributedtask/taskgroups/delete?view=azure-devops-rest-7.1) |
| Set permissions (`betterado_release_definition_permissions`, `betterado_release_folder_permissions`, `betterado_task_group_permissions`) | Security (manage), `vso.security_manage`, and Identity (read), `vso.identity` | [Set entries](https://learn.microsoft.com/en-us/rest/api/azure/devops/security/access-control-entries/set-access-control-entries?view=azure-devops-rest-7.1), [read identities](https://learn.microsoft.com/en-us/rest/api/azure/devops/ims/identities/read-identities?view=azure-devops-rest-7.1) |
| Look up a project (`betterado_project`) | Project and team (read), `vso.project` | [Get project](https://learn.microsoft.com/en-us/rest/api/azure/devops/core/projects/get?view=azure-devops-rest-7.1) |
| Look up a group (`betterado_group`) | Graph (read), `vso.graph` | [List groups](https://learn.microsoft.com/en-us/rest/api/azure/devops/graph/groups/list?view=azure-devops-rest-7.1), [descriptors](https://learn.microsoft.com/en-us/rest/api/azure/devops/graph/descriptors/get?view=azure-devops-rest-7.1) |

* The permissions resources also read [access control lists](https://learn.microsoft.com/en-us/rest/api/azure/devops/security/access-control-lists/query?view=azure-devops-rest-7.1) and [security namespaces](https://learn.microsoft.com/en-us/rest/api/azure/devops/security/security-namespaces/query?view=azure-devops-rest-7.1). Those pages name no scope, so check that part with your own token.
* Changing a pipeline's tags uses a separate call for which we found no documented scope.
* A scope only limits a token. The token's owner also needs the matching permissions in Azure DevOps.

A token with only the read scopes is enough to work through steps 2 to 5, and cannot change the pipeline by accident.
