//go:build all || resource_agent_pool

package taskagent

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// A cancelled apply (Ctrl-C) must reach the call to the service: the mock answers with the
// error of the context it was handed, which is what the SDK's HTTP call returns.
func TestUnitAgentPool_ACancelledReadReachesTheServiceCall(t *testing.T) {
	h := newPoolHarness(t)
	var received error
	h.mock.EXPECT().GetAgentPool(gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, _ taskagent.GetAgentPoolArgs) (*taskagent.TaskAgentPool, error) {
			received = ctx.Err()
			return nil, ctx.Err()
		},
	)
	prior := baseModel("x")
	prior.ID = types.StringValue("5")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	resp := &resource.ReadResponse{State: h.state(t, prior)}
	h.r.Read(ctx, resource.ReadRequest{State: h.state(t, prior)}, resp)

	require.ErrorIs(t, received, context.Canceled)
	require.True(t, resp.Diagnostics.HasError(), "a cancelled read is an error, never 'gone'")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), context.Canceled.Error())
	assert.False(t, resp.State.Raw.IsNull())
}
