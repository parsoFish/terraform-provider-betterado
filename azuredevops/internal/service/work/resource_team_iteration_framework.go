package work

import (
	"context"
	"fmt"
	"log"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*TeamIterationResource)(nil)
	_ resource.ResourceWithConfigure   = (*TeamIterationResource)(nil)
	_ resource.ResourceWithImportState = (*TeamIterationResource)(nil)
)

// TeamIterationResource is the terraform-plugin-framework implementation of
// betterado_team_iteration: one iteration subscribed by one team.
type TeamIterationResource struct {
	client *client.AggregatedClient
	settle teamIterationSettleConfig
}

// NewTeamIterationResource returns a new resource.Resource for betterado_team_iteration.
func NewTeamIterationResource() resource.Resource {
	return &TeamIterationResource{settle: teamIterationDefaultSettle}
}

func (r *TeamIterationResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_team_iteration"
}

func (r *TeamIterationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	uuidValidator := stringvalidator.RegexMatches(teamIterationUUIDPattern, "must be a valid UUID")
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "Adds an iteration to the iterations of a team, so the team plans its sprint in it. The iteration " +
			"itself is a classification node of the project (see `betterado_iteration`); removing this resource takes it " +
			"off the team and leaves the node. The service has nothing to change on a team iteration, so every " +
			"argument forces a new resource. The team needs a backlog iteration first, and the iteration must lie under it: " +
			"a team that was just created has none, and the service refuses with TF400497 until one is set " +
			"(`backlog_iteration_id` of `betterado_team_settings`).",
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
				PlanModifiers: replace,
			},
			"team_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the team.",
				Validators:    []validator.String{uuidValidator},
				PlanModifiers: replace,
			},
			"iteration_id": schema.StringAttribute{
				Required: true,
				Description: "The UUID of the iteration to add: the classification node identifier, for example the " +
					"`id` of `betterado_iteration` or of the `betterado_iteration` data source.",
				Validators:    []validator.String{uuidValidator},
				PlanModifiers: replace,
			},
			"name": schema.StringAttribute{
				Computed:      true,
				Description:   "The name of the iteration.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"path": schema.StringAttribute{
				Computed:      true,
				Description:   "The path of the iteration, for example `Fabrikam\\Sprint 1`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"start_date": schema.StringAttribute{
				Computed: true,
				Description: "The start of the iteration as an RFC 3339 timestamp in UTC. The team inherits it from the " +
					"iteration node; null when the node has no dates.",
			},
			"finish_date": schema.StringAttribute{
				Computed: true,
				Description: "The end of the iteration as an RFC 3339 timestamp in UTC. The team inherits it from the " +
					"iteration node; null when the node has no dates.",
			},
			"time_frame": schema.StringAttribute{
				Computed: true,
				Description: "Where the iteration lies in time, computed by the service: `past`, `current` or `future`. " +
					"It moves on as the dates pass.",
			},
		},
	}
}

func (r *TeamIterationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *TeamIterationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan teamIterationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, teamID, iterationID := plan.ProjectID.ValueString(), plan.TeamID.ValueString(), plan.IterationID.ValueString()
	iterationUUID, err := teamIterationParseUUID(iterationID)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("iteration_id"), "Invalid iteration_id", err.Error())
		return
	}

	// The write and the wait for the service to show it are one step for the team: the
	// next write for the team starts when this one is visible.
	unlock := teamIterationLockTeam(projectID, teamID)
	defer unlock()

	created, err := r.client.WorkClient.PostTeamIteration(ctx, adowork.PostTeamIterationArgs{
		Project:   converter.String(projectID),
		Team:      converter.String(teamID),
		Iteration: &adowork.TeamSettingsIteration{Id: &iterationUUID},
	})
	if err != nil {
		resp.Diagnostics.AddError("Adding the iteration to the team",
			fmt.Sprintf("iteration %s, team %s, project %s: %s", iterationID, teamID, projectID, err))
		return
	}

	// The state comes from the write's own response. The read that follows only
	// makes sure the service shows the iteration, so the refresh after the apply
	// does not find it missing; it supplies the state when the response is bare.
	settled, err := teamIterationSettleVisible(ctx, r.client, r.settle, projectID, teamID, iterationUUID)
	if err != nil {
		resp.Diagnostics.AddError("Waiting for the team iteration", err.Error())
		return
	}
	source := created
	if source == nil || source.Name == nil || source.Path == nil {
		source = settled
	}
	state, err := teamIterationFlatten(projectID, teamID, iterationID, source)
	if err != nil {
		resp.Diagnostics.AddError("Reading the team iteration", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *TeamIterationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior teamIterationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, teamID, iterationID := prior.ProjectID.ValueString(), prior.TeamID.ValueString(), prior.IterationID.ValueString()
	iterationUUID, err := teamIterationParseUUID(iterationID)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("iteration_id"), "Invalid iteration_id", err.Error())
		return
	}

	got, err := teamIterationGet(ctx, r.client, projectID, teamID, iterationUUID)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			log.Printf("[DEBUG] betterado_team_iteration: iteration %s is no longer on team %s, removing from state", iterationID, teamID)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Reading the team iteration", err.Error())
		return
	}
	state, err := teamIterationFlatten(projectID, teamID, iterationID, got)
	if err != nil {
		resp.Diagnostics.AddError("Reading the team iteration", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is never reached: every configurable argument forces a new resource.
func (r *TeamIterationResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("A team iteration cannot be updated",
		"every argument of betterado_team_iteration forces a new resource; this is a provider defect, please report it")
}

func (r *TeamIterationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state teamIterationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, teamID, iterationID := state.ProjectID.ValueString(), state.TeamID.ValueString(), state.IterationID.ValueString()
	iterationUUID, err := teamIterationParseUUID(iterationID)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("iteration_id"), "Invalid iteration_id", err.Error())
		return
	}

	unlock := teamIterationLockTeam(projectID, teamID)
	defer unlock()

	err = r.client.WorkClient.DeleteTeamIteration(ctx, adowork.DeleteTeamIterationArgs{
		Project: converter.String(projectID),
		Team:    converter.String(teamID),
		Id:      &iterationUUID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Removing the iteration from the team",
			fmt.Sprintf("iteration %s, team %s, project %s: %s", iterationID, teamID, projectID, err))
		return
	}
	if err := teamIterationSettleGone(ctx, r.client, r.settle, projectID, teamID, iterationUUID); err != nil {
		resp.Diagnostics.AddError("Waiting for the iteration to leave the team", err.Error())
	}
}

// ImportState adopts a team iteration, by "<project_id>/<team_id>/<iteration_id>".
func (r *TeamIterationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, teamID, iterationID, err := teamIterationParseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), teamIterationResourceID(projectID, teamID, iterationID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_id"), teamID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("iteration_id"), iterationID)...)
}
