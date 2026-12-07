package testplan

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestCaseSuitesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestCaseSuitesDataSource)(nil)
)

// TestCaseSuitesDataSource is the terraform-plugin-framework implementation of the
// betterado_test_case_suites data source: the test suites that contain a test case.
type TestCaseSuitesDataSource struct {
	client *client.AggregatedClient
}

// NewTestCaseSuitesDataSource returns a new datasource.DataSource for betterado_test_case_suites.
func NewTestCaseSuitesDataSource() datasource.DataSource {
	return &TestCaseSuitesDataSource{}
}

type testCaseSuitesDataModel struct {
	ID         types.String `tfsdk:"id"`
	TestCaseID types.Int64  `tfsdk:"test_case_id"`
	Suites     types.List   `tfsdk:"suites"`
}

func (d *TestCaseSuitesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_case_suites"
}

func (d *TestCaseSuitesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to find the test suites that contain a test case, for example to see what a change to the test case affects. The lookup spans the organization.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source: the test case id.",
			},
			"test_case_id": schema.Int64Attribute{
				Required:    true,
				Description: "The id of the test case work item.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"suites": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The test suites that contain the test case; empty when none does.",
				NestedObject: schema.NestedAttributeObject{Attributes: testSuiteListNestedAttributes()},
			},
		},
	}
}

func (d *TestCaseSuitesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *TestCaseSuitesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testCaseSuitesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	testCaseID := int(model.TestCaseID.ValueInt64())
	suites, err := d.client.TestPlanClient.GetSuitesByTestCaseId(ctx, testplan.GetSuitesByTestCaseIdArgs{TestCaseId: &testCaseID})
	if err != nil {
		resp.Diagnostics.AddError("Error listing the test suites of a test case", err.Error())
		return
	}

	var found []testplan.TestSuite
	if suites != nil {
		found = *suites
	}
	list, diags := flattenTestSuiteList(ctx, found)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(strconv.Itoa(testCaseID))
	model.Suites = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
