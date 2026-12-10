//go:build all || policybase

package policybase_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase/policytest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// A cancelled apply (Ctrl-C) must reach the call to the service: the mock answers with the
// error of the context it was handed, which is what the SDK's HTTP call returns.
func TestResourceCancelledRequestReachesTheServiceCall(t *testing.T) {
	spec := repositorySpec()
	prior := repositoryPlan().With("id", types.StringValue("7"))
	state := func(t *testing.T) tfsdk.State {
		return tfsdk.State{Schema: spec.ResourceSchema(), Raw: plan(t, spec, prior).Raw}
	}
	cancelled := func() context.Context {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		return ctx
	}

	t.Run("Create", func(t *testing.T) {
		c := newMockedClient(t)
		r := policytest.NewResource(spec, c.agg)
		var received error
		c.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
			func(ctx context.Context, _ policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
				received = ctx.Err()
				return nil, ctx.Err()
			},
		)
		resp := &resource.CreateResponse{State: tfsdk.State{Schema: spec.ResourceSchema()}}
		r.Create(cancelled(), resource.CreateRequest{Plan: plan(t, spec, repositoryPlan())}, resp)
		require.ErrorIs(t, received, context.Canceled)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), context.Canceled.Error())
	})

	t.Run("Read", func(t *testing.T) {
		c := newMockedClient(t)
		r := policytest.NewResource(spec, c.agg)
		var received error
		c.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
			func(ctx context.Context, _ policy.GetPolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
				received = ctx.Err()
				return nil, ctx.Err()
			},
		)
		resp := &resource.ReadResponse{State: state(t)}
		r.Read(cancelled(), resource.ReadRequest{State: state(t)}, resp)
		require.ErrorIs(t, received, context.Canceled)
		require.True(t, resp.Diagnostics.HasError(), "a cancelled read is an error, never 'gone'")
		assert.False(t, resp.State.Raw.IsNull())
	})
}
