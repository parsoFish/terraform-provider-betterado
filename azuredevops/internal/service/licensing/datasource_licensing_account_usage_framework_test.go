//go:build all || licensing

package licensing

import (
	"context"
	"errors"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestAccountUsageDataSource_MetadataAndConfigure(t *testing.T) {
	ds := NewAccountUsageDataSource()
	assert.Equal(t, "betterado_licensing_account_usage", licensingTestMetadata(ds))
	licensingTestConfigure(t, ds)
}

func accountUsageTestInt(v int) *int { return &v }

func accountUsageTestClients(t *testing.T) (*azdosdkmocks.MockLicensingClient, *client.AggregatedClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	lic := azdosdkmocks.NewMockLicensingClient(ctrl)
	return lic, &client.AggregatedClient{LicensingClient: lic}
}

func TestAccountUsageDataSource_Read_MapsCodesToLicenseTypes(t *testing.T) {
	lic, clients := accountUsageTestClients(t)
	account := licensing.LicensingSourceValues.Account
	msdn := licensing.LicensingSourceValues.Msdn
	lic.EXPECT().
		GetAccountLicensesUsage(context.Background(), licensing.GetAccountLicensesUsageArgs{}).
		Return(&[]licensing.AccountLicenseUsage{
			{
				License:                 &licensing.AccountUserLicense{License: accountUsageTestInt(2), Source: &account},
				ProvisionedCount:        accountUsageTestInt(5),
				UsedCount:               accountUsageTestInt(4),
				MsdnExpiredCount:        accountUsageTestInt(1),
				DisabledCount:           accountUsageTestInt(2),
				PendingProvisionedCount: accountUsageTestInt(3),
			},
			{
				License:          &licensing.AccountUserLicense{License: accountUsageTestInt(5), Source: &account},
				ProvisionedCount: accountUsageTestInt(2147483647),
			},
			{
				License: &licensing.AccountUserLicense{License: accountUsageTestInt(3), Source: &msdn},
			},
			{
				License: &licensing.AccountUserLicense{License: accountUsageTestInt(99), Source: &account},
			},
		}, nil).
		Times(1)

	var out accountUsageDataModel
	resp := licensingTestRead(t, NewAccountUsageDataSource(), clients, &accountUsageDataModel{}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "licensing_account_usage", out.ID.ValueString())
	require.Len(t, out.Usage, 4)

	express := out.Usage[0]
	assert.Equal(t, "express", express.LicenseType.ValueString())
	assert.Equal(t, int64(2), express.LicenseCode.ValueInt64())
	assert.Equal(t, "account", express.LicensingSource.ValueString())
	assert.Equal(t, int64(5), express.ProvisionedCount.ValueInt64())
	assert.Equal(t, int64(4), express.UsedCount.ValueInt64())
	assert.Equal(t, int64(1), express.MsdnExpiredCount.ValueInt64())
	assert.Equal(t, int64(2), express.DisabledCount.ValueInt64())
	assert.Equal(t, int64(3), express.PendingProvisionedCount.ValueInt64())

	assert.Equal(t, "stakeholder", out.Usage[1].LicenseType.ValueString())
	assert.Equal(t, int64(2147483647), out.Usage[1].ProvisionedCount.ValueInt64())
	assert.True(t, out.Usage[1].UsedCount.IsNull(), "a count the service omits is null, not zero")

	assert.Equal(t, "professional", out.Usage[2].LicenseType.ValueString())
	assert.Equal(t, "msdn", out.Usage[2].LicensingSource.ValueString())

	assert.True(t, out.Usage[3].LicenseType.IsNull(), "an unknown code has no name")
	assert.Equal(t, int64(99), out.Usage[3].LicenseCode.ValueInt64())
}

func TestAccountUsageDataSource_Read_NoRowsIsEmptyNotNull(t *testing.T) {
	lic, clients := accountUsageTestClients(t)
	lic.EXPECT().GetAccountLicensesUsage(context.Background(), gomock.Any()).Return(&[]licensing.AccountLicenseUsage{}, nil)

	var out accountUsageDataModel
	resp := licensingTestRead(t, NewAccountUsageDataSource(), clients, &accountUsageDataModel{}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	require.NotNil(t, out.Usage)
	assert.Empty(t, out.Usage)
}

func TestAccountUsageDataSource_Read_RowWithoutLicenseIsKept(t *testing.T) {
	lic, clients := accountUsageTestClients(t)
	lic.EXPECT().GetAccountLicensesUsage(context.Background(), gomock.Any()).
		Return(&[]licensing.AccountLicenseUsage{{UsedCount: accountUsageTestInt(1)}}, nil)

	var out accountUsageDataModel
	resp := licensingTestRead(t, NewAccountUsageDataSource(), clients, &accountUsageDataModel{}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	require.Len(t, out.Usage, 1)
	assert.True(t, out.Usage[0].LicenseType.IsNull())
	assert.True(t, out.Usage[0].LicenseCode.IsNull())
	assert.True(t, out.Usage[0].LicensingSource.IsNull())
	assert.Equal(t, int64(1), out.Usage[0].UsedCount.ValueInt64())
}

func TestAccountUsageDataSource_Read_ServiceErrorIsReturned(t *testing.T) {
	lic, clients := accountUsageTestClients(t)
	lic.EXPECT().GetAccountLicensesUsage(context.Background(), gomock.Any()).Return(nil, errors.New("usage unavailable"))

	resp := licensingTestRead(t, NewAccountUsageDataSource(), clients, &accountUsageDataModel{}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "usage unavailable")
}

func TestAccountUsageDataSource_Read_Unconfigured(t *testing.T) {
	resp := licensingTestReadUnconfigured(t, NewAccountUsageDataSource(), &accountUsageDataModel{})
	require.True(t, resp.Diagnostics.HasError())
}
