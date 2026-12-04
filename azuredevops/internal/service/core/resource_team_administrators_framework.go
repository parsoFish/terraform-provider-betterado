package core

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/ahmetb/go-linq"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*TeamAdministratorsResource)(nil)
	_ resource.ResourceWithConfigure   = (*TeamAdministratorsResource)(nil)
	_ resource.ResourceWithImportState = (*TeamAdministratorsResource)(nil)
)

// TeamAdministratorsResource is the terraform-plugin-framework implementation of
// betterado_team_administrators.
type TeamAdministratorsResource struct {
	client *client.AggregatedClient
}

// NewTeamAdministratorsResource returns a new resource.Resource.
func NewTeamAdministratorsResource() resource.Resource {
	return &TeamAdministratorsResource{}
}

// teamAdministratorsModel is the Terraform state model for betterado_team_administrators.
type teamAdministratorsModel struct {
	ID             types.String `tfsdk:"id"`
	ProjectID      types.String `tfsdk:"project_id"`
	TeamID         types.String `tfsdk:"team_id"`
	Mode           types.String `tfsdk:"mode"`
	Administrators types.Set    `tfsdk:"administrators"`
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *TeamAdministratorsResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_team_administrators"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *TeamAdministratorsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages administrators for a team in Azure DevOps. Import with `<project_id>/<team_id>` or `<project_id>/<team_id>/<mode>`; the imported `administrators` are every current administrator of the team, so in `add` mode a configuration that lists fewer of them removes the rest on the next apply.",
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
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`),
						"must be a valid UUID",
					),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"team_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the team.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`),
						"must be a valid UUID",
					),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"mode": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: `"add" (default) preserves unmanaged admins; "overwrite" removes all not in the list.`,
				Validators: []validator.String{
					stringvalidator.OneOfCaseInsensitive("add", "overwrite"),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"administrators": schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "Set of subject descriptors to grant team administrator permissions.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(
						stringvalidator.LengthAtLeast(1),
					),
				},
			},
		},
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *TeamAdministratorsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *TeamAdministratorsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model teamAdministratorsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Default mode.
	if model.Mode.IsNull() || model.Mode.IsUnknown() {
		model.Mode = types.StringValue("add")
	}

	team, err := r.getTeam(ctx, model)
	if err != nil {
		resp.Diagnostics.AddError("reading team", err.Error())
		return
	}

	var admins []string
	model.Administrators.ElementsAs(ctx, &admins, false)

	if strings.EqualFold(model.Mode.ValueString(), "overwrite") {
		if err := updateTeamAdministrators(nil, r.client, team, &admins); err != nil {
			resp.Diagnostics.AddError("setting team administrators (overwrite)", err.Error())
			return
		}
	} else {
		if err := setTeamAdministratorsPermissions(nil, r.client, team, linq.From(r.toIface(admins)), securityhelper.PermissionTypeValues.Allow); err != nil {
			resp.Diagnostics.AddError("setting team administrators (add)", err.Error())
			return
		}
	}

	// The security ACL lags a write by several seconds, so wait until reads
	// show it before the apply returns. The administrators stay as planned:
	// the wait proves the service now agrees with them.
	if err := r.settleAdministrators(ctx, team, model.Mode.ValueString(), admins, nil); err != nil {
		resp.Diagnostics.AddError("waiting for the team administrators to be visible", err.Error())
		return
	}

	model.ID = types.StringValue(team.ProjectId.String() + "/" + team.Id.String())
	model.ProjectID = types.StringValue(team.ProjectId.String())
	model.TeamID = types.StringValue(team.Id.String())
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *TeamAdministratorsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model teamAdministratorsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	team, err := r.getTeam(ctx, model)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("reading team", err.Error())
		return
	}

	if err := r.readIntoModel(ctx, &model, team); err != nil {
		resp.Diagnostics.AddError("reading administrators", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ImportState adopts the administrators of an existing team. The id is
// "<project_id>/<team_id>" or "<project_id>/<team_id>/<mode>"; the mode
// defaults to "add".
func (r *TeamAdministratorsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, teamID, mode, err := parseTeamAdministratorsImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("invalid import id", err.Error())
		return
	}

	model := teamAdministratorsModel{
		ProjectID:      types.StringValue(projectID),
		TeamID:         types.StringValue(teamID),
		Mode:           types.StringValue(mode),
		Administrators: types.SetNull(types.StringType),
	}
	team, err := r.getTeam(ctx, model)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("importing team administrators", fmt.Sprintf("team %q was not found in project %q", teamID, projectID))
			return
		}
		resp.Diagnostics.AddError("reading team", err.Error())
		return
	}
	if err := r.readIntoModel(ctx, &model, team); err != nil {
		resp.Diagnostics.AddError("reading administrators", err.Error())
		return
	}
	model.ID = types.StringValue(team.ProjectId.String() + "/" + team.Id.String())
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *TeamAdministratorsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan teamAdministratorsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	plan.ID = state.ID
	team, err := r.getTeam(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("reading team during update", err.Error())
		return
	}

	var admins []string
	plan.Administrators.ElementsAs(ctx, &admins, false)

	var removed []string
	if strings.EqualFold(plan.Mode.ValueString(), "overwrite") {
		if err := updateTeamAdministrators(nil, r.client, team, &admins); err != nil {
			resp.Diagnostics.AddError("updating team administrators (overwrite)", err.Error())
			return
		}
	} else {
		var oldAdmins []string
		state.Administrators.ElementsAs(ctx, &oldAdmins, false)
		toAdd := subtract(admins, oldAdmins)
		toRemove := subtract(oldAdmins, admins)
		removed = toRemove
		if len(toAdd) > 0 {
			if err := setTeamAdministratorsPermissions(nil, r.client, team, linq.From(r.toIface(toAdd)), securityhelper.PermissionTypeValues.Allow); err != nil {
				resp.Diagnostics.AddError("adding team administrators", err.Error())
				return
			}
		}
		if len(toRemove) > 0 {
			if err := setTeamAdministratorsPermissions(nil, r.client, team, linq.From(r.toIface(toRemove)), securityhelper.PermissionTypeValues.NotSet); err != nil {
				resp.Diagnostics.AddError("removing team administrators", err.Error())
				return
			}
		}
	}

	// Azure DevOps ACL changes propagate asynchronously: wait until reads show
	// the change, then keep the planned administrators as the new state.
	if err := r.settleAdministrators(ctx, team, plan.Mode.ValueString(), admins, removed); err != nil {
		resp.Diagnostics.AddError("waiting for the team administrators to be visible", err.Error())
		return
	}

	plan.ProjectID = types.StringValue(team.ProjectId.String())
	plan.TeamID = types.StringValue(team.Id.String())
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *TeamAdministratorsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model teamAdministratorsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	team, err := r.getTeam(ctx, model)
	if err != nil {
		// The team, or its project, is already gone: there are no
		// administrators left to remove.
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("reading team during delete", err.Error())
		return
	}

	var adminsToRemove []string
	if strings.EqualFold("overwrite", model.Mode.ValueString()) {
		allAdmins, err := getTeamAdministrators(nil, r.client, team)
		if err != nil {
			resp.Diagnostics.AddError("reading team administrators", err.Error())
			return
		}
		for _, a := range allAdmins.List() {
			adminsToRemove = append(adminsToRemove, a.(string))
		}
	} else {
		model.Administrators.ElementsAs(ctx, &adminsToRemove, false)
	}

	if len(adminsToRemove) > 0 {
		if err := setTeamAdministratorsPermissions(nil, r.client, team, linq.From(r.toIface(adminsToRemove)), securityhelper.PermissionTypeValues.NotSet); err != nil {
			resp.Diagnostics.AddError("removing team administrators on delete", err.Error())
		}
	}
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func (r *TeamAdministratorsResource) getTeam(_ context.Context, model teamAdministratorsModel) (*adocore.WebApiTeam, error) {
	projectID := model.ProjectID.ValueString()
	teamID := model.TeamID.ValueString()
	return r.client.CoreClient.GetTeam(r.client.Ctx, adocore.GetTeamArgs{
		ProjectId:      &projectID,
		TeamId:         &teamID,
		ExpandIdentity: converter.Bool(false),
	})
}

func (r *TeamAdministratorsResource) readIntoModel(ctx context.Context, model *teamAdministratorsModel, team *adocore.WebApiTeam) error {
	allAdmins, err := getTeamAdministrators(nil, r.client, team)
	if err != nil {
		return err
	}

	var currentAdmins []string
	model.Administrators.ElementsAs(ctx, &currentAdmins, false)

	// A null set is an import: nothing is managed yet, so every administrator is adopted.
	result := teamAdministratorsFromACL(model.Mode.ValueString(), currentAdmins, teamAdministratorsSetStrings(allAdmins), model.Administrators.IsNull())

	adminsVal, diags := types.SetValueFrom(ctx, types.StringType, result)
	if diags.HasError() {
		return fmt.Errorf("building administrators set: %s", diags)
	}
	model.Administrators = adminsVal
	model.ProjectID = types.StringValue(team.ProjectId.String())
	model.TeamID = types.StringValue(team.Id.String())
	return nil
}

// teamAdministratorsSetStrings lists the string elements of a schema.Set.
func teamAdministratorsSetStrings(set *sdkschema.Set) []string {
	if set == nil {
		return []string{}
	}
	out := make([]string, 0, set.Len())
	for _, v := range set.List() {
		out = append(out, v.(string))
	}
	return out
}

// teamAdministratorsFromACL returns the administrators the resource reports.
// In overwrite mode, or when adoptAll is set (an import), that is every
// administrator the service lists; in add mode it is only those already
// managed. An administrator the service no longer lists is never reported, so
// removal outside Terraform shows up as a diff. The result is never nil: a nil
// slice would build a null set.
func teamAdministratorsFromACL(mode string, managed, listed []string, adoptAll bool) []string {
	managedSet := make(map[string]bool, len(managed))
	for _, a := range managed {
		managedSet[a] = true
	}
	result := make([]string, 0, len(listed))
	for _, a := range listed {
		if adoptAll || strings.EqualFold("overwrite", mode) || managedSet[a] {
			result = append(result, a)
		}
	}
	return result
}

// parseTeamAdministratorsImportID splits "<project_id>/<team_id>[/<mode>]".
func parseTeamAdministratorsImportID(id string) (projectID, teamID, mode string, err error) {
	parts := strings.Split(id, "/")
	if len(parts) != 2 && len(parts) != 3 {
		return "", "", "", fmt.Errorf("expected \"<project_id>/<team_id>\" or \"<project_id>/<team_id>/<mode>\", got %q", id)
	}
	for i, name := range []string{"project_id", "team_id"} {
		if _, parseErr := uuid.Parse(parts[i]); parseErr != nil {
			return "", "", "", fmt.Errorf("%s %q is not a UUID", name, parts[i])
		}
	}
	mode = "add"
	if len(parts) == 3 {
		mode = strings.ToLower(parts[2])
		if mode != "add" && mode != "overwrite" {
			return "", "", "", fmt.Errorf("mode %q must be \"add\" or \"overwrite\"", parts[2])
		}
	}
	return parts[0], parts[1], mode, nil
}

// teamAdministratorsSettled reports whether the listed administrators show a
// write: in overwrite mode they equal want; in add mode they hold every wanted
// administrator and none of the removed ones.
func teamAdministratorsSettled(mode string, want, removed, listed []string) bool {
	listedSet := make(map[string]bool, len(listed))
	for _, a := range listed {
		listedSet[a] = true
	}
	for _, a := range want {
		if !listedSet[a] {
			return false
		}
	}
	for _, a := range removed {
		if listedSet[a] {
			return false
		}
	}
	if strings.EqualFold(mode, "overwrite") {
		wantSet := make(map[string]bool, len(want))
		for _, a := range want {
			wantSet[a] = true
		}
		for _, a := range listed {
			if !wantSet[a] {
				return false
			}
		}
	}
	return true
}

// waitForTeamAdministrators reads the administrators until cfg.stableReads
// reads in a row show the write, or fails when cfg.timeout passes or ctx ends.
func waitForTeamAdministrators(ctx context.Context, mode string, want, removed []string, read func() ([]string, error), cfg teamConvergeConfig) error {
	deadline := time.Now().Add(cfg.timeout)
	stable := 0
	for {
		listed, err := read()
		if err != nil {
			return err
		}
		if teamAdministratorsSettled(mode, want, removed, listed) {
			stable++
		} else {
			stable = 0
		}
		if stable >= cfg.stableReads {
			return nil
		}
		if !time.Now().Add(cfg.interval).Before(deadline) {
			return fmt.Errorf("after waiting %s the service still does not list the written administrators; apply again once it has caught up", cfg.timeout)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for the team administrators: %w", ctx.Err())
		case <-time.After(cfg.interval):
		}
	}
}

// settleAdministrators waits until the service lists the written administrators.
func (r *TeamAdministratorsResource) settleAdministrators(ctx context.Context, team *adocore.WebApiTeam, mode string, want, removed []string) error {
	return waitForTeamAdministrators(ctx, mode, want, removed, func() ([]string, error) {
		listed, err := getTeamAdministrators(nil, r.client, team)
		if err != nil {
			return nil, err
		}
		return teamAdministratorsSetStrings(listed), nil
	}, defaultTeamConverge)
}

func (r *TeamAdministratorsResource) toIface(strs []string) []interface{} {
	result := make([]interface{}, len(strs))
	for i, s := range strs {
		result[i] = s
	}
	return result
}

// subtract returns elements in a not in b.
func subtract(a, b []string) []string {
	bSet := make(map[string]bool, len(b))
	for _, v := range b {
		bSet[v] = true
	}
	var result []string
	for _, v := range a {
		if !bSet[v] {
			result = append(result, v)
		}
	}
	return result
}
