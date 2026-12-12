package testplan

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestPointsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestPointsDataSource)(nil)
)

// TestPointsDataSource is the terraform-plugin-framework implementation of the
// betterado_test_points data source: the test points (a test case under one
// configuration) of a test suite.
type TestPointsDataSource struct {
	client *client.AggregatedClient
}

// NewTestPointsDataSource returns a new datasource.DataSource for betterado_test_points.
func NewTestPointsDataSource() datasource.DataSource {
	return &TestPointsDataSource{}
}

func (d *TestPointsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_points"
}

func (d *TestPointsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the test points of a test suite: one per test case and configuration, with the assigned tester and the last outcome.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<plan_id>/<suite_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id or name of the project.",
			},
			"plan_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the test plan.",
			},
			"suite_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the test suite.",
			},
			"test_case_id": schema.StringAttribute{
				Optional:    true,
				Description: "Only list the points of this test case.",
			},
			"test_point_ids": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Only list these test points.",
			},
			"is_recursive": schema.BoolAttribute{
				Optional:    true,
				Description: "Also list the points of the child suites.",
			},
			"include_point_details": schema.BoolAttribute{
				Optional:    true,
				Description: "Set to false to ask for the smaller payload with only basic details; the attributes it omits are null.",
			},
			"points": testPointsNestedAttribute("The test points, in the order the service returns them."),
		},
	}
}

func (d *TestPointsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// testPointsDataModel is the Terraform state model for the data source.
type testPointsDataModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	PlanID              types.String `tfsdk:"plan_id"`
	SuiteID             types.String `tfsdk:"suite_id"`
	TestCaseID          types.String `tfsdk:"test_case_id"`
	TestPointIDs        types.List   `tfsdk:"test_point_ids"`
	IsRecursive         types.Bool   `tfsdk:"is_recursive"`
	IncludePointDetails types.Bool   `tfsdk:"include_point_details"`
	Points              types.List   `tfsdk:"points"`
}

func (d *TestPointsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testPointsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	planID, err := testPointsParseID("plan_id", model.PlanID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid plan_id", err.Error())
		return
	}
	suiteID, err := testPointsParseID("suite_id", model.SuiteID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid suite_id", err.Error())
		return
	}
	args := testplan.GetPointsListArgs{Project: &projectID, PlanId: &planID, SuiteId: &suiteID}
	resp.Diagnostics.Append(testPointsFilters(ctx, &model, &args)...)
	if resp.Diagnostics.HasError() {
		return
	}

	points, err := d.testPointsListAll(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading test points", err.Error())
		return
	}

	list, diags := flattenTestPoints(points)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(fmt.Sprintf("%s/%d/%d", projectID, planID, suiteID))
	model.Points = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// testPointsParseID parses a configured numeric id.
func testPointsParseID(attribute, raw string) (int, error) {
	id, err := strconv.Atoi(raw)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("%s must be a positive numeric string, got %q", attribute, raw)
	}
	return id, nil
}

// testPointsFilters copies the optional filters of the configuration onto the request.
func testPointsFilters(ctx context.Context, model *testPointsDataModel, args *testplan.GetPointsListArgs) (diags diag.Diagnostics) {
	if !model.TestCaseID.IsNull() && !model.TestCaseID.IsUnknown() {
		v := model.TestCaseID.ValueString()
		args.TestCaseId = &v
	}
	if !model.TestPointIDs.IsNull() && !model.TestPointIDs.IsUnknown() {
		var ids []string
		diags.Append(model.TestPointIDs.ElementsAs(ctx, &ids, false)...)
		if len(ids) > 0 {
			joined := strings.Join(ids, ",")
			args.TestPointIds = &joined
		}
	}
	if !model.IsRecursive.IsNull() && !model.IsRecursive.IsUnknown() {
		v := model.IsRecursive.ValueBool()
		args.IsRecursive = &v
	}
	if !model.IncludePointDetails.IsNull() && !model.IncludePointDetails.IsUnknown() {
		v := model.IncludePointDetails.ValueBool()
		args.IncludePointDetails = &v
	}
	returnIdentityRef := true
	args.ReturnIdentityRef = &returnIdentityRef
	return diags
}

// testPointsListAll pages through the points of the suite.
func (d *TestPointsDataSource) testPointsListAll(ctx context.Context, args testplan.GetPointsListArgs) ([]testplan.TestPoint, error) {
	all := []testplan.TestPoint{}
	for page := 0; page < testPlansMaxPages; page++ {
		got, err := d.client.TestPlanClient.GetPointsList(ctx, args)
		if err != nil {
			return nil, err
		}
		if got == nil {
			return all, nil
		}
		all = append(all, got.Value...)
		if got.ContinuationToken == "" {
			return all, nil
		}
		next := got.ContinuationToken
		args.ContinuationToken = &next
	}
	return nil, fmt.Errorf("the service kept returning a continuation token after %d pages of test points", testPlansMaxPages)
}
