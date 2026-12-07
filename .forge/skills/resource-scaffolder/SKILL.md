# Terraform Resource Scaffolder Skill

## Purpose

Generate boilerplate code for new Terraform resources following the patterns established in the `betterado` provider. This ensures consistency and reduces the manual work of setting up new resources.

## When to Use

- When adding a new Terraform resource to the provider
- When adding a new data source
- When you have a mapped API and need to create the Go implementation

## Workflow

### Step 1: Gather API Information

Before scaffolding, ensure you have:
1. The API reference doc in `docs/api-reference/` for the resource
2. A clear mapping of API fields → Terraform attributes
3. Understanding of which fields are Required, Optional, Computed, RequiresReplace
4. The CRUD endpoints and any special behaviors

### Step 2: Generate the Resource File

The provider is terraform-plugin-framework only; do not scaffold SDK v2 (`*schema.Resource`)
code. Create `azuredevops/internal/service/<area>/resource_<name>_framework.go`
(data sources: `data_<name>_framework.go` or `datasource_<name>_framework.go`). Copy the
shape of `service/release/resource_release_folder_framework.go`:

```go
package <area>

import (
    "context"
    "fmt"

    "github.com/hashicorp/terraform-plugin-framework/resource"
    "github.com/hashicorp/terraform-plugin-framework/resource/schema"
    "github.com/hashicorp/terraform-plugin-framework/types"

    "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
    _ resource.Resource                = &<name>Resource{}
    _ resource.ResourceWithImportState = &<name>Resource{}
)

type <name>Resource struct{ client *client.AggregatedClient }

// New<Name>Resource is the constructor registered in framework_provider.go.
func New<Name>Resource() resource.Resource { return &<name>Resource{} }

type <name>Model struct {
    ID        types.String `tfsdk:"id"`
    ProjectID types.String `tfsdk:"project_id"`
    // ... one field per attribute, tfsdk tag = attribute name
}

func (r *<name>Resource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
    resp.TypeName = req.ProviderTypeName + "_<name>"
}

func (r *<name>Resource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
    resp.Schema = schema.Schema{
        Description: "<Human readable description>",
        Attributes: map[string]schema.Attribute{
            "id":         schema.StringAttribute{Computed: true /* + UseStateForUnknown */},
            "project_id": schema.StringAttribute{Required: true /* + RequiresReplace */},
            // ... add fields from the API mapping
        },
    }
}

func (r *<name>Resource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
    if req.ProviderData == nil {
        return
    }
    c, ok := req.ProviderData.(*client.AggregatedClient)
    if !ok {
        resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
        return
    }
    r.client = c
}

// Create/Update: req.Plan.Get(ctx, &model), expand<Name>(model) -> API call via
// r.client.<X>Client, flatten<Name>(apiObj) -> model, resp.State.Set(ctx, &model).
// Read: req.State.Get(ctx, &model); on a 404 call resp.State.RemoveResource(ctx) and return.
// Delete: req.State.Get(ctx, &model), API delete, AddError on failure.
// ImportState: parse req.ID (e.g. "<project_id>/<id>") and set the attributes.
```

### Step 3: Generate Expand/Flatten Helpers

`expand<Name>(ctx, model) (*api.<Name>, diag.Diagnostics)` maps the model to the API struct;
`flatten<Name>(ctx, obj) (<name>Model, diag.Diagnostics)` maps back. Nested layers hold
`types.List` / `types.Object` values: give each layer its own expand/flatten pair and
`attr.Type` map (see `expandArtifactsFramework` / `flattenArtifactsFramework` in
`service/release/resource_release_definition_framework.go`). A resource that grows large
is split into `_schema`, `_model`, `_flatten`, `_expand` files beside the main one.

### Step 4: Register

Add `New<Name>Resource` to `resources()` (data sources: `dataSources()`) in
`azuredevops/internal/provider/framework_provider.go`, and a registration test next to the
`azuredevops/internal/provider/framework_provider_*_test.go` ones. Do not touch
`azuredevops/provider.go` (SDK v2 shell, no resources).

### Step 5: Generate Test File

Unit tests in the service package (`resource_<name>_framework_test.go`), and a live
acceptance test in `azuredevops/internal/acceptancetests/` (see `tf-acceptance-test-author`):
- Basic acceptance test (create + verify)
- Complete acceptance test (all fields)
- Update test (modify + verify)
- Import test (import state)
- Destroy check function

### Step 6: Example and Documentation

Create `examples/resources/betterado_<name>/resource.tf` (and `import.sh`). The registry page
`docs/resources/<name>.md` is generated: run `make docs` (see `tfplugindocs-gen`); do not
hand-write it.

## Nested Block Schema Rules

1. **Single nested object** → `SingleNestedAttribute`
2. **List of nested objects** → `ListNestedAttribute` (release `stages` is one)
3. **Map of simple values** → `MapAttribute` with an element type
4. **Sets (unordered)** → `SetNestedAttribute`
5. Nested blocks (`ListNestedBlock`) exist in older resources (`betterado_build_definition`);
   use them only to extend a resource that already has that block.

## Lessons Learned from Implementation

These patterns were discovered during the `betterado_release_definition` and `betterado_task_group` implementations and should be applied to all new resources.

### API-Computed Field Filtering

When the API returns extra fields in maps that the user didn't configure (e.g., artifact `definition_reference` gets `artifactSourceDefinitionUrl`, `defaultVersionSpecific`), the flatten function must drop them. Otherwise Terraform shows perpetual diff.

```go
// In flattenArtifactsFramework: skip the keys the API adds on its own
for k, v := range *a.DefinitionReference {
    if apiComputedArtifactKeys[k] {
        continue
    }
    defRefVals[k] = types.StringValue(*v.Id)
}
```

### Revision-Aware Update with Retry

Release API (and potentially others) returns HTTP 400 (not 409) for stale revisions. Always implement retry (the release definition update matches `strings.Contains(err.Error(), "old copy")`):

```go
_, err := client.UpdateDefinition(ctx, args)
if err != nil && isStaleRevisionError(err) {
    // Re-read to get current revision, retry once
    current, _ := client.GetDefinition(ctx, getArgs)
    args.ReleaseDefinition.Revision = current.Revision
    _, err = client.UpdateDefinition(ctx, args)
}
```

### Task Group References in Workflow Tasks

When a workflow task references a task group (not a built-in task), set `definition_type = "metaTask"`. The schema should support this:
- `definition_type` (Optional, default `"task"`, options: `"task"`, `"metaTask"`)

### Empty String vs Nil Handling

ADO API returns empty strings where nil might be expected (e.g., `email_recipients: ""`). Flatten functions must handle both nil and empty string to avoid drift. For optional string fields, set the value regardless — Terraform will handle the diff.

### Automated Approval UUID Handling

When `is_automated = true`, the API omits the approver identity. The flatten function reports the null UUID (`00000000-0000-0000-0000-000000000000`) so the config value round-trips without a perpetual diff.

### SDK Type Assertions for DeploymentInput

The Go SDK returns `DeploymentInput` as `interface{}` in deploy phases. Use JSON roundtrip to safely extract typed fields:

```go
inputBytes, _ := json.Marshal(phase.DeploymentInput)
var input release.AgentBasedDeploymentInput
json.Unmarshal(inputBytes, &input)
```

### Resource Package Placement

- Release resources → `azuredevops/internal/service/release/`
- Task agent resources (task groups) → `azuredevops/internal/service/taskagent/`
- Match the SDK client used (ReleaseClient vs TaskAgentClient)
- Register in `azuredevops/internal/provider/framework_provider.go` (`resources()` / `dataSources()`)
