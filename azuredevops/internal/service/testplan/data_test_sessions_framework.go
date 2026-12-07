package testplan

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestSessionsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestSessionsDataSource)(nil)
)

// testSessionsSources is every session source the service accepts as a filter.
var testSessionsSources = []string{
	string(test.TestSessionSourceValues.Unknown),
	string(test.TestSessionSourceValues.XtDesktop),
	string(test.TestSessionSourceValues.FeedbackDesktop),
	string(test.TestSessionSourceValues.XtWeb),
	string(test.TestSessionSourceValues.FeedbackWeb),
	string(test.TestSessionSourceValues.XtDesktop2),
	string(test.TestSessionSourceValues.SessionInsightsForAll),
}

// TestSessionsDataSource is the framework data source for betterado_test_sessions:
// the exploratory test sessions of a project or team.
type TestSessionsDataSource struct {
	client *client.AggregatedClient
}

// NewTestSessionsDataSource returns the data source for betterado_test_sessions.
func NewTestSessionsDataSource() datasource.DataSource {
	return &TestSessionsDataSource{}
}

// testSessionsModel is the state model for betterado_test_sessions.
type testSessionsModel struct {
	ID                           types.String      `tfsdk:"id"`
	ProjectID                    types.String      `tfsdk:"project_id"`
	Team                         types.String      `tfsdk:"team"`
	Period                       types.Int64       `tfsdk:"period"`
	AllSessions                  types.Bool        `tfsdk:"all_sessions"`
	IncludeAllProperties         types.Bool        `tfsdk:"include_all_properties"`
	IncludeOnlyCompletedSessions types.Bool        `tfsdk:"include_only_completed_sessions"`
	Source                       types.String      `tfsdk:"source"`
	Sessions                     []testSessionItem `tfsdk:"sessions"`
}

// testSessionItem is one session in the sessions list.
type testSessionItem struct {
	ID               types.String `tfsdk:"id"`
	Title            types.String `tfsdk:"title"`
	State            types.String `tfsdk:"state"`
	Source           types.String `tfsdk:"source"`
	Comment          types.String `tfsdk:"comment"`
	AreaPath         types.String `tfsdk:"area_path"`
	OwnerID          types.String `tfsdk:"owner_id"`
	OwnerDisplayName types.String `tfsdk:"owner_display_name"`
	StartDate        types.String `tfsdk:"start_date"`
	EndDate          types.String `tfsdk:"end_date"`
	LastUpdatedDate  types.String `tfsdk:"last_updated_date"`
	Revision         types.Int64  `tfsdk:"revision"`
	URL              types.String `tfsdk:"url"`
}

func (d *TestSessionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_test_sessions"
}

func (d *TestSessionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the exploratory test sessions of an Azure DevOps project, optionally scoped to a team.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The data source ID, `<project_id>` or `<project_id>/<team>` when a team is set.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project to list test sessions for.",
			},
			"team": schema.StringAttribute{
				Optional:    true,
				Description: "The ID or name of the team to list test sessions for. When unset the project's default team is used.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"period": schema.Int64Attribute{
				Optional:    true,
				Description: "Only list sessions from the last this many days.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"all_sessions": schema.BoolAttribute{
				Optional:    true,
				Description: "When `true`, list the sessions of all users; otherwise only those of the calling identity.",
			},
			"include_all_properties": schema.BoolAttribute{
				Optional:    true,
				Description: "When `true`, the service returns every property of each session instead of the short form.",
			},
			"include_only_completed_sessions": schema.BoolAttribute{
				Optional:    true,
				Description: "When `true`, only list sessions in the completed state.",
			},
			"source": schema.StringAttribute{
				Optional:    true,
				Description: "Only list sessions created from this source, for example `xtWeb`.",
				Validators:  []validator.String{stringvalidator.OneOf(testSessionsSources...)},
			},
			"sessions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The matching test sessions.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                 schema.StringAttribute{Computed: true, Description: "The test session ID."},
						"title":              schema.StringAttribute{Computed: true, Description: "The session title."},
						"state":              schema.StringAttribute{Computed: true, Description: "The session state, for example `inProgress`."},
						"source":             schema.StringAttribute{Computed: true, Description: "The session source, for example `xtWeb`."},
						"comment":            schema.StringAttribute{Computed: true, Description: "The comment stored with the session."},
						"area_path":          schema.StringAttribute{Computed: true, Description: "The area path of the session."},
						"owner_id":           schema.StringAttribute{Computed: true, Description: "The ID of the session owner."},
						"owner_display_name": schema.StringAttribute{Computed: true, Description: "The display name of the session owner."},
						"start_date":         schema.StringAttribute{Computed: true, Description: "When the session started, RFC3339 UTC."},
						"end_date":           schema.StringAttribute{Computed: true, Description: "When the session ended, RFC3339 UTC."},
						"last_updated_date":  schema.StringAttribute{Computed: true, Description: "When the session was last updated, RFC3339 UTC."},
						"revision":           schema.Int64Attribute{Computed: true, Description: "The session revision."},
						"url":                schema.StringAttribute{Computed: true, Description: "The REST URL of the session."},
					},
				},
			},
		},
	}
}

func (d *TestSessionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := testListConfigure(req, resp); agg != nil {
		d.client = agg
	}
}

func (d *TestSessionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}

	var config testSessionsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := config.ProjectID.ValueString()
	args := test.GetTestSessionsArgs{Project: &projectID}
	id := projectID
	if !config.Team.IsNull() {
		args.Team = converter.ToPtr(config.Team.ValueString())
		id = projectID + "/" + config.Team.ValueString()
	}
	if !config.Period.IsNull() {
		args.Period = converter.ToPtr(int(config.Period.ValueInt64()))
	}
	if !config.AllSessions.IsNull() {
		args.AllSessions = converter.ToPtr(config.AllSessions.ValueBool())
	}
	if !config.IncludeAllProperties.IsNull() {
		args.IncludeAllProperties = converter.ToPtr(config.IncludeAllProperties.ValueBool())
	}
	if !config.IncludeOnlyCompletedSessions.IsNull() {
		args.IncludeOnlyCompletedSessions = converter.ToPtr(config.IncludeOnlyCompletedSessions.ValueBool())
	}
	if !config.Source.IsNull() {
		args.Source = converter.ToPtr(test.TestSessionSource(config.Source.ValueString()))
	}

	sessions, err := d.client.TestClient.GetTestSessions(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error listing test sessions", fmt.Sprintf("Listing test sessions of project %s failed: %v", projectID, err))
		return
	}

	config.ID = types.StringValue(id)
	config.Sessions = flattenTestSessionItems(sessions)
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// flattenTestSessionItems maps API sessions to list items. A nil list is an
// empty one.
func flattenTestSessionItems(sessions *[]test.TestSession) []testSessionItem {
	items := make([]testSessionItem, 0)
	if sessions == nil {
		return items
	}
	for i := range *sessions {
		s := &(*sessions)[i]
		item := testSessionItem{
			ID:               types.StringValue(""),
			Title:            types.StringValue(testListString(s.Title)),
			State:            types.StringValue(""),
			Source:           types.StringValue(""),
			Comment:          types.StringValue(testListString(s.Comment)),
			AreaPath:         types.StringValue(""),
			OwnerID:          types.StringValue(""),
			OwnerDisplayName: types.StringValue(""),
			StartDate:        types.StringValue(testListTime(s.StartDate)),
			EndDate:          types.StringValue(testListTime(s.EndDate)),
			LastUpdatedDate:  types.StringValue(testListTime(s.LastUpdatedDate)),
			Revision:         types.Int64Value(testListInt64(s.Revision)),
			URL:              types.StringValue(testListString(s.Url)),
		}
		if s.Id != nil {
			item.ID = types.StringValue(strconv.Itoa(*s.Id))
		}
		if s.State != nil {
			item.State = types.StringValue(string(*s.State))
		}
		if s.Source != nil {
			item.Source = types.StringValue(string(*s.Source))
		}
		if s.Area != nil {
			item.AreaPath = types.StringValue(testListString(s.Area.Name))
		}
		if s.Owner != nil {
			item.OwnerID = types.StringValue(testListString(s.Owner.Id))
			item.OwnerDisplayName = types.StringValue(testListString(s.Owner.DisplayName))
		}
		items = append(items, item)
	}
	return items
}
