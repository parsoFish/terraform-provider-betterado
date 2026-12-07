# Standing demo — betterado release pipeline showcase

One Terraform configuration that exercises the release-pipeline surface of
`parsoFish/betterado`: a release definition, a task group, a release folder,
definition permissions, a work-item query the gates need, and read-back data
sources.

History: this demo was written for provider v0.2.0, when nested collections were
HCL blocks. It has been converted to the 3.0.0 syntax: nested collections are
attributes (`stages = [{ … }]`) and variables are a map keyed by name.
`versions.tf` requires `>= 3.0.0`. Unlike the per-initiative demos under
`demo/INIT-*/`, it covers the whole surface.

## What it showcases

| File | Resource | Features exercised |
|---|---|---|
| `release-definition.tf` | `betterado_release_definition` | `stages`; `triggers` with `cd_artifact_trigger` (branch + tag filters, `create_release_on_build_tagging`), `schedule_trigger`, `container_image_trigger`; `workflow_task` `timeout_in_minutes` + `retry_count_on_task_failure`; pre/post `*_deployment_gates`; `deployment_input.parallel_execution`; approvals + `approval_options`, conditions, variables, environment options, execution + retention policy; agent and agentless phases; a task group as a `metaTask` |
| `release-folder.tf` | `betterado_release_folder` | `path`, `description` |
| `permissions.tf` | `betterado_release_definition_permissions` | all 13 writable ReleaseManagement keys |
| `task-group.tf` | `betterado_task_group` | `icon_url`; input metadata `visible_rule`, `properties`, `aliases`, `group_name` |
| `prereqs.tf` | `betterado_workitemquery` | the query the "Query Work Items" gate points at |
| `data-sources.tf` | data sources | read-back of the definition, folder and task group |

Not in the configuration: `environment_trigger`, `source_repo_trigger` and
`deployment_input.override_inputs`. See the note in `release-definition.tf`.

## Run it

The organisation URL and the token are not Terraform variables; export them.
`terraform.tfvars` holds only project-level values.

```bash
export AZDO_ORG_SERVICE_URL=...            # your organisation URL
export AZDO_PERSONAL_ACCESS_TOKEN=...      # Release read/write/manage
cp terraform.tfvars.example terraform.tfvars   # then edit
terraform init
terraform apply
```

## Validate offline

Needs a provider binary built from the source tree and a CLI config that points
Terraform at it; no credentials, no API calls:

```bash
go build -mod=vendor -o /tmp/tf-betterado-devbin/terraform-provider-betterado .  # from repo root
cat > /tmp/dev.tfrc <<'EOT'
provider_installation {
  dev_overrides { "parsoFish/betterado" = "/tmp/tf-betterado-devbin" }
  direct {}
}
EOT
TF_CLI_CONFIG_FILE=/tmp/dev.tfrc terraform validate
```

## Refresh the evidence

`./refresh-evidence.sh` (credentials from the environment, or from the
repository's gitignored `secrets.env`) applies the configuration, asserts a clean re-plan, then GETs each
resource from the REST API into `evidence/`. Every response passes through
`scrub-evidence.py` first (identities, `_links`, service URLs, organisation
names and e-mail addresses are removed or replaced). Its tests:
`python3 -B -I -m unittest discover -p '*_test.py'` in this folder. The script
leaves the resources in place; run `terraform destroy` when done.

The acceptance suite (`azuredevops/internal/acceptancetests/`, `TF_ACC=1`) covers
per-feature apply, read-back, idempotency and destroy.

## Status

- 2026-12-08: applied with a build of the 3.0.0 tree against a test organisation.
  The release definition, its permissions and the folder were updated in place,
  the re-plan showed no changes, and `evidence/` was refreshed.
- State written by provider 0.2.0 cannot be read by 3.0.0 for
  `betterado_release_definition` and `betterado_task_group`: remove those two
  from the state (`terraform state rm`) and import them again
  (`<project id>/<definition id>`, `<project id>/<task group id>`). State written
  by 2.x is read as it is.
