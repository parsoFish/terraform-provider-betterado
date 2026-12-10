//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// A cancelled apply (Ctrl-C) must reach the call to the service, for every kind: the mock
// answers with the error of the context it was handed, which is what the SDK's HTTP call returns.
func TestEveryKind_ACancelledRequestReachesTheServiceCall(t *testing.T) {
	for name, spec := range allKindSpecs() {
		t.Run(name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			var read, deleted error
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).DoAndReturn(
				func(ctx context.Context, _ serviceendpoint.GetServiceEndpointDetailsArgs) (*serviceendpoint.ServiceEndpoint, error) {
					read = ctx.Err()
					return nil, ctx.Err()
				},
			)
			se.EXPECT().DeleteServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
				func(ctx context.Context, _ serviceendpoint.DeleteServiceEndpointArgs) error {
					deleted = ctx.Err()
					return ctx.Err()
				},
			)
			r := endpointResourceWithClient(spec, agg)
			ctx, cancel := context.WithCancel(context.Background())
			cancel()

			readResp := &resource.ReadResponse{State: se27State(t, r, kindState(t, r))}
			r.Read(ctx, resource.ReadRequest{State: se27State(t, r, kindState(t, r))}, readResp)
			require.ErrorIs(t, read, context.Canceled)
			require.True(t, readResp.Diagnostics.HasError(), "a cancelled read is an error, never 'gone'")
			assert.Contains(t, readResp.Diagnostics.Errors()[0].Detail(), context.Canceled.Error())

			deleteResp := &resource.DeleteResponse{}
			r.Delete(ctx, resource.DeleteRequest{State: se27State(t, r, kindState(t, r))}, deleteResp)
			require.ErrorIs(t, deleted, context.Canceled)
			require.True(t, deleteResp.Diagnostics.HasError(), "a cancelled delete is an error, never success")
		})
	}
}
