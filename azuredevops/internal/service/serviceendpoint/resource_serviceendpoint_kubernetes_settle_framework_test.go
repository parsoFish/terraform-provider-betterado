//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func kubeOperation(state, message string) map[string]interface{} {
	return map[string]interface{}{"state": state, "statusMessage": message}
}

func kubeFastOperationPolling(t *testing.T, timeout time.Duration) {
	t.Helper()
	interval, limit := seKubernetesOperationPollInterval, seKubernetesOperationTimeout
	seKubernetesOperationPollInterval, seKubernetesOperationTimeout = time.Millisecond, timeout
	t.Cleanup(func() { seKubernetesOperationPollInterval, seKubernetesOperationTimeout = interval, limit })
}

func kubeEndpointWithOperation(op interface{}) *serviceendpoint.ServiceEndpoint {
	ep := kubeServiceAccountEndpoint()
	ep.OperationStatus = op
	return ep
}

func TestKubernetes_AwaitOperationDoesNotReadWhenThereIsNothingToWaitFor(t *testing.T) {
	se, _, _ := newImportMocks(t) // no read is expected
	for _, op := range []interface{}{nil, "text", kubeOperation("Succeeded", ""), kubeOperation("Failed", "boom")} {
		_, _, err := seKubernetesAwaitOperation(context.Background(), se, importTestEndpointID, "proj", op)
		require.NoError(t, err)
	}
}

func TestKubernetes_AwaitOperationPollsUntilTheOperationEnds(t *testing.T) {
	kubeFastOperationPolling(t, time.Minute)
	se, _, _ := newImportMocks(t)
	gomock.InOrder(
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(kubeEndpointWithOperation(kubeOperation("InProgress", "")), nil),
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(kubeEndpointWithOperation(kubeOperation("Failed", "no key")), nil),
	)
	state, msg, err := seKubernetesAwaitOperation(context.Background(), se, importTestEndpointID, "proj", kubeOperation("InProgress", ""))
	require.NoError(t, err)
	assert.Equal(t, "Failed", state)
	assert.Equal(t, "no key", msg)
}

func TestKubernetes_AwaitOperationReportsReadErrorsTimeoutsAndCancellation(t *testing.T) {
	kubeFastOperationPolling(t, 20*time.Millisecond)
	inProgress := kubeOperation("InProgress", "")

	se, _, _ := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, errors.New("read failed"))
	_, _, err := seKubernetesAwaitOperation(context.Background(), se, importTestEndpointID, "proj", inProgress)
	require.ErrorContains(t, err, "read failed")

	se, _, _ = newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, nil)
	_, _, err = seKubernetesAwaitOperation(context.Background(), se, importTestEndpointID, "proj", inProgress)
	require.ErrorContains(t, err, "was not returned")

	se, _, _ = newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(kubeEndpointWithOperation(inProgress), nil).AnyTimes()
	_, _, err = seKubernetesAwaitOperation(context.Background(), se, importTestEndpointID, "proj", inProgress)
	require.ErrorContains(t, err, "still in progress")

	seKubernetesOperationTimeout = time.Minute
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	se, _, _ = newImportMocks(t)
	_, _, err = seKubernetesAwaitOperation(ctx, se, importTestEndpointID, "proj", inProgress)
	require.ErrorIs(t, err, context.Canceled)
}

func TestKubernetes_CreateWaitsForTheBackgroundOperationAndWarnsWhenItFails(t *testing.T) {
	kubeFastOperationPolling(t, time.Minute)
	se, _, agg := newImportMocks(t)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(kubeEndpointWithOperation(kubeOperation("InProgress", "")), nil)
	gomock.InOrder(
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(kubeEndpointWithOperation(kubeOperation("InProgress", "")), nil),
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(kubeEndpointWithOperation(kubeOperation("Failed", "Unable to extract key")), nil),
	)

	plan := kubeBaseModel("ServiceAccount")
	plan.ID = types.StringUnknown()
	plan.Authorization = types.MapUnknown(types.StringType)
	plan.ServiceAccountName = types.StringUnknown()
	plan.SecretName = types.StringUnknown()
	plan.RoleBindingName = types.StringUnknown()
	plan.ServiceAccount = []seKubernetesServiceAccountModel{{
		CACert: types.StringValue("ca"), Token: types.StringValue("t"),
		AcceptUntrustedCerts: types.BoolValue(true), IsCreatedFromSecretYaml: types.BoolValue(true),
	}}
	sResp, typ := resourceSchemaAndType(t, kubeResource(nil))
	planState := tfsdk.Plan{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, planState.Set(context.Background(), &plan).HasError())

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	kubeResource(agg).Create(context.Background(), resource.CreateRequest{Plan: planState}, resp)

	require.False(t, resp.Diagnostics.HasError(), "a failed verification does not fail the apply: %v", resp.Diagnostics)
	require.Equal(t, 1, resp.Diagnostics.WarningsCount())
	assert.Contains(t, resp.Diagnostics.Warnings()[0].Detail(), "Unable to extract key")
	assert.Equal(t, importTestEndpointID.String(), kubeModel(t, resp.State).ID.ValueString(), "the endpoint is in state")
}
