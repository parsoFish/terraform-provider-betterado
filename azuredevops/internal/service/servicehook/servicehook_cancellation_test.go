//go:build all || servicehook

package servicehook

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// A cancelled apply (Ctrl-C) must reach the call to the service: the mock answers with the
// error of the context it was handed, which is what the SDK's HTTP call returns.
func TestUnitServicehookCreate_ACancelledRequestReachesTheServiceCall(t *testing.T) {
	c := vsoSimulateCases[0]
	f := newConsumerActionTestFixture(t, c.newResource)
	host := f.org
	if c.releaseHost {
		host = f.release
	}
	var received error
	host.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, _ servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			received = ctx.Err()
			return nil, ctx.Err()
		},
	)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	plan := vsoSimulatePlan(t, f.r, c, types.StringValue("simulate it"))
	resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
	f.r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)

	require.ErrorIs(t, received, context.Canceled, "the call got the request's context")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), context.Canceled.Error())
}
