package dashboard

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*DashboardsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*DashboardsDataSource)(nil)
)

// DashboardsDataSource is the terraform-plugin-framework implementation of the
// betterado_dashboards data source: the dashboards of a project or a team.
type DashboardsDataSource struct {
	client *client.AggregatedClient
}

// NewDashboardsDataSource returns a new datasource.DataSource for betterado_dashboards.
func NewDashboardsDataSource() datasource.DataSource {
	return &DashboardsDataSource{}
}

// dashboardsDSModel is the Terraform model of betterado_dashboards.
type dashboardsDSModel struct {
	ID         types.String `tfsdk:"id"`
	ProjectID  types.String `tfsdk:"project_id"`
	TeamID     types.String `tfsdk:"team_id"`
	Dashboards types.List   `tfsdk:"dashboards"`
}

// dashboardsDSEntry is one element of the dashboards attribute.
type dashboardsDSEntry struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	RefreshInterval types.Int64  `tfsdk:"refresh_interval"`
	Position        types.Int64  `tfsdk:"position"`
	GroupID         types.String `tfsdk:"group_id"`
	OwnerID         types.String `tfsdk:"owner_id"`
	DashboardScope  types.String `tfsdk:"dashboard_scope"`
	ETag            types.String `tfsdk:"etag"`
	ModifiedBy      types.String `tfsdk:"modified_by"`
	ModifiedDate    types.String `tfsdk:"modified_date"`
}

var dashboardsDSEntryAttrTypes = map[string]attr.Type{
	"id":               types.StringType,
	"name":             types.StringType,
	"description":      types.StringType,
	"refresh_interval": types.Int64Type,
	"position":         types.Int64Type,
	"group_id":         types.StringType,
	"owner_id":         types.StringType,
	"dashboard_scope":  types.StringType,
	"etag":             types.StringType,
	"modified_by":      types.StringType,
	"modified_date":    types.StringType,
}

func (d *DashboardsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dashboards"
}

func (d *DashboardsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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
	d.client = agg
}

func (d *DashboardsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.Attribute { return schema.StringAttribute{Computed: true, Description: desc} }
	num := func(desc string) schema.Attribute { return schema.Int64Attribute{Computed: true, Description: desc} }

	resp.Schema = schema.Schema{
		Description: "Use this data source to list the dashboards of an Azure DevOps project, or of one team in it. " +
			"Without `team_id` the service returns the dashboards of every team in the project together with the project-scoped ones.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project ID, followed by `/<team_id>` when a team was given.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project to list the dashboards of.",
			},
			"team_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID or name of the team to list the dashboards of. Leave it unset to list the dashboards of the whole project.",
			},
			"dashboards": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The dashboards, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":               str("The ID of the dashboard."),
						"name":             str("The name of the dashboard."),
						"description":      str("The description of the dashboard."),
						"refresh_interval": num("The interval, in minutes, at which a client refreshes the dashboard automatically (0 disables it)."),
						"position":         num("The position of the dashboard within its dashboard group."),
						"group_id":         str("The ID of the group of the dashboard: the team for a team dashboard, empty for a project dashboard."),
						"owner_id":         str("The ID of the owner of the dashboard: the team for a team dashboard, a user for a project dashboard."),
						"dashboard_scope":  str("The scope of the dashboard storage and permissions (`project_Team`, `project` or `collection_User`)."),
						"etag":             str("The version token of the dashboard, used for edit collision detection."),
						"modified_by":      str("The ID of the identity that last modified the dashboard."),
						"modified_date":    str("When the dashboard was last modified, as an RFC 3339 timestamp."),
					},
				},
			},
		},
	}
}

func (d *DashboardsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_dashboards data source Read: provider client not configured")
		return
	}

	var model dashboardsDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	args := azdodashboard.GetDashboardsByProjectArgs{Project: &project}
	id := project
	if !model.TeamID.IsNull() && model.TeamID.ValueString() != "" {
		team := model.TeamID.ValueString()
		args.Team = &team
		id = project + "/" + team
	}

	got, err := d.client.DashboardClient.GetDashboardsByProject(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Reading dashboards from Azure DevOps", fmt.Sprintf("listing the dashboards of %s: %s", id, err))
		return
	}
	if got == nil {
		resp.Diagnostics.AddError("Reading dashboards from Azure DevOps", fmt.Sprintf("the service returned no dashboard list for %s", id))
		return
	}

	list, diags := dashboardsDSFlatten(ctx, *got)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(id)
	model.Dashboards = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// dashboardsDSFlatten converts the dashboards returned by the service to the
// dashboards attribute. A field the service omits is null.
func dashboardsDSFlatten(ctx context.Context, in []azdodashboard.Dashboard) (types.List, diag.Diagnostics) {
	entries := make([]dashboardsDSEntry, 0, len(in))
	for i := range in {
		d := &in[i]
		entry := dashboardsDSEntry{
			ID:              dashboardsDSUUID(d.Id),
			Name:            types.StringPointerValue(d.Name),
			Description:     types.StringPointerValue(d.Description),
			RefreshInterval: dashboardsDSInt(d.RefreshInterval),
			Position:        dashboardsDSInt(d.Position),
			GroupID:         dashboardsDSUUID(d.GroupId),
			OwnerID:         dashboardsDSUUID(d.OwnerId),
			DashboardScope:  types.StringNull(),
			ETag:            types.StringPointerValue(d.ETag),
			ModifiedBy:      dashboardsDSUUID(d.ModifiedBy),
			ModifiedDate:    types.StringNull(),
		}
		if d.DashboardScope != nil {
			entry.DashboardScope = types.StringValue(string(*d.DashboardScope))
		}
		if d.ModifiedDate != nil && !d.ModifiedDate.Time.IsZero() {
			entry.ModifiedDate = types.StringValue(d.ModifiedDate.Time.UTC().Format(time.RFC3339Nano))
		}
		entries = append(entries, entry)
	}
	return types.ListValueFrom(ctx, types.ObjectType{AttrTypes: dashboardsDSEntryAttrTypes}, entries)
}

func dashboardsDSInt(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

func dashboardsDSUUID(v *uuid.UUID) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(v.String())
}
