//go:build all || data_commerce_offer_meters

package commerce

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/commerce"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/commercereads"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func commerceOfferMetersTestNames(t *testing.T, names ...string) types.List {
	t.Helper()
	list, diags := types.ListValueFrom(context.Background(), types.StringType, names)
	require.False(t, diags.HasError(), "%v", diags)
	return list
}

func TestCommerceOfferMetersDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewCommerceOfferMetersDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_commerce_offer_meters", resp.TypeName)
}

func TestCommerceOfferMetersDataSource_Configure(t *testing.T) {
	commerceOfferTestConfigure(t, NewCommerceOfferMetersDataSource().(datasource.DataSourceWithConfigure))
}

func TestCommerceOfferMetersDataSource_Read_Named(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockCommercereadsClient(ctrl)
	clients := &client.AggregatedClient{CommerceReadsClient: reads, Ctx: context.Background()}
	gomock.InOrder(
		reads.EXPECT().GetMeter(clients.Ctx, commercereads.GetMeterArgs{ResourceName: commerceOfferTestStr("Build")}).Return(&commercereads.MeterUsage{
			Name:                       commerceOfferTestStr("Build"),
			CommittedQuantity:          commerceOfferTestInt(0),
			IncludedQuantity:           commerceOfferTestInt(1800),
			MaximumQuantity:            commerceOfferTestInt(50000),
			IsUseable:                  commerceOfferTestBool(true),
			IsPaidBillingEnabled:       commerceOfferTestBool(false),
			DisabledReason:             commerceOfferTestStr("none"),
			DisabledResourceActionLink: nil,
			ResetDate:                  commerceOfferTestTime(2027),
		}, nil),
		reads.EXPECT().GetMeter(clients.Ctx, commercereads.GetMeterArgs{ResourceName: commerceOfferTestStr("Artifacts")}).
			Return(&commercereads.MeterUsage{Name: commerceOfferTestStr("Artifacts")}, nil),
	)

	var out commerceOfferMetersDataModel
	resp := commerceOfferTestRead(t, NewCommerceOfferMetersDataSource(), clients, &commerceOfferMetersDataModel{
		ResourceNames: commerceOfferMetersTestNames(t, "Build", "Artifacts"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.Equal(t, "Build,Artifacts", out.ID.ValueString())
	require.Len(t, out.Meters, 2)
	build := out.Meters[0]
	assert.Equal(t, "Build", build.Name.ValueString())
	assert.Equal(t, int64(0), build.CommittedQuantity.ValueInt64())
	assert.False(t, build.CommittedQuantity.IsNull(), "a committed quantity of zero is a value, not null")
	assert.Equal(t, int64(1800), build.IncludedQuantity.ValueInt64())
	assert.Equal(t, int64(50000), build.MaximumQuantity.ValueInt64())
	assert.True(t, build.IsUseable.ValueBool())
	assert.False(t, build.IsPaidBillingEnabled.ValueBool())
	assert.Equal(t, "none", build.DisabledReason.ValueString())
	assert.True(t, build.DisabledResourceActionLink.IsNull())
	assert.Equal(t, "2027-01-01T00:00:00Z", build.ResetDate.ValueString())
	assert.True(t, build.MeterID.IsNull(), "the named route carries no definition fields")
	assert.Equal(t, "Artifacts", out.Meters[1].Name.ValueString())
}

func TestCommerceOfferMetersDataSource_Read_List(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockCommercereadsClient(ctrl)
	clients := &client.AggregatedClient{CommerceReadsClient: reads, Ctx: context.Background()}
	meter := commerceOfferTestMeter("Package Management")
	reads.EXPECT().ListMeters(clients.Ctx).Return(&[]commerce.OfferMeter{meter}, nil).Times(1)

	var out commerceOfferMetersDataModel
	resp := commerceOfferTestRead(t, NewCommerceOfferMetersDataSource(), clients, &commerceOfferMetersDataModel{ResourceNames: types.ListNull(types.StringType)}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.Equal(t, commerceOfferMetersAllID, out.ID.ValueString())
	require.Len(t, out.Meters, 1)
	commerceOfferTestAssertMeter(t, "Package Management", out.Meters[0].commerceOfferMeterModel)
	assert.True(t, out.Meters[0].IsUseable.IsNull(), "the listing carries no usage fields")
}

func TestCommerceOfferMetersDataSource_Read_Errors(t *testing.T) {
	status := http.StatusInternalServerError
	wrapped := azuredevops.WrappedError{StatusCode: &status, Message: commerceOfferTestStr("NullReferenceException")}
	t.Run("list", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		reads := azdosdkmocks.NewMockCommercereadsClient(ctrl)
		clients := &client.AggregatedClient{CommerceReadsClient: reads, Ctx: context.Background()}
		reads.EXPECT().ListMeters(clients.Ctx).Return(nil, wrapped).Times(1)

		resp := commerceOfferTestRead(t, NewCommerceOfferMetersDataSource(), clients, &commerceOfferMetersDataModel{ResourceNames: types.ListNull(types.StringType)}, nil)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Error listing offer meters", resp.Diagnostics.Errors()[0].Summary())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "NullReferenceException")
	})
	t.Run("named", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		reads := azdosdkmocks.NewMockCommercereadsClient(ctrl)
		clients := &client.AggregatedClient{CommerceReadsClient: reads, Ctx: context.Background()}
		reads.EXPECT().GetMeter(clients.Ctx, gomock.Any()).Return(nil, wrapped).Times(1)

		resp := commerceOfferTestRead(t, NewCommerceOfferMetersDataSource(), clients, &commerceOfferMetersDataModel{
			ResourceNames: commerceOfferMetersTestNames(t, "Build"),
		}, nil)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Error reading offer meter", resp.Diagnostics.Errors()[0].Summary())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), `"Build"`)
	})
}
