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
	"github.com/hashicorp/terraform-plugin-framework/types"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// teamFieldValuesPriorKey is the private-state key that holds the area paths the
// team owned when the resource adopted it.
const teamFieldValuesPriorKey = "prior_team_field_values"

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
	uuidValidator := validate.UUIDStringCanonical()
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "Adopts the area paths a team already owns when it is created, recording them, and puts the " +
			"recorded area paths back when it is destroyed; a resource that was imported has no record, so destroying " +
			"it leaves the area paths as they are. The work items under the area paths show on the team's boards and " +
			"backlogs. A team has exactly one set of area paths, so this resource adopts it rather than creating it. " +
			"The service refuses a team that owns no area path: if the team owned none when it was adopted, destroying " +
			"the resource leaves the area paths on the team and says so in a warning. " +
			"Manage the area paths of a team with one resource only.",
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
// reads show the write. accepted, when set, is called with the plan as soon as the
// service has accepted the write, before the reads that can still fail. The state is built from the write's own response; the
// settled read stands in when the response does not carry what was written.
func (r *TeamFieldValuesResource) write(ctx context.Context, plan teamFieldValuesResourceModel, accepted func(teamFieldValuesResourceModel)) (teamFieldValuesResourceModel, error) {
	projectID, teamID := plan.ProjectID.ValueString(), plan.TeamID.ValueString()
	patch, diags := teamFieldValuesExpand(ctx, plan.DefaultValue, plan.Values)
	if diags.HasError() {
		return teamFieldValuesResourceModel{}, fmt.Errorf("reading the plan: %v", diags)
	}
	written, err := teamFieldValuesPatch(ctx, r.client, projectID, teamID, patch)
	if err != nil {
		return teamFieldValuesResourceModel{}, fmt.Errorf("team %s, project %s: %w", teamID, projectID, err)
	}
	if accepted != nil {
		accepted(plan)
	}
	settled, err := teamFieldValuesSettle(ctx, r.client, r.settle, projectID, teamID, patch)
	if err != nil {
		return teamFieldValuesResourceModel{}, err
	}
	source := written
	if !teamFieldValuesMatches(source, patch) {
		source = settled
	}
	state, diags := teamFieldValuesFlattenResource(ctx, projectID, teamID, source)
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
	projectID, teamID := plan.ProjectID.ValueString(), plan.TeamID.ValueString()

	// A team's area paths exist before Terraform manages them: record them so
	// that destroying the resource puts them back.
	prior, err := teamFieldValuesGet(ctx, r.client, projectID, teamID)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Team not found", fmt.Sprintf("team %s in project %s does not exist", teamID, projectID))
			return
		}
		resp.Diagnostics.AddError("Reading the area paths of the team", err.Error())
		return
	}
	resp.Diagnostics.Append(adoption.Record(ctx, resp.Private, teamFieldValuesPriorKey, teamFieldValuesPriorOf(prior))...)
	if resp.Diagnostics.HasError() {
		return
	}

	state, err := r.write(ctx, plan, func(accepted teamFieldValuesResourceModel) {
		accepted.ID = types.StringValue(teamFieldValuesResourceID(projectID, teamID))
		resp.Diagnostics.Append(adoption.Keep(ctx, &resp.State, &accepted)...)
	})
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
	state, diags := teamFieldValuesFlattenResource(ctx, projectID, teamID, got)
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
	state, err := r.write(ctx, plan, nil)
	if err != nil {
		resp.Diagnostics.AddError("Updating the area paths of the team", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Delete puts the area paths the team owned when the resource adopted it back and
// reads them back. A resource without that record (an imported one) leaves them as
// they are. The service refuses a team without area paths, so a team that owned none
// keeps the ones the resource set, and a warning says so.
func (r *TeamFieldValuesResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state teamFieldValuesResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, teamID := state.ProjectID.ValueString(), state.TeamID.ValueString()

	prior, found, diags := adoption.Recorded[adowork.TeamFieldValuesPatch](ctx, req.Private, teamFieldValuesPriorKey)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if found && (prior.Values == nil || len(*prior.Values) == 0) {
		resp.Diagnostics.AddWarning("Area paths left on the team", fmt.Sprintf(
			"team %s owned no area path when the resource adopted it, and the service refuses a team without one, "+
				"so the area paths the resource set stay on the team", teamID,
		))
		return
	}

	resp.Diagnostics.Append(adoption.Restore(ctx, req.Private, adoption.Plan[adowork.TeamFieldValuesPatch]{
		What: fmt.Sprintf("area paths of team %s", teamID),
		Key:  teamFieldValuesPriorKey,
		Put: func(ctx context.Context, want adowork.TeamFieldValuesPatch) error {
			_, err := teamFieldValuesPatch(ctx, r.client, projectID, teamID, &want)
			return err
		},
		Get: func(ctx context.Context) (adowork.TeamFieldValuesPatch, error) {
			got, err := teamFieldValuesGet(ctx, r.client, projectID, teamID)
			if err != nil {
				return adowork.TeamFieldValuesPatch{}, err
			}
			return teamFieldValuesPriorOf(got), nil
		},
		Matches: func(want, got adowork.TeamFieldValuesPatch) bool {
			return teamFieldValuesMatches(&adowork.TeamFieldValues{DefaultValue: got.DefaultValue, Values: got.Values}, &want)
		},
		Gone:     utils.ResponseWasNotFound,
		Timeout:  r.settle.timeout,
		Interval: r.settle.interval,
	})...)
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
