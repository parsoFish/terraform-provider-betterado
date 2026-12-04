//go:build all || resource_servicehook_subscription_diagnostics

package servicehook

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const testSubscriptionID = "11111111-2222-3333-4444-555555555555"

func tracing(enabled bool) *notification.SubscriptionTracing {
	return &notification.SubscriptionTracing{Enabled: &enabled}
}

func tracingObj(t *testing.T, enabled *bool) types.Object {
	t.Helper()
	m := tracingModel{
		Enabled:          types.BoolPointerValue(enabled),
		StartDate:        types.StringUnknown(),
		EndDate:          types.StringUnknown(),
		MaxTracedEntries: types.Int64Unknown(),
		TracedEntries:    types.Int64Unknown(),
	}
	obj, diags := types.ObjectValueFrom(context.Background(), tracingAttrTypes, m)
	require.False(t, diags.HasError(), "%s", diags)
	return obj
}

func boolPtr(b bool) *bool { return &b }

func plannedModel(t *testing.T, results, delivery, evaluation *bool) subscriptionDiagnosticsModel {
	t.Helper()
	unknown := types.ObjectUnknown(tracingAttrTypes)
	m := subscriptionDiagnosticsModel{
		ID:                types.StringUnknown(),
		SubscriptionID:    types.StringValue(testSubscriptionID),
		DeliveryResults:   unknown,
		DeliveryTracing:   unknown,
		EvaluationTracing: unknown,
	}
	if results != nil {
		m.DeliveryResults = tracingObj(t, results)
	}
	if delivery != nil {
		m.DeliveryTracing = tracingObj(t, delivery)
	}
	if evaluation != nil {
		m.EvaluationTracing = tracingObj(t, evaluation)
	}
	return m
}

func diagnosticsResourceSchema(t *testing.T) (resource.Resource, resource.SchemaResponse) {
	t.Helper()
	r := NewServicehookSubscriptionDiagnosticsResource()
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	return r, resp
}

func configuredResource(t *testing.T, ctrl *gomock.Controller) (resource.Resource, *azdosdkmocks.MockServicehooksClient, resource.SchemaResponse) {
	t.Helper()
	r, schemaResp := diagnosticsResourceSchema(t)
	mock := azdosdkmocks.NewMockServicehooksClient(ctrl)
	var cresp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{
		ProviderData: &client.AggregatedClient{ServiceHooksClient: mock, Ctx: context.Background()},
	}, &cresp)
	require.False(t, cresp.Diagnostics.HasError())
	return r, mock, schemaResp
}

func planFor(t *testing.T, schemaResp resource.SchemaResponse, m subscriptionDiagnosticsModel) tfsdk.Plan {
	t.Helper()
	plan := tfsdk.Plan{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan
}

func stateFor(t *testing.T, schemaResp resource.SchemaResponse, m *subscriptionDiagnosticsModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}
	if m != nil {
		require.False(t, st.Set(context.Background(), m).HasError())
	}
	return st
}

func serverDiagnostics(results, delivery, evaluation bool) *notification.SubscriptionDiagnostics {
	max := 100
	start := azuredevops.Time{Time: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)}
	end := azuredevops.Time{Time: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)}
	set := func(on bool) *notification.SubscriptionTracing {
		t := tracing(on)
		t.MaxTracedEntries = &max
		if on {
			t.StartDate = &start
			t.EndDate = &end
			left := 42
			t.TracedEntries = &left
		}
		return t
	}
	return &notification.SubscriptionDiagnostics{DeliveryResults: set(results), DeliveryTracing: set(delivery), EvaluationTracing: set(evaluation)}
}

func TestSubscriptionDiagnostics_SchemaAndMetadata(t *testing.T) {
	r, schemaResp := diagnosticsResourceSchema(t)
	for _, name := range []string{"id", "subscription_id", "delivery_results", "delivery_tracing", "evaluation_tracing"} {
		assert.Contains(t, schemaResp.Schema.Attributes, name)
	}
	assert.False(t, schemaResp.Schema.Attributes["subscription_id"].IsComputed())
	assert.True(t, schemaResp.Schema.Attributes["subscription_id"].IsRequired())
	assert.Empty(t, schemaResp.Schema.ValidateImplementation(context.Background()))

	var meta resource.MetadataResponse
	r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_servicehook_subscription_diagnostics", meta.TypeName)

	ds := NewServicehookSubscriptionDiagnosticsDataSource()
	var dmeta datasource.MetadataResponse
	ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &dmeta)
	assert.Equal(t, "betterado_servicehook_subscription_diagnostics", dmeta.TypeName)
	var dschema datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &dschema)
	require.False(t, dschema.Diagnostics.HasError())
	assert.Empty(t, dschema.Schema.ValidateImplementation(context.Background()))
	assert.True(t, dschema.Schema.Attributes["subscription_id"].IsRequired())
	assert.True(t, dschema.Schema.Attributes["delivery_results"].IsComputed())
}

func TestSubscriptionDiagnostics_SubscriptionIDValidation(t *testing.T) {
	assert.True(t, subscriptionIDPattern.MatchString(testSubscriptionID))
	for _, bad := range []string{"", "not-a-uuid", testSubscriptionID + "x", " " + testSubscriptionID} {
		assert.False(t, subscriptionIDPattern.MatchString(bad), "%q must be rejected", bad)
	}
}

func TestSubscriptionDiagnostics_Expand(t *testing.T) {
	ctx := context.Background()
	t.Run("only configured settings are sent", func(t *testing.T) {
		params, diags := expandDiagnosticsParameters(ctx, plannedModel(t, boolPtr(true), nil, boolPtr(false)))
		require.False(t, diags.HasError())
		require.NotNil(t, params.DeliveryResults)
		assert.True(t, *params.DeliveryResults.Enabled)
		assert.Nil(t, params.DeliveryTracing)
		require.NotNil(t, params.EvaluationTracing)
		assert.False(t, *params.EvaluationTracing.Enabled)
	})
	t.Run("object without enabled sends nothing", func(t *testing.T) {
		m := plannedModel(t, nil, nil, nil)
		m.DeliveryTracing = tracingObj(t, nil)
		params, diags := expandDiagnosticsParameters(ctx, m)
		require.False(t, diags.HasError())
		assert.True(t, diagnosticsParametersEmpty(params))
	})
}

func TestSubscriptionDiagnostics_Flatten(t *testing.T) {
	var m subscriptionDiagnosticsModel
	diags := flattenDiagnostics(testSubscriptionID, serverDiagnostics(true, false, true), &m)
	require.False(t, diags.HasError())
	assert.Equal(t, testSubscriptionID, m.ID.ValueString())

	var results tracingModel
	require.False(t, m.DeliveryResults.As(context.Background(), &results, basetypes.ObjectAsOptions{}).HasError())
	assert.True(t, results.Enabled.ValueBool())
	assert.Equal(t, "2026-12-04T10:00:00Z", results.StartDate.ValueString())
	assert.Equal(t, "2026-12-05T10:00:00Z", results.EndDate.ValueString())
	assert.EqualValues(t, 100, results.MaxTracedEntries.ValueInt64())
	assert.EqualValues(t, 42, results.TracedEntries.ValueInt64())

	var off tracingModel
	require.False(t, m.DeliveryTracing.As(context.Background(), &off, basetypes.ObjectAsOptions{}).HasError())
	assert.False(t, off.Enabled.ValueBool())
	assert.True(t, off.StartDate.IsNull(), "an unset date is null, not an empty string")

	var empty subscriptionDiagnosticsModel
	require.False(t, flattenDiagnostics(testSubscriptionID, &notification.SubscriptionDiagnostics{}, &empty).HasError())
	assert.True(t, empty.DeliveryResults.IsNull())
}

func TestPutDiagnostics_StaleReadIsPolled(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockServicehooksClient(ctrl)
	prev := diagnosticsSettleWait
	diagnosticsSettleWait.timeout, diagnosticsSettleWait.interval = time.Second, time.Millisecond
	t.Cleanup(func() { diagnosticsSettleWait = prev })

	want := &notification.UpdateSubscripitonDiagnosticsParameters{DeliveryTracing: &notification.UpdateSubscripitonTracingParameters{Enabled: boolPtr(true)}}
	mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(serverDiagnostics(false, false, false), nil)
	gomock.InOrder(
		mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(serverDiagnostics(false, false, false), nil),
		mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(serverDiagnostics(false, true, false), nil),
	)
	got, err := putDiagnostics(context.Background(), mock, testSubscriptionID, want)
	require.NoError(t, err)
	assert.True(t, *got.DeliveryTracing.Enabled, "the stale write response and first read must not be trusted")
}

func TestPutDiagnostics_TrustsReflectingResponse(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockServicehooksClient(ctrl)
	want := &notification.UpdateSubscripitonDiagnosticsParameters{DeliveryResults: &notification.UpdateSubscripitonTracingParameters{Enabled: boolPtr(true)}}
	mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(serverDiagnostics(true, false, false), nil)
	_, err := putDiagnostics(context.Background(), mock, testSubscriptionID, want)
	require.NoError(t, err)
}

func TestPutDiagnostics_TimeoutAndCancellation(t *testing.T) {
	prev := diagnosticsSettleWait
	t.Cleanup(func() { diagnosticsSettleWait = prev })
	want := &notification.UpdateSubscripitonDiagnosticsParameters{EvaluationTracing: &notification.UpdateSubscripitonTracingParameters{Enabled: boolPtr(true)}}

	t.Run("timeout is a clear error", func(t *testing.T) {
		diagnosticsSettleWait.timeout, diagnosticsSettleWait.interval = 20*time.Millisecond, time.Millisecond
		ctrl := gomock.NewController(t)
		mock := azdosdkmocks.NewMockServicehooksClient(ctrl)
		mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(serverDiagnostics(false, false, false), nil)
		mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(serverDiagnostics(false, false, false), nil).AnyTimes()
		_, err := putDiagnostics(context.Background(), mock, testSubscriptionID, want)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "did not reflect")
	})
	t.Run("context cancellation stops the poll", func(t *testing.T) {
		diagnosticsSettleWait.timeout, diagnosticsSettleWait.interval = time.Minute, time.Minute
		ctx, cancel := context.WithCancel(context.Background())
		ctrl := gomock.NewController(t)
		mock := azdosdkmocks.NewMockServicehooksClient(ctrl)
		mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(serverDiagnostics(false, false, false), nil)
		mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).DoAndReturn(
			func(context.Context, servicehooks.GetSubscriptionDiagnosticsArgs) (*notification.SubscriptionDiagnostics, error) {
				cancel()
				return serverDiagnostics(false, false, false), nil
			},
		)
		_, err := putDiagnostics(ctx, mock, testSubscriptionID, want)
		require.ErrorIs(t, err, context.Canceled)
	})
}

func TestSubscriptionDiagnostics_Create(t *testing.T) {
	ctrl := gomock.NewController(t)
	r, mock, schemaResp := configuredResource(t, ctrl)

	mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.UpdateSubscriptionDiagnosticsArgs) (*notification.SubscriptionDiagnostics, error) {
			assert.Equal(t, testSubscriptionID, *args.SubscriptionId)
			require.NotNil(t, args.UpdateParameters.DeliveryResults)
			assert.True(t, *args.UpdateParameters.DeliveryResults.Enabled)
			assert.Nil(t, args.UpdateParameters.DeliveryTracing, "unset settings are not sent")
			return serverDiagnostics(true, false, false), nil
		},
	)

	resp := resource.CreateResponse{State: stateFor(t, schemaResp, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: planFor(t, schemaResp, plannedModel(t, boolPtr(true), nil, nil))}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var got subscriptionDiagnosticsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, testSubscriptionID, got.ID.ValueString())
	var results tracingModel
	require.False(t, got.DeliveryResults.As(context.Background(), &results, basetypes.ObjectAsOptions{}).HasError())
	assert.True(t, results.Enabled.ValueBool())
	assert.EqualValues(t, 42, results.TracedEntries.ValueInt64())
}

func TestSubscriptionDiagnostics_CreateWithoutSettingsOnlyReads(t *testing.T) {
	ctrl := gomock.NewController(t)
	r, mock, schemaResp := configuredResource(t, ctrl)
	mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(serverDiagnostics(false, false, false), nil)

	resp := resource.CreateResponse{State: stateFor(t, schemaResp, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: planFor(t, schemaResp, plannedModel(t, nil, nil, nil))}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
}

func TestSubscriptionDiagnostics_UpdateUsesWriteResponseNotStaleRead(t *testing.T) {
	ctrl := gomock.NewController(t)
	r, mock, schemaResp := configuredResource(t, ctrl)
	prev := diagnosticsSettleWait
	diagnosticsSettleWait.timeout, diagnosticsSettleWait.interval = time.Second, time.Millisecond
	t.Cleanup(func() { diagnosticsSettleWait = prev })

	// The write response and the first read still lack the new delivery_tracing value; the second read has caught up.
	mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(serverDiagnostics(true, false, false), nil)
	gomock.InOrder(
		mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(serverDiagnostics(true, false, false), nil),
		mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(serverDiagnostics(true, true, false), nil),
	)

	var prior subscriptionDiagnosticsModel
	require.False(t, flattenDiagnostics(testSubscriptionID, serverDiagnostics(true, false, false), &prior).HasError())
	resp := resource.UpdateResponse{State: stateFor(t, schemaResp, &prior)}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  planFor(t, schemaResp, plannedModel(t, boolPtr(true), boolPtr(true), nil)),
		State: stateFor(t, schemaResp, &prior),
	}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var got subscriptionDiagnosticsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	var tr tracingModel
	require.False(t, got.DeliveryTracing.As(context.Background(), &tr, basetypes.ObjectAsOptions{}).HasError())
	assert.True(t, tr.Enabled.ValueBool(), "state must hold what was written")
}

func TestSubscriptionDiagnostics_WriteErrorIsReturned(t *testing.T) {
	ctrl := gomock.NewController(t)
	r, mock, schemaResp := configuredResource(t, ctrl)
	mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := resource.CreateResponse{State: stateFor(t, schemaResp, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: planFor(t, schemaResp, plannedModel(t, boolPtr(true), nil, nil))}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func notFoundErr() error {
	code := 404
	return azuredevops.WrappedError{StatusCode: &code}
}

func TestSubscriptionDiagnostics_Read(t *testing.T) {
	var prior subscriptionDiagnosticsModel
	require.False(t, flattenDiagnostics(testSubscriptionID, serverDiagnostics(false, false, false), &prior).HasError())

	t.Run("404 removes the resource", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		r, mock, schemaResp := configuredResource(t, ctrl)
		mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
		resp := resource.ReadResponse{State: stateFor(t, schemaResp, &prior)}
		r.Read(context.Background(), resource.ReadRequest{State: stateFor(t, schemaResp, &prior)}, &resp)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("other errors are returned, not treated as gone", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		r, mock, schemaResp := configuredResource(t, ctrl)
		mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(nil, errors.New("503"))
		resp := resource.ReadResponse{State: stateFor(t, schemaResp, &prior)}
		r.Read(context.Background(), resource.ReadRequest{State: stateFor(t, schemaResp, &prior)}, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
	t.Run("success refreshes the settings", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		r, mock, schemaResp := configuredResource(t, ctrl)
		mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(serverDiagnostics(false, true, false), nil)
		resp := resource.ReadResponse{State: stateFor(t, schemaResp, &prior)}
		r.Read(context.Background(), resource.ReadRequest{State: stateFor(t, schemaResp, &prior)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
		var got subscriptionDiagnosticsModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		var tr tracingModel
		require.False(t, got.DeliveryTracing.As(context.Background(), &tr, basetypes.ObjectAsOptions{}).HasError())
		assert.True(t, tr.Enabled.ValueBool())
	})
}

func TestSubscriptionDiagnostics_DeleteResetsEverySetting(t *testing.T) {
	var prior subscriptionDiagnosticsModel
	require.False(t, flattenDiagnostics(testSubscriptionID, serverDiagnostics(true, true, true), &prior).HasError())

	t.Run("switches all three off", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		r, mock, schemaResp := configuredResource(t, ctrl)
		mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args servicehooks.UpdateSubscriptionDiagnosticsArgs) (*notification.SubscriptionDiagnostics, error) {
				p := args.UpdateParameters
				for _, s := range []*notification.UpdateSubscripitonTracingParameters{p.DeliveryResults, p.DeliveryTracing, p.EvaluationTracing} {
					require.NotNil(t, s)
					assert.False(t, *s.Enabled)
				}
				return serverDiagnostics(false, false, false), nil
			},
		)
		resp := resource.DeleteResponse{State: stateFor(t, schemaResp, &prior)}
		r.Delete(context.Background(), resource.DeleteRequest{State: stateFor(t, schemaResp, &prior)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	})
	t.Run("a subscription already gone is not an error", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		r, mock, schemaResp := configuredResource(t, ctrl)
		mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
		resp := resource.DeleteResponse{State: stateFor(t, schemaResp, &prior)}
		r.Delete(context.Background(), resource.DeleteRequest{State: stateFor(t, schemaResp, &prior)}, &resp)
		require.False(t, resp.Diagnostics.HasError())
	})
	t.Run("other errors surface", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		r, mock, schemaResp := configuredResource(t, ctrl)
		mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))
		resp := resource.DeleteResponse{State: stateFor(t, schemaResp, &prior)}
		r.Delete(context.Background(), resource.DeleteRequest{State: stateFor(t, schemaResp, &prior)}, &resp)
		require.True(t, resp.Diagnostics.HasError())
	})
}

func TestSubscriptionDiagnostics_ImportState(t *testing.T) {
	r, schemaResp := diagnosticsResourceSchema(t)
	imp := r.(resource.ResourceWithImportState)

	resp := resource.ImportStateResponse{State: stateFor(t, schemaResp, nil)}
	imp.ImportState(context.Background(), resource.ImportStateRequest{ID: testSubscriptionID}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	var got subscriptionDiagnosticsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, testSubscriptionID, got.SubscriptionID.ValueString())

	bad := resource.ImportStateResponse{State: stateFor(t, schemaResp, nil)}
	imp.ImportState(context.Background(), resource.ImportStateRequest{ID: "nope"}, &bad)
	assert.True(t, bad.Diagnostics.HasError())
}

func TestSubscriptionDiagnosticsDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockServicehooksClient(ctrl)
	ds := NewServicehookSubscriptionDiagnosticsDataSource()
	ds.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{
		ProviderData: &client.AggregatedClient{ServiceHooksClient: mock, Ctx: context.Background()},
	}, &datasource.ConfigureResponse{})

	var schemaResp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	raw := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)

	mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(serverDiagnostics(true, false, true), nil)

	cfg := tfsdk.Config{Schema: schemaResp.Schema, Raw: raw}
	config := subscriptionDiagnosticsModel{
		ID:                types.StringNull(),
		SubscriptionID:    types.StringValue(testSubscriptionID),
		DeliveryResults:   types.ObjectNull(tracingAttrTypes),
		DeliveryTracing:   types.ObjectNull(tracingAttrTypes),
		EvaluationTracing: types.ObjectNull(tracingAttrTypes),
	}
	st := tfsdk.State{Schema: schemaResp.Schema, Raw: raw}
	require.False(t, st.Set(context.Background(), &config).HasError())
	cfg.Raw = st.Raw

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: raw}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: cfg}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var got subscriptionDiagnosticsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	var tr tracingModel
	require.False(t, got.EvaluationTracing.As(context.Background(), &tr, basetypes.ObjectAsOptions{}).HasError())
	assert.True(t, tr.Enabled.ValueBool())
}
