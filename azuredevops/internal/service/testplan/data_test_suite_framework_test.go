//go:build all || data_test_suite

package testplan

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func testSuiteDataTestSchema(t *testing.T) datasource.SchemaResponse {
	t.Helper()
	resp := datasource.SchemaResponse{}
	NewTestSuiteDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp
}

// testSuiteDataTestConfig builds a config with the given lookup inputs; the
// computed attributes are null as in a real config.
func testSuiteDataTestConfig(t *testing.T, suiteID, name, suiteType string) tfsdk.Config {
	t.Helper()
	s := testSuiteDataTestSchema(t).Schema
	str := func(v string) types.String {
		if v == "" {
			return types.StringNull()
		}
		return types.StringValue(v)
	}
	model := testSuiteDataModel{
		ProjectID:               types.StringValue("proj"),
		PlanID:                  types.StringValue("5"),
		SuiteID:                 str(suiteID),
		Name:                    str(name),
		SuiteType:               str(suiteType),
		ID:                      types.StringNull(),
		ParentSuiteID:           types.StringNull(),
		ParentSuiteName:         types.StringNull(),
		PlanName:                types.StringNull(),
		QueryString:             types.StringNull(),
		RequirementID:           types.Int64Null(),
		DefaultConfigurationIDs: types.SetNull(types.StringType),
		DefaultTesters:          types.SetNull(types.StringType),
		Revision:                types.Int64Null(),
		LastError:               types.StringNull(),
		LastPopulatedDate:       types.StringNull(),
		LastUpdatedBy:           types.StringNull(),
		LastUpdatedDate:         types.StringNull(),
		Children:                types.ListNull(testSuiteChildObjectType()),
	}
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &model).HasError())
	return tfsdk.Config{Schema: s, Raw: state.Raw}
}

func testSuiteDataTestSource(t *testing.T) (*TestSuiteDataSource, *azdosdkmocks.MockTestplanClient) {
	t.Helper()
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	return &TestSuiteDataSource{client: &client.AggregatedClient{TestPlanClient: m, Ctx: context.Background()}}, m
}

func testSuiteDataTestRead(t *testing.T, d *TestSuiteDataSource, cfg tfsdk.Config) *datasource.ReadResponse {
	t.Helper()
	s := testSuiteDataTestSchema(t).Schema
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	return resp
}

func testSuiteDataTestSuite(id int, name string, suiteType testplan.TestSuiteType) testplan.TestSuite {
	return testplan.TestSuite{
		Id:        converter.Int(id),
		Name:      converter.String(name),
		SuiteType: &suiteType,
		Plan:      &testplan.TestPlanReference{Id: converter.Int(5), Name: converter.String("plan")},
	}
}

func TestUnitTestSuiteDataSource_Schema(t *testing.T) {
	resp := testSuiteDataTestSchema(t)
	meta := datasource.MetadataResponse{}
	NewTestSuiteDataSource().Metadata(context.Background(), datasource.MetadataRequest{}, &meta)
	assert.Equal(t, "betterado_test_suite", meta.TypeName)

	for _, name := range []string{"project_id", "plan_id"} {
		assert.True(t, resp.Schema.Attributes[name].IsRequired(), "%s must be required", name)
	}
	for _, name := range []string{"suite_id", "name", "suite_type"} {
		a := resp.Schema.Attributes[name]
		assert.True(t, a.IsOptional() && a.IsComputed(), "%s must be a lookup input that is also read back", name)
	}
	for _, name := range []string{
		"id", "revision", "last_error", "last_populated_date", "last_updated_by", "last_updated_date",
		"has_children", "children", "plan_name", "parent_suite_id", "parent_suite_name", "query_string", "requirement_id",
		"inherit_default_configurations", "default_configuration_ids", "default_testers",
	} {
		a, ok := resp.Schema.Attributes[name]
		require.True(t, ok, "attribute %q must exist", name)
		assert.True(t, a.IsComputed() && !a.IsOptional(), "%s must be read-only", name)
	}
}

func TestUnitTestSuiteDataSource_requiresExactlyOneLookup(t *testing.T) {
	validators := (&TestSuiteDataSource{}).ConfigValidators(context.Background())
	require.Len(t, validators, 1)
	for name, tc := range map[string]struct {
		suiteID, suiteName string
		wantError          bool
	}{
		"id only":   {"10", "", false},
		"name only": {"", "Smoke", false},
		"both":      {"10", "Smoke", true},
		"neither":   {"", "", true},
	} {
		resp := &datasource.ValidateConfigResponse{}
		validators[0].ValidateDataSource(context.Background(),
			datasource.ValidateConfigRequest{Config: testSuiteDataTestConfig(t, tc.suiteID, tc.suiteName, "")}, resp)
		assert.Equal(t, tc.wantError, resp.Diagnostics.HasError(), name)
	}
}

func TestUnitTestSuiteDataSource_readBySuiteID(t *testing.T) {
	d, m := testSuiteDataTestSource(t)
	suite := testSuiteDataTestSuite(10, "Smoke", testplan.TestSuiteTypeValues.StaticTestSuite)
	suite.Revision = converter.Int(3)
	m.EXPECT().GetTestSuiteById(gomock.Any(), gomock.Any()).Return(&suite, nil).AnyTimes()

	resp := testSuiteDataTestRead(t, d, testSuiteDataTestConfig(t, "10", "", ""))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got testSuiteDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "10", got.ID.ValueString())
	assert.Equal(t, "10", got.SuiteID.ValueString())
	assert.Equal(t, "Smoke", got.Name.ValueString())
	assert.Equal(t, "plan", got.PlanName.ValueString())
	assert.Equal(t, int64(3), got.Revision.ValueInt64())
}

func TestUnitTestSuiteDataSource_readByName_followsContinuationAndFilters(t *testing.T) {
	d, m := testSuiteDataTestSource(t)
	static := testplan.TestSuiteTypeValues.StaticTestSuite
	dynamic := testplan.TestSuiteTypeValues.DynamicTestSuite

	first := &testplan.GetTestSuitesForPlanResponseValue{
		Value:             []testplan.TestSuite{testSuiteDataTestSuite(1, "Plan", static), testSuiteDataTestSuite(11, "Smoke", static)},
		ContinuationToken: "next",
	}
	second := &testplan.GetTestSuitesForPlanResponseValue{
		Value: []testplan.TestSuite{testSuiteDataTestSuite(12, "Smoke", dynamic)},
	}
	m.EXPECT().GetTestSuitesForPlan(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args testplan.GetTestSuitesForPlanArgs) (*testplan.GetTestSuitesForPlanResponseValue, error) {
			if args.ContinuationToken != nil && *args.ContinuationToken == "next" {
				return second, nil
			}
			return first, nil
		}).AnyTimes()
	picked := testSuiteDataTestSuite(12, "Smoke", dynamic)
	m.EXPECT().GetTestSuiteById(gomock.Any(), gomock.Any()).Return(&picked, nil).AnyTimes()

	// Two suites share the name: the type tells them apart.
	resp := testSuiteDataTestRead(t, d, testSuiteDataTestConfig(t, "", "Smoke", string(dynamic)))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got testSuiteDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "12", got.SuiteID.ValueString())

	// Without the type the name is ambiguous, which is an error.
	ambiguous := testSuiteDataTestRead(t, d, testSuiteDataTestConfig(t, "", "Smoke", ""))
	require.True(t, ambiguous.Diagnostics.HasError())
	assert.Contains(t, ambiguous.Diagnostics.Errors()[0].Detail(), "2 suites")
}

func TestUnitTestSuiteDataSource_readByName_noMatchIsAnError(t *testing.T) {
	d, m := testSuiteDataTestSource(t)
	m.EXPECT().GetTestSuitesForPlan(gomock.Any(), gomock.Any()).
		Return(&testplan.GetTestSuitesForPlanResponseValue{Value: []testplan.TestSuite{testSuiteDataTestSuite(1, "Plan", testplan.TestSuiteTypeValues.StaticTestSuite)}}, nil)

	resp := testSuiteDataTestRead(t, d, testSuiteDataTestConfig(t, "", "Missing", ""))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no suite named")
}

func TestUnitTestSuiteDataSource_listErrorIsReturned(t *testing.T) {
	d, m := testSuiteDataTestSource(t)
	m.EXPECT().GetTestSuitesForPlan(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := testSuiteDataTestRead(t, d, testSuiteDataTestConfig(t, "", "Smoke", ""))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitTestSuiteDataSource_notFoundIsAnError(t *testing.T) {
	d, m := testSuiteDataTestSource(t)
	m.EXPECT().GetTestSuiteById(gomock.Any(), gomock.Any()).
		Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("gone")}).AnyTimes()

	resp := testSuiteDataTestRead(t, d, testSuiteDataTestConfig(t, "10", "", ""))
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Test suite not found", resp.Diagnostics.Errors()[0].Summary())
}
