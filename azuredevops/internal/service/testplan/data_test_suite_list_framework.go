package testplan

import (
	"context"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
)

// The list data sources that return test suites (betterado_test_case_suites and
// betterado_test_suites_recycle_bin) share one nested shape.

// testSuiteListItemModel is one test suite of a list data source.
type testSuiteListItemModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	SuiteType       types.String `tfsdk:"suite_type"`
	PlanID          types.String `tfsdk:"plan_id"`
	PlanName        types.String `tfsdk:"plan_name"`
	ParentSuiteID   types.String `tfsdk:"parent_suite_id"`
	ParentSuiteName types.String `tfsdk:"parent_suite_name"`
	ProjectID       types.String `tfsdk:"project_id"`
	QueryString     types.String `tfsdk:"query_string"`
	RequirementID   types.String `tfsdk:"requirement_id"`
	Revision        types.Int64  `tfsdk:"revision"`
	HasChildren     types.Bool   `tfsdk:"has_children"`
	LastUpdatedDate types.String `tfsdk:"last_updated_date"`
}

var testSuiteListItemAttrTypes = map[string]attr.Type{
	"id":                types.StringType,
	"name":              types.StringType,
	"suite_type":        types.StringType,
	"plan_id":           types.StringType,
	"plan_name":         types.StringType,
	"parent_suite_id":   types.StringType,
	"parent_suite_name": types.StringType,
	"project_id":        types.StringType,
	"query_string":      types.StringType,
	"requirement_id":    types.StringType,
	"revision":          types.Int64Type,
	"has_children":      types.BoolType,
	"last_updated_date": types.StringType,
}

// testSuiteListNestedAttributes returns the attributes of one suite in a list data source.
func testSuiteListNestedAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":                schema.StringAttribute{Computed: true, Description: "The id of the test suite."},
		"name":              schema.StringAttribute{Computed: true, Description: "The name of the test suite."},
		"suite_type":        schema.StringAttribute{Computed: true, Description: "The suite type: `staticTestSuite`, `dynamicTestSuite` or `requirementTestSuite`."},
		"plan_id":           schema.StringAttribute{Computed: true, Description: "The id of the test plan the suite belongs to."},
		"plan_name":         schema.StringAttribute{Computed: true, Description: "The name of the test plan the suite belongs to."},
		"parent_suite_id":   schema.StringAttribute{Computed: true, Description: "The id of the parent suite; empty for a plan's root suite."},
		"parent_suite_name": schema.StringAttribute{Computed: true, Description: "The name of the parent suite; empty for a plan's root suite."},
		"project_id":        schema.StringAttribute{Computed: true, Description: "The id of the project the suite belongs to."},
		"query_string":      schema.StringAttribute{Computed: true, Description: "The work item query of a dynamic suite; empty for other suite types."},
		"requirement_id":    schema.StringAttribute{Computed: true, Description: "The id of the requirement work item of a requirement suite; empty for other suite types."},
		"revision":          schema.Int64Attribute{Computed: true, Description: "The revision of the suite."},
		"has_children":      schema.BoolAttribute{Computed: true, Description: "Whether the suite has child suites."},
		"last_updated_date": schema.StringAttribute{Computed: true, Description: "When the suite was last updated, as an RFC 3339 timestamp."},
	}
}

// flattenTestSuiteList maps API test suites to the nested list of a data source.
func flattenTestSuiteList(ctx context.Context, suites []testplan.TestSuite) (types.List, diag.Diagnostics) {
	items := make([]testSuiteListItemModel, 0, len(suites))
	for i := range suites {
		items = append(items, flattenTestSuiteListItem(&suites[i]))
	}
	return types.ListValueFrom(ctx, types.ObjectType{AttrTypes: testSuiteListItemAttrTypes}, items)
}

func flattenTestSuiteListItem(s *testplan.TestSuite) testSuiteListItemModel {
	item := testSuiteListItemModel{
		ID:              testSuiteListInt(s.Id),
		Name:            types.StringPointerValue(s.Name),
		SuiteType:       types.StringNull(),
		PlanID:          types.StringNull(),
		PlanName:        types.StringNull(),
		ParentSuiteID:   types.StringNull(),
		ParentSuiteName: types.StringNull(),
		ProjectID:       types.StringNull(),
		QueryString:     types.StringPointerValue(s.QueryString),
		RequirementID:   testSuiteListInt(s.RequirementId),
		Revision:        types.Int64Null(),
		HasChildren:     types.BoolPointerValue(s.HasChildren),
		LastUpdatedDate: types.StringNull(),
	}
	if s.SuiteType != nil {
		item.SuiteType = types.StringValue(string(*s.SuiteType))
	}
	if s.Plan != nil {
		item.PlanID = testSuiteListInt(s.Plan.Id)
		item.PlanName = types.StringPointerValue(s.Plan.Name)
	}
	if s.ParentSuite != nil {
		item.ParentSuiteID = testSuiteListInt(s.ParentSuite.Id)
		item.ParentSuiteName = types.StringPointerValue(s.ParentSuite.Name)
	}
	if s.Project != nil && s.Project.Id != nil {
		item.ProjectID = types.StringValue(s.Project.Id.String())
	}
	if s.Revision != nil {
		item.Revision = types.Int64Value(int64(*s.Revision))
	}
	if s.LastUpdatedDate != nil && !s.LastUpdatedDate.Time.IsZero() {
		item.LastUpdatedDate = types.StringValue(s.LastUpdatedDate.Time.UTC().Format(time.RFC3339))
	}
	return item
}

func testSuiteListInt(v *int) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(strconv.Itoa(*v))
}
