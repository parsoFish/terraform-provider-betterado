//go:build all || memberentitlementmanagement

package memberentitlementmanagement

import (
	"context"
	"errors"
	"testing"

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

func TestUsersSummaryDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewUsersSummaryDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_users_summary", resp.TypeName)
}

func TestUsersSummaryDataSource_Configure(t *testing.T) {
	entitlementReadsTestConfigure(t, NewUsersSummaryDataSource())
}

func TestUsersSummaryDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockEntitlementreadsClient(ctrl)
	clients := &client.AggregatedClient{EntitlementReadsClient: reads, Ctx: context.Background()}

	express := &entitlementreads.AccessLevel{
		AccountLicenseType: converter.String("express"),
		LicenseDisplayName: converter.String("Basic"),
		LicensingSource:    converter.String("account"),
		Status:             converter.String("active"),
	}
	reads.EXPECT().
		GetUsersSummary(clients.Ctx, entitlementreads.GetUsersSummaryArgs{Select: converter.String("Licenses,Groups")}).
		Return(&entitlementreads.UsersSummary{
			Licenses: &[]entitlementreads.LicenseSummary{{
				AccountLicenseType:        converter.String("express"),
				Assigned:                  converter.Int(3),
				Available:                 converter.Int(2),
				Disabled:                  converter.Int(0),
				IncludedQuantity:          converter.Int(5),
				IsPurchasable:             converter.Bool(true),
				LicenseName:               converter.String("Basic"),
				MsdnExpired:               converter.Int(1),
				Source:                    converter.String("account"),
				Total:                     converter.Int(5),
				TotalAfterNextBillingDate: converter.Int(5),
			}},
			AvailableAccessLevels: &[]entitlementreads.AccessLevel{*express},
			DefaultAccessLevel:    express,
			GroupOptions: &[]entitlementreads.GroupOption{{
				AccessLevel: express,
				Group:       &entitlementreads.Group{DisplayName: converter.String("Project Contributors"), GroupType: converter.String("projectContributor")},
			}},
			ProjectRefs: &[]entitlementreads.Ref{{Id: converter.String("p-1"), Name: converter.String("Fabrikam")}},
		}, nil).
		Times(1)

	var out usersSummaryDataModel
	resp := entitlementReadsTestRead(t, NewUsersSummaryDataSource(), clients, &usersSummaryDataModel{
		Select: types.StringValue("Licenses,Groups"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "users-summary", out.ID.ValueString())
	require.Len(t, out.Licenses, 1)
	license := out.Licenses[0]
	assert.Equal(t, "Basic", license.LicenseName.ValueString())
	assert.Equal(t, int64(3), license.Assigned.ValueInt64())
	assert.Equal(t, int64(2), license.Available.ValueInt64())
	assert.Equal(t, int64(0), license.Disabled.ValueInt64())
	assert.Equal(t, int64(1), license.MsdnExpired.ValueInt64())
	assert.Equal(t, int64(5), license.Total.ValueInt64())
	assert.True(t, license.IsPurchasable.ValueBool())
	assert.True(t, license.MsdnLicenseType.IsNull(), "a member the service omits is null")

	require.Len(t, out.AvailableAccessLevels, 1)
	assert.Equal(t, "express", out.AvailableAccessLevels[0].AccountLicenseType.ValueString())
	require.NotNil(t, out.DefaultAccessLevel)
	assert.Equal(t, "Basic", out.DefaultAccessLevel.LicenseDisplayName.ValueString())
	require.Len(t, out.GroupOptions, 1)
	assert.Equal(t, "Project Contributors", out.GroupOptions[0].GroupDisplayName.ValueString())
	assert.Equal(t, "active", out.GroupOptions[0].AccessLevel.Status.ValueString())
	require.Len(t, out.ProjectRefs, 1)
	assert.Equal(t, "Fabrikam", out.ProjectRefs[0].Name.ValueString())
}

func TestUsersSummaryDataSource_Read_EmptySummaryYieldsEmptyListsAndNullDefault(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockEntitlementreadsClient(ctrl)
	clients := &client.AggregatedClient{EntitlementReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetUsersSummary(clients.Ctx, entitlementreads.GetUsersSummaryArgs{}).
		Return(&entitlementreads.UsersSummary{}, nil).Times(1)

	var out usersSummaryDataModel
	resp := entitlementReadsTestRead(t, NewUsersSummaryDataSource(), clients, &usersSummaryDataModel{}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.NotNil(t, out.Licenses)
	assert.Empty(t, out.Licenses)
	assert.NotNil(t, out.GroupOptions)
	assert.Empty(t, out.ProjectRefs)
	assert.Nil(t, out.DefaultAccessLevel)
}

func TestUsersSummaryDataSource_Read_ServiceError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockEntitlementreadsClient(ctrl)
	clients := &client.AggregatedClient{EntitlementReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetUsersSummary(clients.Ctx, entitlementreads.GetUsersSummaryArgs{}).
		Return(nil, errors.New("boom")).Times(1)

	resp := entitlementReadsTestRead(t, NewUsersSummaryDataSource(), clients, &usersSummaryDataModel{}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUsersSummaryDataSource_SelectRejectsEmpty(t *testing.T) {
	assert.True(t, entitlementReadsTestValidate(t, NewUsersSummaryDataSource(), "select", ""))
	assert.False(t, entitlementReadsTestValidate(t, NewUsersSummaryDataSource(), "select", "Licenses"))
}
