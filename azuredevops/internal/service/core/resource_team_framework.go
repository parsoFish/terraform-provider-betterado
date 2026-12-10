package core

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// teamDescriptionMaxLength is the longest team description the service accepts.
const teamDescriptionMaxLength = 256

// teamNotBlankRegexp matches any string holding at least one non-space character.
var teamNotBlankRegexp = regexp.MustCompile(`\S`)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*TeamResource)(nil)
	_ resource.ResourceWithConfigure   = (*TeamResource)(nil)
	_ resource.ResourceWithImportState = (*TeamResource)(nil)
)

// TeamResource is the terraform-plugin-framework implementation of betterado_team.
type TeamResource struct {
	client *client.AggregatedClient
}

// NewTeamResource returns a new resource.Resource for betterado_team.
func NewTeamResource() resource.Resource {
	return &TeamResource{}
}

// teamModel is the Terraform state model for betterado_team.
type teamModel struct {
	ID             types.String `tfsdk:"id"`
	ProjectID      types.String `tfsdk:"project_id"`
	Name           types.String `tfsdk:"name"`
	Description    types.String `tfsdk:"description"`
	Administrators types.Set    `tfsdk:"administrators"`
	Members        types.Set    `tfsdk:"members"`
	Descriptor     types.String `tfsdk:"descriptor"`

	ProjectName        types.String `tfsdk:"project_name"`
	IdentityURL        types.String `tfsdk:"identity_url"`
	IdentityDescriptor types.String `tfsdk:"identity_descriptor"`
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *TeamResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_team"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *TeamResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a team in an Azure DevOps project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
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
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the team.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.RegexMatches(
						teamNotBlankRegexp,
						"must not be whitespace-only",
					),
				},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The description of the team. At most 256 characters.",
				Validators: []validator.String{
					stringvalidator.LengthAtMost(teamDescriptionMaxLength),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"administrators": schema.SetAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Description: "Set of subject descriptors for team administrators.",
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(
						stringvalidator.LengthAtLeast(1),
						stringvalidator.RegexMatches(teamNotBlankRegexp, "must not be whitespace-only"),
					),
				},
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.UseStateForUnknown(),
				},
			},
			"members": schema.SetAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Description: "Set of subject descriptors for team members.",
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(
						stringvalidator.LengthAtLeast(1),
						stringvalidator.RegexMatches(teamNotBlankRegexp, "must not be whitespace-only"),
					),
				},
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.UseStateForUnknown(),
				},
			},
			"descriptor": schema.StringAttribute{
				Computed:    true,
				Description: "The descriptor of the team (for use in permission references).",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"project_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the project that owns the team.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"identity_url": schema.StringAttribute{
				Computed:    true,
				Description: "The REST URL of the team's identity object.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"identity_descriptor": schema.StringAttribute{
				Computed:    true,
				Description: "The legacy identity descriptor of the team (Microsoft.TeamFoundation.Identity;S-1-9-...), as used by the identity and security APIs. The `descriptor` attribute is the graph subject descriptor.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *TeamResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ── CRUD ──────────────────────────────────────────────────────────────────────

func (r *TeamResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model teamModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	planned := model

	projectID := model.ProjectID.ValueString()
	teamData := adocore.WebApiTeam{
		Name: converter.ToPtr(model.Name.ValueString()),
	}
	if !model.Description.IsNull() && !model.Description.IsUnknown() {
		desc := model.Description.ValueString()
		teamData.Description = &desc
	}

	team, err := r.client.CoreClient.CreateTeam(r.client.Ctx, adocore.CreateTeamArgs{
		ProjectId: &projectID,
		Team:      &teamData,
	})
	if err != nil {
		resp.Diagnostics.AddError("creating team", err.Error())
		return
	}

	model.ID = types.StringValue(team.Id.String())

	// Apply administrators if set.
	if !model.Administrators.IsNull() && !model.Administrators.IsUnknown() {
		var admins []string
		model.Administrators.ElementsAs(ctx, &admins, false)
		if err := updateTeamAdministrators(r.client, team, &admins); err != nil {
			resp.Diagnostics.AddError("setting team administrators", err.Error())
			return
		}
	}

	// Apply members if set.
	if !model.Members.IsNull() && !model.Members.IsUnknown() {
		var members []string
		model.Members.ElementsAs(ctx, &members, false)
		if err := setTeamMembers(r.client, team, &members); err != nil {
			resp.Diagnostics.AddError("setting team members", err.Error())
			return
		}
	}

	written := teamWrittenFromResponse(team, true, true, planned)
	if err := r.settleTeam(ctx, &model, written, planned); err != nil {
		resp.Diagnostics.AddError("reading team after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *TeamResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model teamModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.readTeamIntoModel(ctx, &model); err != nil {
		if utils.ResponseWasNotFound(err) || errors.Is(err, errTeamNotListed) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("reading team", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *TeamResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan teamModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	plan.ID = state.ID
	projectID := state.ProjectID.ValueString()
	teamID := state.ID.ValueString()

	teamData := adocore.WebApiTeam{}
	needsUpdate := false
	renamed := !plan.Name.Equal(state.Name)
	redescribed := !plan.Description.Equal(state.Description)

	if renamed {
		name := plan.Name.ValueString()
		teamData.Name = &name
		needsUpdate = true
	}
	if redescribed {
		desc := plan.Description.ValueString()
		teamData.Description = &desc
		needsUpdate = true
	}

	var team *adocore.WebApiTeam
	var err error
	if needsUpdate {
		team, err = r.client.CoreClient.UpdateTeam(r.client.Ctx, adocore.UpdateTeamArgs{
			ProjectId: &projectID,
			TeamId:    &teamID,
			TeamData:  &teamData,
		})
		if err != nil {
			resp.Diagnostics.AddError("updating team", err.Error())
			return
		}
	} else {
		team, err = r.client.CoreClient.GetTeam(r.client.Ctx, adocore.GetTeamArgs{
			ProjectId:      &projectID,
			TeamId:         &teamID,
			ExpandIdentity: converter.Bool(false),
		})
		if err != nil {
			resp.Diagnostics.AddError("reading team during update", err.Error())
			return
		}
	}

	if !plan.Administrators.Equal(state.Administrators) {
		var admins []string
		plan.Administrators.ElementsAs(ctx, &admins, false)
		if err := updateTeamAdministrators(r.client, team, &admins); err != nil {
			resp.Diagnostics.AddError("updating team administrators", err.Error())
			return
		}
	}

	if !plan.Members.Equal(state.Members) {
		var members []string
		plan.Members.ElementsAs(ctx, &members, false)
		if err := setTeamMembers(r.client, team, &members); err != nil {
			resp.Diagnostics.AddError("updating team members", err.Error())
			return
		}
	}

	written := teamWrittenFromResponse(team, renamed, redescribed, plan)
	if !needsUpdate {
		written = teamWritten{Name: plan.Name, Description: plan.Description}
	}
	if err := r.settleTeam(ctx, &plan, written, plan); err != nil {
		resp.Diagnostics.AddError("reading team after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *TeamResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model teamModel
	resp.Diagnostics.Append(req.State.Get(context.Background(), &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	teamID := model.ID.ValueString()

	if err := r.client.CoreClient.DeleteTeam(r.client.Ctx, adocore.DeleteTeamArgs{
		ProjectId: &projectID,
		TeamId:    &teamID,
	}); err != nil {
		resp.Diagnostics.AddError("deleting team", err.Error())
		return
	}
	resp.Diagnostics.Append(r.settleTeamDeleted(ctx, projectID, teamID, teamDeleteTimeout, 0)...)
}

// teamDeleteTimeout bounds the wait for a deleted team to stop being served. The service deletes
// teams asynchronously and has been seen serving one for over twenty minutes under load.
const teamDeleteTimeout = 30 * time.Minute

// teamDashboardsGoneTimeout bounds the wait for the dashboards of a deleted team to stop being
// served: usually seconds, though the service has served them for over ten minutes.
const teamDashboardsGoneTimeout = 3 * time.Minute

// settleTeamDeleted waits until a deleted team stops reading, then until its dashboards do, so what
// depends on them sees them gone. The service has accepted the delete, so running out of time (or a
// failed read) is a warning, never an error: an error would leave a team the user cannot remove from
// state. interval 0 is the retry package's default.
func (r *TeamResource) settleTeamDeleted(ctx context.Context, projectID, teamID string, timeout, interval time.Duration) diag.Diagnostics {
	var diags diag.Diagnostics
	err := retry.UntilGone(ctx, retry.Options{
		What:     fmt.Sprintf("team %s to be deleted", teamID),
		Timeout:  timeout,
		Interval: interval,
		Stable:   2,
	}, func(ctx context.Context) (bool, error) {
		_, err := findListedTeam(r.client, projectID, teamID)
		switch {
		case err == nil:
			return true, nil
		case errors.Is(err, errTeamNotListed) || utils.ResponseWasNotFound(err):
			return false, nil
		}
		return false, err
	})
	if err != nil {
		diags.AddWarning("The deleted team was still served", fmt.Sprintf("The service accepted the delete of team %s, so it is removed from state: %s", teamID, err))
		return diags
	}
	err = retry.UntilGone(ctx, retry.Options{
		What:     fmt.Sprintf("the dashboards of deleted team %s to disappear", teamID),
		Timeout:  min(timeout, teamDashboardsGoneTimeout),
		Interval: interval,
		Stable:   2,
	}, func(ctx context.Context) (bool, error) {
		dashboards, err := r.client.DashboardClient.GetDashboardsByProject(ctx, dashboard.GetDashboardsByProjectArgs{Project: &projectID, Team: &teamID})
		if err != nil {
			return false, nil //nolint:nilerr // the route no longer answers for the team: its dashboards are gone
		}
		return dashboards != nil && len(*dashboards) > 0, nil
	})
	if err != nil {
		diags.AddWarning("The dashboards of the deleted team were still served", err.Error())
	}
	return diags
}

// ── ImportState ───────────────────────────────────────────────────────────────

// ImportState supports import by "projectID/teamID".
func (r *TeamResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Accept "projectID/teamID" format.
	var projectID, teamID string
	if parts := strings.SplitN(req.ID, "/", 2); len(parts) == 2 {
		projectID, teamID = parts[0], parts[1]
	}
	if _, err := uuid.Parse(projectID); err != nil || teamID == "" {
		// Fall back: treat req.ID as teamID; project_id will need to be set.
		resp.Diagnostics.AddError(
			"Invalid import ID",
			`Expected format: "<project_uuid>/<team_uuid>", got: `+req.ID,
		)
		return
	}

	model := teamModel{
		ID:        types.StringValue(teamID),
		ProjectID: types.StringValue(projectID),
	}
	if err := r.readTeamIntoModel(ctx, &model); err != nil {
		resp.Diagnostics.AddError("importing team", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func (r *TeamResource) readTeamIntoModel(ctx context.Context, model *teamModel) error {
	projectID := model.ProjectID.ValueString()
	teamID := model.ID.ValueString()

	team, err := r.client.CoreClient.GetTeam(r.client.Ctx, adocore.GetTeamArgs{
		ProjectId:      &projectID,
		TeamId:         &teamID,
		ExpandIdentity: converter.Bool(true),
	})
	if err != nil {
		return err
	}
	if team == nil {
		return fmt.Errorf("team %s not found in project %s", teamID, projectID)
	}

	// Name and description come from the team list: the GET above can still
	// serve the previous ones for minutes after a rename.
	listed, err := findListedTeam(r.client, projectID, teamID)
	if err != nil {
		return err
	}
	applyListedTeam(model, listed)

	// Members.
	members, err := getTeamMembers(r.client, team)
	if err != nil {
		return fmt.Errorf("reading team members: %w", err)
	}
	membersVal, _ := types.SetValueFrom(ctx, types.StringType, members)
	model.Members = membersVal

	// Administrators.
	admins, err := getTeamAdministrators(r.client, team)
	if err != nil {
		return fmt.Errorf("reading team administrators: %w", err)
	}
	adminsVal, _ := types.SetValueFrom(ctx, types.StringType, admins)
	model.Administrators = adminsVal

	// Descriptor.
	descriptor, err := r.client.GraphClient.GetDescriptor(r.client.Ctx, graph.GetDescriptorArgs{
		StorageKey: team.Id,
	})
	if err != nil {
		return fmt.Errorf("reading team descriptor: %w", err)
	}
	model.Descriptor = types.StringValue(*descriptor.Value)

	model.ProjectName, model.IdentityURL, model.IdentityDescriptor = flattenTeamIdentityFields(team)

	return nil
}

// flattenTeamIdentityFields returns the owning project name, the identity URL
// and the legacy identity descriptor of a team. A value the service did not
// return is null. The identity descriptor is only present when the team was
// read with expandIdentity=true.
func flattenTeamIdentityFields(team *adocore.WebApiTeam) (projectName, identityURL, identityDescriptor types.String) {
	projectName = types.StringPointerValue(team.ProjectName)
	identityURL = types.StringPointerValue(team.IdentityUrl)
	identityDescriptor = types.StringNull()
	if team.Identity != nil {
		identityDescriptor = types.StringPointerValue(team.Identity.Descriptor)
	}
	return projectName, identityURL, identityDescriptor
}
