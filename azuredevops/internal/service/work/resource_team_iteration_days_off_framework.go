package work

import (
	"context"
	"fmt"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// teamIterationDaysOffPriorKey is the private-state key that holds the days off the
// iteration had when the resource adopted it.
const teamIterationDaysOffPriorKey = "prior_days_off"

// Compile-time interface checks.
var (
	_ resource.Resource                   = (*TeamIterationDaysOffResource)(nil)
	_ resource.ResourceWithConfigure      = (*TeamIterationDaysOffResource)(nil)
	_ resource.ResourceWithImportState    = (*TeamIterationDaysOffResource)(nil)
	_ resource.ResourceWithValidateConfig = (*TeamIterationDaysOffResource)(nil)
)

// TeamIterationDaysOffResource is the terraform-plugin-framework implementation of
// betterado_team_iteration_days_off: the days the whole team is off in one iteration.
type TeamIterationDaysOffResource struct {
	client *client.AggregatedClient
	settle boardChartSettleConfig
}

// NewTeamIterationDaysOffResource returns a new resource.Resource for betterado_team_iteration_days_off.
func NewTeamIterationDaysOffResource() resource.Resource {
	return &TeamIterationDaysOffResource{settle: boardChartDefaultSettle}
}

func (r *TeamIterationDaysOffResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_team_iteration_days_off"
}

func (r *TeamIterationDaysOffResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	uuidValidator := validate.UUIDStringCanonical()
	resp.Schema = schema.Schema{
		Description: "Adopts the days the whole team is off in one of its iterations when it is created, recording " +
			"the list the iteration has, and puts the recorded list back when it is destroyed; a resource that was " +
			"imported has no record, so destroying it leaves the days off as they are. The resource owns the " +
			"complete list while it exists: the ranges named here replace the ones the iteration has. The " +
			"iteration must already be one of the team's iterations.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The resource id, `<project_id>/<team_id>/<iteration_id>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the project that owns the team.",
				Validators:    []validator.String{uuidValidator},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"team_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the team.",
				Validators:    []validator.String{uuidValidator},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"iteration_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the iteration (the classification node identifier, for example the `id` of the `betterado_iteration` data source).",
				Validators:    []validator.String{uuidValidator},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"days_off": schema.SetNestedAttribute{
				Required:    true,
				Description: "The ranges of days off. An empty set means the team has no days off in the iteration.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"start": schema.StringAttribute{
							Required:    true,
							Description: "The start of the range, as an RFC 3339 timestamp in UTC such as `2026-12-24T00:00:00Z`.",
							Validators:  []validator.String{boardChartTimestampValidator{}},
						},
						"end": schema.StringAttribute{
							Required:    true,
							Description: "The end of the range, as an RFC 3339 timestamp in UTC. It must not be before `start`.",
							Validators:  []validator.String{boardChartTimestampValidator{}},
						},
					},
				},
			},
		},
	}
}

// ValidateConfig rejects a range that ends before it starts, which the service refuses at apply.
func (r *TeamIterationDaysOffResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var set types.Set
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("days_off"), &set)...)
	if resp.Diagnostics.HasError() || set.IsNull() || set.IsUnknown() {
		return
	}
	var models []teamIterationDaysOffRangeModel
	resp.Diagnostics.Append(set.ElementsAs(ctx, &models, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	for _, m := range models {
		if m.Start.IsUnknown() || m.End.IsUnknown() || m.Start.IsNull() || m.End.IsNull() {
			continue
		}
		start, startErr := boardChartUTCTimestamp(m.Start.ValueString())
		end, endErr := boardChartUTCTimestamp(m.End.ValueString())
		if startErr != nil || endErr != nil {
			continue // the attribute validators report the malformed value
		}
		if end.Before(start) {
			resp.Diagnostics.AddAttributeError(path.Root("days_off"), "Invalid days_off",
				fmt.Sprintf("a range ends (%s) before it starts (%s)", m.End.ValueString(), m.Start.ValueString()))
		}
	}
}

func (r *TeamIterationDaysOffResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *TeamIterationDaysOffResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan teamIterationDaysOffModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// An iteration has a list of days off before Terraform manages it: record it so
	// that destroying the resource puts it back.
	current, err := r.getDaysOff(ctx, plan)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Iteration not found", fmt.Sprintf("iteration %s of team %s in project %s does not exist",
				plan.IterationID.ValueString(), plan.TeamID.ValueString(), plan.ProjectID.ValueString()))
			return
		}
		resp.Diagnostics.AddError("Reading the days off", err.Error())
		return
	}
	prior, err := teamIterationDaysOffFromAPI(current)
	if err != nil {
		resp.Diagnostics.AddError("Reading the days off", err.Error())
		return
	}
	resp.Diagnostics.Append(adoption.Record(ctx, resp.Private, teamIterationDaysOffPriorKey, prior)...)
	if resp.Diagnostics.HasError() {
		return
	}

	state, diags := r.apply(ctx, plan, "Setting the days off", func(accepted teamIterationDaysOffModel) {
		resp.Diagnostics.Append(adoption.Keep(ctx, &resp.State, &accepted)...)
	})
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *TeamIterationDaysOffResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior teamIterationDaysOffModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.getDaysOff(ctx, prior)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			log.Printf("[DEBUG] betterado_team_iteration_days_off: %s no longer exists, removing from state", prior.ID.ValueString())
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Reading the days off", err.Error())
		return
	}
	ranges, err := teamIterationDaysOffFromAPI(got)
	if err != nil {
		resp.Diagnostics.AddError("Reading the days off", err.Error())
		return
	}
	set, diags := teamIterationDaysOffToSet(ranges)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	prior.DaysOff = set
	resp.Diagnostics.Append(resp.State.Set(ctx, &prior)...)
}

func (r *TeamIterationDaysOffResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan teamIterationDaysOffModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, diags := r.apply(ctx, plan, "Updating the days off", nil)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Delete puts the list of days off the iteration had when the resource adopted it
// back and reads it back. A resource without that record (an imported one) leaves
// the days off as they are.
func (r *TeamIterationDaysOffResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state teamIterationDaysOffModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(adoption.Restore(ctx, req.Private, adoption.Plan[[]teamIterationDaysOffRange]{
		What: fmt.Sprintf("days off of iteration %s of team %s", state.IterationID.ValueString(), state.TeamID.ValueString()),
		Key:  teamIterationDaysOffPriorKey,
		Put: func(ctx context.Context, want []teamIterationDaysOffRange) error {
			_, err := r.patchDaysOff(ctx, state, want)
			return err
		},
		Get: func(ctx context.Context) ([]teamIterationDaysOffRange, error) {
			got, err := r.getDaysOff(ctx, state)
			if err != nil {
				return nil, err
			}
			return teamIterationDaysOffFromAPI(got)
		},
		Matches:  teamIterationDaysOffEqual,
		Gone:     utils.ResponseWasNotFound,
		Timeout:  r.settle.timeout,
		Interval: r.settle.interval,
	})...)
}

// ImportState adopts the days off of an iteration, by "<project_id>/<team_id>/<iteration_id>".
func (r *TeamIterationDaysOffResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, teamID, iterationID, err := teamIterationDaysOffParseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), teamIterationDaysOffResourceID(projectID, teamID, iterationID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_id"), teamID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("iteration_id"), iterationID)...)
}

// apply writes the planned list and returns the state it produces. accepted, when set, is called
// with the plan as soon as the service has accepted the write, before the reads that can still fail.
// The service is eventually
// consistent after a write, so the days off are read until they show the list (within the settle
// bound) before the state is built, and the reads that follow agree with it.
func (r *TeamIterationDaysOffResource) apply(ctx context.Context, plan teamIterationDaysOffModel, action string, accepted func(teamIterationDaysOffModel)) (teamIterationDaysOffModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	want, wantDiags := teamIterationDaysOffFromSet(ctx, plan.DaysOff)
	diags.Append(wantDiags...)
	if diags.HasError() {
		return teamIterationDaysOffModel{}, diags
	}
	written, err := r.patchDaysOff(ctx, plan, want)
	if err != nil {
		diags.AddError(action, err.Error())
		return teamIterationDaysOffModel{}, diags
	}
	if accepted != nil {
		kept := plan
		kept.ID = types.StringValue(teamIterationDaysOffResourceID(plan.ProjectID.ValueString(), plan.TeamID.ValueString(), plan.IterationID.ValueString()))
		accepted(kept)
	}
	got, _ := teamIterationDaysOffIfReadable(written)
	pollErr := retry.Until(ctx, r.settle.options("the days off to show the new list"), func(ctx context.Context) (bool, error) {
		seenResp, getErr := r.getDaysOff(ctx, plan)
		if getErr != nil {
			return false, getErr
		}
		seen, readable := teamIterationDaysOffIfReadable(seenResp)
		if !readable {
			return false, nil
		}
		got = seen
		return teamIterationDaysOffEqual(seen, want), nil
	})
	if pollErr != nil {
		diags.AddError(action, pollErr.Error())
		return teamIterationDaysOffModel{}, diags
	}
	set, setDiags := teamIterationDaysOffToSet(got)
	diags.Append(setDiags...)
	if diags.HasError() {
		return teamIterationDaysOffModel{}, diags
	}
	plan.ID = types.StringValue(teamIterationDaysOffResourceID(plan.ProjectID.ValueString(), plan.TeamID.ValueString(), plan.IterationID.ValueString()))
	plan.DaysOff = set
	return plan, diags
}

func (r *TeamIterationDaysOffResource) patchDaysOff(ctx context.Context, id teamIterationDaysOffModel, ranges []teamIterationDaysOffRange) (*work.TeamSettingsDaysOff, error) {
	iteration, err := teamIterationDaysOffParseIteration(id.IterationID.ValueString())
	if err != nil {
		return nil, err
	}
	return r.client.WorkClient.UpdateTeamDaysOff(ctx, work.UpdateTeamDaysOffArgs{
		DaysOffPatch: teamIterationDaysOffPatch(ranges),
		Project:      converter.String(id.ProjectID.ValueString()),
		Team:         converter.String(id.TeamID.ValueString()),
		IterationId:  &iteration,
	})
}

func (r *TeamIterationDaysOffResource) getDaysOff(ctx context.Context, id teamIterationDaysOffModel) (*work.TeamSettingsDaysOff, error) {
	iteration, err := teamIterationDaysOffParseIteration(id.IterationID.ValueString())
	if err != nil {
		return nil, err
	}
	return r.client.WorkClient.GetTeamDaysOff(ctx, work.GetTeamDaysOffArgs{
		Project:     converter.String(id.ProjectID.ValueString()),
		Team:        converter.String(id.TeamID.ValueString()),
		IterationId: &iteration,
	})
}
