package testplan

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// testCasesMaxPages bounds the continuation-token loop of the list read.
const testCasesMaxPages = 200

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestCasesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestCasesDataSource)(nil)
)

// TestCasesDataSource is the terraform-plugin-framework implementation of the
// betterado_test_cases data source: the test cases in one test suite.
type TestCasesDataSource struct {
	client *client.AggregatedClient
}

// NewTestCasesDataSource returns a new datasource.DataSource for betterado_test_cases.
func NewTestCasesDataSource() datasource.DataSource {
	return &TestCasesDataSource{}
}

type testCasesDataModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	PlanID    types.Int64  `tfsdk:"plan_id"`
	SuiteID   types.Int64  `tfsdk:"suite_id"`
	TestCases types.List   `tfsdk:"test_cases"`
}

type testCasesItemModel struct {
	WorkItemID       types.String `tfsdk:"work_item_id"`
	WorkItemName     types.String `tfsdk:"work_item_name"`
	Order            types.Int64  `tfsdk:"order"`
	PointAssignments types.List   `tfsdk:"point_assignments"`
}

type testCasesPointModel struct {
	ID                types.String `tfsdk:"id"`
	ConfigurationID   types.String `tfsdk:"configuration_id"`
	ConfigurationName types.String `tfsdk:"configuration_name"`
	TesterID          types.String `tfsdk:"tester_id"`
	TesterName        types.String `tfsdk:"tester_name"`
}

var testCasesPointAttrTypes = map[string]attr.Type{
	"id":                 types.StringType,
	"configuration_id":   types.StringType,
	"configuration_name": types.StringType,
	"tester_id":          types.StringType,
	"tester_name":        types.StringType,
}

var testCasesItemAttrTypes = map[string]attr.Type{
	"work_item_id":      types.StringType,
	"work_item_name":    types.StringType,
	"order":             types.Int64Type,
	"point_assignments": types.ListType{ElemType: types.ObjectType{AttrTypes: testCasesPointAttrTypes}},
}

func (d *TestCasesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_cases"
}

func (d *TestCasesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the test cases of a test suite, with their order and the points (configuration and tester) each is assigned to.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source: `<project_id>/<plan_id>/<suite_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the project the test plan belongs to.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"plan_id": schema.Int64Attribute{
				Required:    true,
				Description: "The id of the test plan.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"suite_id": schema.Int64Attribute{
				Required:    true,
				Description: "The id of the test suite.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"test_cases": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The test cases of the suite, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"work_item_id":   schema.StringAttribute{Computed: true, Description: "The id of the test case work item."},
						"work_item_name": schema.StringAttribute{Computed: true, Description: "The title of the test case work item."},
						"order":          schema.Int64Attribute{Computed: true, Description: "The position of the test case in the suite."},
						"point_assignments": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The test points of the test case in this suite.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"id":                 schema.StringAttribute{Computed: true, Description: "The id of the test point."},
									"configuration_id":   schema.StringAttribute{Computed: true, Description: "The id of the configuration assigned to the point."},
									"configuration_name": schema.StringAttribute{Computed: true, Description: "The name of the configuration assigned to the point."},
									"tester_id":          schema.StringAttribute{Computed: true, Description: "The id of the tester assigned to the point; empty when unassigned."},
									"tester_name":        schema.StringAttribute{Computed: true, Description: "The display name of the tester assigned to the point; empty when unassigned."},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *TestCasesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *TestCasesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testCasesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	planID := int(model.PlanID.ValueInt64())
	suiteID := int(model.SuiteID.ValueInt64())
	cases, err := d.listAll(ctx, projectID, planID, suiteID)
	if err != nil {
		resp.Diagnostics.AddError("Error listing the test cases of a test suite", err.Error())
		return
	}

	list, diags := flattenTestCasesList(ctx, cases)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(projectID + "/" + strconv.Itoa(planID) + "/" + strconv.Itoa(suiteID))
	model.TestCases = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// listAll reads every page of the suite's test cases.
func (d *TestCasesDataSource) listAll(ctx context.Context, projectID string, planID, suiteID int) ([]testplan.TestCase, error) {
	var all []testplan.TestCase
	token := ""
	for page := 0; page < testCasesMaxPages; page++ {
		args := testplan.GetTestCaseListArgs{Project: &projectID, PlanId: &planID, SuiteId: &suiteID}
		if token != "" {
			args.ContinuationToken = &token
		}
		got, err := d.client.TestPlanClient.GetTestCaseList(ctx, args)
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
		token = got.ContinuationToken
	}
	return nil, fmt.Errorf("the service kept returning continuation tokens after %d pages", testCasesMaxPages)
}

// flattenTestCasesList maps the API test cases to the data source list.
func flattenTestCasesList(ctx context.Context, cases []testplan.TestCase) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	items := make([]testCasesItemModel, 0, len(cases))
	for _, tc := range cases {
		item := testCasesItemModel{
			WorkItemID:   types.StringNull(),
			WorkItemName: types.StringNull(),
			Order:        types.Int64Null(),
		}
		if tc.WorkItem != nil {
			item.WorkItemID = testSuiteListInt(tc.WorkItem.Id)
			item.WorkItemName = types.StringPointerValue(tc.WorkItem.Name)
		}
		if tc.Order != nil {
			item.Order = types.Int64Value(int64(*tc.Order))
		}

		points := make([]testCasesPointModel, 0)
		if tc.PointAssignments != nil {
			for _, pa := range *tc.PointAssignments {
				point := testCasesPointModel{
					ID:                testSuiteListInt(pa.Id),
					ConfigurationID:   testSuiteListInt(pa.ConfigurationId),
					ConfigurationName: types.StringPointerValue(pa.ConfigurationName),
					TesterID:          types.StringNull(),
					TesterName:        types.StringNull(),
				}
				if pa.Tester != nil {
					point.TesterID = types.StringPointerValue(pa.Tester.Id)
					point.TesterName = types.StringPointerValue(pa.Tester.DisplayName)
				}
				points = append(points, point)
			}
		}
		pointList, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: testCasesPointAttrTypes}, points)
		diags.Append(d...)
		item.PointAssignments = pointList
		items = append(items, item)
	}
	list, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: testCasesItemAttrTypes}, items)
	diags.Append(d...)
	return list, diags
}
