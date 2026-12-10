//go:build all || graph

package graph

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// A cancelled apply (Ctrl-C) must reach the call to the service: the mock answers with the
// error of the context it was handed, which is what the SDK's HTTP call returns.
func TestGroupDataSource_ACancelledReadReachesTheServiceCall(t *testing.T) {
	mock := newGroupDSMock(t)
	var received error
	mock.EXPECT().GetGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, _ graph.GetGroupArgs) (*graph.GraphGroup, error) {
			received = ctx.Err()
			return nil, ctx.Err()
		},
	)
	cfg := nullGroupDSModel()
	cfg.Descriptor = types.StringValue(testGroupDescriptor)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	d := &groupDataSource{client: &client.AggregatedClient{GraphClient: mock}}
	s := groupDSSchema(t)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}}
	d.Read(ctx, datasource.ReadRequest{Config: groupDSConfig(t, cfg)}, resp)

	require.ErrorIs(t, received, context.Canceled)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), context.Canceled.Error())
}
