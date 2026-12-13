//go:build all || licensing

package licensing

import (
	"context"
	"errors"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestAccountAssignedExtensionsDataSource_MetadataAndConfigure(t *testing.T) {
	ds := NewAccountAssignedExtensionsDataSource()
	assert.Equal(t, "betterado_licensing_account_assigned_extensions", licensingTestMetadata(ds))
	licensingTestConfigure(t, ds)
}

func accountAssignedExtensionsTestClients(t *testing.T) (*azdosdkmocks.MockLicensingClient, *client.AggregatedClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	lic := azdosdkmocks.NewMockLicensingClient(ctrl)
	return lic, &client.AggregatedClient{LicensingClient: lic}
}

func TestAccountAssignedExtensionsDataSource_Read_MapsEveryField(t *testing.T) {
	lic, clients := accountAssignedExtensionsTestClients(t)
	groupRule := licensing.AssignmentSourceValues.GroupRule
	account := licensing.LicensingSourceValues.Account
	lic.EXPECT().
		GetAccountAssignedExtensions(context.Background(), licensing.GetAccountAssignedExtensionsArgs{}).
		Return(&[]licensing.ExtensionSource{
			{ExtensionGalleryId: converter.String("ms.feed"), AssignmentSource: &groupRule, LicensingSource: &account},
			{ExtensionGalleryId: converter.String("fabrikam.tool")},
		}, nil).
		Times(1)

	var out accountAssignedExtensionsDataModel
	resp := licensingTestRead(t, NewAccountAssignedExtensionsDataSource(), clients, &accountAssignedExtensionsDataModel{}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "licensing_account_assigned_extensions", out.ID.ValueString())
	require.Len(t, out.Extensions, 2)
	assert.Equal(t, "ms.feed", out.Extensions[0].ExtensionID.ValueString())
	assert.Equal(t, "groupRule", out.Extensions[0].AssignmentSource.ValueString())
	assert.Equal(t, "account", out.Extensions[0].LicensingSource.ValueString())
	assert.Equal(t, "fabrikam.tool", out.Extensions[1].ExtensionID.ValueString())
	assert.True(t, out.Extensions[1].AssignmentSource.IsNull())
	assert.True(t, out.Extensions[1].LicensingSource.IsNull())
}

// The test organisation has no assigned extension: the service answers an empty list.
func TestAccountAssignedExtensionsDataSource_Read_EmptyIsEmptyNotNull(t *testing.T) {
	lic, clients := accountAssignedExtensionsTestClients(t)
	lic.EXPECT().GetAccountAssignedExtensions(context.Background(), gomock.Any()).Return(&[]licensing.ExtensionSource{}, nil)

	var out accountAssignedExtensionsDataModel
	resp := licensingTestRead(t, NewAccountAssignedExtensionsDataSource(), clients, &accountAssignedExtensionsDataModel{}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	require.NotNil(t, out.Extensions)
	assert.Empty(t, out.Extensions)
}

func TestAccountAssignedExtensionsDataSource_Read_ServiceErrorIsReturned(t *testing.T) {
	lic, clients := accountAssignedExtensionsTestClients(t)
	lic.EXPECT().GetAccountAssignedExtensions(context.Background(), gomock.Any()).Return(nil, errors.New("extensions unavailable"))

	resp := licensingTestRead(t, NewAccountAssignedExtensionsDataSource(), clients, &accountAssignedExtensionsDataModel{}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "extensions unavailable")
}

func TestAccountAssignedExtensionsDataSource_Read_Unconfigured(t *testing.T) {
	resp := licensingTestReadUnconfigured(t, NewAccountAssignedExtensionsDataSource(), &accountAssignedExtensionsDataModel{})
	require.True(t, resp.Diagnostics.HasError())
}
