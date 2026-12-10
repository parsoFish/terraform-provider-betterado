//go:build all || permissions

package permissions

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// A cancelled apply (Ctrl-C) must reach the call to the service: the mock answers with the
// error of the context it was handed, which is what the SDK's HTTP call returns.
func TestPermissionsBase_ACancelledRequestReachesTheServiceCall(t *testing.T) {
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	var received error
	sec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, _ security.QuerySecurityNamespacesArgs) (*[]security.SecurityNamespaceDescription, error) {
			received = ctx.Err()
			return nil, ctx.Err()
		},
	).AnyTimes()
	r := servicehookPermissionsTestResource(t, &client.AggregatedClient{
		SecurityClient: sec,
		IdentityClient: azdosdkmocks.NewMockIdentityClient(ctrl),
	})

	sch := servicehookPermissionsTestSchema(t)
	resp := resource.ImportStateResponse{State: tfsdk.State{
		Schema: sch.Schema,
		Raw:    tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil),
	}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r.(resource.ResourceWithImportState).ImportState(ctx, resource.ImportStateRequest{
		ID: servicehookPermissionsToken(servicehookPermissionsTestProject) + "/" + servicehookPermissionsTestGroup,
	}, &resp)

	require.ErrorIs(t, received, context.Canceled, "the call got the request's context")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), context.Canceled.Error())
}
