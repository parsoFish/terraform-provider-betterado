//go:build all || notification

package notification

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const notifDiagTestSubID = "sub-diag-1"

func notifDiagTestTracing(enabled bool, traced, max int, start time.Time) *notificationapi.SubscriptionTracing {
	end := start.Add(24 * time.Hour)
	return &notificationapi.SubscriptionTracing{
		Enabled:          &enabled,
		StartDate:        &azuredevops.Time{Time: start},
		EndDate:          &azuredevops.Time{Time: end},
		MaxTracedEntries: &max,
		TracedEntries:    &traced,
	}
}

func notifDiagTestUnsetModel() notifDiagModel {
	return notifDiagModel{
		ID:                       types.StringUnknown(),
		SubscriptionID:           types.StringValue(notifDiagTestSubID),
		DeliveryResultsEnabled:   types.BoolUnknown(),
		DeliveryTracingEnabled:   types.BoolUnknown(),
		EvaluationTracingEnabled: types.BoolUnknown(),

		DeliveryResultsStartDate: types.StringUnknown(), DeliveryResultsEndDate: types.StringUnknown(),
		DeliveryResultsMaxTracedEntries: types.Int64Unknown(), DeliveryResultsTracedEntries: types.Int64Unknown(),
		DeliveryTracingStartDate: types.StringUnknown(), DeliveryTracingEndDate: types.StringUnknown(),
		DeliveryTracingMaxTracedEntries: types.Int64Unknown(), DeliveryTracingTracedEntries: types.Int64Unknown(),
		EvaluationTracingStartDate: types.StringUnknown(), EvaluationTracingEndDate: types.StringUnknown(),
		EvaluationTracingMaxTracedEntries: types.Int64Unknown(), EvaluationTracingTracedEntries: types.Int64Unknown(),
	}
}

func notifDiagTestResource(t *testing.T) (*notificationSubscriptionDiagnosticsResource, *azdosdkmocks.MockNotificationClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	r := &notificationSubscriptionDiagnosticsResource{client: &client.AggregatedClient{NotificationClient: mock, Ctx: context.Background()}}
	return r, mock
}

func notifDiagTestSchema(t *testing.T, r *notificationSubscriptionDiagnosticsResource) resource.SchemaResponse {
	t.Helper()
	var sr resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &sr)
	require.False(t, sr.Diagnostics.HasError(), "%v", sr.Diagnostics)
	return sr
}

func notifDiagTestPlan(t *testing.T, r *notificationSubscriptionDiagnosticsResource, m notifDiagModel) tfsdk.Plan {
	t.Helper()
	sr := notifDiagTestSchema(t, r)
	p := tfsdk.Plan{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, p.Set(context.Background(), &m).HasError())
	return p
}

func notifDiagTestState(t *testing.T, r *notificationSubscriptionDiagnosticsResource, m notifDiagModel) tfsdk.State {
	t.Helper()
	sr := notifDiagTestSchema(t, r)
	s := tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, s.Set(context.Background(), &m).HasError())
	return s
}

func TestNotificationSubscriptionDiagnostics_SchemaValid(t *testing.T) {
	r, _ := notifDiagTestResource(t)
	sr := notifDiagTestSchema(t, r)
	assert.False(t, sr.Schema.ValidateImplementation(context.Background()).HasError())
	for _, k := range []string{
		"id", "subscription_id",
		"delivery_results_enabled", "delivery_results_start_date", "delivery_results_end_date", "delivery_results_max_traced_entries", "delivery_results_traced_entries",
		"delivery_tracing_enabled", "delivery_tracing_start_date", "delivery_tracing_end_date", "delivery_tracing_max_traced_entries", "delivery_tracing_traced_entries",
		"evaluation_tracing_enabled", "evaluation_tracing_start_date", "evaluation_tracing_end_date", "evaluation_tracing_max_traced_entries", "evaluation_tracing_traced_entries",
	} {
		assert.Contains(t, sr.Schema.Attributes, k)
	}
	assert.True(t, sr.Schema.Attributes["subscription_id"].IsRequired())
	assert.True(t, sr.Schema.Attributes["delivery_tracing_enabled"].IsOptional())
	assert.True(t, sr.Schema.Attributes["delivery_tracing_enabled"].IsComputed())
	assert.True(t, sr.Schema.Attributes["delivery_tracing_traced_entries"].IsComputed())
	assert.False(t, sr.Schema.Attributes["delivery_tracing_traced_entries"].IsOptional())

	var ds datasource.SchemaResponse
	(&notificationSubscriptionDiagnosticsDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &ds)
	require.False(t, ds.Diagnostics.HasError())
	assert.False(t, ds.Schema.ValidateImplementation(context.Background()).HasError())
	assert.True(t, ds.Schema.Attributes["subscription_id"].IsRequired())
	for k, a := range ds.Schema.Attributes {
		if k != "subscription_id" {
			assert.True(t, a.IsComputed(), k)
		}
	}
	var _ dsschema.Attribute = ds.Schema.Attributes["id"]
}

func TestNotificationSubscriptionDiagnostics_ExpandOnlyConfiguredSwitches(t *testing.T) {
	m := notifDiagTestUnsetModel()
	assert.Nil(t, notifDiagExpandUpdate(&m, nil), "no switch configured: nothing to send")

	m.DeliveryTracingEnabled = types.BoolValue(true)
	m.EvaluationTracingEnabled = types.BoolValue(false)
	p := notifDiagExpandUpdate(&m, nil)
	require.NotNil(t, p)
	assert.Nil(t, p.DeliveryResults, "an unset switch is not sent")
	require.NotNil(t, p.DeliveryTracing)
	assert.True(t, *p.DeliveryTracing.Enabled)
	require.NotNil(t, p.EvaluationTracing)
	assert.False(t, *p.EvaluationTracing.Enabled, "an explicit false is sent")
}

// The service rejects a switch the subscription does not support even when it is
// false, so an update re-sends only what changed.
func TestNotificationSubscriptionDiagnostics_ExpandOmitsUnchangedSwitches(t *testing.T) {
	prior := notifDiagTestUnsetModel()
	notifDiagFlatten(notifDiagTestSubID, nil, &prior) // all three known and false

	plan := prior
	plan.DeliveryTracingEnabled = types.BoolValue(true)
	p := notifDiagExpandUpdate(&plan, &prior)
	require.NotNil(t, p)
	assert.Nil(t, p.DeliveryResults, "unchanged false must not be re-sent")
	assert.Nil(t, p.EvaluationTracing)
	require.NotNil(t, p.DeliveryTracing)
	assert.True(t, *p.DeliveryTracing.Enabled)

	assert.Nil(t, notifDiagExpandUpdate(&prior, &prior), "nothing changed: nothing to send")
}

func TestNotificationSubscriptionDiagnostics_DisableEnabledSendsOnlyActiveBlocks(t *testing.T) {
	m := notifDiagTestUnsetModel()
	notifDiagFlatten(notifDiagTestSubID, nil, &m)
	assert.Nil(t, notifDiagDisableEnabled(&m), "everything off: nothing to send")

	m.EvaluationTracingEnabled = types.BoolValue(true)
	p := notifDiagDisableEnabled(&m)
	require.NotNil(t, p)
	assert.Nil(t, p.DeliveryResults)
	assert.Nil(t, p.DeliveryTracing)
	require.NotNil(t, p.EvaluationTracing)
	assert.False(t, *p.EvaluationTracing.Enabled)
}

func TestNotificationSubscriptionDiagnostics_FlattenAllFields(t *testing.T) {
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	d := &notificationapi.SubscriptionDiagnostics{
		DeliveryResults:   notifDiagTestTracing(true, 1, 10, start),
		DeliveryTracing:   notifDiagTestTracing(false, 2, 20, start),
		EvaluationTracing: notifDiagTestTracing(true, 3, 30, start),
	}
	m := notifDiagTestUnsetModel()
	notifDiagFlatten(notifDiagTestSubID, d, &m)

	assert.Equal(t, notifDiagTestSubID, m.ID.ValueString())
	assert.Equal(t, notifDiagTestSubID, m.SubscriptionID.ValueString())
	assert.True(t, m.DeliveryResultsEnabled.ValueBool())
	assert.Equal(t, "2026-12-01T10:00:00Z", m.DeliveryResultsStartDate.ValueString())
	assert.Equal(t, "2026-12-02T10:00:00Z", m.DeliveryResultsEndDate.ValueString())
	assert.EqualValues(t, 10, m.DeliveryResultsMaxTracedEntries.ValueInt64())
	assert.EqualValues(t, 1, m.DeliveryResultsTracedEntries.ValueInt64())
	assert.False(t, m.DeliveryTracingEnabled.ValueBool())
	assert.EqualValues(t, 20, m.DeliveryTracingMaxTracedEntries.ValueInt64())
	assert.EqualValues(t, 2, m.DeliveryTracingTracedEntries.ValueInt64())
	assert.True(t, m.EvaluationTracingEnabled.ValueBool())
	assert.EqualValues(t, 30, m.EvaluationTracingMaxTracedEntries.ValueInt64())
	assert.EqualValues(t, 3, m.EvaluationTracingTracedEntries.ValueInt64())
}

func TestNotificationSubscriptionDiagnostics_FlattenLeavesNothingUnknown(t *testing.T) {
	for name, d := range map[string]*notificationapi.SubscriptionDiagnostics{
		"nil response":   nil,
		"empty response": {},
		"empty blocks":   {DeliveryResults: &notificationapi.SubscriptionTracing{}, DeliveryTracing: &notificationapi.SubscriptionTracing{}, EvaluationTracing: &notificationapi.SubscriptionTracing{}},
	} {
		m := notifDiagTestUnsetModel()
		notifDiagFlatten(notifDiagTestSubID, d, &m)
		for _, v := range []interface{ IsUnknown() bool }{
			m.ID, m.DeliveryResultsEnabled, m.DeliveryResultsStartDate, m.DeliveryResultsEndDate, m.DeliveryResultsMaxTracedEntries, m.DeliveryResultsTracedEntries,
			m.DeliveryTracingEnabled, m.DeliveryTracingStartDate, m.DeliveryTracingEndDate, m.DeliveryTracingMaxTracedEntries, m.DeliveryTracingTracedEntries,
			m.EvaluationTracingEnabled, m.EvaluationTracingStartDate, m.EvaluationTracingEndDate, m.EvaluationTracingMaxTracedEntries, m.EvaluationTracingTracedEntries,
		} {
			assert.False(t, v.IsUnknown(), name)
		}
		assert.False(t, m.DeliveryTracingEnabled.ValueBool(), name)
	}
}

func TestNotificationSubscriptionDiagnostics_FlattenKeepsKnownSwitchWhenOmitted(t *testing.T) {
	m := notifDiagTestUnsetModel()
	m.DeliveryTracingEnabled = types.BoolValue(true)
	notifDiagFlatten(notifDiagTestSubID, &notificationapi.SubscriptionDiagnostics{DeliveryTracing: &notificationapi.SubscriptionTracing{}}, &m)
	assert.True(t, m.DeliveryTracingEnabled.ValueBool())
}

// The service is eventually consistent after a write: Create must use the PUT
// response. The mock has no GetSubscriptionDiagnostics expectation, so a read
// issued after the write fails the test.
func TestNotificationSubscriptionDiagnostics_CreateUsesTheWriteResponse(t *testing.T) {
	r, mock := notifDiagTestResource(t)
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	m := notifDiagTestUnsetModel()
	m.DeliveryTracingEnabled = types.BoolValue(true)

	mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a notificationapi.UpdateSubscriptionDiagnosticsArgs) (*notificationapi.SubscriptionDiagnostics, error) {
			assert.Equal(t, notifDiagTestSubID, *a.SubscriptionId)
			require.NotNil(t, a.UpdateParameters.DeliveryTracing)
			assert.True(t, *a.UpdateParameters.DeliveryTracing.Enabled)
			assert.Nil(t, a.UpdateParameters.DeliveryResults)
			return &notificationapi.SubscriptionDiagnostics{DeliveryTracing: notifDiagTestTracing(true, 5, 50, start)}, nil
		},
	)

	resp := resource.CreateResponse{State: notifDiagTestState(t, r, m)}
	r.Create(context.Background(), resource.CreateRequest{Plan: notifDiagTestPlan(t, r, m)}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got notifDiagModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, notifDiagTestSubID, got.ID.ValueString())
	assert.True(t, got.DeliveryTracingEnabled.ValueBool())
	assert.EqualValues(t, 50, got.DeliveryTracingMaxTracedEntries.ValueInt64())
	assert.False(t, got.DeliveryResultsEnabled.IsUnknown())
}

func TestNotificationSubscriptionDiagnostics_CreateWithoutSwitchesReadsInstead(t *testing.T) {
	r, mock := notifDiagTestResource(t)
	m := notifDiagTestUnsetModel()
	mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(&notificationapi.SubscriptionDiagnostics{}, nil)

	resp := resource.CreateResponse{State: notifDiagTestState(t, r, m)}
	r.Create(context.Background(), resource.CreateRequest{Plan: notifDiagTestPlan(t, r, m)}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestNotificationSubscriptionDiagnostics_CreateSurfacesTheError(t *testing.T) {
	r, mock := notifDiagTestResource(t)
	m := notifDiagTestUnsetModel()
	m.DeliveryResultsEnabled = types.BoolValue(true)
	mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := resource.CreateResponse{State: notifDiagTestState(t, r, m)}
	r.Create(context.Background(), resource.CreateRequest{Plan: notifDiagTestPlan(t, r, m)}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestNotificationSubscriptionDiagnostics_UpdateUsesTheWriteResponse(t *testing.T) {
	r, mock := notifDiagTestResource(t)
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	prior := notifDiagTestUnsetModel()
	notifDiagFlatten(notifDiagTestSubID, &notificationapi.SubscriptionDiagnostics{}, &prior)

	plan := prior
	plan.EvaluationTracingEnabled = types.BoolValue(true)
	plan.DeliveryResultsStartDate = types.StringUnknown()

	mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(
		&notificationapi.SubscriptionDiagnostics{EvaluationTracing: notifDiagTestTracing(true, 0, 100, start)}, nil,
	)

	resp := resource.UpdateResponse{State: notifDiagTestState(t, r, prior)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: notifDiagTestPlan(t, r, plan), State: notifDiagTestState(t, r, prior)}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got notifDiagModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.EvaluationTracingEnabled.ValueBool())
	assert.EqualValues(t, 100, got.EvaluationTracingMaxTracedEntries.ValueInt64())
	assert.False(t, got.DeliveryResultsStartDate.IsUnknown())
}

func TestNotificationSubscriptionDiagnostics_ReadNotFoundRemovesResource(t *testing.T) {
	r, mock := notifDiagTestResource(t)
	m := notifDiagTestUnsetModel()
	notifDiagFlatten(notifDiagTestSubID, nil, &m)
	st := notifDiagTestState(t, r, m)

	mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: notifDiagTestIntPtr(http.StatusNotFound)})
	resp := resource.ReadResponse{State: st}
	r.Read(context.Background(), resource.ReadRequest{State: st}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a 404 removes the resource from state")
}

func TestNotificationSubscriptionDiagnostics_ReadOtherErrorIsReturned(t *testing.T) {
	r, mock := notifDiagTestResource(t)
	m := notifDiagTestUnsetModel()
	notifDiagFlatten(notifDiagTestSubID, nil, &m)
	st := notifDiagTestState(t, r, m)

	mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: notifDiagTestIntPtr(http.StatusInternalServerError)})
	resp := resource.ReadResponse{State: st}
	r.Read(context.Background(), resource.ReadRequest{State: st}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "a server error must not drop the resource from state")
}

func notifDiagTestEnabledState() notifDiagModel {
	m := notifDiagTestUnsetModel()
	notifDiagFlatten(notifDiagTestSubID, nil, &m)
	m.DeliveryTracingEnabled = types.BoolValue(true)
	return m
}

func TestNotificationSubscriptionDiagnostics_DeleteSwitchesActiveBlocksOff(t *testing.T) {
	r, mock := notifDiagTestResource(t)
	st := notifDiagTestState(t, r, notifDiagTestEnabledState())

	mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a notificationapi.UpdateSubscriptionDiagnosticsArgs) (*notificationapi.SubscriptionDiagnostics, error) {
			assert.Equal(t, notifDiagTestSubID, *a.SubscriptionId)
			assert.Nil(t, a.UpdateParameters.DeliveryResults)
			assert.Nil(t, a.UpdateParameters.EvaluationTracing)
			require.NotNil(t, a.UpdateParameters.DeliveryTracing)
			assert.False(t, *a.UpdateParameters.DeliveryTracing.Enabled)
			return &notificationapi.SubscriptionDiagnostics{}, nil
		},
	)
	resp := resource.DeleteResponse{State: st}
	r.Delete(context.Background(), resource.DeleteRequest{State: st}, &resp)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestNotificationSubscriptionDiagnostics_DeleteWithNothingActiveCallsNothing(t *testing.T) {
	r, _ := notifDiagTestResource(t) // the mock has no expectations: any call fails the test
	m := notifDiagTestUnsetModel()
	notifDiagFlatten(notifDiagTestSubID, nil, &m)
	st := notifDiagTestState(t, r, m)
	resp := resource.DeleteResponse{State: st}
	r.Delete(context.Background(), resource.DeleteRequest{State: st}, &resp)
	assert.False(t, resp.Diagnostics.HasError())
}

func TestNotificationSubscriptionDiagnostics_DeleteToleratesGoneSubscriptionButNotOtherErrors(t *testing.T) {
	r, mock := notifDiagTestResource(t)
	st := notifDiagTestState(t, r, notifDiagTestEnabledState())
	mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: notifDiagTestIntPtr(http.StatusNotFound)})
	resp := resource.DeleteResponse{State: st}
	r.Delete(context.Background(), resource.DeleteRequest{State: st}, &resp)
	assert.False(t, resp.Diagnostics.HasError())

	r2, mock2 := notifDiagTestResource(t)
	st2 := notifDiagTestState(t, r2, notifDiagTestEnabledState())
	mock2.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))
	resp2 := resource.DeleteResponse{State: st2}
	r2.Delete(context.Background(), resource.DeleteRequest{State: st2}, &resp2)
	assert.True(t, resp2.Diagnostics.HasError())
}

func TestNotificationSubscriptionDiagnostics_ImportSetsIDAndSubscriptionID(t *testing.T) {
	r, _ := notifDiagTestResource(t)
	sr := notifDiagTestSchema(t, r)
	resp := resource.ImportStateResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: notifDiagTestSubID}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var id, sub types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("subscription_id"), &sub).HasError())
	assert.Equal(t, notifDiagTestSubID, id.ValueString())
	assert.Equal(t, notifDiagTestSubID, sub.ValueString())

	bad := resource.ImportStateResponse{State: resp.State}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: ""}, &bad)
	assert.True(t, bad.Diagnostics.HasError())
}

func TestNotificationSubscriptionDiagnostics_DataSourceRead(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	d := &notificationSubscriptionDiagnosticsDataSource{client: &client.AggregatedClient{NotificationClient: mock, Ctx: context.Background()}}
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	var sr datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sr)
	m := notifDiagTestUnsetModel()
	cfg := tfsdk.Config{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}
	// The config carries only subscription_id; computed attributes are null in config.
	raw := map[string]tftypes.Value{}
	for k, at := range sr.Schema.Type().TerraformType(context.Background()).(tftypes.Object).AttributeTypes {
		raw[k] = tftypes.NewValue(at, nil)
	}
	raw["subscription_id"] = tftypes.NewValue(tftypes.String, m.SubscriptionID.ValueString())
	cfg.Raw = tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), raw)

	mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(
		&notificationapi.SubscriptionDiagnostics{DeliveryResults: notifDiagTestTracing(true, 4, 40, start)}, nil,
	)
	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got notifDiagModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, notifDiagTestSubID, got.ID.ValueString())
	assert.True(t, got.DeliveryResultsEnabled.ValueBool())
	assert.EqualValues(t, 4, got.DeliveryResultsTracedEntries.ValueInt64())

	mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(nil, errors.New("nope"))
	resp2 := datasource.ReadResponse{State: resp.State}
	d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, &resp2)
	assert.True(t, resp2.Diagnostics.HasError())
}

func notifDiagTestIntPtr(v int) *int { return &v }
