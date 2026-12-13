//go:build all || notification

package notification

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func notifDiagAdoptionDiagnostics(results, delivery, evaluation bool) *notificationapi.SubscriptionDiagnostics {
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	return &notificationapi.SubscriptionDiagnostics{
		DeliveryResults:   notifDiagTestTracing(results, 1, 10, start),
		DeliveryTracing:   notifDiagTestTracing(delivery, 1, 10, start),
		EvaluationTracing: notifDiagTestTracing(evaluation, 1, 10, start),
	}
}

func TestNotificationSubscriptionDiagnostics_CreateRecordsThePriorSwitches(t *testing.T) {
	r, mock := notifDiagTestResource(t)
	store := notificationSubscriberFakePrivate{}
	m := notifDiagTestUnsetModel()
	m.DeliveryTracingEnabled = types.BoolValue(false)
	// The subscription had evaluation tracing on before Terraform.
	notifDiagTestPrior(mock, notifDiagAdoptionDiagnostics(false, true, true))
	mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).
		Return(notifDiagAdoptionDiagnostics(false, false, true), nil).Times(1)

	resp := resource.CreateResponse{State: notifDiagTestState(t, r, m)}
	resp.Diagnostics.Append(r.create(context.Background(), notifDiagTestPlan(t, r, m), store, &resp.State)...)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.JSONEq(t, `{"delivery_results":false,"delivery_tracing":true,"evaluation_tracing":true}`, string(store[notifDiagPriorKey]))
}

func TestNotificationSubscriptionDiagnostics_CreateReadFailureWritesNothing(t *testing.T) {
	r, mock := notifDiagTestResource(t)
	store := notificationSubscriberFakePrivate{}
	m := notifDiagTestUnsetModel()
	m.DeliveryTracingEnabled = types.BoolValue(true)
	mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied")).Times(1)
	resp := resource.CreateResponse{State: notifDiagTestState(t, r, m)}
	resp.Diagnostics.Append(r.create(context.Background(), notifDiagTestPlan(t, r, m), store, &resp.State)...)
	require.True(t, resp.Diagnostics.HasError())
	assert.Empty(t, store)
}

func TestNotificationSubscriptionDiagnostics_DeletePutsTheRecordedSwitchesBackAndReadsThemBack(t *testing.T) {
	r, mock := notifDiagTestResource(t)
	store := notificationSubscriberFakePrivate{notifDiagPriorKey: []byte(`{"delivery_results":false,"delivery_tracing":false,"evaluation_tracing":true}`)}
	m := notifDiagTestUnsetModel()
	notifDiagFlatten(notifDiagTestSubID, nil, &m)
	gomock.InOrder(
		// the live switches: delivery tracing is on, evaluation tracing was switched off
		mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(notifDiagAdoptionDiagnostics(false, true, false), nil),
		mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a notificationapi.UpdateSubscriptionDiagnosticsArgs) (*notificationapi.SubscriptionDiagnostics, error) {
				assert.Nil(t, a.UpdateParameters.DeliveryResults, "a switch that already matches is not re-sent: the service rejects unsupported ones")
				require.NotNil(t, a.UpdateParameters.DeliveryTracing)
				assert.False(t, *a.UpdateParameters.DeliveryTracing.Enabled)
				require.NotNil(t, a.UpdateParameters.EvaluationTracing)
				assert.True(t, *a.UpdateParameters.EvaluationTracing.Enabled)
				return notifDiagAdoptionDiagnostics(false, false, true), nil
			},
		),
		mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(notifDiagAdoptionDiagnostics(false, false, true), nil),
	)
	diags := r.restore(context.Background(), m, store)
	require.False(t, diags.HasError(), "%v", diags)
}

func TestNotificationSubscriptionDiagnostics_DeleteRefusedRestoreReturnsTheAPIMessage(t *testing.T) {
	r, mock := notifDiagTestResource(t)
	store := notificationSubscriberFakePrivate{notifDiagPriorKey: []byte(`{"delivery_results":false,"delivery_tracing":false,"evaluation_tracing":true}`)}
	m := notifDiagTestUnsetModel()
	notifDiagFlatten(notifDiagTestSubID, nil, &m)
	mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(notifDiagAdoptionDiagnostics(false, false, false), nil)
	mock.EXPECT().UpdateSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied by the service"))
	diags := r.restore(context.Background(), m, store)
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "denied by the service")
}

func TestNotificationSubscriptionDiagnostics_DeleteImportedResourceLeavesTheSwitches(t *testing.T) {
	r, _ := notifDiagTestResource(t) // no expectations: any call fails the test
	m := notifDiagTestUnsetModel()
	notifDiagFlatten(notifDiagTestSubID, nil, &m)
	diags := r.restore(context.Background(), m, notificationSubscriberFakePrivate{})
	assert.False(t, diags.HasError(), "%v", diags)
}

func TestNotificationSubscriptionDiagnostics_DeleteGoneSubscriptionIsNotAnError(t *testing.T) {
	r, mock := notifDiagTestResource(t)
	store := notificationSubscriberFakePrivate{notifDiagPriorKey: []byte(`{"delivery_results":false,"delivery_tracing":false,"evaluation_tracing":false}`)}
	m := notifDiagTestUnsetModel()
	notifDiagFlatten(notifDiagTestSubID, nil, &m)
	mock.EXPECT().GetSubscriptionDiagnostics(gomock.Any(), gomock.Any()).Return(nil, notification07NotFound())
	diags := r.restore(context.Background(), m, store)
	assert.False(t, diags.HasError(), "%v", diags)
}
