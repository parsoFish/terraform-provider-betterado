package work

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ resource.Resource                   = (*TeamFieldValuesResource)(nil)
	_ resource.ResourceWithConfigure      = (*TeamFieldValuesResource)(nil)
	_ resource.ResourceWithImportState    = (*TeamFieldValuesResource)(nil)
	_ resource.ResourceWithValidateConfig = (*TeamFieldValuesResource)(nil)
)

// TeamFieldValuesResource is the terraform-plugin-framework implementation of
// betterado_team_field_values: the area paths one team owns.
type TeamFieldValuesResource struct {
	client *client.AggregatedClient
	settle teamFieldValuesSettleConfig
}

// NewTeamFieldValuesResource returns a new resource.Resource for betterado_team_field_values.
func NewTeamFieldValuesResource() resource.Resource {
	return &TeamFieldValuesResource{settle: teamFieldValuesDefaultSettle}
}

func (r *TeamFieldValuesResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_team_field_values"
}

func (r *TeamFieldValuesResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	uuidValidator := stringvalidator.RegexMatches(teamFieldValuesUUIDPattern, "must be a valid UUID")
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "Manages the area paths a team owns: the work items under them show on the team's boards and " +
			"backlogs. A team has exactly one set of area paths, so this resource adopts it rather than creating it; " +
			"a team created through the API starts with none. Destroying the resource takes every area path off " +
			"the team. Manage the area paths of a team with one resource only.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The resource id, `<project_id>/<team_id>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the project that owns the team.",
				Validators:    []validator.String{uuidValidator},
				PlanModifiers: replace,
			},
			"team_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the team.",
				Validators:    []validator.String{uuidValidator},
				PlanModifiers: replace,
			},
			"default_value": schema.StringAttribute{
				Required: true,
				Description: "The default area path of the team: the one new work items of the team get. It must be " +
					"one of the `value` entries of `values`, for example `Fabrikam\\Web`.",
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"values": schema.SetNestedAttribute{
				Required:    true,
				Description: "The area paths the team owns.",
				Validators:  []validator.Set{setvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"value": schema.StringAttribute{
							Required: true,
							Description: "An area path, starting with the name of the project, for example " +
								"`Fabrikam\\Web`. The area (see `betterado_area`) must exist.",
							Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
						},
						"include_children": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(false),
							Description: "Whether the areas below this area path belong to the team as well. Defaults to `false`.",
						},
					},
				},
			},
			"field_reference_name": schema.StringAttribute{
				Computed: true,
				Description: "The reference name of the work item field the area paths are values of, set by the " +
					"service: `System.AreaPath`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *TeamFieldValuesResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.client = agg
}

// ValidateConfig rejects what the service rejects: a default that is not one of the
// area paths, and an area path listed twice.
func (r *TeamFieldValuesResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var model teamFieldValuesResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if model.Values.IsNull() || model.Values.IsUnknown() {
		return
	}
	elements, diags := teamFieldValuesElements(ctx, model.Values)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}
	known := true
	seen := map[string]bool{}
	for _, element := range elements {
		if element.Value.IsUnknown() {
			known = false
			continue
		}
		key := strings.ToLower(element.Value.ValueString())
		if seen[key] {
			resp.Diagnostics.AddAttributeError(path.Root("values"), "Duplicate area path",
				fmt.Sprintf("the area path %q is listed more than once", element.Value.ValueString()))
		}
		seen[key] = true
	}
	if known && !model.DefaultValue.IsNull() && !model.DefaultValue.IsUnknown() && !seen[strings.ToLower(model.DefaultValue.ValueString())] {
		resp.Diagnostics.AddAttributeError(path.Root("default_value"), "Default is not one of the area paths",
			fmt.Sprintf("default_value %q must be the value of one of the entries of values", model.DefaultValue.ValueString()))
	}
}

// write sends the plan to the service and returns what the service holds once its
// reads show the write. The state is built from the write's own response; the
// settled read stands in when the response does not carry what was written.
func (r *TeamFieldValuesResource) write(ctx context.Context, plan teamFieldValuesResourceModel) (teamFieldValuesResourceModel, error) {
	projectID, teamID := plan.ProjectID.ValueString(), plan.TeamID.ValueString()
	patch, diags := teamFieldValuesExpand(ctx, plan.DefaultValue, plan.Values)
	if diags.HasError() {
		return teamFieldValuesResourceModel{}, fmt.Errorf("reading the plan: %v", diags)
	}
	written, err := teamFieldValuesPatch(ctx, r.client, projectID, teamID, patch)
	if err != nil {
		return teamFieldValuesResourceModel{}, fmt.Errorf("team %s, project %s: %w", teamID, projectID, err)
	}
	settled, err := teamFieldValuesSettle(ctx, r.client, r.settle, projectID, teamID, patch)
	if err != nil {
		return teamFieldValuesResourceModel{}, err
	}
	source := written
	if !teamFieldValuesMatches(source, patch) {
		source = settled
	}
	state, diags := teamFieldValuesFlattenResource(projectID, teamID, source)
	if diags.HasError() {
		return teamFieldValuesResourceModel{}, fmt.Errorf("building the state: %v", diags)
	}
	return state, nil
}

func (r *TeamFieldValuesResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan teamFieldValuesResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, err := r.write(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Setting the area paths of the team", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *TeamFieldValuesResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior teamFieldValuesResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, teamID := prior.ProjectID.ValueString(), prior.TeamID.ValueString()
	got, err := teamFieldValuesGet(ctx, r.client, projectID, teamID)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			log.Printf("[DEBUG] betterado_team_field_values: team %s of project %s no longer exists, removing from state", teamID, projectID)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Reading the area paths of the team", err.Error())
		return
	}
	state, diags := teamFieldValuesFlattenResource(projectID, teamID, got)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *TeamFieldValuesResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan teamFieldValuesResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, err := r.write(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Updating the area paths of the team", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Delete takes every area path off the team. A team that is already gone has
// none, so a 404 is success.
func (r *TeamFieldValuesResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state teamFieldValuesResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, teamID := state.ProjectID.ValueString(), state.TeamID.ValueString()
	patch := teamFieldValuesClearPatch()
	if _, err := teamFieldValuesPatch(ctx, r.client, projectID, teamID, patch); err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Removing the area paths from the team",
			fmt.Sprintf("team %s, project %s: %s", teamID, projectID, err))
		return
	}
	if _, err := teamFieldValuesSettle(ctx, r.client, r.settle, projectID, teamID, patch); err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Waiting for the area paths to leave the team", err.Error())
	}
}

// ImportState adopts the area paths of a team, by "<project_id>/<team_id>".
func (r *TeamFieldValuesResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, teamID, err := teamFieldValuesParseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), teamFieldValuesResourceID(projectID, teamID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_id"), teamID)...)
}
