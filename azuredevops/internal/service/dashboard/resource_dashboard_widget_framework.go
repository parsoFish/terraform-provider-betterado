package dashboard

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*DashboardWidgetResource)(nil)
	_ resource.ResourceWithConfigure   = (*DashboardWidgetResource)(nil)
	_ resource.ResourceWithImportState = (*DashboardWidgetResource)(nil)
)

// DashboardWidgetResource is the terraform-plugin-framework implementation of
// betterado_dashboard_widget.
type DashboardWidgetResource struct {
	client *client.AggregatedClient
}

// NewDashboardWidgetResource returns a new resource.Resource for betterado_dashboard_widget.
func NewDashboardWidgetResource() resource.Resource {
	return &DashboardWidgetResource{}
}

func (r *DashboardWidgetResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_dashboard_widget"
}

func (r *DashboardWidgetResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = dashboardWidgetResourceSchema()
}

func dashboardWidgetResourceSchema() schema.Schema {
	stableString := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	stableBool := []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}
	stableInt := []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}
	atLeastOne := []validator.Int64{int64validator.AtLeast(1)}
	atLeastZero := []validator.Int64{int64validator.AtLeast(0)}
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}

	return schema.Schema{
		Description: "Manages a widget on an Azure DevOps dashboard.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the widget, assigned by the service.",
				PlanModifiers: stableString,
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project that holds the dashboard. Changing it forces a new widget.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    nonEmpty,
			},
			"team_id": schema.StringAttribute{
				Optional:      true,
				Description:   "The ID of the team the dashboard belongs to. Leave it unset for a project dashboard. Changing it forces a new widget.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    nonEmpty,
			},
			"dashboard_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the dashboard the widget is placed on. Changing it forces a new widget.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{validate.UUIDStringCanonical()},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The title of the widget.",
				Validators:  nonEmpty,
			},
			"contribution_id": schema.StringAttribute{
				Required:      true,
				Description:   "The type of the widget, as the ID of its contribution, for example `ms.vss-dashboards-web.Microsoft.VisualStudioOnline.Dashboards.MarkdownWidget`. Changing it forces a new widget.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    nonEmpty,
			},
			"position_row": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				Description:   "The row of the widget on the dashboard grid (the first row is 1).",
				PlanModifiers: stableInt,
				Validators:    atLeastOne,
			},
			"position_column": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				Description:   "The column of the widget on the dashboard grid (the first column is 1).",
				PlanModifiers: stableInt,
				Validators:    atLeastOne,
			},
			"size_row_span": schema.Int64Attribute{
				Required:    true,
				Description: "The height of the widget in grid rows. It must be a size the widget type allows.",
				Validators:  atLeastOne,
			},
			"size_column_span": schema.Int64Attribute{
				Required:    true,
				Description: "The width of the widget in grid columns. It must be a size the widget type allows.",
				Validators:  atLeastOne,
			},
			"settings": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The configuration of the widget as a JSON document; its shape depends on the widget type. A re-ordered or re-spaced but equivalent document is not a change.",
				PlanModifiers: stableString,
				Validators:    []validator.String{dashboardWidgetJSONValidator()},
			},
			"settings_version_major": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				Description:   "The major component of the version of the settings schema.",
				PlanModifiers: stableInt,
				Validators:    atLeastZero,
			},
			"settings_version_minor": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				Description:   "The minor component of the version of the settings schema.",
				PlanModifiers: stableInt,
				Validators:    atLeastZero,
			},
			"settings_version_patch": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				Description:   "The patch component of the version of the settings schema.",
				PlanModifiers: stableInt,
				Validators:    atLeastZero,
			},
			"artifact_id": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The identifier of the feature artifact the widget is pinned to.",
				PlanModifiers: stableString,
				Validators:    nonEmpty,
			},
			"is_name_configurable": schema.BoolAttribute{
				Computed:      true,
				Description:   "Whether the widget type allows a custom name.",
				PlanModifiers: stableBool,
			},
			"configuration_contribution_id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the contribution that provides the configuration pane of the widget.",
				PlanModifiers: stableString,
			},
			"configuration_contribution_relative_id": schema.StringAttribute{
				Computed:      true,
				Description:   "The relative ID of the contribution that provides the configuration pane of the widget.",
				PlanModifiers: stableString,
			},
			"loading_image_url": schema.StringAttribute{
				Computed:      true,
				Description:   "The URL of the placeholder image shown while the widget loads.",
				PlanModifiers: stableString,
			},
			"type_id": schema.StringAttribute{
				Computed:      true,
				Description:   "The legacy type ID of the widget, returned next to `contribution_id`.",
				PlanModifiers: stableString,
			},
			"etag": schema.StringAttribute{
				Computed:    true,
				Description: "The version token of the widget; it changes with every update.",
			},
			"dashboard_etag": schema.StringAttribute{
				Computed:    true,
				Description: "The version token of the dashboard the widget is on, as returned with the widget; it changes whenever any widget of the dashboard changes.",
			},
		},
	}
}

func (r *DashboardWidgetResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// dashboardWidgetRoute is the {project}/{team}/dashboards/{dashboardId} part of the
// widget routes.
type dashboardWidgetRoute struct {
	project     *string
	team        *string
	dashboardID *uuid.UUID
}

func dashboardWidgetRouteOf(m *dashboardWidgetModel) (dashboardWidgetRoute, error) {
	dashboardID, err := uuid.Parse(m.DashboardID.ValueString())
	if err != nil {
		return dashboardWidgetRoute{}, fmt.Errorf("invalid dashboard_id %q: %w", m.DashboardID.ValueString(), err)
	}
	route := dashboardWidgetRoute{
		project:     converter.String(m.ProjectID.ValueString()),
		dashboardID: &dashboardID,
	}
	if dashboardWidgetKnown(m.TeamID) && m.TeamID.ValueString() != "" {
		route.team = converter.String(m.TeamID.ValueString())
	}
	return route, nil
}

func dashboardWidgetIDOf(m *dashboardWidgetModel) (*uuid.UUID, error) {
	id, err := uuid.Parse(m.ID.ValueString())
	if err != nil {
		return nil, fmt.Errorf("invalid widget id %q: %w", m.ID.ValueString(), err)
	}
	return &id, nil
}

// dashboardWidgetConflictTimeout bounds how long a write retries a version conflict.
var dashboardWidgetConflictTimeout = 2 * time.Minute

// dashboardWidgetConflictMarker is the exception the service raises when a widget
// write loses against another write to the same dashboard.
const dashboardWidgetConflictMarker = "WidgetETagConflictException"

// dashboardWidgetRetryOnConflict runs f again, until it succeeds, fails with another
// error or the timeout (or ctx) ends, while the service reports a version conflict.
func dashboardWidgetRetryOnConflict(ctx context.Context, f func() error) error {
	return utils.RetryOnCondition(ctx, dashboardWidgetConflictTimeout, f, func(err error) bool {
		return utils.ResponseContainsStatusMessage(err, dashboardWidgetConflictMarker)
	})
}

func (r *DashboardWidgetResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan dashboardWidgetModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	route, err := dashboardWidgetRouteOf(&plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid dashboard widget configuration", err.Error())
		return
	}

	defer dashboardWidgetLock(route.dashboardID.String())()

	var created *azdodashboard.Widget
	err = dashboardWidgetRetryOnConflict(ctx, func() error {
		var createErr error
		created, createErr = r.client.DashboardClient.CreateWidget(ctx, azdodashboard.CreateWidgetArgs{
			Widget:      dashboardWidgetExpand(&plan),
			Project:     route.project,
			Team:        route.team,
			DashboardId: route.dashboardID,
		})
		return createErr
	})
	if err != nil {
		resp.Diagnostics.AddError("Creating dashboard widget in Azure DevOps", err.Error())
		return
	}
	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Creating dashboard widget in Azure DevOps", "the service returned no widget id")
		return
	}

	// The service is eventually consistent after a write and its write response is
	// partial: the state is built from a read that shows what was written.
	plan.ID = types.StringValue(created.Id.String())
	settled, err := dashboardWidgetAwait(ctx, r.client, azdodashboard.GetWidgetArgs{
		Project: route.project, Team: route.team, DashboardId: route.dashboardID, WidgetId: created.Id,
	}, dashboardWidgetExpand(&plan))
	if err != nil {
		// The widget exists: keep its identity in state (the resource is tainted) so a
		// later apply replaces it instead of leaving it behind.
		for name, value := range map[string]types.String{"id": plan.ID, "project_id": plan.ProjectID, "team_id": plan.TeamID, "dashboard_id": plan.DashboardID} {
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), value)...)
		}
		resp.Diagnostics.AddError("Reading the new dashboard widget from Azure DevOps", err.Error())
		return
	}
	dashboardWidgetFlatten(settled, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *DashboardWidgetResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state dashboardWidgetModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	route, err := dashboardWidgetRouteOf(&state)
	if err != nil {
		resp.Diagnostics.AddError("Invalid dashboard widget state", err.Error())
		return
	}
	widgetID, err := dashboardWidgetIDOf(&state)
	if err != nil {
		resp.Diagnostics.AddError("Invalid dashboard widget state", err.Error())
		return
	}

	widget, err := r.client.DashboardClient.GetWidget(ctx, azdodashboard.GetWidgetArgs{
		Project:     route.project,
		Team:        route.team,
		DashboardId: route.dashboardID,
		WidgetId:    widgetID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Reading dashboard widget from Azure DevOps", err.Error())
		return
	}
	if widget == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	dashboardWidgetFlatten(widget, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *DashboardWidgetResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state dashboardWidgetModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID

	route, err := dashboardWidgetRouteOf(&plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid dashboard widget configuration", err.Error())
		return
	}
	widgetID, err := dashboardWidgetIDOf(&state)
	if err != nil {
		resp.Diagnostics.AddError("Invalid dashboard widget state", err.Error())
		return
	}

	defer dashboardWidgetLock(route.dashboardID.String())()

	getArgs := azdodashboard.GetWidgetArgs{Project: route.project, Team: route.team, DashboardId: route.dashboardID, WidgetId: widgetID}
	body := dashboardWidgetExpand(&plan)
	body.Id = widgetID

	// The service rejects a replace that does not carry the current version tokens of
	// the widget and of its dashboard. Every attempt takes them from a fresh read, so
	// a change to the dashboard in between (another widget, say) only costs a retry.
	err = dashboardWidgetRetryOnConflict(ctx, func() error {
		current, getErr := r.client.DashboardClient.GetWidget(ctx, getArgs)
		if getErr != nil {
			return getErr
		}
		if current == nil {
			return fmt.Errorf("the service returned no widget")
		}
		attempt := *body
		attempt.ETag = current.ETag
		if current.Dashboard != nil {
			attempt.Dashboard = &azdodashboard.Dashboard{ETag: current.Dashboard.ETag}
		}
		_, replaceErr := r.client.DashboardClient.ReplaceWidget(ctx, azdodashboard.ReplaceWidgetArgs{
			Widget:      &attempt,
			Project:     route.project,
			Team:        route.team,
			DashboardId: route.dashboardID,
			WidgetId:    widgetID,
		})
		return replaceErr
	})
	if err != nil {
		resp.Diagnostics.AddError("Updating dashboard widget in Azure DevOps", err.Error())
		return
	}

	// The write response is partial and a read can still show the old widget: state
	// is built from a read that shows what was written.
	settled, err := dashboardWidgetAwait(ctx, r.client, getArgs, body)
	if err != nil {
		resp.Diagnostics.AddError("Reading the updated dashboard widget from Azure DevOps", err.Error())
		return
	}
	dashboardWidgetFlatten(settled, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *DashboardWidgetResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state dashboardWidgetModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	route, err := dashboardWidgetRouteOf(&state)
	if err != nil {
		resp.Diagnostics.AddError("Invalid dashboard widget state", err.Error())
		return
	}
	widgetID, err := dashboardWidgetIDOf(&state)
	if err != nil {
		resp.Diagnostics.AddError("Invalid dashboard widget state", err.Error())
		return
	}

	defer dashboardWidgetLock(route.dashboardID.String())()

	err = dashboardWidgetRetryOnConflict(ctx, func() error {
		_, deleteErr := r.client.DashboardClient.DeleteWidget(ctx, azdodashboard.DeleteWidgetArgs{
			Project:     route.project,
			Team:        route.team,
			DashboardId: route.dashboardID,
			WidgetId:    widgetID,
		})
		return deleteErr
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Deleting dashboard widget in Azure DevOps", err.Error())
	}
}

// ImportState accepts <projectId>/<dashboardId>/<widgetId> for a project dashboard
// and <projectId>/<teamId>/<dashboardId>/<widgetId> for a team dashboard; Read then
// fills in the rest.
func (r *DashboardWidgetResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) < 3 || len(parts) > 4 {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			fmt.Sprintf("Unexpected ID format (%q), expected: <projectId>/<dashboardId>/<widgetId> or <projectId>/<teamId>/<dashboardId>/<widgetId>", req.ID),
		)
		return
	}
	for _, p := range parts {
		if p == "" {
			resp.Diagnostics.AddError("Invalid Import ID", fmt.Sprintf("Import ID %q has an empty segment", req.ID))
			return
		}
	}

	projectID, rest := parts[0], parts[1:]
	teamID := types.StringNull()
	if len(rest) == 3 {
		teamID, rest = types.StringValue(rest[0]), rest[1:]
	}
	dashboardID, widgetID := rest[0], rest[1]
	if _, err := uuid.Parse(dashboardID); err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", fmt.Sprintf("dashboard id %q is not a UUID", dashboardID))
		return
	}
	if _, err := uuid.Parse(widgetID); err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", fmt.Sprintf("widget id %q is not a UUID", widgetID))
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_id"), teamID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("dashboard_id"), dashboardID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), widgetID)...)
}
