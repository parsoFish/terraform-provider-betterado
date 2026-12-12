//go:build all || resource_servicehook_subscription_diagnostics

package servicehook

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// diagnosticsTestStore is an in-memory stand-in for the framework's private state.
type diagnosticsTestStore map[string][]byte

func (s diagnosticsTestStore) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	return s[key], nil
}

func (s diagnosticsTestStore) SetKey(_ context.Context, key string, v []byte) diag.Diagnostics {
	s[key] = v
	return nil
}

func TestSubscriptionDiagnostics_CreateRecordsPriorAndKeepsStateWhenTheSettleFails(t *testing.T) {
	ctrl := gomock.NewController(t)
	r, mock, schemaResp := configuredResource(t, ctrl)
	prev := diagnosticsSettleWait
	diagnosticsSettleWait.timeout, diagnosticsSettleWait.interval = 20*time.Millisecond, time.Millisecond
	t.Cleanup(func() { diagnosticsSettleWait = prev })

	store := diagnosticsTestStore{}
	diagnosticsTestPrior(mock, false, true) // evaluation tracing was on before Terraform
	mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(serverDiagnostics(false, true), nil)
	// the reads never show delivery tracing on
	mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(serverDiagnostics(false, true), nil).MinTimes(1)

	resp := resource.CreateResponse{State: stateFor(t, schemaResp, nil)}
	resp.Diagnostics.Append(r.(*servicehookSubscriptionDiagnosticsResource).create(context.Background(),
		planFor(t, schemaResp, plannedModel(t, nil, boolPtr(true), nil)), store, &resp.State)...)

	require.True(t, resp.Diagnostics.HasError(), "a write the service never shows is an error")
	assert.JSONEq(t, `{"delivery_tracing":false,"evaluation_tracing":true}`, string(store[subscriptionDiagnosticsPriorKey]))
	require.False(t, resp.State.Raw.IsNull(), "state is saved before the settle so the record is not lost")
	var got subscriptionDiagnosticsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, subscriptionDiagnosticsTestSubscriptionID, got.ID.ValueString())
}

func TestSubscriptionDiagnostics_CreateReadFailureWritesNothing(t *testing.T) {
	ctrl := gomock.NewController(t)
	r, mock, schemaResp := configuredResource(t, ctrl)
	store := diagnosticsTestStore{}
	mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))
	resp := resource.CreateResponse{State: stateFor(t, schemaResp, nil)}
	resp.Diagnostics.Append(r.(*servicehookSubscriptionDiagnosticsResource).create(context.Background(),
		planFor(t, schemaResp, plannedModel(t, nil, boolPtr(true), nil)), store, &resp.State)...)
	require.True(t, resp.Diagnostics.HasError())
	assert.Empty(t, store)
	assert.True(t, resp.State.Raw.IsNull())
}

func TestSubscriptionDiagnostics_DeletePutsTheRecordedSwitchesBackAndReadsThemBack(t *testing.T) {
	ctrl := gomock.NewController(t)
	r, mock, _ := configuredResource(t, ctrl)
	store := diagnosticsTestStore{subscriptionDiagnosticsPriorKey: []byte(`{"delivery_tracing":false,"evaluation_tracing":true}`)}
	gomock.InOrder(
		mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args servicehooks.UpdateSubscriptionDiagnosticsArgs) (*notification.SubscriptionDiagnostics, error) {
				p := args.UpdateParameters
				assert.Nil(t, p.DeliveryResults, "the service rejects writes to delivery results")
				require.NotNil(t, p.DeliveryTracing)
				assert.False(t, *p.DeliveryTracing.Enabled)
				require.NotNil(t, p.EvaluationTracing)
				assert.True(t, *p.EvaluationTracing.Enabled, "the recorded switch is put back, not a default")
				return serverDiagnostics(false, true), nil
			},
		),
		mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(serverDiagnostics(false, true), nil),
	)
	diags := r.(*servicehookSubscriptionDiagnosticsResource).restore(context.Background(), subscriptionDiagnosticsTestSubscriptionID, store)
	require.False(t, diags.HasError(), "%v", diags)
}

func TestSubscriptionDiagnostics_DeleteRefusedRestoreReturnsTheAPIMessage(t *testing.T) {
	ctrl := gomock.NewController(t)
	r, mock, _ := configuredResource(t, ctrl)
	store := diagnosticsTestStore{subscriptionDiagnosticsPriorKey: []byte(`{"delivery_tracing":true,"evaluation_tracing":false}`)}
	mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied by the service"))
	diags := r.(*servicehookSubscriptionDiagnosticsResource).restore(context.Background(), subscriptionDiagnosticsTestSubscriptionID, store)
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "denied by the service")
}

func TestSubscriptionDiagnostics_DeleteGoneSubscriptionIsNotAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	r, mock, _ := configuredResource(t, ctrl)
	store := diagnosticsTestStore{subscriptionDiagnosticsPriorKey: []byte(`{"delivery_tracing":true,"evaluation_tracing":false}`)}
	mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
	diags := r.(*servicehookSubscriptionDiagnosticsResource).restore(context.Background(), subscriptionDiagnosticsTestSubscriptionID, store)
	assert.False(t, diags.HasError(), "%v", diags)
}

func TestSubscriptionDiagnostics_DeleteImportedResourceLeavesTheSwitches(t *testing.T) {
	ctrl := gomock.NewController(t)
	r, _, _ := configuredResource(t, ctrl) // no expectations: any call fails the test
	diags := r.(*servicehookSubscriptionDiagnosticsResource).restore(context.Background(), subscriptionDiagnosticsTestSubscriptionID, diagnosticsTestStore{})
	assert.False(t, diags.HasError(), "%v", diags)
}
