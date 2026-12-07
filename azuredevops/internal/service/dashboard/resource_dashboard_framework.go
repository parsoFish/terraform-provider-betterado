package dashboard

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*DashboardResource)(nil)
	_ resource.ResourceWithConfigure   = (*DashboardResource)(nil)
	_ resource.ResourceWithImportState = (*DashboardResource)(nil)
)

// ── Plan modifier helpers ─────────────────────────────────────────────────────

// useStateForUnknownString copies the prior state value when the plan value is
// unknown (prevents perpetual diffs for computed-only attributes).
type dashboardUseStateForUnknownString struct{}

func dashboardUseStateForUnknown() planmodifier.String { return dashboardUseStateForUnknownString{} }

func (m dashboardUseStateForUnknownString) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m dashboardUseStateForUnknownString) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m dashboardUseStateForUnknownString) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// dashboardRequiresReplaceString marks the resource for replacement when the
// attribute value changes.
type dashboardRequiresReplaceString struct{}

func dashboardRequiresReplace() planmodifier.String { return dashboardRequiresReplaceString{} }
func (m dashboardRequiresReplaceString) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m dashboardRequiresReplaceString) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m dashboardRequiresReplaceString) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// dashboardUseStateForUnknownInt64Struct copies the prior state value when
// the plan value is unknown for Int64 attributes.
type dashboardUseStateForUnknownInt64Struct struct{}

func dashboardUseStateForUnknownInt64() planmodifier.Int64 {
	return dashboardUseStateForUnknownInt64Struct{}
}

func (m dashboardUseStateForUnknownInt64Struct) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m dashboardUseStateForUnknownInt64Struct) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m dashboardUseStateForUnknownInt64Struct) PlanModifyInt64(_ context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// ── Resource struct ───────────────────────────────────────────────────────────

// DashboardResource is the terraform-plugin-framework implementation of
// betterado_dashboard.
type DashboardResource struct {
	client *client.AggregatedClient
}

// NewDashboardResource returns a new resource.Resource for betterado_dashboard.
func NewDashboardResource() resource.Resource {
	return &DashboardResource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *DashboardResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_dashboard"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *DashboardResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an Azure DevOps Dashboard. The last dashboard of a team cannot be deleted on its own: " +
			"destroying it removes it from state and leaves it to the deletion of its team.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of this resource.",
				PlanModifiers: []planmodifier.String{
					dashboardUseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the Dashboard.",
				Validators:  dashboardNameValidators(),
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the Project.",
				Validators:  dashboardIDValidators(),
				PlanModifiers: []planmodifier.String{
					dashboardRequiresReplace(),
				},
			},
			"team_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the team associated with the Dashboard. If not provided, the Dashboard is project-scoped.",
				Validators:  dashboardTeamIDValidators(),
				PlanModifiers: []planmodifier.String{
					dashboardRequiresReplace(),
				},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The description of the Dashboard.",
				PlanModifiers: []planmodifier.String{
					dashboardUseStateForUnknown(),
				},
			},
			"refresh_interval": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The interval for the client to automatically refresh the Dashboard. Expressed in minutes. The portal offers 0 (disabled) and 5.",
				PlanModifiers: []planmodifier.Int64{
					dashboardUseStateForUnknownInt64(),
				},
			},
			"position": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The position of the Dashboard within its dashboard group. If unset the service decides.",
				PlanModifiers: []planmodifier.Int64{
					dashboardUseStateForUnknownInt64(),
				},
			},
			"owner_id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the owner of the Dashboard.",
				PlanModifiers: []planmodifier.String{
					dashboardUseStateForUnknown(),
				},
			},
			"dashboard_scope": schema.StringAttribute{
				Computed:    true,
				Description: "The scope of the Dashboard, `project` or `project_Team`.",
				PlanModifiers: []planmodifier.String{
					dashboardUseStateForUnknown(),
				},
			},
			"etag": schema.StringAttribute{
				Computed:    true,
				Description: "The version tracking value the service keeps for the Dashboard. It changes with each update.",
			},
			"modified_by": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the identity that last modified the Dashboard.",
			},
			"modified_date": schema.StringAttribute{
				Computed:    true,
				Description: "The time the Dashboard was last modified (RFC 3339).",
			},
			"widget_ids": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The IDs of the widgets on the Dashboard. The widgets themselves are managed with `betterado_dashboard_widget`.",
			},
			"global_parameters_config": schema.StringAttribute{
				Computed:    true,
				Description: "The global parameters configuration of the Dashboard as JSON, or null when the Dashboard has none.",
			},
		},
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *DashboardResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *DashboardResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model dashboardModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	params := azdodashboard.CreateDashboardArgs{
		Project: &projectID,
		Dashboard: &azdodashboard.Dashboard{
			Name:        converter.String(model.Name.ValueString()),
			Description: converter.String(model.Description.ValueString()),
		},
	}

	if !model.RefreshInterval.IsNull() && !model.RefreshInterval.IsUnknown() {
		ri := int(model.RefreshInterval.ValueInt64())
		params.Dashboard.RefreshInterval = &ri
	}
	if !model.Position.IsNull() && !model.Position.IsUnknown() {
		pos := int(model.Position.ValueInt64())
		params.Dashboard.Position = &pos
	}
	if dashboardTeamSet(model.TeamID) {
		params.Team = converter.String(model.TeamID.ValueString())
	}

	created, err := r.client.DashboardClient.CreateDashboard(r.client.Ctx, params)
	if err != nil {
		resp.Diagnostics.AddError("Creating Dashboard in Azure DevOps", err.Error())
		return
	}
	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Creating Dashboard in Azure DevOps", "the service returned no dashboard id")
		return
	}
	model.ID = types.StringValue(created.Id.String())

	// The create response omits server-computed attributes (dashboard_scope),
	// and a read straight after the write can answer "not found": wait until the
	// service shows what was written, then build the state from that read.
	written := dashboardWritten{
		name:            model.Name.ValueString(),
		description:     dashboardPlannedDescription(model.Description),
		refreshInterval: params.Dashboard.RefreshInterval,
		position:        params.Dashboard.Position,
	}
	seen, err := r.dashboardAwaitWrite(ctx, &model, written, dashboardDefaultConverge)
	if err != nil {
		resp.Diagnostics.AddError("Reading the created Dashboard", err.Error())
		return
	}
	if err := dashboardApplyResponse(&model, seen); err != nil {
		resp.Diagnostics.AddError("Reading the created Dashboard", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *DashboardResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model dashboardModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	found, err := r.readIntoModel(&model)
	if err != nil {
		resp.Diagnostics.AddError("Error reading Dashboard", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *DashboardResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan dashboardModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var stateModel dashboardModel
	resp.Diagnostics.Append(req.State.Get(ctx, &stateModel)...)
	if resp.Diagnostics.HasError() {
		return
	}

	plan.ID = stateModel.ID

	dashboardID, err := uuid.Parse(stateModel.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid Dashboard ID", err.Error())
		return
	}

	projectID := plan.ProjectID.ValueString()

	// The body carries only the fields this resource manages. ReplaceDashboard
	// replaces the widget list when the property is supplied, so the widgets are
	// left out: a dashboard update never overwrites widgets changed in between.
	body := &azdodashboard.Dashboard{
		Id:          &dashboardID,
		Name:        converter.String(plan.Name.ValueString()),
		Description: converter.String(plan.Description.ValueString()),
	}
	// The service refuses an update that does not name the owner ("Owner
	// identity is invalid"); the owner never changes, so it is the one in state.
	if ownerID, err := uuid.Parse(stateModel.OwnerID.ValueString()); err == nil {
		body.OwnerId = &ownerID
	}
	if !plan.RefreshInterval.IsNull() && !plan.RefreshInterval.IsUnknown() {
		ri := int(plan.RefreshInterval.ValueInt64())
		body.RefreshInterval = &ri
	}
	if !plan.Position.IsNull() && !plan.Position.IsUnknown() {
		pos := int(plan.Position.ValueInt64())
		body.Position = &pos
	}

	updateArgs := azdodashboard.ReplaceDashboardArgs{
		Project:     &projectID,
		DashboardId: &dashboardID,
		Dashboard:   body,
	}
	if dashboardTeamSet(plan.TeamID) {
		updateArgs.Team = converter.String(plan.TeamID.ValueString())
	}

	// The position is written through the group, before the rename: the group
	// write sets the name of every entry to the one it read.
	if body.Position != nil && !stateModel.Position.IsNull() && stateModel.Position.ValueInt64() != int64(*body.Position) {
		if err := r.dashboardWritePosition(ctx, &plan, *body.Position); err != nil {
			resp.Diagnostics.AddError("Error moving Dashboard", err.Error())
			return
		}
	}

	if _, err := r.client.DashboardClient.ReplaceDashboard(r.client.Ctx, updateArgs); err != nil {
		resp.Diagnostics.AddError("Error updating Dashboard", err.Error())
		return
	}

	// The update response omits server-computed attributes and a read straight
	// after it can still show the old values: wait for the service to show the
	// write, then build the state from that read.
	written := dashboardWritten{
		name:            plan.Name.ValueString(),
		description:     dashboardPlannedDescription(plan.Description),
		refreshInterval: body.RefreshInterval,
		position:        body.Position,
	}
	seen, err := r.dashboardAwaitWrite(ctx, &plan, written, dashboardDefaultConverge)
	if err != nil {
		resp.Diagnostics.AddError("Reading the updated Dashboard", err.Error())
		return
	}
	if err := dashboardApplyResponse(&plan, seen); err != nil {
		resp.Diagnostics.AddError("Reading the updated Dashboard", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *DashboardResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model dashboardModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	dashboardID, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid Dashboard ID", err.Error())
		return
	}

	projectID := model.ProjectID.ValueString()
	params := azdodashboard.DeleteDashboardArgs{
		Project:     &projectID,
		DashboardId: &dashboardID,
	}
	if dashboardTeamSet(model.TeamID) {
		params.Team = converter.String(model.TeamID.ValueString())
	}

	err = r.client.DashboardClient.DeleteDashboard(r.client.Ctx, params)
	if err == nil {
		return
	}
	// Already deleted outside Terraform: nothing left to destroy.
	if utils.ResponseWasNotFound(err) {
		return
	}
	// The service never deletes the last dashboard of a team; it goes with the
	// team. Report it and let the destroy go on, so the team can be deleted.
	if strings.Contains(err.Error(), dashboardLastTeamDashboardCode) {
		resp.Diagnostics.AddWarning(
			"Last team dashboard left to its team",
			fmt.Sprintf("The service does not delete the last dashboard of a team, so dashboard %s was removed from state only. It is deleted with its team. Service message: %s", model.ID.ValueString(), err.Error()),
		)
		return
	}
	resp.Diagnostics.AddError("Error deleting Dashboard", err.Error())
}

// ── ImportState ───────────────────────────────────────────────────────────────

func (r *DashboardResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	idParts := strings.Split(req.ID, "/")
	if len(idParts) < 2 || len(idParts) > 3 {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			fmt.Sprintf("Unexpected ID format (%q), expected: <projectId>/<dashboardId> or <projectId>/<teamId>/<dashboardId>", req.ID),
		)
		return
	}

	model := dashboardModel{
		ProjectID:              types.StringValue(idParts[0]),
		Name:                   types.StringUnknown(),
		Description:            types.StringUnknown(),
		RefreshInterval:        types.Int64Unknown(),
		Position:               types.Int64Unknown(),
		OwnerID:                types.StringUnknown(),
		DashboardScope:         types.StringUnknown(),
		ETag:                   types.StringUnknown(),
		ModifiedBy:             types.StringUnknown(),
		ModifiedDate:           types.StringUnknown(),
		WidgetIDs:              types.ListUnknown(types.StringType),
		GlobalParametersConfig: types.StringUnknown(),
	}

	if len(idParts) == 2 {
		model.ID = types.StringValue(idParts[1])
		model.TeamID = types.StringNull()
	} else {
		model.TeamID = types.StringValue(idParts[1])
		model.ID = types.StringValue(idParts[2])
	}

	found, err := r.readIntoModel(&model)
	if err != nil {
		resp.Diagnostics.AddError("Error reading Dashboard", err.Error())
		return
	}
	if !found {
		resp.Diagnostics.AddError("Dashboard not found", fmt.Sprintf("Dashboard with ID %s was not found", req.ID))
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Internal read helper ──────────────────────────────────────────────────────

// dashboardLastTeamDashboardCode is the service error code for deleting the
// last dashboard of a team.
const dashboardLastTeamDashboardCode = "VS402433"

// dashboardTeamSet reports whether a team id was given.
func dashboardTeamSet(team types.String) bool {
	return !team.IsNull() && !team.IsUnknown() && team.ValueString() != ""
}

// readIntoModel fetches the dashboard by ID and populates model. It reports
// false, with no error, only when the service answers that the dashboard does
// not exist; any other failure is returned.
func (r *DashboardResource) readIntoModel(model *dashboardModel) (bool, error) {
	dashboardID, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		return false, fmt.Errorf("invalid dashboard id %q: %w", model.ID.ValueString(), err)
	}

	projectID := model.ProjectID.ValueString()
	params := azdodashboard.GetDashboardArgs{
		Project:     &projectID,
		DashboardId: &dashboardID,
	}
	if dashboardTeamSet(model.TeamID) {
		params.Team = converter.String(model.TeamID.ValueString())
	}

	apiResp, err := r.client.DashboardClient.GetDashboard(r.client.Ctx, params)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return false, nil
		}
		return false, err
	}
	if apiResp == nil {
		return false, fmt.Errorf("the service returned an empty response for dashboard %s", dashboardID)
	}
	if err := dashboardApplyResponse(model, apiResp); err != nil {
		return false, err
	}
	return true, nil
}
