package core

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ProjectPropertiesResource)(nil)
	_ resource.ResourceWithConfigure   = (*ProjectPropertiesResource)(nil)
	_ resource.ResourceWithImportState = (*ProjectPropertiesResource)(nil)
)

// ProjectPropertiesResource is the terraform-plugin-framework implementation of
// betterado_project_properties.
type ProjectPropertiesResource struct {
	client *client.AggregatedClient
}

// NewProjectPropertiesResource returns a new resource.Resource.
func NewProjectPropertiesResource() resource.Resource {
	return &ProjectPropertiesResource{}
}

// projectPropertiesModel is the Terraform state model for betterado_project_properties.
type projectPropertiesModel struct {
	ID         types.String `tfsdk:"id"`
	ProjectID  types.String `tfsdk:"project_id"`
	Properties types.Map    `tfsdk:"properties"`
}

func (r *ProjectPropertiesResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_project_properties"
}

func (r *ProjectPropertiesResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages custom key/value properties of an Azure DevOps project. " +
			"Creating the resource adopts the property names it manages: what the project holds for each name is recorded, and destroying the resource puts the recorded values back and removes only the names the project did not hold before. " +
			"An imported resource has no record, so destroying it leaves the properties as they are. " +
			"The recorded prior values are kept in the resource's state (as private data) until it is destroyed. " +
			"The `System.*` properties the service owns and the project tags (see `betterado_project_tags`) are not managed here. " +
			"Importing by project id adopts every other property of the project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The UUID of the project.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"properties": schema.MapAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "Map of property name to value. Properties set on the project outside this map are left alone.",
				Validators: []validator.Map{
					mapvalidator.SizeAtLeast(1),
					mapvalidator.KeysAre(projectPropertyNameValidator{}),
					mapvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
				},
			},
		},
	}
}

func (r *ProjectPropertiesResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	r.client = agg
}

func (r *ProjectPropertiesResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model projectPropertiesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, err := uuid.Parse(model.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("parsing project_id", err.Error())
		return
	}
	want, diags := projectPropertiesFromMap(ctx, model.Properties)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// A project always has a property bag, and a managed name may already be in
	// it: record what it holds for those names before the write.
	current, err := r.readAll(projectID)
	if err != nil {
		resp.Diagnostics.AddError("reading project properties before creating them", err.Error())
		return
	}
	resp.Diagnostics.Append(r.recordNames(ctx, resp.Private, adoption.Bag{}, want, current)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.patch(projectID, projectPropertiesPatch(nil, want)); err != nil {
		resp.Diagnostics.AddError("creating project properties", err.Error())
		return
	}
	// The write is accepted: keep the resource (and its record) tracked even
	// when the settle below fails.
	model.ID = types.StringValue(projectID.String())
	resp.Diagnostics.Append(adoption.Keep(ctx, &resp.State, &model)...)
	if err := r.settle(ctx, projectID, want, nil); err != nil {
		resp.Diagnostics.AddError("reading project properties after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *ProjectPropertiesResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model projectPropertiesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("parsing project id", err.Error())
		return
	}

	current, err := r.readManaged(projectID, model.Properties)
	if err != nil {
		// The project was deleted outside Terraform.
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("reading project properties", err.Error())
		return
	}
	props, diags := types.MapValueFrom(ctx, types.StringType, current)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.Properties = props
	model.ProjectID = types.StringValue(projectID.String())
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *ProjectPropertiesResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan projectPropertiesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	projectID, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("parsing project id", err.Error())
		return
	}
	old, diags := projectPropertiesFromMap(ctx, state.Properties)
	resp.Diagnostics.Append(diags...)
	want, diags := projectPropertiesFromMap(ctx, plan.Properties)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Names the configuration adds now are adopted like the first ones: record
	// what the project holds for them before they are written.
	resp.Diagnostics.Append(r.recordAdded(ctx, resp.Private, projectID, want)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.patch(projectID, projectPropertiesPatch(old, want)); err != nil {
		resp.Diagnostics.AddError("updating project properties", err.Error())
		return
	}
	if err := r.settle(ctx, projectID, want, removedProjectProperties(old, want)); err != nil {
		resp.Diagnostics.AddError("reading project properties after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ProjectPropertiesResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model projectPropertiesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("parsing project id", err.Error())
		return
	}
	managed, diags := projectPropertiesFromMap(ctx, model.Properties)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.restorePrior(ctx, req.Private, projectID, sortedKeys(managed))...)
}

// ImportState adopts every manageable property of the project; the id is the project id.
func (r *ProjectPropertiesResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, err := uuid.Parse(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("invalid import id", fmt.Sprintf("expected the project id (a UUID), got %q", req.ID))
		return
	}
	current, err := r.readManaged(projectID, types.MapNull(types.StringType))
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("importing project properties", fmt.Sprintf("project %s was not found", projectID))
			return
		}
		resp.Diagnostics.AddError("importing project properties", err.Error())
		return
	}
	props, diags := types.MapValueFrom(ctx, types.StringType, current)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &projectPropertiesModel{
		ID:         types.StringValue(projectID.String()),
		ProjectID:  types.StringValue(projectID.String()),
		Properties: props,
	})...)
}

// ── helpers ───────────────────────────────────────────────────────────────────

func projectPropertiesFromMap(ctx context.Context, m types.Map) (map[string]string, diag.Diagnostics) {
	out := map[string]string{}
	if m.IsNull() || m.IsUnknown() {
		return out, nil
	}
	diags := m.ElementsAs(ctx, &out, false)
	return out, diags
}

// projectPropertiesPatch builds the JSON patch that takes the managed
// properties from old to want: an add (which replaces) for every new or
// changed property, a remove for every property dropped. Operations are
// ordered by name so the document is stable.
func projectPropertiesPatch(old, want map[string]string) []webapi.JsonPatchOperation {
	ops := make([]webapi.JsonPatchOperation, 0, len(old)+len(want))
	for _, name := range sortedKeys(old) {
		if _, kept := want[name]; kept {
			continue
		}
		ops = append(ops, webapi.JsonPatchOperation{
			Op:   converter.ToPtr(webapi.OperationValues.Remove),
			Path: converter.String("/" + name),
		})
	}
	for _, name := range sortedKeys(want) {
		if previous, had := old[name]; had && previous == want[name] {
			continue
		}
		ops = append(ops, webapi.JsonPatchOperation{
			Op:    converter.ToPtr(webapi.OperationValues.Add),
			Path:  converter.String("/" + name),
			Value: converter.String(want[name]),
		})
	}
	return ops
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// patch sends the operations; an empty document is not sent, the service rejects it.
func (r *ProjectPropertiesResource) patch(projectID uuid.UUID, ops []webapi.JsonPatchOperation) error {
	if len(ops) == 0 {
		return nil
	}
	return r.client.CoreClient.SetProjectProperties(r.client.Ctx, adocore.SetProjectPropertiesArgs{
		PatchDocument: &ops,
		ProjectId:     &projectID,
	})
}

// readManaged returns the project's properties this resource manages. With a
// null state map (an import) that is every manageable property; otherwise it is
// the managed names the service still holds, so a property removed outside
// Terraform is absent and shows as a diff.
func (r *ProjectPropertiesResource) readManaged(projectID uuid.UUID, managed types.Map) (map[string]string, error) {
	props, err := r.client.CoreClient.GetProjectProperties(r.client.Ctx, adocore.GetProjectPropertiesArgs{ProjectId: &projectID})
	if err != nil {
		return nil, err
	}
	return projectPropertiesSelect(projectPropertiesToMap(props), managed), nil
}

// projectPropertiesSelect narrows all the project's properties to the managed ones.
func projectPropertiesSelect(all map[string]string, managed types.Map) map[string]string {
	out := map[string]string{}
	for name, value := range all {
		if managed.IsNull() || managed.IsUnknown() {
			if projectPropertiesIsManageable(name) {
				out[name] = value
			}
			continue
		}
		if configured, ok := projectPropertiesConfiguredName(managed, name); ok {
			out[configured] = value
		}
	}
	return out
}

// projectPropertiesConfiguredName returns the spelling in managed of the name, matched
// case-insensitively: the service keeps the casing it first stored, the state keeps the configured one.
func projectPropertiesConfiguredName(managed types.Map, name string) (string, bool) {
	if _, ok := managed.Elements()[name]; ok {
		return name, true
	}
	for k := range managed.Elements() {
		if strings.EqualFold(k, name) {
			return k, true
		}
	}
	return "", false
}

// defaultProjectPropertiesConverge bounds how long a write waits for reads to show it.
var defaultProjectPropertiesConverge = teamConvergeConfig{
	timeout:     teamConvergeTimeout,
	interval:    teamConvergeInterval,
	stableReads: 2,
}

func (r *ProjectPropertiesResource) settle(ctx context.Context, projectID uuid.UUID, want map[string]string, removed []string) error {
	return waitForProjectProperties(ctx, want, removed, func() (map[string]string, error) {
		props, err := r.client.CoreClient.GetProjectProperties(r.client.Ctx, adocore.GetProjectPropertiesArgs{ProjectId: &projectID})
		if err != nil {
			return nil, err
		}
		return projectPropertiesToMap(props), nil
	}, defaultProjectPropertiesConverge)
}

// waitForProjectProperties reads all the project's properties until stableReads
// reads in a row hold every wanted property with its value, and fails with a
// clear error on timeout or when ctx ends.
func waitForProjectProperties(ctx context.Context, want map[string]string, removed []string, read func() (map[string]string, error), cfg teamConvergeConfig) error {
	deadline := time.Now().Add(cfg.timeout)
	stable := 0
	for {
		got, err := read()
		if err != nil {
			return err
		}
		if projectPropertiesShow(got, want, removed) {
			stable++
		} else {
			stable = 0
		}
		if stable >= cfg.stableReads {
			return nil
		}
		if !time.Now().Add(cfg.interval).Before(deadline) {
			return fmt.Errorf("after waiting %s the service still does not show the written properties; apply again once it has caught up", cfg.timeout)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for the project properties: %w", ctx.Err())
		case <-time.After(cfg.interval):
		}
	}
}

// projectPropertiesShow reports whether got holds every wanted property with
// its value and none of the removed ones.
func projectPropertiesShow(got, want map[string]string, removed []string) bool {
	got = projectPropertiesFold(got)
	for name, value := range want {
		if actual, ok := got[strings.ToLower(name)]; !ok || actual != value {
			return false
		}
	}
	for _, name := range removed {
		if _, still := got[strings.ToLower(name)]; still {
			return false
		}
	}
	return true
}

// removedProjectProperties lists the names in old that want drops.
func removedProjectProperties(old, want map[string]string) []string {
	removed := []string{}
	for _, name := range sortedKeys(old) {
		if _, kept := want[name]; !kept {
			removed = append(removed, name)
		}
	}
	return removed
}

// projectPropertyNameValidator rejects the names the resource must not manage:
// the service's reserved System.* properties and the project tags.
type projectPropertyNameValidator struct{}

func (projectPropertyNameValidator) Description(_ context.Context) string {
	return "a property name that is not reserved: it must not contain `/` or whitespace, nor start with `System.` or `" + projectTagsKeyPrefix + "`"
}

func (v projectPropertyNameValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (projectPropertyNameValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	name := req.ConfigValue.ValueString()
	switch {
	case name == "":
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid property name", "A property name must not be empty.")
	case strings.ContainsAny(name, "/ \t\r\n"):
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid property name", fmt.Sprintf("Property name %q must not contain `/` or whitespace.", name))
	case !projectPropertiesIsManageable(name):
		resp.Diagnostics.AddAttributeError(req.Path, "Reserved property name",
			fmt.Sprintf("Property name %q starts with `%s` (reserved by the service) or `%s` (a project tag, see betterado_project_tags).", name, projectPropertiesSystemPrefix, projectTagsKeyPrefix))
	}
}
