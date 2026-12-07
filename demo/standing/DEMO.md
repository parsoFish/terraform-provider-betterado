# betterado standing showcase

The configuration in this folder was written for provider v0.2.0 and converted to
the 3.0.0 syntax. The snippets below come from it.

## 1. Stages, and the 3.0.0 syntax

A release pipeline is a sequence of stages (the REST API calls them
environments). Up to 0.2.0 `stages` and the other nested collections were
blocks. Since 2.0.0 the provider is built on terraform-plugin-framework and they
are attributes:

```diff
- stages {
+ stages = [{
    name = "Production"
    rank = 2
    ...
- }
+ }]
```

Other renames: `variable { name = "X" … }` is now `variables = { X = { … } }`;
a task's `name` is `display_name` and its `version` is `version_spec`;
`environment_options.auto_link_work_items` is `auto_link_workitems`;
`branch_filter { include = [...] }` is `branch_filters = [...]`.

`release-definition.tf` has two stages, `Staging` then `Production`, chained by
an `environmentState` condition.

## 2. Features exercised

| Feature | Where |
|---|---|
| `container_image_trigger` | `triggers = [{ container_image_trigger = [{ … }] }]` |
| `cd_artifact_trigger` tag filter + `create_release_on_build_tagging` | same block |
| `schedule_trigger` | same block; needs a `ReleaseStarted` condition on the first stage |
| `workflow_task.timeout_in_minutes` + `retry_count_on_task_failure` | Staging "Deploy artifacts" task |
| `pre_deployment_gates` / `post_deployment_gates` | Staging, a Query Work Items gate |
| `deployment_input.parallel_execution` | Staging agent phase |

`environment_trigger`, `source_repo_trigger` and `deployment_input.override_inputs`
are not in the configuration. `TestAccReleaseDefinition_environmentConfig` covers
`environment_trigger`; the note in `release-definition.tf` gives the reason.

```hcl
triggers = [{
  container_image_trigger = [{
    artifact_alias = "_build"
    label          = "latest"
  }]
}]

workflow_task = [{
  display_name                = "Deploy artifacts"
  timeout_in_minutes          = 15
  retry_count_on_task_failure = 2
  # …
}]
```

## 3. The resources

- `betterado_release_definition`: stages, deploy phases (deployment input and
  workflow tasks), approvals, conditions, gates, options, policies, artifacts,
  triggers, variables.
- `betterado_release_folder`: a folder for pipelines.
- `betterado_release_definition_permissions`: all 13 writable ReleaseManagement
  keys, by action name (`ViewReleaseDefinition`, `ManageReleaseSettings`, …).
- `betterado_task_group`: reusable steps with input metadata (`icon_url`,
  `visible_rule`, `properties`, `aliases`).
- `betterado_workitemquery` (in `prereqs.tf`): the query the gates reference.

## 4. Checking it

| Check | How |
|---|---|
| Schema | `terraform validate` against a provider built from the 3.0.0 source, offline |
| Apply and idempotency | `./refresh-evidence.sh` applies, then re-plans and fails on any diff |
| REST evidence | `evidence/*.json`, written by the same script after `scrub-evidence.py` |

Credentials come from `AZDO_ORG_SERVICE_URL` and `AZDO_PERSONAL_ACCESS_TOKEN`
in the environment; see `README.md`.
