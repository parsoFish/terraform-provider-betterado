package testplan

import (
	"fmt"
	"sort"
	"strconv"
	"time"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// testSuiteChildAttrTypes is the object type of one entry of the computed children list.
var testSuiteChildAttrTypes = map[string]attr.Type{
	"id":         types.StringType,
	"name":       types.StringType,
	"suite_type": types.StringType,
}

// testSuiteChildObjectType is the element type of the computed children list.
func testSuiteChildObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: testSuiteChildAttrTypes}
}

// testSuiteKnown reports whether v carries a configured or planned value.
func testSuiteKnown(v attr.Value) bool {
	return !v.IsNull() && !v.IsUnknown()
}

// testSuiteParseID parses a positive numeric string identifier.
func testSuiteParseID(attribute, value string) (int, error) {
	id, err := strconv.Atoi(value)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("%s must be a positive integer, got %q", attribute, value)
	}
	return id, nil
}

// testSuiteStringSet reads a known set of strings into a sorted, de-duplicated slice.
func testSuiteStringSet(set types.Set) []string {
	if !testSuiteKnown(set) {
		return nil
	}
	seen := make(map[string]struct{}, len(set.Elements()))
	out := make([]string, 0, len(set.Elements()))
	for _, element := range set.Elements() {
		s, ok := element.(types.String)
		if !ok || !testSuiteKnown(s) {
			continue
		}
		if _, dup := seen[s.ValueString()]; dup {
			continue
		}
		seen[s.ValueString()] = struct{}{}
		out = append(out, s.ValueString())
	}
	sort.Strings(out)
	return out
}

// testSuiteSetOf builds a set of strings from values, sorted and de-duplicated.
func testSuiteSetOf(values []string) types.Set {
	seen := make(map[string]struct{}, len(values))
	elements := make([]attr.Value, 0, len(values))
	sorted := append([]string(nil), values...)
	sort.Strings(sorted)
	for _, v := range sorted {
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		elements = append(elements, types.StringValue(v))
	}
	return types.SetValueMust(types.StringType, elements)
}

// testSuiteConfigurationRefs converts the planned configuration IDs to API references.
func testSuiteConfigurationRefs(set types.Set) (*[]testplan.TestConfigurationReference, error) {
	if !testSuiteKnown(set) {
		return nil, nil
	}
	refs := make([]testplan.TestConfigurationReference, 0, len(set.Elements()))
	for _, raw := range testSuiteStringSet(set) {
		id, err := testSuiteParseID("default_configuration_ids element", raw)
		if err != nil {
			return nil, err
		}
		refs = append(refs, testplan.TestConfigurationReference{Id: converter.Int(id)})
	}
	return &refs, nil
}

// testSuiteTesterRefs converts the planned tester identity IDs to API identity references.
func testSuiteTesterRefs(set types.Set) *[]webapi.IdentityRef {
	if !testSuiteKnown(set) {
		return nil
	}
	refs := make([]webapi.IdentityRef, 0, len(set.Elements()))
	for _, id := range testSuiteStringSet(set) {
		refs = append(refs, webapi.IdentityRef{Id: converter.String(id)})
	}
	return &refs
}

// expandTestSuite converts the planned model to API create params.
func expandTestSuite(model *testSuiteModel) (*testplan.TestSuiteCreateParams, error) {
	suiteTyp := testplan.TestSuiteType(model.SuiteType.ValueString())
	params := &testplan.TestSuiteCreateParams{
		Name:      converter.String(model.Name.ValueString()),
		SuiteType: &suiteTyp,
	}

	if testSuiteKnown(model.ParentSuiteID) {
		pid, err := testSuiteParseID("parent_suite_id", model.ParentSuiteID.ValueString())
		if err != nil {
			return nil, err
		}
		params.ParentSuite = &testplan.TestSuiteReference{Id: &pid}
	}

	// query_string and requirement_id apply to one suite type each.
	switch model.SuiteType.ValueString() {
	case suiteTypeDynamic:
		if testSuiteKnown(model.QueryString) {
			params.QueryString = converter.String(model.QueryString.ValueString())
		}
	case suiteTypeRequirement:
		if testSuiteKnown(model.RequirementID) {
			params.RequirementId = converter.Int(int(model.RequirementID.ValueInt64()))
		}
	}

	if testSuiteKnown(model.InheritDefaultConfigurations) {
		params.InheritDefaultConfigurations = converter.Bool(model.InheritDefaultConfigurations.ValueBool())
	}
	configs, err := testSuiteConfigurationRefs(model.DefaultConfigurationIDs)
	if err != nil {
		return nil, err
	}
	params.DefaultConfigurations = configs
	params.DefaultTesters = testSuiteTesterRefs(model.DefaultTesters)

	return params, nil
}

// expandTestSuiteUpdate converts the planned model to API update params. The
// parent, default configurations, default testers and inherit flag are sent
// only when they differ from state, so an update never rewrites them blindly.
func expandTestSuiteUpdate(plan, state *testSuiteModel) (*testplan.TestSuiteUpdateParams, error) {
	params := &testplan.TestSuiteUpdateParams{
		Name: converter.String(plan.Name.ValueString()),
	}

	// query_string only applies to dynamic suites
	if plan.SuiteType.ValueString() == suiteTypeDynamic && testSuiteKnown(plan.QueryString) {
		params.QueryString = converter.String(plan.QueryString.ValueString())
	}

	if state == nil {
		state = &testSuiteModel{}
	}

	if testSuiteKnown(plan.ParentSuiteID) && !plan.ParentSuiteID.Equal(state.ParentSuiteID) {
		pid, err := testSuiteParseID("parent_suite_id", plan.ParentSuiteID.ValueString())
		if err != nil {
			return nil, err
		}
		params.ParentSuite = &testplan.TestSuiteReference{Id: &pid}
	}
	if testSuiteKnown(plan.InheritDefaultConfigurations) && !plan.InheritDefaultConfigurations.Equal(state.InheritDefaultConfigurations) {
		params.InheritDefaultConfigurations = converter.Bool(plan.InheritDefaultConfigurations.ValueBool())
	}
	if testSuiteKnown(plan.DefaultConfigurationIDs) && !plan.DefaultConfigurationIDs.Equal(state.DefaultConfigurationIDs) {
		configs, err := testSuiteConfigurationRefs(plan.DefaultConfigurationIDs)
		if err != nil {
			return nil, err
		}
		params.DefaultConfigurations = configs
	}
	if testSuiteKnown(plan.DefaultTesters) && !plan.DefaultTesters.Equal(state.DefaultTesters) {
		params.DefaultTesters = testSuiteTesterRefs(plan.DefaultTesters)
	}

	return params, nil
}

// testSuiteTime renders an API timestamp as RFC 3339 UTC, null when absent.
func testSuiteTime(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

// testSuiteIdentityID renders an identity reference as its ID, null when absent.
func testSuiteIdentityID(ref *webapi.IdentityRef) types.String {
	if ref == nil || ref.Id == nil || *ref.Id == "" {
		return types.StringNull()
	}
	return types.StringValue(*ref.Id)
}

// flattenTestSuite maps the API response to the state model.
func flattenTestSuite(model *testSuiteModel, suite *testplan.TestSuite) {
	if suite.Id != nil {
		model.ID = types.StringValue(strconv.Itoa(*suite.Id))
	}
	model.Name = types.StringValue(converter.ToString(suite.Name, ""))

	if suite.SuiteType != nil {
		model.SuiteType = types.StringValue(string(*suite.SuiteType))
	}

	if suite.QueryString != nil {
		model.QueryString = types.StringValue(*suite.QueryString)
	} else {
		model.QueryString = types.StringValue("")
	}

	// requirement_id is meaningful for requirement suites only.
	model.RequirementID = types.Int64Null()
	if model.SuiteType.ValueString() == suiteTypeRequirement && suite.RequirementId != nil {
		model.RequirementID = types.Int64Value(int64(*suite.RequirementId))
	}

	if suite.Plan != nil && suite.Plan.Id != nil {
		model.PlanID = types.StringValue(strconv.Itoa(*suite.Plan.Id))
	}
	model.PlanName = types.StringNull()
	if suite.Plan != nil && suite.Plan.Name != nil {
		model.PlanName = types.StringValue(*suite.Plan.Name)
	}

	if suite.ParentSuite != nil && suite.ParentSuite.Id != nil {
		model.ParentSuiteID = types.StringValue(strconv.Itoa(*suite.ParentSuite.Id))
	}
	model.ParentSuiteName = types.StringNull()
	if suite.ParentSuite != nil && suite.ParentSuite.Name != nil {
		model.ParentSuiteName = types.StringValue(*suite.ParentSuite.Name)
	}

	model.InheritDefaultConfigurations = types.BoolNull()
	if suite.InheritDefaultConfigurations != nil {
		model.InheritDefaultConfigurations = types.BoolValue(*suite.InheritDefaultConfigurations)
	}

	configIDs := []string{}
	if suite.DefaultConfigurations != nil {
		for _, c := range *suite.DefaultConfigurations {
			if c.Id != nil {
				configIDs = append(configIDs, strconv.Itoa(*c.Id))
			}
		}
	}
	model.DefaultConfigurationIDs = testSuiteSetOf(configIDs)

	testerIDs := []string{}
	if suite.DefaultTesters != nil {
		for _, ref := range *suite.DefaultTesters {
			if ref.Id != nil && *ref.Id != "" {
				testerIDs = append(testerIDs, *ref.Id)
			}
		}
	}
	model.DefaultTesters = testSuiteSetOf(testerIDs)

	model.Revision = types.Int64Null()
	if suite.Revision != nil {
		model.Revision = types.Int64Value(int64(*suite.Revision))
	}
	model.LastError = types.StringNull()
	if suite.LastError != nil {
		model.LastError = types.StringValue(*suite.LastError)
	}
	model.LastPopulatedDate = testSuiteTime(suite.LastPopulatedDate)
	model.LastUpdatedBy = testSuiteIdentityID(suite.LastUpdatedBy)
	model.LastUpdatedDate = testSuiteTime(suite.LastUpdatedDate)

	children := testSuiteChildValues(suite.Children)
	model.Children = types.ListValueMust(testSuiteChildObjectType(), children)
	switch {
	case suite.HasChildren != nil:
		model.HasChildren = types.BoolValue(*suite.HasChildren)
	default:
		model.HasChildren = types.BoolValue(len(children) > 0)
	}
}

// testSuiteChildValues renders child suites as list elements ordered by ID.
func testSuiteChildValues(children *[]testplan.TestSuite) []attr.Value {
	if children == nil {
		return []attr.Value{}
	}
	ordered := append([]testplan.TestSuite(nil), *children...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return testSuiteIntOrZero(ordered[i].Id) < testSuiteIntOrZero(ordered[j].Id)
	})
	out := make([]attr.Value, 0, len(ordered))
	for _, child := range ordered {
		id := types.StringNull()
		if child.Id != nil {
			id = types.StringValue(strconv.Itoa(*child.Id))
		}
		suiteType := types.StringNull()
		if child.SuiteType != nil {
			suiteType = types.StringValue(string(*child.SuiteType))
		}
		out = append(out, types.ObjectValueMust(testSuiteChildAttrTypes, map[string]attr.Value{
			"id":         id,
			"name":       types.StringValue(converter.ToString(child.Name, "")),
			"suite_type": suiteType,
		}))
	}
	return out
}

func testSuiteIntOrZero(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}
