package work

import (
	"context"
	"fmt"
	"log"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// teamSettingsPriorKey is the private state key that holds the settings the team
// had before this resource first managed them, as the PATCH body that restores them.
const teamSettingsPriorKey = "prior_settings"

// Compile-time interface checks.
var (
	_ resource.Resource                = (*TeamSettingsResource)(nil)
	_ resource.ResourceWithConfigure   = (*TeamSettingsResource)(nil)
	_ resource.ResourceWithImportState = (*TeamSettingsResource)(nil)
)

// TeamSettingsResource is the terraform-plugin-framework implementation of
// betterado_team_settings.
type TeamSettingsResource struct {
	client *client.AggregatedClient
	settle teamSettingsSettleConfig
}

// NewTeamSettingsResource returns a new resource.Resource for betterado_team_settings.
func NewTeamSettingsResource() resource.Resource {
	return &TeamSettingsResource{settle: teamSettingsDefaultSettle}
}

func (r *TeamSettingsResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_team_settings"
}

func (r *TeamSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	uuidValidator := validate.UUIDStringCanonical()
	resp.Schema = schema.Schema{
		Description: "Manages the settings of one team: its backlog iteration, default iteration, bugs behaviour, " +
			"working days and backlog levels. Every team has these settings from the day it is created, so creating the " +
			"resource adopts them and sets what the configuration names; an attribute the configuration leaves out keeps " +
			"the value the team has. Destroying the resource puts the settings back to what they were when the " +
			"resource first managed them (a resource that was imported has no such record and leaves the settings as they are; " +
			"a team that never chose a backlog iteration keeps the one the resource set, as the service has no way to unset it).",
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
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"team_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the team.",
				Validators:    []validator.String{uuidValidator},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"backlog_iteration_id": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "The UUID of the root iteration node of the team's backlog (a classification node " +
					"identifier, for example the `id` of the `betterado_iteration` data source).",
				Validators:    []validator.String{uuidValidator},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"backlog_visibilities": schema.MapAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.BoolType,
				Description: "Which backlog levels are visible, keyed by the backlog category reference name " +
					"(`Microsoft.EpicCategory`, `Microsoft.FeatureCategory`, `Microsoft.RequirementCategory`, or the " +
					"category of a custom backlog level). Only the levels named here are managed; the others keep their value.",
				Validators:    []validator.Map{mapvalidator.KeysAre(stringvalidator.LengthAtLeast(1))},
				PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
			},
			"bugs_behavior": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "How bugs appear on the team's backlog: `off`, `asRequirements` or `asTasks`.",
				Validators:    []validator.String{stringvalidator.OneOf(teamSettingsBugsBehaviors...)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"default_iteration_id": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "The UUID of the iteration new work items get by default. Conflicts with " +
					"`default_iteration_macro`. When the macro is set this is the iteration it currently resolves to.",
				Validators: []validator.String{
					uuidValidator,
					stringvalidator.ConflictsWith(path.MatchRoot("default_iteration_macro")),
				},
			},
			"default_iteration_macro": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "The macro that picks the default iteration, for example `@currentIteration`. Conflicts " +
					"with `default_iteration_id`.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.ConflictsWith(path.MatchRoot("default_iteration_id")),
				},
			},
			"working_days": schema.SetAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Description: "The days the team works, from `monday` to `sunday`.",
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(stringvalidator.OneOf(teamSettingsWorkingDays...)),
				},
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			"backlog_iteration_path": schema.StringAttribute{
				Computed:    true,
				Description: "The path of the backlog iteration (empty for the root).",
			},
			"backlog_iteration_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the backlog iteration.",
			},
			"default_iteration_path": schema.StringAttribute{
				Computed:    true,
				Description: "The path of the iteration new work items get by default.",
			},
			"default_iteration_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the iteration new work items get by default.",
			},
		},
	}
}

func (r *TeamSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *TeamSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, cfg teamSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, teamID := plan.ProjectID.ValueString(), plan.TeamID.ValueString()

	prior, err := r.getSettings(ctx, projectID, teamID)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Team not found", fmt.Sprintf("team %s in project %s does not exist", teamID, projectID))
			return
		}
		resp.Diagnostics.AddError("Reading the team settings", err.Error())
		return
	}
	resp.Diagnostics.Append(adoption.Record(ctx, resp.Private, teamSettingsPriorKey, teamSettingsRestorePatch(prior))...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The write is accepted before the settle that can still fail: keep the state (the
	// resource is tainted by the error) so the record of the prior settings is not lost.
	state, diags := r.apply(ctx, projectID, teamID, cfg, plan.BacklogVisibilities, prior, func() {
		kept := plan
		kept.ID = types.StringValue(teamSettingsResourceID(projectID, teamID))
		resp.Diagnostics.Append(adoption.Keep(ctx, &resp.State, &kept)...)
	})
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *TeamSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior teamSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, teamID := prior.ProjectID.ValueString(), prior.TeamID.ValueString()

	got, err := r.getSettings(ctx, projectID, teamID)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			log.Printf("[DEBUG] betterado_team_settings: team %s no longer exists, removing from state", teamID)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Reading the team settings", err.Error())
		return
	}
	state, diags := teamSettingsFlatten(ctx, projectID, teamID, got, teamSettingsManagedKeys(prior.BacklogVisibilities))
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *TeamSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, cfg teamSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, teamID := plan.ProjectID.ValueString(), plan.TeamID.ValueString()

	state, diags := r.apply(ctx, projectID, teamID, cfg, plan.BacklogVisibilities, nil, nil)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Delete puts the settings back to what they were when the resource first managed
// them. The settings of a team cannot be deleted, so a resource without that
// record (an imported one) leaves them as they are.
func (r *TeamSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state teamSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, teamID := state.ProjectID.ValueString(), state.TeamID.ValueString()

	restore, found, diags := adoption.Recorded[work.TeamSettingsPatch](ctx, req.Private, teamSettingsPriorKey)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !found || teamSettingsPatchIsEmpty(&restore) {
		log.Printf("[DEBUG] betterado_team_settings: nothing to restore for team %s, leaving the settings as they are", teamID)
		return
	}
	var lastRead *work.TeamSetting // the settings the last read-back returned, for Matches
	resp.Diagnostics.Append(adoption.Restore(ctx, req.Private, adoption.Plan[work.TeamSettingsPatch]{
		What: fmt.Sprintf("settings of team %s", teamID),
		Key:  teamSettingsPriorKey,
		Put: func(ctx context.Context, want work.TeamSettingsPatch) error {
			_, err := r.client.WorkClient.UpdateTeamSettings(ctx, work.UpdateTeamSettingsArgs{
				Project:           converter.String(projectID),
				Team:              converter.String(teamID),
				TeamSettingsPatch: &want,
			})
			return err
		},
		Get: func(ctx context.Context) (work.TeamSettingsPatch, error) {
			got, err := r.getSettings(ctx, projectID, teamID)
			if err != nil {
				return work.TeamSettingsPatch{}, err
			}
			lastRead = got
			return *teamSettingsRestorePatch(got), nil
		},
		// The read-back is compared on what the record holds: a setting the service
		// cannot be asked to restore (a backlog iteration that was never chosen) is not in it.
		Matches: func(want, _ work.TeamSettingsPatch) bool {
			return teamSettingsDifference(&want, lastRead) == ""
		},
		Gone:     utils.ResponseWasNotFound,
		Timeout:  r.settle.timeout,
		Interval: r.settle.interval,
	})...)
}

// ImportState adopts the settings of a team, by "<project_id>/<team_id>".
func (r *TeamSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, teamID, err := teamSettingsParseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), teamSettingsResourceID(projectID, teamID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_id"), teamID)...)
}

// apply sends what the configuration sets, waits for the service's reads to show
// it, and returns the state built from the settled read. current, when given, is
// the settings the caller has just read and is used as is when there is nothing
// to send. accepted, when set, is called as soon as the service has accepted the write,
// before the reads that can still fail.
func (r *TeamSettingsResource) apply(ctx context.Context, projectID, teamID string, cfg teamSettingsModel, plannedVisibilities types.Map, current *work.TeamSetting, accepted func()) (teamSettingsModel, diag.Diagnostics) {
	patch, diags := teamSettingsExpandPatch(ctx, cfg)
	if diags.HasError() {
		return teamSettingsModel{}, diags
	}
	result := current
	if !teamSettingsPatchIsEmpty(patch) {
		if _, err := r.client.WorkClient.UpdateTeamSettings(ctx, work.UpdateTeamSettingsArgs{
			Project:           converter.String(projectID),
			Team:              converter.String(teamID),
			TeamSettingsPatch: patch,
		}); err != nil {
			diags.AddError("Updating the team settings", err.Error())
			return teamSettingsModel{}, diags
		}
		if accepted != nil {
			accepted()
		}
		settled, err := r.teamSettingsSettle(ctx, projectID, teamID, patch)
		if err != nil {
			diags.AddError("Waiting for the team settings", err.Error())
			return teamSettingsModel{}, diags
		}
		result = settled
	} else if result == nil {
		got, err := r.getSettings(ctx, projectID, teamID)
		if err != nil {
			diags.AddError("Reading the team settings", err.Error())
			return teamSettingsModel{}, diags
		}
		result = got
	}
	state, flattenDiags := teamSettingsFlatten(ctx, projectID, teamID, result, teamSettingsManagedKeys(plannedVisibilities))
	diags.Append(flattenDiags...)
	return state, diags
}

func (r *TeamSettingsResource) getSettings(ctx context.Context, projectID, teamID string) (*work.TeamSetting, error) {
	return r.client.WorkClient.GetTeamSettings(ctx, work.GetTeamSettingsArgs{
		Project: converter.String(projectID),
		Team:    converter.String(teamID),
	})
}
