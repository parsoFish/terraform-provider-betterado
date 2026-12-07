//go:build all || memberentitlementmanagement

package memberentitlementmanagement

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/entitlementreads"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestLicensingDataSources_Metadata(t *testing.T) {
	for typeName, ds := range map[string]datasource.DataSource{
		"betterado_licensing_extension_status":            NewLicensingExtensionStatusDataSource(),
		"betterado_licensing_user_extension_entitlements": NewLicensingUserExtensionEntitlementsDataSource(),
	} {
		var resp datasource.MetadataResponse
		ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		assert.Equal(t, typeName, resp.TypeName)
		entitlementReadsTestConfigure(t, ds)
	}
}

func TestLicensingExtensionStatusDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockEntitlementreadsClient(ctrl)
	clients := &client.AggregatedClient{EntitlementReadsClient: reads, Ctx: context.Background()}

	reads.EXPECT().
		GetExtensionStatusForUsers(clients.Ctx, entitlementreads.GetExtensionStatusForUsersArgs{ExtensionId: converter.String("ms.feed")}).
		Return(map[string]entitlementreads.ExtensionAssignmentDetails{
			"b-user": {AssignmentStatus: converter.String("assigned"), SourceCollectionName: converter.String("Fabrikam")},
			"a-user": {AssignmentStatus: converter.String("notAssigned")},
		}, nil).
		Times(1)

	var out licensingExtensionStatusDataModel
	resp := entitlementReadsTestRead(t, NewLicensingExtensionStatusDataSource(), clients, &licensingExtensionStatusDataModel{
		ExtensionID: types.StringValue("ms.feed"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "ms.feed", out.ID.ValueString())
	require.Len(t, out.Users, 2)
	assert.Equal(t, "a-user", out.Users[0].UserID.ValueString(), "users are sorted by id")
	assert.Equal(t, "notAssigned", out.Users[0].AssignmentStatus.ValueString())
	assert.True(t, out.Users[0].SourceCollectionName.IsNull())
	assert.Equal(t, "assigned", out.Users[1].AssignmentStatus.ValueString())
	assert.Equal(t, "Fabrikam", out.Users[1].SourceCollectionName.ValueString())
}

func TestLicensingExtensionStatusDataSource_Read_NoUsersYieldsEmptyList(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockEntitlementreadsClient(ctrl)
	clients := &client.AggregatedClient{EntitlementReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetExtensionStatusForUsers(clients.Ctx, gomock.Any()).Return(nil, nil).Times(1)

	var out licensingExtensionStatusDataModel
	resp := entitlementReadsTestRead(t, NewLicensingExtensionStatusDataSource(), clients, &licensingExtensionStatusDataModel{
		ExtensionID: types.StringValue("ms.feed"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.NotNil(t, out.Users)
	assert.Empty(t, out.Users)
}

func TestLicensingExtensionStatusDataSource_Read_ServiceError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockEntitlementreadsClient(ctrl)
	clients := &client.AggregatedClient{EntitlementReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetExtensionStatusForUsers(clients.Ctx, gomock.Any()).Return(nil, errors.New("boom")).Times(1)

	resp := entitlementReadsTestRead(t, NewLicensingExtensionStatusDataSource(), clients, &licensingExtensionStatusDataModel{
		ExtensionID: types.StringValue("ms.feed"),
	}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestLicensingExtensionStatusDataSource_ExtensionIDValidation(t *testing.T) {
	ds := NewLicensingExtensionStatusDataSource()
	for _, ok := range []string{"ms.feed", "ms.vss-code-search", "Fabrikam.Contoso-Tool"} {
		assert.False(t, entitlementReadsTestValidate(t, ds, "extension_id", ok), ok)
	}
	for _, bad := range []string{"", "ms/feed", "ms feed", "../ms.feed"} {
		assert.True(t, entitlementReadsTestValidate(t, ds, "extension_id", bad), "%q", bad)
	}
}

func TestLicensingUserExtensionEntitlementsDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockEntitlementreadsClient(ctrl)
	clients := &client.AggregatedClient{EntitlementReadsClient: reads, Ctx: context.Background()}

	userID := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	reads.EXPECT().
		GetExtensionsAssignedToUser(clients.Ctx, entitlementreads.GetExtensionsAssignedToUserArgs{UserId: &userID}).
		Return([]entitlementreads.UserExtension{
			{
				ExtensionID:        "ms.feed",
				ExtensionGalleryID: converter.String("ms.feed"),
				LicensingSource:    converter.String("account"),
				AssignmentSource:   converter.String("implicit"),
			},
			{ExtensionID: "contoso.tool", LicensingSource: converter.String("trial")},
		}, nil).
		Times(1)

	var out licensingUserExtensionEntitlementsDataModel
	resp := entitlementReadsTestRead(t, NewLicensingUserExtensionEntitlementsDataSource(), clients, &licensingUserExtensionEntitlementsDataModel{
		UserID: types.StringValue(userID.String()),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, userID.String(), out.ID.ValueString())
	require.Len(t, out.Extensions, 2)
	assert.Equal(t, "ms.feed", out.Extensions[0].ExtensionID.ValueString())
	assert.Equal(t, "ms.feed", out.Extensions[0].ExtensionGalleryID.ValueString())
	assert.Equal(t, "account", out.Extensions[0].LicensingSource.ValueString())
	assert.Equal(t, "implicit", out.Extensions[0].AssignmentSource.ValueString())
	assert.True(t, out.Extensions[1].ExtensionGalleryID.IsNull())
	assert.True(t, out.Extensions[1].AssignmentSource.IsNull())
}

func TestLicensingUserExtensionEntitlementsDataSource_Read_NoneYieldsEmptyList(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockEntitlementreadsClient(ctrl)
	clients := &client.AggregatedClient{EntitlementReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetExtensionsAssignedToUser(clients.Ctx, gomock.Any()).Return(nil, nil).Times(1)

	var out licensingUserExtensionEntitlementsDataModel
	resp := entitlementReadsTestRead(t, NewLicensingUserExtensionEntitlementsDataSource(), clients, &licensingUserExtensionEntitlementsDataModel{
		UserID: types.StringValue("11111111-2222-3333-4444-555555555555"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.NotNil(t, out.Extensions)
	assert.Empty(t, out.Extensions)
}

func TestLicensingUserExtensionEntitlementsDataSource_Read_ServiceError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockEntitlementreadsClient(ctrl)
	clients := &client.AggregatedClient{EntitlementReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetExtensionsAssignedToUser(clients.Ctx, gomock.Any()).Return(nil, errors.New("boom")).Times(1)

	resp := entitlementReadsTestRead(t, NewLicensingUserExtensionEntitlementsDataSource(), clients, &licensingUserExtensionEntitlementsDataModel{
		UserID: types.StringValue("11111111-2222-3333-4444-555555555555"),
	}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestLicensingUserExtensionEntitlementsDataSource_UserIDValidation(t *testing.T) {
	ds := NewLicensingUserExtensionEntitlementsDataSource()
	assert.False(t, entitlementReadsTestValidate(t, ds, "user_id", "11111111-2222-3333-4444-555555555555"))
	for _, bad := range []string{"", "not-a-uuid", "11111111222233334444555555555555", "../etc"} {
		assert.True(t, entitlementReadsTestValidate(t, ds, "user_id", bad), "%q", bad)
	}
}
