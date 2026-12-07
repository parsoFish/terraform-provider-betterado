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
	_ datasource.DataSource              = (*TestRunsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestRunsDataSource)(nil)
)

// TestRunsDataSource is the framework data source for betterado_test_runs: the
// test runs of a project, optionally filtered by build, plan, owner or whether
// the run is automated.
type TestRunsDataSource struct {
	client *client.AggregatedClient
}

// NewTestRunsDataSource returns the data source for betterado_test_runs.
func NewTestRunsDataSource() datasource.DataSource {
	return &TestRunsDataSource{}
}

// testRunsModel is the state model for betterado_test_runs.
type testRunsModel struct {
	ID        types.String  `tfsdk:"id"`
	ProjectID types.String  `tfsdk:"project_id"`
	BuildURI  types.String  `tfsdk:"build_uri"`
	PlanID    types.String  `tfsdk:"plan_id"`
	Owner     types.String  `tfsdk:"owner"`
	Automated types.Bool    `tfsdk:"automated"`
	Top       types.Int64   `tfsdk:"top"`
	Runs      []testRunItem `tfsdk:"runs"`
}

// testRunItem is one run in the runs list.
type testRunItem struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	State           types.String `tfsdk:"state"`
	IsAutomated     types.Bool   `tfsdk:"is_automated"`
	TotalTests      types.Int64  `tfsdk:"total_tests"`
	PassedTests     types.Int64  `tfsdk:"passed_tests"`
	FailedTests     types.Int64  `tfsdk:"failed_tests"`
	IncompleteTests types.Int64  `tfsdk:"incomplete_tests"`
	BuildID         types.String `tfsdk:"build_id"`
	PlanID          types.String `tfsdk:"plan_id"`
	StartedDate     types.String `tfsdk:"started_date"`
	CompletedDate   types.String `tfsdk:"completed_date"`
	URL             types.String `tfsdk:"url"`
	WebAccessURL    types.String `tfsdk:"web_access_url"`
}

func (d *TestRunsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_test_runs"
}

func (d *TestRunsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the test runs of an Azure DevOps project, optionally filtered by build, test plan, owner or automation.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The data source ID, the project the runs were listed for.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project to list test runs for.",
			},
			"build_uri": schema.StringAttribute{
				Optional:    true,
				Description: "Only list runs that used the build with this URI, for example `vstfs:///Build/Build/42`.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"plan_id": schema.StringAttribute{
				Optional:    true,
				Description: "Only list runs that belong to the test plan with this numeric ID.",
			},
			"owner": schema.StringAttribute{
				Optional:    true,
				Description: "Only list runs owned by this identity (a team foundation ID).",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"automated": schema.BoolAttribute{
				Optional:    true,
				Description: "When `true`, only list automated runs.",
			},
			"top": schema.Int64Attribute{
				Optional:    true,
				Description: "The maximum number of runs to return. When unset, every run is listed.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"runs": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The matching test runs.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":               schema.StringAttribute{Computed: true, Description: "The test run ID."},
						"name":             schema.StringAttribute{Computed: true, Description: "The test run name."},
						"state":            schema.StringAttribute{Computed: true, Description: "The test run state."},
						"is_automated":     schema.BoolAttribute{Computed: true, Description: "Whether the run is automated."},
						"total_tests":      schema.Int64Attribute{Computed: true, Description: "The total number of tests in the run."},
						"passed_tests":     schema.Int64Attribute{Computed: true, Description: "The number of passed tests."},
						"failed_tests":     schema.Int64Attribute{Computed: true, Description: "The number of failed (unanalyzed) tests."},
						"incomplete_tests": schema.Int64Attribute{Computed: true, Description: "The number of incomplete tests."},
						"build_id":         schema.StringAttribute{Computed: true, Description: "The ID of the build the run used, empty when none."},
						"plan_id":          schema.StringAttribute{Computed: true, Description: "The ID of the test plan the run belongs to, empty when none."},
						"started_date":     schema.StringAttribute{Computed: true, Description: "When the run started, RFC3339 UTC."},
						"completed_date":   schema.StringAttribute{Computed: true, Description: "When the run completed, RFC3339 UTC."},
						"url":              schema.StringAttribute{Computed: true, Description: "The REST URL of the run."},
						"web_access_url":   schema.StringAttribute{Computed: true, Description: "The web URL of the run."},
					},
				},
			},
		},
	}
}

func (d *TestRunsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := testListConfigure(req, resp); agg != nil {
		d.client = agg
	}
}

func (d *TestRunsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}

	var config testRunsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := config.ProjectID.ValueString()
	filter := test.GetTestRunsArgs{Project: &projectID}
	if !config.BuildURI.IsNull() {
		filter.BuildUri = converter.ToPtr(config.BuildURI.ValueString())
	}
	if !config.Owner.IsNull() {
		filter.Owner = converter.ToPtr(config.Owner.ValueString())
	}
	if !config.Automated.IsNull() {
		filter.Automated = converter.ToPtr(config.Automated.ValueBool())
	}
	if !config.PlanID.IsNull() {
		planID, err := testListNumericID("plan_id", config.PlanID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Invalid plan_id", err.Error())
			return
		}
		filter.PlanId = &planID
	}
	limit := 0
	if !config.Top.IsNull() {
		limit = int(config.Top.ValueInt64())
	}

	runs, err := d.listRuns(ctx, filter, limit)
	if err != nil {
		resp.Diagnostics.AddError("Error listing test runs", fmt.Sprintf("Listing test runs of project %s failed: %v", projectID, err))
		return
	}

	config.ID = types.StringValue(projectID)
	config.Runs = flattenTestRunItems(runs)
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// listRuns reads the runs matching filter. With limit > 0 it returns at most
// limit runs; with limit 0 it walks every page.
func (d *TestRunsDataSource) listRuns(ctx context.Context, filter test.GetTestRunsArgs, limit int) ([]test.TestRun, error) {
	runs := make([]test.TestRun, 0)
	for page := 0; page < testListMaxPages; page++ {
		pageSize := testListPageSize
		if limit > 0 && limit-len(runs) < pageSize {
			pageSize = limit - len(runs)
		}
		args := filter
		args.Skip = converter.ToPtr(len(runs))
		args.Top = converter.ToPtr(pageSize)

		got, err := d.client.TestClient.GetTestRuns(ctx, args)
		if err != nil {
			return nil, err
		}
		if got == nil {
			return runs, nil
		}
		runs = append(runs, *got...)
		if len(*got) < pageSize || (limit > 0 && len(runs) >= limit) {
			return runs, nil
		}
	}
	return nil, fmt.Errorf("the service kept returning full pages after %d pages; narrow the listing with a filter or `top`", testListMaxPages)
}

// flattenTestRunItems maps API runs to list items.
func flattenTestRunItems(runs []test.TestRun) []testRunItem {
	items := make([]testRunItem, 0, len(runs))
	for i := range runs {
		r := &runs[i]
		item := testRunItem{
			ID:              types.StringValue(""),
			Name:            types.StringValue(testListString(r.Name)),
			State:           types.StringValue(testListString(r.State)),
			IsAutomated:     types.BoolValue(r.IsAutomated != nil && *r.IsAutomated),
			TotalTests:      types.Int64Value(testListInt64(r.TotalTests)),
			PassedTests:     types.Int64Value(testListInt64(r.PassedTests)),
			FailedTests:     types.Int64Value(testListInt64(r.UnanalyzedTests)),
			IncompleteTests: types.Int64Value(testListInt64(r.IncompleteTests)),
			BuildID:         types.StringValue(""),
			PlanID:          types.StringValue(""),
			StartedDate:     types.StringValue(testListTime(r.StartedDate)),
			CompletedDate:   types.StringValue(testListTime(r.CompletedDate)),
			URL:             types.StringValue(testListString(r.Url)),
			WebAccessURL:    types.StringValue(testListString(r.WebAccessUrl)),
		}
		if r.Id != nil {
			item.ID = types.StringValue(strconv.Itoa(*r.Id))
		}
		if r.Build != nil {
			item.BuildID = types.StringValue(testListString(r.Build.Id))
		}
		if r.Plan != nil {
			item.PlanID = types.StringValue(testListString(r.Plan.Id))
		}
		items = append(items, item)
	}
	return items
}
