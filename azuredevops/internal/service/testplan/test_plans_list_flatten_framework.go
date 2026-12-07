package testplan

import (
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
)

// testPlansListAttrTypes is the element type of the plans list shared by the
// betterado_test_plans and betterado_test_plans_recycle_bin data sources.
var testPlansListAttrTypes = map[string]attr.Type{
	"id":                      types.StringType,
	"name":                    types.StringType,
	"state":                   types.StringType,
	"description":             types.StringType,
	"area_path":               types.StringType,
	"iteration_path":          types.StringType,
	"start_date":              types.StringType,
	"end_date":                types.StringType,
	"owner_id":                types.StringType,
	"owner_display_name":      types.StringType,
	"root_suite_id":           types.StringType,
	"revision":                types.Int64Type,
	"build_id":                types.Int64Type,
	"previous_build_id":       types.Int64Type,
	"updated_date":            types.StringType,
	"updated_by_id":           types.StringType,
	"updated_by_display_name": types.StringType,
}

// testPlansListNestedAttribute returns the computed plans list attribute.
func testPlansListNestedAttribute(description string) schema.ListNestedAttribute {
	computedString := func(desc string) schema.Attribute {
		return schema.StringAttribute{Computed: true, Description: desc}
	}
	computedInt := func(desc string) schema.Attribute {
		return schema.Int64Attribute{Computed: true, Description: desc}
	}
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: description,
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"id":                      computedString("The test plan id."),
				"name":                    computedString("The test plan name."),
				"state":                   computedString("The state of the test plan (for example Active or Inactive)."),
				"description":             computedString("The test plan description."),
				"area_path":               computedString("The area path of the test plan."),
				"iteration_path":          computedString("The iteration path of the test plan."),
				"start_date":              computedString("The start date, RFC 3339 in UTC; null when unset."),
				"end_date":                computedString("The end date, RFC 3339 in UTC; null when unset."),
				"owner_id":                computedString("The id of the plan owner identity."),
				"owner_display_name":      computedString("The display name of the plan owner."),
				"root_suite_id":           computedString("The id of the plan's root test suite."),
				"revision":                computedInt("The revision of the test plan."),
				"build_id":                computedInt("The build the plan tests; null when unset."),
				"previous_build_id":       computedInt("The build previously associated with the plan; null when unset."),
				"updated_date":            computedString("When the plan was last updated, RFC 3339 in UTC."),
				"updated_by_id":           computedString("The id of the identity that last updated the plan."),
				"updated_by_display_name": computedString("The display name of the identity that last updated the plan."),
			},
		},
	}
}

// testPlansListTime formats an API time as RFC 3339 in UTC; a missing or zero time is null.
func testPlansListTime(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

// testPlansListIdentity returns the id and display name of an identity, null when absent.
func testPlansListIdentity(ref *webapi.IdentityRef) (types.String, types.String) {
	if ref == nil {
		return types.StringNull(), types.StringNull()
	}
	return types.StringPointerValue(ref.Id), types.StringPointerValue(ref.DisplayName)
}

// testPlansListInt64 maps an optional API integer to a number, null when absent.
func testPlansListInt64(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

// testPlansListIDString maps an optional API integer to its decimal string, null when absent.
func testPlansListIDString(v *int) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(strconv.Itoa(*v))
}

// flattenTestPlansList maps API test plans to the plans list attribute.
func flattenTestPlansList(plans []testplan.TestPlan) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: testPlansListAttrTypes}
	elems := make([]attr.Value, 0, len(plans))
	for i := range plans {
		plan := &plans[i]
		ownerID, ownerName := testPlansListIdentity(plan.Owner)
		updatedByID, updatedByName := testPlansListIdentity(plan.UpdatedBy)
		rootSuite := types.StringNull()
		if plan.RootSuite != nil {
			rootSuite = testPlansListIDString(plan.RootSuite.Id)
		}
		obj, diags := types.ObjectValue(testPlansListAttrTypes, map[string]attr.Value{
			"id":                      testPlansListIDString(plan.Id),
			"name":                    types.StringPointerValue(plan.Name),
			"state":                   types.StringPointerValue(plan.State),
			"description":             types.StringPointerValue(plan.Description),
			"area_path":               types.StringPointerValue(plan.AreaPath),
			"iteration_path":          types.StringPointerValue(plan.Iteration),
			"start_date":              testPlansListTime(plan.StartDate),
			"end_date":                testPlansListTime(plan.EndDate),
			"owner_id":                ownerID,
			"owner_display_name":      ownerName,
			"root_suite_id":           rootSuite,
			"revision":                testPlansListInt64(plan.Revision),
			"build_id":                testPlansListInt64(plan.BuildId),
			"previous_build_id":       testPlansListInt64(plan.PreviousBuildId),
			"updated_date":            testPlansListTime(plan.UpdatedDate),
			"updated_by_id":           updatedByID,
			"updated_by_display_name": updatedByName,
		})
		if diags.HasError() {
			return types.ListNull(elemType), diags
		}
		elems = append(elems, obj)
	}
	return types.ListValue(elemType, elems)
}
