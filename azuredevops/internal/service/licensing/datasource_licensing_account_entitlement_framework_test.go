//go:build all || data_licensing_account_entitlement

package licensing

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/licensingreads"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const licensingAccountEntitlementTestUser = "22222222-2222-2222-2222-222222222222"

func TestLicensingAccountEntitlementDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewLicensingAccountEntitlementDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_licensing_account_entitlement", resp.TypeName)
}

func TestLicensingAccountEntitlementDataSource_Configure(t *testing.T) {
	licensingAccountEntitlementTestConfigure(t, NewLicensingAccountEntitlementDataSource().(datasource.DataSourceWithConfigure))
}

func TestLicensingAccountEntitlementDataSource_Read_ByUserID(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockLicensingreadsClient(ctrl)
	clients := &client.AggregatedClient{LicensingReadsClient: reads, Ctx: context.Background()}
	id := uuid.MustParse(licensingAccountEntitlementTestUser)
	entitlement := licensingAccountEntitlementTestEntitlement(licensingAccountEntitlementTestUser)
	reads.EXPECT().
		GetAccountEntitlement(clients.Ctx, licensingreads.GetAccountEntitlementArgs{UserId: &id}).
		Return(&entitlement, nil).
		Times(1)

	var out licensingAccountEntitlementDataModel
	resp := licensingAccountEntitlementTestRead(t, NewLicensingAccountEntitlementDataSource(), clients, &licensingAccountEntitlementDataModel{
		licensingAccountEntitlementFields: licensingAccountEntitlementFields{UserID: types.StringValue(licensingAccountEntitlementTestUser)},
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.Equal(t, licensingAccountEntitlementTestUser, out.ID.ValueString())
	assert.Equal(t, licensingAccountEntitlementTestUser, out.UserID.ValueString())
	assert.Equal(t, "11111111-1111-1111-1111-111111111111", out.AccountID.ValueString())
	assert.Equal(t, "Account-Express", out.License.ValueString())
	assert.Equal(t, "unknown", out.AssignmentSource.ValueString())
	assert.Equal(t, "none", out.Origin.ValueString())
	assert.Equal(t, "active", out.Status.ValueString())
	assert.Equal(t, "2024-06-19T08:45:14.4587724+00:00", out.AssignmentDate.ValueString())
	assert.Equal(t, "2026-12-04T15:07:20.82178+00:00", out.LastAccessedDate.ValueString())
	assert.Equal(t, "2024-06-19T08:45:13.9900224+00:00", out.DateCreated.ValueString())
	assert.Equal(t, "2024-06-19T08:45:14.4587724+00:00", out.LastUpdated.ValueString())
	assert.Equal(t, "0001-01-01T00:00:00+00:00", out.ExternalLastSyncDate.ValueString())
	require.NotNil(t, out.User)
	assert.Equal(t, "Jane Doe", out.User.DisplayName.ValueString())
	assert.Equal(t, "jane@fabrikam.example", out.User.UniqueName.ValueString())
	assert.Equal(t, "aad.abc", out.User.Descriptor.ValueString())
	assert.Equal(t, "https://example.invalid/avatar", out.User.ImageURL.ValueString())
	assert.Nil(t, out.Rights, "the service returns rights for the calling identity only")
}

func TestLicensingAccountEntitlementDataSource_Read_Me(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockLicensingreadsClient(ctrl)
	clients := &client.AggregatedClient{LicensingReadsClient: reads, Ctx: context.Background()}
	entitlement := licensingAccountEntitlementTestEntitlement(licensingAccountEntitlementTestUser)
	entitlement.Rights = &licensingreads.AccountRights{Level: licensingAccountEntitlementTestStr("express"), Reason: licensingAccountEntitlementTestStr("")}
	reads.EXPECT().GetMyAccountEntitlement(clients.Ctx).Return(&entitlement, nil).Times(1)

	var out licensingAccountEntitlementDataModel
	resp := licensingAccountEntitlementTestRead(t, NewLicensingAccountEntitlementDataSource(), clients, &licensingAccountEntitlementDataModel{
		Me: types.BoolValue(true),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.Equal(t, licensingAccountEntitlementTestUser, out.ID.ValueString())
	assert.Equal(t, licensingAccountEntitlementTestUser, out.UserID.ValueString())
	require.NotNil(t, out.Rights)
	assert.Equal(t, "express", out.Rights.Level.ValueString())
	assert.Equal(t, "", out.Rights.Reason.ValueString())
}

func TestLicensingAccountEntitlementDataSource_Read_SparseEntitlement(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockLicensingreadsClient(ctrl)
	clients := &client.AggregatedClient{LicensingReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetAccountEntitlement(clients.Ctx, gomock.Any()).Return(&licensingreads.AccountEntitlement{}, nil).Times(1)

	var out licensingAccountEntitlementDataModel
	resp := licensingAccountEntitlementTestRead(t, NewLicensingAccountEntitlementDataSource(), clients, &licensingAccountEntitlementDataModel{
		licensingAccountEntitlementFields: licensingAccountEntitlementFields{UserID: types.StringValue(licensingAccountEntitlementTestUser)},
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.Equal(t, licensingAccountEntitlementTestUser, out.UserID.ValueString(), "the requested user id fills a response that omits it")
	assert.True(t, out.License.IsNull())
	assert.Nil(t, out.User)
}

func TestLicensingAccountEntitlementDataSource_Read_Selector(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	clients := &client.AggregatedClient{LicensingReadsClient: azdosdkmocks.NewMockLicensingreadsClient(ctrl), Ctx: context.Background()}

	for name, input := range map[string]licensingAccountEntitlementDataModel{
		"neither":              {},
		"me false and no user": {Me: types.BoolValue(false)},
		"both":                 {Me: types.BoolValue(true), licensingAccountEntitlementFields: licensingAccountEntitlementFields{UserID: types.StringValue(licensingAccountEntitlementTestUser)}},
		"not a uuid":           {licensingAccountEntitlementFields: licensingAccountEntitlementFields{UserID: types.StringValue("jane")}},
	} {
		t.Run(name, func(t *testing.T) {
			resp := licensingAccountEntitlementTestRead(t, NewLicensingAccountEntitlementDataSource(), clients, &input, nil)
			require.True(t, resp.Diagnostics.HasError(), "no API call is expected, and an error must be reported")
		})
	}
}

func TestLicensingAccountEntitlementDataSource_Read_NotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockLicensingreadsClient(ctrl)
	clients := &client.AggregatedClient{LicensingReadsClient: reads, Ctx: context.Background()}
	status := http.StatusNotFound
	reads.EXPECT().GetAccountEntitlement(clients.Ctx, gomock.Any()).
		Return(nil, azuredevops.WrappedError{StatusCode: &status, Message: licensingAccountEntitlementTestStr("gone")}).Times(1)

	resp := licensingAccountEntitlementTestRead(t, NewLicensingAccountEntitlementDataSource(), clients, &licensingAccountEntitlementDataModel{
		licensingAccountEntitlementFields: licensingAccountEntitlementFields{UserID: types.StringValue(licensingAccountEntitlementTestUser)},
	}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Account entitlement not found", resp.Diagnostics.Errors()[0].Summary())
}

func TestLicensingAccountEntitlementDataSource_Read_APIError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockLicensingreadsClient(ctrl)
	clients := &client.AggregatedClient{LicensingReadsClient: reads, Ctx: context.Background()}
	status := http.StatusUnauthorized
	reads.EXPECT().GetMyAccountEntitlement(clients.Ctx).
		Return(nil, azuredevops.WrappedError{StatusCode: &status, Message: licensingAccountEntitlementTestStr("denied")}).Times(1)

	resp := licensingAccountEntitlementTestRead(t, NewLicensingAccountEntitlementDataSource(), clients, &licensingAccountEntitlementDataModel{
		Me: types.BoolValue(true),
	}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error reading account entitlement", resp.Diagnostics.Errors()[0].Summary())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}
