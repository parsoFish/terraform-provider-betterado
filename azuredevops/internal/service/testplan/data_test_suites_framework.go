package testplan

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestSuitesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestSuitesDataSource)(nil)
)

// testSuitesMaxPages bounds the continuation-token loop so a service that keeps
// answering a token cannot hold a plan forever.
const testSuitesMaxPages = 1000

// TestSuitesDataSource is the terraform-plugin-framework implementation of the
// betterado_test_suites data source.
type TestSuitesDataSource struct {
	client *client.AggregatedClient
}

// NewTestSuitesDataSource returns a new datasource.DataSource for betterado_test_suites.
func NewTestSuitesDataSource() datasource.DataSource {
	return &TestSuitesDataSource{}
}

func (d *TestSuitesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_suites"
}

func (d *TestSuitesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the test suites of a test plan, flat. Every suite carries its parent_suite_id, which gives the tree.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project id and the plan id, joined by a slash.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id or name of the project.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"plan_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the test plan.",
			},
			"suites": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The test suites of the plan, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":              schema.StringAttribute{Computed: true, Description: "The suite id."},
						"name":            schema.StringAttribute{Computed: true, Description: "The suite name."},
						"suite_type":      schema.StringAttribute{Computed: true, Description: "The suite type: staticTestSuite, dynamicTestSuite or requirementTestSuite."},
						"parent_suite_id": schema.StringAttribute{Computed: true, Description: "The id of the parent suite, empty for the root suite."},
						"query_string":    schema.StringAttribute{Computed: true, Description: "The query of a dynamic suite, empty for the other types."},
						"requirement_id":  schema.StringAttribute{Computed: true, Description: "The id of the requirement work item of a requirement suite, empty for the other types."},
						"has_children":    schema.BoolAttribute{Computed: true, Description: "Whether the suite has child suites."},
						"revision":        schema.Int64Attribute{Computed: true, Description: "The revision of the suite."},
					},
				},
			},
		},
	}
}

func (d *TestSuitesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// testSuitesItemModel is one entry of the suites attribute.
type testSuitesItemModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	SuiteType     types.String `tfsdk:"suite_type"`
	ParentSuiteID types.String `tfsdk:"parent_suite_id"`
	QueryString   types.String `tfsdk:"query_string"`
	RequirementID types.String `tfsdk:"requirement_id"`
	HasChildren   types.Bool   `tfsdk:"has_children"`
	Revision      types.Int64  `tfsdk:"revision"`
}

// testSuitesModel is the Terraform state model for betterado_test_suites.
type testSuitesModel struct {
	ID        types.String          `tfsdk:"id"`
	ProjectID types.String          `tfsdk:"project_id"`
	PlanID    types.String          `tfsdk:"plan_id"`
	Suites    []testSuitesItemModel `tfsdk:"suites"`
}

func (d *TestSuitesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testSuitesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	planID, err := strconv.Atoi(model.PlanID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid plan_id", fmt.Sprintf("plan_id must be a numeric string: %s", err.Error()))
		return
	}

	suites, err := listTestSuitesAllPages(ctx, d.client.TestPlanClient, projectID, planID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading test suites", err.Error())
		return
	}

	model.ID = types.StringValue(projectID + "/" + strconv.Itoa(planID))
	model.Suites = flattenTestSuitesList(suites)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// listTestSuitesAllPages follows the continuation token until the service has returned
// every suite of the plan. The flat list is requested: the parent id gives the tree.
func listTestSuitesAllPages(ctx context.Context, c testplan.Client, projectID string, planID int) ([]testplan.TestSuite, error) {
	var all []testplan.TestSuite
	asTree := false
	var token *string
	for page := 0; page < testSuitesMaxPages; page++ {
		res, err := c.GetTestSuitesForPlan(ctx, testplan.GetTestSuitesForPlanArgs{
			Project:           &projectID,
			PlanId:            &planID,
			AsTreeView:        &asTree,
			ContinuationToken: token,
		})
		if err != nil {
			return nil, err
		}
		if res == nil {
			return all, nil
		}
		all = append(all, res.Value...)
		if res.ContinuationToken == "" {
			return all, nil
		}
		next := res.ContinuationToken
		token = &next
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	return nil, fmt.Errorf("the service kept returning a continuation token after %d pages", testSuitesMaxPages)
}

// flattenTestSuitesList maps the API response to the state entries.
func flattenTestSuitesList(suites []testplan.TestSuite) []testSuitesItemModel {
	items := make([]testSuitesItemModel, 0, len(suites))
	for _, s := range suites {
		item := testSuitesItemModel{
			ID:            types.StringValue(""),
			Name:          types.StringValue(converter.ToString(s.Name, "")),
			SuiteType:     types.StringValue(""),
			ParentSuiteID: types.StringValue(""),
			QueryString:   types.StringValue(converter.ToString(s.QueryString, "")),
			RequirementID: types.StringValue(""),
			HasChildren:   types.BoolValue(s.HasChildren != nil && *s.HasChildren),
			Revision:      types.Int64Value(0),
		}
		if s.Id != nil {
			item.ID = types.StringValue(strconv.Itoa(*s.Id))
		}
		if s.SuiteType != nil {
			item.SuiteType = types.StringValue(string(*s.SuiteType))
		}
		if s.ParentSuite != nil && s.ParentSuite.Id != nil {
			item.ParentSuiteID = types.StringValue(strconv.Itoa(*s.ParentSuite.Id))
		}
		if s.RequirementId != nil {
			item.RequirementID = types.StringValue(strconv.Itoa(*s.RequirementId))
		}
		if s.Revision != nil {
			item.Revision = types.Int64Value(int64(*s.Revision))
		}
		items = append(items, item)
	}
	return items
}
