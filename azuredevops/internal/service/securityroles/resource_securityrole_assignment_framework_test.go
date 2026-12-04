//go:build all || securityroles

package securityroles

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	sdkroles "github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/securityroles"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const testIdentityID = "11111111-1111-1111-1111-111111111111"

// readAssignment drives the resource's Read with a stored state and returns
// the response.
func readAssignment(t *testing.T, mock *azdosdkmocks.MockSecurityrolesClient) *resource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	r := NewSecurityRoleAssignmentResource()
	var cfgResp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(ctx,
		resource.ConfigureRequest{ProviderData: &client.AggregatedClient{SecurityRolesClient: mock}}, &cfgResp)
	require.False(t, cfgResp.Diagnostics.HasError())

	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	objType := schemaResp.Schema.Type().TerraformType(ctx)
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, map[string]tftypes.Value{
		"id":          tftypes.NewValue(tftypes.String, "s/res/"+testIdentityID),
		"scope":       tftypes.NewValue(tftypes.String, "s"),
		"resource_id": tftypes.NewValue(tftypes.String, "res"),
		"identity_id": tftypes.NewValue(tftypes.String, testIdentityID),
		"role_name":   tftypes.NewValue(tftypes.String, "Reader"),
	})}
	resp := &resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, resp)
	return resp
}

// A not-found from the SDK means the assignment was removed outside Terraform.
func TestUnitSecurityRoleAssignment_ReadRemovesResourceWhenNotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockSecurityrolesClient(ctrl)
	mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).
		Return(nil, fmt.Errorf("%w: scope=s", sdkroles.ErrAssignmentNotFound))

	resp := readAssignment(t, mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "state must be removed")
}

// Any other error is a diagnostic, never treated as "gone".
func TestUnitSecurityRoleAssignment_ReadReportsOtherErrors(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockSecurityrolesClient(ctrl)
	mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable"))

	resp := readAssignment(t, mock)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "state must be kept on a non-404 error")
}
