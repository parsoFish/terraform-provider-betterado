//go:build all || resource_test_suite

package testplan

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const (
	testSuiteTestTesterA = "11111111-1111-1111-1111-111111111111"
	testSuiteTestTesterB = "22222222-2222-2222-2222-222222222222"
)

func testSuiteTestSchema(t *testing.T) rschema.Schema {
	t.Helper()
	resp := &resource.SchemaResponse{}
	NewTestSuiteResource().Schema(context.Background(), resource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp.Schema
}

// testSuiteTestModel is a planned static suite whose computed values are unknown.
func testSuiteTestModel() testSuiteModel {
	return testSuiteModel{
		ID:                           types.StringUnknown(),
		ProjectID:                    types.StringValue("proj"),
		PlanID:                       types.StringValue("5"),
		ParentSuiteID:                types.StringValue("1"),
		Name:                         types.StringValue("suite"),
		SuiteType:                    types.StringValue(suiteTypeStatic),
		QueryString:                  types.StringUnknown(),
		RequirementID:                types.Int64Null(),
		InheritDefaultConfigurations: types.BoolUnknown(),
		DefaultConfigurationIDs:      types.SetUnknown(types.StringType),
		DefaultTesters:               types.SetUnknown(types.StringType),
		Revision:                     types.Int64Unknown(),
		LastError:                    types.StringUnknown(),
		LastPopulatedDate:            types.StringUnknown(),
		LastUpdatedBy:                types.StringUnknown(),
		LastUpdatedDate:              types.StringUnknown(),
		HasChildren:                  types.BoolUnknown(),
		Children:                     types.ListUnknown(testSuiteChildObjectType()),
		PlanName:                     types.StringUnknown(),
		ParentSuiteName:              types.StringUnknown(),
	}
}

func testSuiteTestAPISuite(name string) *testplan.TestSuite {
	static := testplan.TestSuiteType(suiteTypeStatic)
	return &testplan.TestSuite{
		Id:        converter.Int(10),
		Name:      converter.String(name),
		SuiteType: &static,
		Plan:      &testplan.TestPlanReference{Id: converter.Int(5), Name: converter.String("plan")},
		ParentSuite: &testplan.TestSuiteReference{
			Id: converter.Int(1), Name: converter.String("root"),
		},
	}
}

// ── schema ────────────────────────────────────────────────────────────────────

func TestUnitTestSuite_Schema_newAttributes(t *testing.T) {
	s := testSuiteTestSchema(t)
	for _, name := range []string{
		"requirement_id", "inherit_default_configurations", "default_configuration_ids", "default_testers",
		"revision", "last_error", "last_populated_date", "last_updated_by", "last_updated_date",
		"has_children", "children", "plan_name", "parent_suite_name",
	} {
		_, ok := s.Attributes[name]
		assert.True(t, ok, "attribute %q must exist", name)
	}
	for _, name := range []string{
		"revision", "last_error", "last_populated_date", "last_updated_by", "last_updated_date",
		"has_children", "children", "plan_name", "parent_suite_name",
	} {
		assert.True(t, s.Attributes[name].IsComputed(), "%q must be computed", name)
		assert.False(t, s.Attributes[name].IsOptional(), "%q must be read-only", name)
	}
	for _, name := range []string{"inherit_default_configurations", "default_configuration_ids", "default_testers"} {
		assert.True(t, s.Attributes[name].IsOptional() && s.Attributes[name].IsComputed(), "%q must be optional and computed", name)
	}
	assert.True(t, s.Attributes["requirement_id"].IsOptional())
	assert.False(t, s.Attributes["requirement_id"].IsComputed())
}

// A suite is moved in place: parent_suite_id must not force a replacement.
func TestUnitTestSuite_ParentSuiteID_isUpdatedInPlace(t *testing.T) {
	parent, ok := testSuiteTestSchema(t).Attributes["parent_suite_id"].(rschema.StringAttribute)
	require.True(t, ok)
	assert.Empty(t, parent.PlanModifiers, "parent_suite_id must carry no requires-replace modifier")
}

func TestUnitTestSuite_RequirementID_forcesReplacement(t *testing.T) {
	requirement, ok := testSuiteTestSchema(t).Attributes["requirement_id"].(rschema.Int64Attribute)
	require.True(t, ok)
	assert.NotEmpty(t, requirement.PlanModifiers, "the update body cannot carry requirement_id")
}

// ── expand ────────────────────────────────────────────────────────────────────

func TestUnitTestSuite_expand_create_carriesNewFields(t *testing.T) {
	model := testSuiteTestModel()
	model.InheritDefaultConfigurations = types.BoolValue(false)
	model.DefaultConfigurationIDs = testSuiteSetOf([]string{"8", "3"})
	model.DefaultTesters = testSuiteSetOf([]string{testSuiteTestTesterB, testSuiteTestTesterA})

	params, err := expandTestSuite(&model)
	require.NoError(t, err)
	require.NotNil(t, params.InheritDefaultConfigurations)
	assert.False(t, *params.InheritDefaultConfigurations)
	require.NotNil(t, params.DefaultConfigurations)
	require.Len(t, *params.DefaultConfigurations, 2)
	assert.Equal(t, 3, *(*params.DefaultConfigurations)[0].Id)
	assert.Equal(t, 8, *(*params.DefaultConfigurations)[1].Id)
	require.NotNil(t, params.DefaultTesters)
	require.Len(t, *params.DefaultTesters, 2)
	assert.Equal(t, testSuiteTestTesterA, *(*params.DefaultTesters)[0].Id)
	assert.Nil(t, params.RequirementId, "a static suite carries no requirement")
}

func TestUnitTestSuite_expand_create_unsetOptionalsAreOmitted(t *testing.T) {
	model := testSuiteTestModel()
	params, err := expandTestSuite(&model)
	require.NoError(t, err)
	assert.Nil(t, params.InheritDefaultConfigurations)
	assert.Nil(t, params.DefaultConfigurations)
	assert.Nil(t, params.DefaultTesters)
}

func TestUnitTestSuite_expand_create_emptySetIsSentAsEmpty(t *testing.T) {
	model := testSuiteTestModel()
	model.DefaultTesters = testSuiteSetOf(nil)
	params, err := expandTestSuite(&model)
	require.NoError(t, err)
	require.NotNil(t, params.DefaultTesters, "an explicitly empty set clears the testers")
	assert.Empty(t, *params.DefaultTesters)
}

func TestUnitTestSuite_expand_create_requirementSuite(t *testing.T) {
	model := testSuiteTestModel()
	model.SuiteType = types.StringValue(suiteTypeRequirement)
	model.RequirementID = types.Int64Value(77)
	params, err := expandTestSuite(&model)
	require.NoError(t, err)
	require.NotNil(t, params.RequirementId)
	assert.Equal(t, 77, *params.RequirementId)
	assert.Nil(t, params.QueryString)
}

func TestUnitTestSuite_expand_create_rejectsNonNumericParent(t *testing.T) {
	model := testSuiteTestModel()
	model.ParentSuiteID = types.StringValue("root")
	_, err := expandTestSuite(&model)
	require.Error(t, err, "a non-numeric parent must not be dropped silently")
	assert.Contains(t, err.Error(), "parent_suite_id")
}

func TestUnitTestSuite_expand_create_rejectsNonNumericConfiguration(t *testing.T) {
	model := testSuiteTestModel()
	model.DefaultConfigurationIDs = testSuiteSetOf([]string{"abc"})
	_, err := expandTestSuite(&model)
	require.Error(t, err)
}

func TestUnitTestSuite_expand_update_movesParentOnlyWhenChanged(t *testing.T) {
	state := testSuiteTestModel()
	state.ID = types.StringValue("10")

	unchanged := testSuiteTestModel()
	params, err := expandTestSuiteUpdate(&unchanged, &state)
	require.NoError(t, err)
	assert.Nil(t, params.ParentSuite, "an unchanged parent is not re-sent")

	moved := testSuiteTestModel()
	moved.ParentSuiteID = types.StringValue("4")
	params, err = expandTestSuiteUpdate(&moved, &state)
	require.NoError(t, err)
	require.NotNil(t, params.ParentSuite, "a changed parent moves the suite")
	assert.Equal(t, 4, *params.ParentSuite.Id)
}

func TestUnitTestSuite_expand_update_sendsChangedSets(t *testing.T) {
	state := testSuiteTestModel()
	state.DefaultTesters = testSuiteSetOf([]string{testSuiteTestTesterA})
	state.DefaultConfigurationIDs = testSuiteSetOf([]string{"3"})
	state.InheritDefaultConfigurations = types.BoolValue(true)

	plan := state
	plan.DefaultTesters = testSuiteSetOf([]string{testSuiteTestTesterA, testSuiteTestTesterB})
	plan.InheritDefaultConfigurations = types.BoolValue(false)

	params, err := expandTestSuiteUpdate(&plan, &state)
	require.NoError(t, err)
	require.NotNil(t, params.DefaultTesters)
	assert.Len(t, *params.DefaultTesters, 2)
	require.NotNil(t, params.InheritDefaultConfigurations)
	assert.False(t, *params.InheritDefaultConfigurations)
	assert.Nil(t, params.DefaultConfigurations, "an unchanged set is not re-sent")
}

// ── flatten ───────────────────────────────────────────────────────────────────

func TestUnitTestSuite_flatten_computedFields(t *testing.T) {
	updated := time.Date(2031, 2, 3, 4, 5, 6, 0, time.UTC)
	suite := testSuiteTestAPISuite("suite")
	suite.Revision = converter.Int(7)
	suite.LastError = converter.String("boom")
	suite.LastPopulatedDate = &azuredevops.Time{Time: updated}
	suite.LastUpdatedDate = &azuredevops.Time{Time: updated.Add(time.Hour)}
	suite.LastUpdatedBy = &webapi.IdentityRef{Id: converter.String(testSuiteTestTesterA)}
	suite.InheritDefaultConfigurations = converter.Bool(true)
	suite.DefaultConfigurations = &[]testplan.TestConfigurationReference{{Id: converter.Int(8)}, {Id: converter.Int(3)}}
	suite.DefaultTesters = &[]webapi.IdentityRef{{Id: converter.String(testSuiteTestTesterB)}}
	static := testplan.TestSuiteType(suiteTypeStatic)
	suite.Children = &[]testplan.TestSuite{
		{Id: converter.Int(30), Name: converter.String("b"), SuiteType: &static},
		{Id: converter.Int(20), Name: converter.String("a"), SuiteType: &static},
	}

	var model testSuiteModel
	flattenTestSuite(&model, suite)

	assert.Equal(t, int64(7), model.Revision.ValueInt64())
	assert.Equal(t, "boom", model.LastError.ValueString())
	assert.Equal(t, "2031-02-03T04:05:06Z", model.LastPopulatedDate.ValueString())
	assert.Equal(t, "2031-02-03T05:05:06Z", model.LastUpdatedDate.ValueString())
	assert.Equal(t, testSuiteTestTesterA, model.LastUpdatedBy.ValueString())
	assert.Equal(t, "plan", model.PlanName.ValueString())
	assert.Equal(t, "root", model.ParentSuiteName.ValueString())
	assert.True(t, model.InheritDefaultConfigurations.ValueBool())
	assert.ElementsMatch(t, []string{"3", "8"}, testSuiteStringSet(model.DefaultConfigurationIDs))
	assert.Equal(t, []string{testSuiteTestTesterB}, testSuiteStringSet(model.DefaultTesters))
	assert.True(t, model.HasChildren.ValueBool(), "children imply has_children when the service omits the flag")
	children := model.Children.Elements()
	require.Len(t, children, 2)
	first, ok := children[0].(types.Object)
	require.True(t, ok)
	assert.Equal(t, "20", first.Attributes()["id"].(types.String).ValueString(), "children are ordered by id")
	assert.True(t, model.RequirementID.IsNull())
}

func TestUnitTestSuite_flatten_absentComputedAreKnownNull(t *testing.T) {
	var model testSuiteModel
	flattenTestSuite(&model, testSuiteTestAPISuite("suite"))
	for name, v := range map[string]attr.Value{
		"revision": model.Revision, "last_error": model.LastError,
		"last_populated_date": model.LastPopulatedDate, "last_updated_by": model.LastUpdatedBy,
		"last_updated_date": model.LastUpdatedDate,
	} {
		assert.True(t, v.IsNull() && !v.IsUnknown(), "%s must be known after apply", name)
	}
	assert.False(t, model.HasChildren.ValueBool())
	assert.Empty(t, model.Children.Elements())
	assert.False(t, model.Children.IsNull())
}

func TestUnitTestSuite_flatten_requirementID(t *testing.T) {
	req := testplan.TestSuiteType(suiteTypeRequirement)
	suite := testSuiteTestAPISuite("req")
	suite.SuiteType = &req
	suite.RequirementId = converter.Int(55)

	var model testSuiteModel
	flattenTestSuite(&model, suite)
	assert.Equal(t, int64(55), model.RequirementID.ValueInt64())

	// A static suite never carries the attribute, whatever the service sends.
	static := testSuiteTestAPISuite("s")
	static.RequirementId = converter.Int(0)
	var other testSuiteModel
	flattenTestSuite(&other, static)
	assert.True(t, other.RequirementID.IsNull())
}

// ── validators ────────────────────────────────────────────────────────────────

func testSuiteTestRunValidators(t *testing.T, attrName string, value types.String) bool {
	t.Helper()
	attribute, ok := testSuiteTestSchema(t).Attributes[attrName].(rschema.StringAttribute)
	require.True(t, ok)
	resp := &validator.StringResponse{}
	for _, v := range attribute.Validators {
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: value}, resp)
	}
	return resp.Diagnostics.HasError()
}

func TestUnitTestSuite_name_validator(t *testing.T) {
	for _, ok := range []string{"a", "Smoke suite", strings.Repeat("x", testSuiteMaxNameLength)} {
		assert.False(t, testSuiteTestRunValidators(t, "name", types.StringValue(ok)), "%q must be accepted", ok)
	}
	for _, bad := range []string{"", " ", "\t\n", strings.Repeat("x", testSuiteMaxNameLength+1)} {
		assert.True(t, testSuiteTestRunValidators(t, "name", types.StringValue(bad)), "%q must be rejected", bad)
	}
	assert.False(t, testSuiteTestRunValidators(t, "name", types.StringUnknown()))
}

func TestUnitTestSuite_numericID_validators(t *testing.T) {
	for _, attrName := range []string{"plan_id", "parent_suite_id"} {
		for _, ok := range []string{"1", "42", "1000"} {
			assert.False(t, testSuiteTestRunValidators(t, attrName, types.StringValue(ok)), "%s %q must be accepted", attrName, ok)
		}
		for _, bad := range []string{"", "0", "abc", "1.5", "-3", " 4", "04"} {
			assert.True(t, testSuiteTestRunValidators(t, attrName, types.StringValue(bad)), "%s %q must be rejected", attrName, bad)
		}
		assert.False(t, testSuiteTestRunValidators(t, attrName, types.StringUnknown()), "an unknown value is validated at apply time")
	}
}

func TestUnitTestSuite_setElement_validators(t *testing.T) {
	ctx := context.Background()
	s := testSuiteTestSchema(t)
	run := func(attrName string, values ...string) bool {
		set, ok := s.Attributes[attrName].(rschema.SetAttribute)
		require.True(t, ok)
		resp := &validator.SetResponse{}
		for _, v := range set.Validators {
			v.ValidateSet(ctx, validator.SetRequest{Path: path.Root(attrName), ConfigValue: testSuiteSetOf(values)}, resp)
		}
		return resp.Diagnostics.HasError()
	}
	assert.False(t, run("default_configuration_ids", "3", "8"))
	assert.True(t, run("default_configuration_ids", "3", "x"))
	assert.False(t, run("default_testers", testSuiteTestTesterA))
	assert.True(t, run("default_testers", "not-an-identity"))
}

func testSuiteTestConfig(t *testing.T, suiteType, query string, requirement *int64) tfsdk.Config {
	t.Helper()
	s := testSuiteTestSchema(t)
	model := testSuiteTestModel()
	model.SuiteType = types.StringValue(suiteType)
	model.QueryString = types.StringNull()
	if query != "" {
		model.QueryString = types.StringValue(query)
	}
	model.RequirementID = types.Int64Null()
	if requirement != nil {
		model.RequirementID = types.Int64Value(*requirement)
	}
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &model).HasError())
	return tfsdk.Config{Schema: s, Raw: plan.Raw}
}

func TestUnitTestSuite_ValidateConfig_crossAttribute(t *testing.T) {
	seven := int64(7)
	cases := []struct {
		name        string
		suiteType   string
		query       string
		requirement *int64
		wantError   string
	}{
		{"static with neither", suiteTypeStatic, "", nil, ""},
		{"dynamic with query", suiteTypeDynamic, "SELECT [System.Id] FROM WorkItems", nil, ""},
		{"requirement with id", suiteTypeRequirement, "", &seven, ""},
		{"dynamic without query", suiteTypeDynamic, "", nil, "query_string"},
		{"dynamic with blank query", suiteTypeDynamic, "   ", nil, "query_string"},
		{"static with query", suiteTypeStatic, "SELECT 1", nil, "query_string"},
		{"requirement with query", suiteTypeRequirement, "SELECT 1", &seven, "query_string"},
		{"requirement without id", suiteTypeRequirement, "", nil, "requirement_id"},
		{"static with requirement", suiteTypeStatic, "", &seven, "requirement_id"},
		{"dynamic with requirement", suiteTypeDynamic, "SELECT 1", &seven, "requirement_id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := &resource.ValidateConfigResponse{}
			(&TestSuiteResource{}).ValidateConfig(context.Background(),
				resource.ValidateConfigRequest{Config: testSuiteTestConfig(t, tc.suiteType, tc.query, tc.requirement)}, resp)
			if tc.wantError == "" {
				assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
				return
			}
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tc.wantError)
		})
	}
}

// ── import ────────────────────────────────────────────────────────────────────

func TestUnitTestSuite_parseImportID(t *testing.T) {
	const project = "8a3c1b6e-0000-4000-8000-000000000001"
	p, plan, suite, err := parseTestSuiteImportID(project + "/5/12")
	require.NoError(t, err)
	assert.Equal(t, project, p)
	assert.Equal(t, 5, plan)
	assert.Equal(t, 12, suite)

	for _, bad := range []string{"", "5/12", project + "/5", project + "/5/12/9", "name/5/12", project + "/x/12", project + "/5/0", project + "/-1/3"} {
		_, _, _, err := parseTestSuiteImportID(bad)
		assert.Error(t, err, "%q must be rejected", bad)
	}
}

func TestUnitTestSuite_ImportState_setsKeys(t *testing.T) {
	const project = "8a3c1b6e-0000-4000-8000-000000000001"
	s := testSuiteTestSchema(t)
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	(&TestSuiteResource{}).ImportState(context.Background(), resource.ImportStateRequest{ID: project + "/5/12"}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model testSuiteModel
	// children etc. are null in the imported shell, which is what Read fills in.
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, project, model.ProjectID.ValueString())
	assert.Equal(t, "5", model.PlanID.ValueString())
	assert.Equal(t, "12", model.ID.ValueString())

	bad := &resource.ImportStateResponse{State: resp.State}
	(&TestSuiteResource{}).ImportState(context.Background(), resource.ImportStateRequest{ID: "nope"}, bad)
	assert.True(t, bad.Diagnostics.HasError())
}

// ── eventual consistency ──────────────────────────────────────────────────────

func testSuiteTestFastSettle(t *testing.T) {
	t.Helper()
	oldTimeout, oldInterval := testSuiteSettleTimeout, testSuiteSettleInterval
	testSuiteSettleTimeout, testSuiteSettleInterval = 300*time.Millisecond, time.Millisecond
	t.Cleanup(func() { testSuiteSettleTimeout, testSuiteSettleInterval = oldTimeout, oldInterval })
}

// testSuiteTestStaleReads serves a stale suite for the first stale reads and
// the current one afterwards, for either expansion.
func testSuiteTestStaleReads(m *azdosdkmocks.MockTestplanClient, stale, current *testplan.TestSuite, staleReads int32) *int32 {
	var calls int32
	m.EXPECT().GetTestSuiteById(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ testplan.GetTestSuiteByIdArgs) (*testplan.TestSuite, error) {
			if atomic.AddInt32(&calls, 1) <= staleReads {
				return stale, nil
			}
			return current, nil
		}).AnyTimes()
	return &calls
}

func testSuiteTestResource(t *testing.T) (*TestSuiteResource, *azdosdkmocks.MockTestplanClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	m := azdosdkmocks.NewMockTestplanClient(ctrl)
	return &TestSuiteResource{client: &client.AggregatedClient{TestPlanClient: m, Ctx: context.Background()}}, m
}

func testSuiteTestPlanValue(t *testing.T, model testSuiteModel) tfsdk.Plan {
	t.Helper()
	s := testSuiteTestSchema(t)
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &model).HasError())
	return plan
}

// A rename whose write response omits the suite and whose first reads still
// return the old name must settle on the new one, not fail with "inconsistent
// result after apply".
func TestUnitTestSuite_Update_staleReadAfterRename(t *testing.T) {
	testSuiteTestFastSettle(t)
	r, m := testSuiteTestResource(t)

	state := testSuiteTestModel()
	state.ID = types.StringValue("10")
	flattenTestSuite(&state, testSuiteTestAPISuite("old"))
	state.ProjectID = types.StringValue("proj")

	plan := state
	plan.Name = types.StringValue("new")
	plan.Revision = types.Int64Unknown()

	written := &testplan.TestSuite{Id: converter.Int(10)}
	m.EXPECT().UpdateTestSuite(gomock.Any(), gomock.Any()).Return(written, nil)
	calls := testSuiteTestStaleReads(m, testSuiteTestAPISuite("old"), testSuiteTestAPISuite("new"), 4)

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: testSuiteTestSchema(t), Raw: tftypes.NewValue(testSuiteTestSchema(t).Type().TerraformType(context.Background()), nil)}}
	stateObj := testSuiteTestPlanValue(t, state)
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  testSuiteTestPlanValue(t, plan),
		State: tfsdk.State{Schema: stateObj.Schema, Raw: stateObj.Raw},
	}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got testSuiteModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "new", got.Name.ValueString())
	assert.Greater(t, atomic.LoadInt32(calls), int32(4), "it must have polled past the stale reads")
}

// The write response is trusted when it already reflects the plan, but
// expansions a write does not return come from a read.
func TestUnitTestSuite_Create_settlesDefaultTesters(t *testing.T) {
	testSuiteTestFastSettle(t)
	r, m := testSuiteTestResource(t)

	model := testSuiteTestModel()
	model.DefaultTesters = testSuiteSetOf([]string{testSuiteTestTesterA})

	written := testSuiteTestAPISuite("suite") // a write returns no testers
	read := testSuiteTestAPISuite("suite")
	read.DefaultTesters = &[]webapi.IdentityRef{{Id: converter.String(testSuiteTestTesterA)}}

	m.EXPECT().CreateTestSuite(gomock.Any(), gomock.Any()).Return(written, nil)
	testSuiteTestStaleReads(m, written, read, 2)

	s := testSuiteTestSchema(t)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: testSuiteTestPlanValue(t, model)}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got testSuiteModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, []string{testSuiteTestTesterA}, testSuiteStringSet(got.DefaultTesters))
	assert.Equal(t, "10", got.ID.ValueString())
}

// A service that never reflects the write ends in a clear error, not a hang.
func TestUnitTestSuite_Update_timesOutWithClearError(t *testing.T) {
	testSuiteTestFastSettle(t)
	r, m := testSuiteTestResource(t)

	state := testSuiteTestModel()
	state.ID = types.StringValue("10")
	flattenTestSuite(&state, testSuiteTestAPISuite("old"))
	plan := state
	plan.Name = types.StringValue("new")

	// Neither the write response nor any read ever carries the new name.
	m.EXPECT().UpdateTestSuite(gomock.Any(), gomock.Any()).Return(testSuiteTestAPISuite("old"), nil)
	testSuiteTestStaleReads(m, testSuiteTestAPISuite("old"), testSuiteTestAPISuite("old"), 1<<30)

	s := testSuiteTestSchema(t)
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	stateObj := testSuiteTestPlanValue(t, state)
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  testSuiteTestPlanValue(t, plan),
		State: tfsdk.State{Schema: stateObj.Schema, Raw: stateObj.Raw},
	}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "does not reflect")
}

func TestUnitTestSuite_Update_contextCancelStopsPolling(t *testing.T) {
	testSuiteTestFastSettle(t)
	testSuiteSettleTimeout = time.Minute
	r, m := testSuiteTestResource(t)

	plan := testSuiteTestModel()
	plan.ID = types.StringValue("10")
	plan.Name = types.StringValue("new")
	m.EXPECT().GetTestSuiteById(gomock.Any(), gomock.Any()).Return(testSuiteTestAPISuite("old"), nil).AnyTimes()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := testSuiteSettle(ctx, r.client, "proj", 5, 10, &plan, testSuiteTestAPISuite("old"))
	require.Error(t, err)
	assert.ErrorIs(t, err, context.Canceled)
}

func TestUnitTestSuite_settle_toleratesNotFoundRightAfterWrite(t *testing.T) {
	testSuiteTestFastSettle(t)
	r, m := testSuiteTestResource(t)

	var calls int32
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("not found")}
	m.EXPECT().GetTestSuiteById(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ testplan.GetTestSuiteByIdArgs) (*testplan.TestSuite, error) {
			if atomic.AddInt32(&calls, 1) <= 2 {
				return nil, notFound
			}
			return testSuiteTestAPISuite("suite"), nil
		}).AnyTimes()

	plan := testSuiteTestModel()
	got, err := testSuiteSettle(context.Background(), r.client, "proj", 5, 10, &plan, testSuiteTestAPISuite("suite"))
	require.NoError(t, err)
	assert.Equal(t, "suite", *got.Name)
}

func TestUnitTestSuite_Read_returnsNonNotFoundErrors(t *testing.T) {
	r, m := testSuiteTestResource(t)
	m.EXPECT().GetTestSuiteById(gomock.Any(), gomock.Any()).
		Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("boom")}).AnyTimes()

	state := testSuiteTestModel()
	state.ID = types.StringValue("10")
	s := testSuiteTestSchema(t)
	stateObj := testSuiteTestPlanValue(t, state)
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: stateObj.Raw}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: stateObj.Raw}}, resp)
	require.True(t, resp.Diagnostics.HasError(), "a 500 is a failure, never 'gone'")
	assert.False(t, resp.State.Raw.IsNull(), "the resource must stay in state")
}

func TestUnitTestSuite_Read_notFoundRemovesResource(t *testing.T) {
	r, m := testSuiteTestResource(t)
	m.EXPECT().GetTestSuiteById(gomock.Any(), gomock.Any()).
		Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("gone")}).AnyTimes()

	state := testSuiteTestModel()
	state.ID = types.StringValue("10")
	s := testSuiteTestSchema(t)
	stateObj := testSuiteTestPlanValue(t, state)
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: stateObj.Raw}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: stateObj.Raw}}, resp)
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

// When the write response already carries the new values it is the source of
// state, even while reads are still stale.
func TestUnitTestSuite_Update_trustsTheWriteResponse(t *testing.T) {
	testSuiteTestFastSettle(t)
	r, m := testSuiteTestResource(t)

	state := testSuiteTestModel()
	state.ID = types.StringValue("10")
	flattenTestSuite(&state, testSuiteTestAPISuite("old"))
	plan := state
	plan.Name = types.StringValue("new")

	m.EXPECT().UpdateTestSuite(gomock.Any(), gomock.Any()).Return(testSuiteTestAPISuite("new"), nil)
	testSuiteTestStaleReads(m, testSuiteTestAPISuite("old"), testSuiteTestAPISuite("old"), 1<<30)

	s := testSuiteTestSchema(t)
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	stateObj := testSuiteTestPlanValue(t, state)
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  testSuiteTestPlanValue(t, plan),
		State: tfsdk.State{Schema: stateObj.Schema, Raw: stateObj.Raw},
	}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got testSuiteModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "new", got.Name.ValueString())
}
