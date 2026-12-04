//go:build all || resource_test_plan

package testplan

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	testPlanFieldsProjectID = "11111111-1111-1111-1111-111111111111"
	testPlanFieldsOwnerID   = "22222222-2222-2222-2222-222222222222"
)

// testPlanFieldsAPIPlan is a plan as the service returns it, every field set.
func testPlanFieldsAPIPlan() *testplan.TestPlan {
	start, _ := testPlanParseDate("start_date", types.StringValue("2026-02-01T00:00:00Z"))
	end, _ := testPlanParseDate("end_date", types.StringValue("2026-03-01T00:00:00Z"))
	updated, _ := testPlanParseDate("updated_date", types.StringValue("2026-02-15T10:30:00Z"))
	return &testplan.TestPlan{
		Id:              converter.Int(42),
		Name:            converter.String("plan"),
		Description:     converter.String("what it covers"),
		AreaPath:        converter.String("proj"),
		Iteration:       converter.String("proj\\Sprint 1"),
		StartDate:       start,
		EndDate:         end,
		State:           converter.String("Inactive"),
		Owner:           &webapi.IdentityRef{Id: converter.String(testPlanFieldsOwnerID)},
		BuildId:         converter.Int(129),
		BuildDefinition: &testplan.BuildDefinitionReference{Id: converter.Int(7), Name: converter.String("ci")},
		ReleaseEnvironmentDefinition: &test.ReleaseEnvironmentDefinitionReference{
			DefinitionId:            converter.Int(11),
			EnvironmentDefinitionId: converter.Int(12),
		},
		TestOutcomeSettings: &test.TestOutcomeSettings{SyncOutcomeAcrossSuites: converter.Bool(true)},
		Revision:            converter.Int(5),
		PreviousBuildId:     converter.Int(100),
		Project:             &core.TeamProjectReference{},
		RootSuite:           &testplan.TestSuiteReference{Id: converter.Int(43), Name: converter.String("plan")},
		UpdatedBy:           &webapi.IdentityRef{Id: converter.String(testPlanFieldsOwnerID)},
		UpdatedDate:         updated,
	}
}

// testPlanFieldsConfigured is a model with every writable attribute set.
func testPlanFieldsConfigured() testPlanModel {
	return testPlanModel{
		ID:                             types.StringUnknown(),
		ProjectID:                      types.StringValue(testPlanFieldsProjectID),
		Name:                           types.StringValue("plan"),
		Description:                    types.StringValue("what it covers"),
		AreaPath:                       types.StringUnknown(),
		IterationPath:                  types.StringUnknown(),
		StartDate:                      types.StringValue("2026-02-01T00:00:00Z"),
		EndDate:                        types.StringValue("2026-03-01T00:00:00Z"),
		State:                          types.StringValue("Inactive"),
		Owner:                          types.StringValue(testPlanFieldsOwnerID),
		BuildID:                        types.Int64Value(129),
		BuildDefinitionID:              types.Int64Value(7),
		ReleaseDefinitionID:            types.Int64Value(11),
		ReleaseEnvironmentDefinitionID: types.Int64Value(12),
		SyncOutcomeAcrossSuites:        types.BoolValue(true),
		RootSuiteID:                    types.StringUnknown(),
		RootSuiteName:                  types.StringUnknown(),
		BuildDefinitionName:            types.StringUnknown(),
		Revision:                       types.Int64Unknown(),
		PreviousBuildID:                types.Int64Unknown(),
		UpdatedBy:                      types.StringUnknown(),
		UpdatedDate:                    types.StringUnknown(),
	}
}

func testPlanFieldsSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewTestPlanResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func testPlanFieldsPlan(t *testing.T, m testPlanModel) tfsdk.Plan {
	t.Helper()
	s := testPlanFieldsSchema(t).Schema
	p := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, p.Set(context.Background(), &m).HasError())
	return p
}

func testPlanFieldsState(t *testing.T, m testPlanModel) tfsdk.State {
	t.Helper()
	s := testPlanFieldsSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func testPlanFieldsResource(t *testing.T) (*TestPlanResource, *azdosdkmocks.MockTestplanClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	m := azdosdkmocks.NewMockTestplanClient(ctrl)
	return &TestPlanResource{client: &client.AggregatedClient{TestPlanClient: m, Ctx: context.Background()}}, m
}

// ── schema ────────────────────────────────────────────────────────────────────

func TestUnitTestPlanFields_Schema(t *testing.T) {
	attrs := testPlanFieldsSchema(t).Schema.Attributes
	for _, name := range []string{"state", "owner", "build_id", "build_definition_id", "release_definition_id", "release_environment_definition_id", "sync_outcome_across_suites"} {
		a, ok := attrs[name]
		require.True(t, ok, name)
		assert.True(t, a.IsOptional() && a.IsComputed(), "%s is Optional and Computed", name)
	}
	d, ok := attrs["description"]
	require.True(t, ok)
	assert.True(t, d.IsOptional() && !d.IsComputed(), "description is Optional only")
	for _, name := range []string{"revision", "updated_by", "updated_date", "previous_build_id", "root_suite_name", "build_definition_name", "root_suite_id"} {
		a, ok := attrs[name]
		require.True(t, ok, name)
		assert.True(t, a.IsComputed() && !a.IsOptional() && !a.IsRequired(), "%s is Computed only", name)
	}
}

func runTestPlanStringValidators(t *testing.T, attribute string, value types.String) bool {
	t.Helper()
	attr, ok := testPlanFieldsSchema(t).Schema.Attributes[attribute]
	require.True(t, ok)
	type withValidators interface{ StringValidators() []validator.String }
	vs, ok := attr.(withValidators)
	require.True(t, ok, "%s has string validators", attribute)
	failed := false
	for _, v := range vs.StringValidators() {
		var resp validator.StringResponse
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: value}, &resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return failed
}

func TestUnitTestPlanFields_NameValidator(t *testing.T) {
	assert.False(t, runTestPlanStringValidators(t, "name", types.StringValue("Sprint 1 plan")))
	assert.True(t, runTestPlanStringValidators(t, "name", types.StringValue("")), "empty name rejected")
	assert.True(t, runTestPlanStringValidators(t, "name", types.StringValue("   ")), "blank name rejected")
}

func TestUnitTestPlanFields_DateValidators(t *testing.T) {
	for _, attribute := range []string{"start_date", "end_date"} {
		for _, ok := range []string{"2026-02-01T00:00:00Z", "2026-02-01T10:00:00+02:00"} {
			assert.False(t, runTestPlanStringValidators(t, attribute, types.StringValue(ok)), "%s accepts %s", attribute, ok)
		}
		for _, bad := range []string{"2026-02-01", "tomorrow", "01/02/2026", "2026-13-01T00:00:00Z"} {
			assert.True(t, runTestPlanStringValidators(t, attribute, types.StringValue(bad)), "%s rejects %s", attribute, bad)
		}
		assert.False(t, runTestPlanStringValidators(t, attribute, types.StringUnknown()), "unknown is not validated")
	}
}

func testPlanFieldsValidateConfig(t *testing.T, start, end types.String) resource.ValidateConfigResponse {
	t.Helper()
	m := testPlanFieldsConfigured()
	m.StartDate, m.EndDate = start, end
	s := testPlanFieldsSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	cfg := tfsdk.Config{Schema: s, Raw: st.Raw}
	var resp resource.ValidateConfigResponse
	NewTestPlanResource().(*TestPlanResource).ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: cfg}, &resp)
	return resp
}

func TestUnitTestPlanFields_EndBeforeStartRejected(t *testing.T) {
	resp := testPlanFieldsValidateConfig(t, types.StringValue("2026-03-01T00:00:00Z"), types.StringValue("2026-02-01T00:00:00Z"))
	assert.True(t, resp.Diagnostics.HasError(), "end before start is rejected")

	resp = testPlanFieldsValidateConfig(t, types.StringValue("2026-02-01T00:00:00Z"), types.StringValue("2026-03-01T00:00:00Z"))
	assert.False(t, resp.Diagnostics.HasError())

	// The same instant written with different offsets is not "before".
	resp = testPlanFieldsValidateConfig(t, types.StringValue("2026-02-01T02:00:00+02:00"), types.StringValue("2026-02-01T00:00:00Z"))
	assert.False(t, resp.Diagnostics.HasError())

	resp = testPlanFieldsValidateConfig(t, types.StringUnknown(), types.StringValue("2026-02-01T00:00:00Z"))
	assert.False(t, resp.Diagnostics.HasError(), "unknown start is not checked")
	resp = testPlanFieldsValidateConfig(t, types.StringNull(), types.StringNull())
	assert.False(t, resp.Diagnostics.HasError())
}

// ── expand ────────────────────────────────────────────────────────────────────

func TestUnitTestPlanFields_ExpandCreateCarriesEveryWritableField(t *testing.T) {
	m := testPlanFieldsConfigured()
	p, err := expandTestPlan(&m)
	require.NoError(t, err)
	assert.Equal(t, "plan", *p.Name)
	assert.Equal(t, "what it covers", *p.Description)
	assert.Equal(t, "Inactive", *p.State)
	assert.Equal(t, testPlanFieldsOwnerID, *p.Owner.Id)
	assert.Equal(t, 129, *p.BuildId)
	assert.Equal(t, 7, *p.BuildDefinition.Id)
	assert.Equal(t, 11, *p.ReleaseEnvironmentDefinition.DefinitionId)
	assert.Equal(t, 12, *p.ReleaseEnvironmentDefinition.EnvironmentDefinitionId)
	assert.True(t, *p.TestOutcomeSettings.SyncOutcomeAcrossSuites)
	assert.Nil(t, p.AreaPath, "an unknown computed attribute is not sent")
	require.NotNil(t, p.StartDate)
}

func TestUnitTestPlanFields_ExpandUpdateCarriesEveryWritableField(t *testing.T) {
	m := testPlanFieldsConfigured()
	prior := testPlanFieldsConfigured()
	p, err := expandTestPlanUpdate(&m, &prior)
	require.NoError(t, err)
	assert.Equal(t, "what it covers", *p.Description)
	assert.Equal(t, "Inactive", *p.State)
	assert.Equal(t, testPlanFieldsOwnerID, *p.Owner.Id)
	assert.Equal(t, 129, *p.BuildId)
	assert.Equal(t, 7, *p.BuildDefinition.Id)
	assert.Equal(t, 12, *p.ReleaseEnvironmentDefinition.EnvironmentDefinitionId)
	assert.True(t, *p.TestOutcomeSettings.SyncOutcomeAcrossSuites)
}

func TestUnitTestPlanFields_ExpandUpdateFalseBoolIsSent(t *testing.T) {
	m := testPlanFieldsConfigured()
	m.SyncOutcomeAcrossSuites = types.BoolValue(false)
	p, err := expandTestPlanUpdate(&m, &m)
	require.NoError(t, err)
	require.NotNil(t, p.TestOutcomeSettings)
	assert.False(t, *p.TestOutcomeSettings.SyncOutcomeAcrossSuites, "false is a value, not an absent field")
}

func TestUnitTestPlanFields_ExpandUpdateClearsRemovedDescription(t *testing.T) {
	prior := testPlanFieldsConfigured()
	m := testPlanFieldsConfigured()
	m.Description = types.StringNull()
	p, err := expandTestPlanUpdate(&m, &prior)
	require.NoError(t, err)
	require.NotNil(t, p.Description, "a removed description is sent as an empty string")
	assert.Equal(t, "", *p.Description)

	prior.Description = types.StringNull()
	p, err = expandTestPlanUpdate(&m, &prior)
	require.NoError(t, err)
	assert.Nil(t, p.Description, "nothing to clear when it was never set")
}

// The defect: an unparsable date used to be dropped from the body, so the
// apply succeeded with the date unset.
func TestUnitTestPlanFields_ExpandRejectsUnparsableDates(t *testing.T) {
	for _, field := range []string{"start_date", "end_date"} {
		m := testPlanFieldsConfigured()
		if field == "start_date" {
			m.StartDate = types.StringValue("not-a-date")
		} else {
			m.EndDate = types.StringValue("2026-03-01")
		}
		_, err := expandTestPlan(&m)
		require.Error(t, err, "create: %s", field)
		assert.Contains(t, err.Error(), field)
		_, err = expandTestPlanUpdate(&m, &m)
		require.Error(t, err, "update: %s", field)
		assert.Contains(t, err.Error(), field)
	}
}

// ── flatten ───────────────────────────────────────────────────────────────────

func TestUnitTestPlanFields_FlattenMapsEveryField(t *testing.T) {
	var m testPlanModel
	flattenTestPlan(&m, testPlanFieldsAPIPlan())
	assert.Equal(t, "42", m.ID.ValueString())
	assert.Equal(t, "what it covers", m.Description.ValueString())
	assert.Equal(t, "Inactive", m.State.ValueString())
	assert.Equal(t, testPlanFieldsOwnerID, m.Owner.ValueString())
	assert.Equal(t, int64(129), m.BuildID.ValueInt64())
	assert.Equal(t, int64(7), m.BuildDefinitionID.ValueInt64())
	assert.Equal(t, "ci", m.BuildDefinitionName.ValueString())
	assert.Equal(t, int64(11), m.ReleaseDefinitionID.ValueInt64())
	assert.Equal(t, int64(12), m.ReleaseEnvironmentDefinitionID.ValueInt64())
	assert.True(t, m.SyncOutcomeAcrossSuites.ValueBool())
	assert.Equal(t, int64(5), m.Revision.ValueInt64())
	assert.Equal(t, int64(100), m.PreviousBuildID.ValueInt64())
	assert.Equal(t, "43", m.RootSuiteID.ValueString())
	assert.Equal(t, "plan", m.RootSuiteName.ValueString())
	assert.Equal(t, testPlanFieldsOwnerID, m.UpdatedBy.ValueString())
	assert.Equal(t, "2026-02-15T10:30:00Z", m.UpdatedDate.ValueString())
	assert.Equal(t, "2026-02-01T00:00:00Z", m.StartDate.ValueString())
}

func TestUnitTestPlanFields_FlattenSparsePlan(t *testing.T) {
	m := testPlanModel{Description: types.StringNull()}
	flattenTestPlan(&m, &testplan.TestPlan{Id: converter.Int(1), Name: converter.String("bare")})
	assert.True(t, m.Description.IsNull(), "an unset description stays null")
	assert.True(t, m.BuildID.IsNull())
	assert.True(t, m.BuildDefinitionID.IsNull())
	assert.True(t, m.ReleaseDefinitionID.IsNull())
	assert.False(t, m.SyncOutcomeAcrossSuites.ValueBool(), "absent outcome settings read as false")
	assert.Equal(t, "", m.StartDate.ValueString())
	assert.Equal(t, "", m.RootSuiteName.ValueString())
	assert.False(t, m.Revision.IsUnknown())
}

func TestUnitTestPlanFields_FlattenKeepsDescriptionSetToEmpty(t *testing.T) {
	m := testPlanModel{Description: types.StringValue("")}
	flattenTestPlan(&m, &testplan.TestPlan{Id: converter.Int(1), Name: converter.String("bare")})
	assert.False(t, m.Description.IsNull())
	assert.Equal(t, "", m.Description.ValueString())
}

func TestUnitTestPlanFields_FlattenKeepsSameInstantAsConfigured(t *testing.T) {
	m := testPlanModel{StartDate: types.StringValue("2026-02-01T02:00:00+02:00")}
	flattenTestPlan(&m, testPlanFieldsAPIPlan())
	assert.Equal(t, "2026-02-01T02:00:00+02:00", m.StartDate.ValueString(), "same instant: the configured text is kept")

	m = testPlanModel{StartDate: types.StringValue("2026-02-02T00:00:00Z")}
	flattenTestPlan(&m, testPlanFieldsAPIPlan())
	assert.Equal(t, "2026-02-01T00:00:00Z", m.StartDate.ValueString(), "a different instant is reported as the server holds it")
}

// ── CRUD: state comes from the write's own response ───────────────────────────

func TestUnitTestPlanFields_CreateUsesWriteResponseNotARead(t *testing.T) {
	r, m := testPlanFieldsResource(t)
	// No GetTestPlanById expectation: a read after the write would fail the
	// test, because the service can still serve the old (or no) plan then.
	m.EXPECT().CreateTestPlan(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args testplan.CreateTestPlanArgs) (*testplan.TestPlan, error) {
			assert.Equal(t, "what it covers", *args.TestPlanCreateParams.Description)
			assert.Equal(t, testPlanFieldsProjectID, *args.Project)
			return testPlanFieldsAPIPlan(), nil
		})

	plan := testPlanFieldsConfigured()
	resp := resource.CreateResponse{State: testPlanFieldsState(t, testPlanModel{})}
	r.Create(context.Background(), resource.CreateRequest{Plan: testPlanFieldsPlan(t, plan)}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got testPlanModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "42", got.ID.ValueString())
	assert.Equal(t, int64(5), got.Revision.ValueInt64())
	assert.Equal(t, "ci", got.BuildDefinitionName.ValueString())
}

func TestUnitTestPlanFields_CreateWithBadDateCallsNoAPI(t *testing.T) {
	r, _ := testPlanFieldsResource(t) // no expectations: any call fails
	plan := testPlanFieldsConfigured()
	plan.EndDate = types.StringValue("31/01/2026")
	resp := resource.CreateResponse{State: testPlanFieldsState(t, testPlanModel{})}
	r.Create(context.Background(), resource.CreateRequest{Plan: testPlanFieldsPlan(t, plan)}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "end_date")
}

func TestUnitTestPlanFields_CreateRefusesAResponseWithoutAnID(t *testing.T) {
	r, m := testPlanFieldsResource(t)
	m.EXPECT().CreateTestPlan(gomock.Any(), gomock.Any()).Return(&testplan.TestPlan{Name: converter.String("x")}, nil)
	resp := resource.CreateResponse{State: testPlanFieldsState(t, testPlanModel{})}
	r.Create(context.Background(), resource.CreateRequest{Plan: testPlanFieldsPlan(t, testPlanFieldsConfigured())}, &resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func testPlanFieldsStored() testPlanModel {
	m := testPlanFieldsConfigured()
	flattenTestPlan(&m, testPlanFieldsAPIPlan())
	m.Name = types.StringValue("old name")
	return m
}

func TestUnitTestPlanFields_UpdateUsesWriteResponseNotARead(t *testing.T) {
	r, m := testPlanFieldsResource(t)
	updated := testPlanFieldsAPIPlan()
	updated.Name = converter.String("new name")
	updated.Revision = converter.Int(6)
	m.EXPECT().UpdateTestPlan(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args testplan.UpdateTestPlanArgs) (*testplan.TestPlan, error) {
			assert.Equal(t, 42, *args.PlanId)
			assert.Equal(t, "new name", *args.TestPlanUpdateParams.Name)
			return updated, nil
		})

	planned := testPlanFieldsStored()
	planned.Name = types.StringValue("new name")
	planned.Revision = types.Int64Unknown()
	resp := resource.UpdateResponse{State: testPlanFieldsState(t, testPlanFieldsStored())}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  testPlanFieldsPlan(t, planned),
		State: testPlanFieldsState(t, testPlanFieldsStored()),
	}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got testPlanModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "new name", got.Name.ValueString(), "the renamed plan is read back from the PATCH response")
	assert.Equal(t, int64(6), got.Revision.ValueInt64())
	assert.Equal(t, "42", got.ID.ValueString())
}

func TestUnitTestPlanFields_UpdateErrorsAreSurfaced(t *testing.T) {
	r, m := testPlanFieldsResource(t)
	m.EXPECT().UpdateTestPlan(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := resource.UpdateResponse{State: testPlanFieldsState(t, testPlanFieldsStored())}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  testPlanFieldsPlan(t, testPlanFieldsStored()),
		State: testPlanFieldsState(t, testPlanFieldsStored()),
	}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

// ── Read / Delete ─────────────────────────────────────────────────────────────

func testPlanFieldsStatusError(code int) error {
	return &azuredevops.WrappedError{StatusCode: converter.Int(code), Message: converter.String("status")}
}

func TestUnitTestPlanFields_ReadRemovesStateOnlyOn404(t *testing.T) {
	for _, tc := range []struct {
		name      string
		err       error
		wantError bool
		wantGone  bool
	}{
		{"404 by value", azuredevops.WrappedError{StatusCode: converter.Int(404)}, false, true},
		{"404 by pointer", testPlanFieldsStatusError(404), false, true},
		{"403", testPlanFieldsStatusError(403), true, false},
		{"transport", errors.New("connection reset"), true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, m := testPlanFieldsResource(t)
			m.EXPECT().GetTestPlanById(gomock.Any(), gomock.Any()).Return(nil, tc.err)
			resp := resource.ReadResponse{State: testPlanFieldsState(t, testPlanFieldsStored())}
			r.Read(context.Background(), resource.ReadRequest{State: testPlanFieldsState(t, testPlanFieldsStored())}, &resp)
			assert.Equal(t, tc.wantError, resp.Diagnostics.HasError())
			assert.Equal(t, tc.wantGone, resp.State.Raw.IsNull())
		})
	}
}

func TestUnitTestPlanFields_ReadRefreshesComputedFields(t *testing.T) {
	r, m := testPlanFieldsResource(t)
	changed := testPlanFieldsAPIPlan()
	changed.Revision = converter.Int(9)
	changed.UpdatedBy = &webapi.IdentityRef{Id: converter.String("33333333-3333-3333-3333-333333333333")}
	m.EXPECT().GetTestPlanById(gomock.Any(), gomock.Any()).Return(changed, nil)
	resp := resource.ReadResponse{State: testPlanFieldsState(t, testPlanFieldsStored())}
	r.Read(context.Background(), resource.ReadRequest{State: testPlanFieldsState(t, testPlanFieldsStored())}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got testPlanModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(9), got.Revision.ValueInt64())
	assert.Equal(t, "33333333-3333-3333-3333-333333333333", got.UpdatedBy.ValueString())
}

func TestUnitTestPlanFields_DeleteTreats404AsGone(t *testing.T) {
	r, m := testPlanFieldsResource(t)
	m.EXPECT().DeleteTestPlan(gomock.Any(), gomock.Any()).Return(testPlanFieldsStatusError(404))
	var resp resource.DeleteResponse
	r.Delete(context.Background(), resource.DeleteRequest{State: testPlanFieldsState(t, testPlanFieldsStored())}, &resp)
	assert.False(t, resp.Diagnostics.HasError())

	r, m = testPlanFieldsResource(t)
	m.EXPECT().DeleteTestPlan(gomock.Any(), gomock.Any()).Return(testPlanFieldsStatusError(500))
	resp = resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: testPlanFieldsState(t, testPlanFieldsStored())}, &resp)
	assert.True(t, resp.Diagnostics.HasError())
}

// ── Import ────────────────────────────────────────────────────────────────────

func TestUnitTestPlanFields_ImportState(t *testing.T) {
	r, _ := testPlanFieldsResource(t)
	resp := resource.ImportStateResponse{State: testPlanFieldsState(t, testPlanModel{})}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: testPlanFieldsProjectID + "/42"}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got testPlanModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, testPlanFieldsProjectID, got.ProjectID.ValueString())
	assert.Equal(t, "42", got.ID.ValueString())

	for _, bad := range []string{"", "42", testPlanFieldsProjectID, "name/42", testPlanFieldsProjectID + "/x", testPlanFieldsProjectID + "/0", testPlanFieldsProjectID + "/4/2"} {
		resp := resource.ImportStateResponse{State: testPlanFieldsState(t, testPlanModel{})}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, &resp)
		assert.True(t, resp.Diagnostics.HasError(), "import ID %q is rejected", bad)
	}
}
