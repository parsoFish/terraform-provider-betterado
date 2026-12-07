//go:build all || resource_test_result_retention_settings

package testplan

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const testResultRetentionTestProject = "11111111-1111-1111-1111-111111111111"

func testResultRetentionTestResource(t *testing.T) (*TestResultRetentionSettingsResource, *azdosdkmocks.MockTestClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockTestClient(gomock.NewController(t))
	return &TestResultRetentionSettingsResource{client: &client.AggregatedClient{TestClient: mock, Ctx: context.Background()}}, mock
}

// testResultRetentionFakePrivate is an in-memory private state.
type testResultRetentionFakePrivate map[string][]byte

func (p testResultRetentionFakePrivate) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	return p[key], nil
}

func (p testResultRetentionFakePrivate) SetKey(_ context.Context, key string, value []byte) diag.Diagnostics {
	p[key] = value
	return nil
}

func testResultRetentionFastSettle(t *testing.T) {
	t.Helper()
	timeout, interval := testSingletonSettleTimeout, testSingletonSettleInterval
	testSingletonSettleTimeout, testSingletonSettleInterval = 50*time.Millisecond, time.Millisecond
	t.Cleanup(func() { testSingletonSettleTimeout, testSingletonSettleInterval = timeout, interval })
}

func testResultRetentionServed(automated, manual int) *test.ResultRetentionSettings {
	when := azuredevops.Time{Time: time.Date(2026, 6, 12, 13, 10, 32, 987000000, time.UTC)}
	return &test.ResultRetentionSettings{
		AutomatedResultsRetentionDuration: converter.Int(automated),
		ManualResultsRetentionDuration:    converter.Int(manual),
		LastUpdatedBy:                     &webapi.IdentityRef{DisplayName: converter.String("Alex Contoso")},
		LastUpdatedDate:                   &when,
	}
}

// testResultRetentionOpenPlan is a create plan that fixes only the project.
func testResultRetentionOpenPlan() testResultRetentionSettingsModel {
	return testResultRetentionSettingsModel{
		ID:                                types.StringUnknown(),
		ProjectID:                         types.StringValue(testResultRetentionTestProject),
		AutomatedResultsRetentionDuration: types.Int64Unknown(),
		ManualResultsRetentionDuration:    types.Int64Unknown(),
		LastUpdatedBy:                     types.StringUnknown(),
		LastUpdatedDate:                   types.StringUnknown(),
	}
}

func testResultRetentionAnyUnknown(m testResultRetentionSettingsModel) bool {
	return m.ID.IsUnknown() || m.AutomatedResultsRetentionDuration.IsUnknown() || m.ManualResultsRetentionDuration.IsUnknown() ||
		m.LastUpdatedBy.IsUnknown() || m.LastUpdatedDate.IsUnknown()
}

func TestUnitTestResultRetentionSettings_SchemaShape(t *testing.T) {
	var resp resource.SchemaResponse
	NewTestResultRetentionSettingsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	attrs := resp.Schema.Attributes

	assert.True(t, attrs["project_id"].IsRequired())
	for _, name := range []string{"automated_results_retention_duration", "manual_results_retention_duration"} {
		assert.True(t, attrs[name].IsOptional(), name)
		assert.True(t, attrs[name].IsComputed(), name)
	}
	for _, name := range []string{"id", "last_updated_by", "last_updated_date"} {
		assert.True(t, attrs[name].IsComputed(), name)
		assert.False(t, attrs[name].IsOptional(), name)
	}
}

func TestUnitTestResultRetentionSettings_Create_RecordsTheOriginalAndFillsTheOpenValues(t *testing.T) {
	testResultRetentionFastSettle(t)
	r, mock := testResultRetentionTestResource(t)
	private := testResultRetentionFakePrivate{}

	var sent *test.ResultRetentionSettings
	gomock.InOrder(
		mock.EXPECT().GetResultRetentionSettings(gomock.Any(), gomock.Any()).Return(testResultRetentionServed(30, 365), nil), // the original
		mock.EXPECT().UpdateResultRetentionSettings(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, a test.UpdateResultRetentionSettingsArgs) (*test.ResultRetentionSettings, error) {
				sent = a.RetentionSettings
				return testResultRetentionServed(20, 365), nil
			}),
		mock.EXPECT().GetResultRetentionSettings(gomock.Any(), gomock.Any()).Return(testResultRetentionServed(20, 365), nil).Times(testSingletonSettleReads),
	)

	plan := testResultRetentionOpenPlan()
	plan.AutomatedResultsRetentionDuration = types.Int64Value(20)
	diags, wrote := r.createSettings(context.Background(), &plan, private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.True(t, wrote)

	require.NotNil(t, sent)
	assert.Equal(t, 20, *sent.AutomatedResultsRetentionDuration)
	assert.Equal(t, 365, *sent.ManualResultsRetentionDuration, "an open value is sent as the project has it")

	assert.Equal(t, testResultRetentionTestProject, plan.ID.ValueString())
	assert.Equal(t, int64(20), plan.AutomatedResultsRetentionDuration.ValueInt64())
	assert.Equal(t, int64(365), plan.ManualResultsRetentionDuration.ValueInt64())
	assert.Equal(t, "Alex Contoso", plan.LastUpdatedBy.ValueString())
	assert.Equal(t, "2026-06-12T13:10:32Z", plan.LastUpdatedDate.ValueString())
	assert.False(t, testResultRetentionAnyUnknown(plan), "no attribute may stay unknown after apply")

	var recorded test.ResultRetentionSettings
	require.NoError(t, json.Unmarshal(private[testResultRetentionOriginalKey], &recorded))
	assert.Equal(t, 30, *recorded.AutomatedResultsRetentionDuration)
	assert.Equal(t, 365, *recorded.ManualResultsRetentionDuration)
}

// The service lags behind a write: the first reads still return the old value. Create
// polls until the write shows and never builds state from the stale read.
func TestUnitTestResultRetentionSettings_Create_WaitsForAStaleRead(t *testing.T) {
	testResultRetentionFastSettle(t)
	r, mock := testResultRetentionTestResource(t)

	stale, fresh := testResultRetentionServed(30, 365), testResultRetentionServed(20, 365)
	gomock.InOrder(
		mock.EXPECT().GetResultRetentionSettings(gomock.Any(), gomock.Any()).Return(stale, nil), // the original
		mock.EXPECT().UpdateResultRetentionSettings(gomock.Any(), gomock.Any()).Return(nil, nil),
		mock.EXPECT().GetResultRetentionSettings(gomock.Any(), gomock.Any()).Return(stale, nil),
		mock.EXPECT().GetResultRetentionSettings(gomock.Any(), gomock.Any()).Return(fresh, nil),
		mock.EXPECT().GetResultRetentionSettings(gomock.Any(), gomock.Any()).Return(stale, nil), // the service flips for a moment
		mock.EXPECT().GetResultRetentionSettings(gomock.Any(), gomock.Any()).Return(fresh, nil).Times(testSingletonSettleReads),
	)

	plan := testResultRetentionOpenPlan()
	plan.AutomatedResultsRetentionDuration = types.Int64Value(20)
	diags, wrote := r.createSettings(context.Background(), &plan, testResultRetentionFakePrivate{})
	require.False(t, diags.HasError(), "%v", diags)
	assert.True(t, wrote)
	assert.Equal(t, int64(20), plan.AutomatedResultsRetentionDuration.ValueInt64())
}

// A value the service never applies is an error naming it; the resource is still
// stored, with what the service holds, so that a destroy restores the original.
func TestUnitTestResultRetentionSettings_Create_UnappliedValueTimesOut(t *testing.T) {
	testResultRetentionFastSettle(t)
	r, mock := testResultRetentionTestResource(t)

	pinned := testResultRetentionServed(30, 365)
	mock.EXPECT().GetResultRetentionSettings(gomock.Any(), gomock.Any()).Return(pinned, nil).AnyTimes()
	mock.EXPECT().UpdateResultRetentionSettings(gomock.Any(), gomock.Any()).Return(nil, nil)

	plan := testResultRetentionOpenPlan()
	plan.ManualResultsRetentionDuration = types.Int64Value(10)
	diags, wrote := r.createSettings(context.Background(), &plan, testResultRetentionFakePrivate{})
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "manual_results_retention_duration")
	assert.True(t, wrote)
	assert.Equal(t, int64(365), plan.ManualResultsRetentionDuration.ValueInt64(), "the state holds what the service reports")
	assert.False(t, testResultRetentionAnyUnknown(plan))
}

func TestUnitTestResultRetentionSettings_Create_ErrorsBeforeTheWriteStoreNothing(t *testing.T) {
	r, mock := testResultRetentionTestResource(t)
	mock.EXPECT().GetResultRetentionSettings(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	plan := testResultRetentionOpenPlan()
	diags, wrote := r.createSettings(context.Background(), &plan, testResultRetentionFakePrivate{})
	require.True(t, diags.HasError())
	assert.False(t, wrote)

	mock.EXPECT().GetResultRetentionSettings(gomock.Any(), gomock.Any()).Return(testResultRetentionServed(30, 365), nil)
	mock.EXPECT().UpdateResultRetentionSettings(gomock.Any(), gomock.Any()).Return(nil, errors.New("refused"))
	diags, wrote = r.createSettings(context.Background(), &plan, testResultRetentionFakePrivate{})
	require.True(t, diags.HasError())
	assert.False(t, wrote, "a refused write leaves nothing to track")
}

func TestUnitTestResultRetentionSettings_RestorePutsTheOriginalBack(t *testing.T) {
	testResultRetentionFastSettle(t)
	r, mock := testResultRetentionTestResource(t)
	encoded, err := json.Marshal(testResultRetentionServed(30, 365))
	require.NoError(t, err)
	private := testResultRetentionFakePrivate{testResultRetentionOriginalKey: encoded}

	var sent *test.ResultRetentionSettings
	mock.EXPECT().UpdateResultRetentionSettings(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a test.UpdateResultRetentionSettingsArgs) (*test.ResultRetentionSettings, error) {
			sent = a.RetentionSettings
			return nil, nil
		})
	mock.EXPECT().GetResultRetentionSettings(gomock.Any(), gomock.Any()).Return(testResultRetentionServed(30, 365), nil).Times(testSingletonSettleReads)

	diags := r.restore(context.Background(), testResultRetentionTestProject, private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, 30, *sent.AutomatedResultsRetentionDuration)
	assert.Equal(t, 365, *sent.ManualResultsRetentionDuration)
	assert.Nil(t, sent.LastUpdatedBy, "only the durations are written back")
}

func TestUnitTestResultRetentionSettings_RestoreWithoutARecordDoesNothing(t *testing.T) {
	r, _ := testResultRetentionTestResource(t) // a call on the mock would fail the test
	diags := r.restore(context.Background(), testResultRetentionTestProject, testResultRetentionFakePrivate{})
	require.False(t, diags.HasError())
}

func TestUnitTestResultRetentionSettings_RestoreIgnoresAGoneProject(t *testing.T) {
	r, mock := testResultRetentionTestResource(t)
	encoded, err := json.Marshal(testResultRetentionServed(30, 365))
	require.NoError(t, err)
	status := http.StatusNotFound
	mock.EXPECT().UpdateResultRetentionSettings(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &status})

	diags := r.restore(context.Background(), testResultRetentionTestProject, testResultRetentionFakePrivate{testResultRetentionOriginalKey: encoded})
	require.False(t, diags.HasError(), "%v", diags)
}

func TestUnitTestResultRetentionSettings_RestoreReportsAFailedWrite(t *testing.T) {
	r, mock := testResultRetentionTestResource(t)
	encoded, err := json.Marshal(testResultRetentionServed(30, 365))
	require.NoError(t, err)
	mock.EXPECT().UpdateResultRetentionSettings(gomock.Any(), gomock.Any()).Return(nil, errors.New("refused"))

	diags := r.restore(context.Background(), testResultRetentionTestProject, testResultRetentionFakePrivate{testResultRetentionOriginalKey: encoded})
	require.True(t, diags.HasError())
}

func TestUnitTestResultRetentionSettings_UpdateSendsThePlannedValuesAndWaits(t *testing.T) {
	testResultRetentionFastSettle(t)
	r, mock := testResultRetentionTestResource(t)

	var sent *test.ResultRetentionSettings
	mock.EXPECT().UpdateResultRetentionSettings(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a test.UpdateResultRetentionSettingsArgs) (*test.ResultRetentionSettings, error) {
			sent = a.RetentionSettings
			return nil, nil
		})
	gomock.InOrder(
		mock.EXPECT().GetResultRetentionSettings(gomock.Any(), gomock.Any()).Return(testResultRetentionServed(20, 365), nil), // stale
		mock.EXPECT().GetResultRetentionSettings(gomock.Any(), gomock.Any()).Return(testResultRetentionServed(25, 120), nil).Times(testSingletonSettleReads),
	)

	plan := testResultRetentionSettingsModel{
		AutomatedResultsRetentionDuration: types.Int64Value(25),
		ManualResultsRetentionDuration:    types.Int64Value(120),
	}
	got, err := r.write(context.Background(), testResultRetentionTestProject, testResultRetentionBody(&plan, nil))
	require.NoError(t, err)
	assert.Equal(t, 25, *sent.AutomatedResultsRetentionDuration)
	assert.Equal(t, 120, *sent.ManualResultsRetentionDuration)
	assert.Equal(t, 25, *got.AutomatedResultsRetentionDuration)
}

func TestUnitTestResultRetentionSettings_BodyLeavesOutValuesNoOneFixed(t *testing.T) {
	body := testResultRetentionBody(&testResultRetentionSettingsModel{
		AutomatedResultsRetentionDuration: types.Int64Null(),
		ManualResultsRetentionDuration:    types.Int64Unknown(),
	}, nil)
	assert.Nil(t, body.AutomatedResultsRetentionDuration)
	assert.Nil(t, body.ManualResultsRetentionDuration)
}

func TestUnitTestResultRetentionSettings_FlattenReportsAbsentValuesAsNull(t *testing.T) {
	model := testResultRetentionOpenPlan()
	testResultRetentionFlatten(&test.ResultRetentionSettings{}, &model)
	assert.True(t, model.AutomatedResultsRetentionDuration.IsNull())
	assert.True(t, model.ManualResultsRetentionDuration.IsNull())
	assert.True(t, model.LastUpdatedBy.IsNull())
	assert.True(t, model.LastUpdatedDate.IsNull())
}

func TestUnitTestResultRetentionSettings_ReadRemovesAGoneResource(t *testing.T) {
	r, mock := testResultRetentionTestResource(t)
	status := http.StatusNotFound
	mock.EXPECT().GetResultRetentionSettings(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &status})

	var schemaResp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}
	model := testResultRetentionSettingsModel{
		ID: types.StringValue(testResultRetentionTestProject), ProjectID: types.StringValue(testResultRetentionTestProject),
		AutomatedResultsRetentionDuration: types.Int64Value(20), ManualResultsRetentionDuration: types.Int64Value(100),
		LastUpdatedBy: types.StringNull(), LastUpdatedDate: types.StringNull(),
	}
	require.False(t, state.Set(context.Background(), &model).HasError())

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a project gone outside Terraform removes the resource")
}

func TestUnitTestResultRetentionSettings_ReadReturnsOtherErrors(t *testing.T) {
	r, mock := testResultRetentionTestResource(t)
	status := http.StatusForbidden
	mock.EXPECT().GetResultRetentionSettings(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &status})

	var schemaResp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}
	model := testResultRetentionSettingsModel{
		ID: types.StringValue(testResultRetentionTestProject), ProjectID: types.StringValue(testResultRetentionTestProject),
		AutomatedResultsRetentionDuration: types.Int64Value(20), ManualResultsRetentionDuration: types.Int64Value(100),
		LastUpdatedBy: types.StringNull(), LastUpdatedDate: types.StringNull(),
	}
	require.False(t, state.Set(context.Background(), &model).HasError())

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "a forbidden read is an error, never a removal")
}

func TestUnitTestResultRetentionSettings_DataSourceReadsTheSettings(t *testing.T) {
	mock := azdosdkmocks.NewMockTestClient(gomock.NewController(t))
	d := &TestResultRetentionSettingsDataSource{client: &client.AggregatedClient{TestClient: mock, Ctx: context.Background()}}
	mock.EXPECT().GetResultRetentionSettings(gomock.Any(), gomock.Any()).Return(testResultRetentionServed(30, 365), nil)

	var schemaResp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	objType := schemaResp.Schema.Type().TerraformType(context.Background())
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, map[string]tftypes.Value{
		"id":                                   tftypes.NewValue(tftypes.String, nil),
		"project_id":                           tftypes.NewValue(tftypes.String, testResultRetentionTestProject),
		"automated_results_retention_duration": tftypes.NewValue(tftypes.Number, nil),
		"manual_results_retention_duration":    tftypes.NewValue(tftypes.Number, nil),
		"last_updated_by":                      tftypes.NewValue(tftypes.String, nil),
		"last_updated_date":                    tftypes.NewValue(tftypes.String, nil),
	})}
	resp := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got testResultRetentionSettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, testResultRetentionTestProject, got.ID.ValueString())
	assert.Equal(t, int64(30), got.AutomatedResultsRetentionDuration.ValueInt64())
	assert.Equal(t, int64(365), got.ManualResultsRetentionDuration.ValueInt64())
	assert.Equal(t, "Alex Contoso", got.LastUpdatedBy.ValueString())
}
