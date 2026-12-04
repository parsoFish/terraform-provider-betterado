package testplan

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
)

// testPointsAttrTypes is the element type of the points list of betterado_test_points.
var testPointsAttrTypes = map[string]attr.Type{
	"id":                           types.StringType,
	"plan_id":                      types.StringType,
	"suite_id":                     types.StringType,
	"suite_name":                   types.StringType,
	"test_case_id":                 types.StringType,
	"test_case_name":               types.StringType,
	"test_case_state":              types.StringType,
	"configuration_id":             types.StringType,
	"configuration_name":           types.StringType,
	"comment":                      types.StringType,
	"is_active":                    types.BoolType,
	"is_automated":                 types.BoolType,
	"tester_id":                    types.StringType,
	"tester_display_name":          types.StringType,
	"tester_unique_name":           types.StringType,
	"last_updated_date":            types.StringType,
	"last_updated_by_display_name": types.StringType,
	"last_reset_to_active":         types.StringType,
	"outcome":                      types.StringType,
	"state":                        types.StringType,
	"last_result_state":            types.StringType,
	"last_result_id":               types.Int64Type,
	"last_test_run_id":             types.Int64Type,
	"last_run_build_number":        types.StringType,
	"failure_type":                 types.StringType,
	"last_resolution_state":        types.StringType,
}

// testPointsNestedAttribute returns the computed points list attribute.
func testPointsNestedAttribute(description string) schema.ListNestedAttribute {
	str := func(desc string) schema.Attribute {
		return schema.StringAttribute{Computed: true, Description: desc}
	}
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: description,
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"id":                           str("The test point id."),
				"plan_id":                      str("The id of the test plan the point belongs to."),
				"suite_id":                     str("The id of the test suite the point belongs to."),
				"suite_name":                   str("The name of the test suite the point belongs to."),
				"test_case_id":                 str("The id of the test case (work item)."),
				"test_case_name":               str("The name of the test case."),
				"test_case_state":              str("The state of the test case work item."),
				"configuration_id":             str("The id of the test configuration the point runs under."),
				"configuration_name":           str("The name of the test configuration."),
				"comment":                      str("The comment on the point."),
				"is_active":                    schema.BoolAttribute{Computed: true, Description: "Whether the point is active."},
				"is_automated":                 schema.BoolAttribute{Computed: true, Description: "Whether the test case is automated rather than manual."},
				"tester_id":                    str("The id of the identity assigned as tester; null when unassigned."),
				"tester_display_name":          str("The display name of the assigned tester."),
				"tester_unique_name":           str("The unique name of the assigned tester."),
				"last_updated_date":            str("When the point was last updated, RFC 3339 in UTC."),
				"last_updated_by_display_name": str("The display name of the identity that last updated the point."),
				"last_reset_to_active":         str("When the point was last reset to active, RFC 3339 in UTC."),
				"outcome":                      str("The outcome of the last run of the point."),
				"state":                        str("The state of the point."),
				"last_result_state":            str("The state of the last result."),
				"last_result_id":               schema.Int64Attribute{Computed: true, Description: "The id of the last result."},
				"last_test_run_id":             schema.Int64Attribute{Computed: true, Description: "The id of the last test run."},
				"last_run_build_number":        str("The build number of the last run."),
				"failure_type":                 str("The failure type of the last result."),
				"last_resolution_state":        str("The last resolution state."),
			},
		},
	}
}

// testPointsEnum returns the string of an optional API enum, null when absent.
func testPointsEnum[E ~string](v *E) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(string(*v))
}

// testPointsBool maps an optional API bool to a bool, null when absent.
func testPointsBool(v *bool) types.Bool {
	return types.BoolPointerValue(v)
}

// testPointsAttrValues maps one API test point to the attribute values of a points element.
func testPointsAttrValues(point *testplan.TestPoint) map[string]attr.Value {
	testerID, testerName := testPlansListIdentity(point.Tester)
	testerUnique := types.StringNull()
	if point.Tester != nil {
		testerUnique = types.StringPointerValue(point.Tester.UniqueName)
	}
	updatedByName := types.StringNull()
	if point.LastUpdatedBy != nil {
		updatedByName = types.StringPointerValue(point.LastUpdatedBy.DisplayName)
	}

	values := map[string]attr.Value{
		"id":                           testPlansListIDString(point.Id),
		"plan_id":                      types.StringNull(),
		"suite_id":                     types.StringNull(),
		"suite_name":                   types.StringNull(),
		"test_case_id":                 types.StringNull(),
		"test_case_name":               types.StringNull(),
		"test_case_state":              types.StringNull(),
		"configuration_id":             types.StringNull(),
		"configuration_name":           types.StringNull(),
		"comment":                      types.StringPointerValue(point.Comment),
		"is_active":                    testPointsBool(point.IsActive),
		"is_automated":                 testPointsBool(point.IsAutomated),
		"tester_id":                    testerID,
		"tester_display_name":          testerName,
		"tester_unique_name":           testerUnique,
		"last_updated_date":            testPlansListTime(point.LastUpdatedDate),
		"last_updated_by_display_name": updatedByName,
		"last_reset_to_active":         testPlansListTime(point.LastResetToActive),
		"outcome":                      types.StringNull(),
		"state":                        types.StringNull(),
		"last_result_state":            types.StringNull(),
		"last_result_id":               types.Int64Null(),
		"last_test_run_id":             types.Int64Null(),
		"last_run_build_number":        types.StringNull(),
		"failure_type":                 types.StringNull(),
		"last_resolution_state":        types.StringNull(),
	}
	if point.TestPlan != nil {
		values["plan_id"] = testPlansListIDString(point.TestPlan.Id)
	}
	if point.TestSuite != nil {
		values["suite_id"] = testPlansListIDString(point.TestSuite.Id)
		values["suite_name"] = types.StringPointerValue(point.TestSuite.Name)
	}
	if ref := point.TestCaseReference; ref != nil {
		values["test_case_id"] = testPlansListIDString(ref.Id)
		values["test_case_name"] = types.StringPointerValue(ref.Name)
		values["test_case_state"] = types.StringPointerValue(ref.State)
	}
	if cfg := point.Configuration; cfg != nil {
		values["configuration_id"] = testPlansListIDString(cfg.Id)
		values["configuration_name"] = types.StringPointerValue(cfg.Name)
	}
	if res := point.Results; res != nil {
		values["outcome"] = testPointsEnum(res.Outcome)
		values["state"] = testPointsEnum(res.State)
		values["last_result_state"] = testPointsEnum(res.LastResultState)
		values["last_result_id"] = testPlansListInt64(res.LastResultId)
		values["last_test_run_id"] = testPlansListInt64(res.LastTestRunId)
		values["last_run_build_number"] = types.StringPointerValue(res.LastRunBuildNumber)
		values["failure_type"] = testPointsEnum(res.FailureType)
		values["last_resolution_state"] = testPointsEnum(res.LastResolutionState)
	}
	return values
}

// flattenTestPoints maps API test points to the points list attribute.
func flattenTestPoints(points []testplan.TestPoint) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: testPointsAttrTypes}
	elems := make([]attr.Value, 0, len(points))
	for i := range points {
		obj, diags := types.ObjectValue(testPointsAttrTypes, testPointsAttrValues(&points[i]))
		if diags.HasError() {
			return types.ListNull(elemType), diags
		}
		elems = append(elems, obj)
	}
	return types.ListValue(elemType, elems)
}
