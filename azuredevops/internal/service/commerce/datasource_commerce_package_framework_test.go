//go:build all || data_commerce_package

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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestCommercePackageDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewCommercePackageDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_commerce_package", resp.TypeName)
}

func TestCommercePackageDataSource_Configure(t *testing.T) {
	commerceOfferTestConfigure(t, NewCommercePackageDataSource().(datasource.DataSourceWithConfigure))
}

func TestCommercePackageDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockCommercereadsClient(ctrl)
	clients := &client.AggregatedClient{CommerceReadsClient: reads, Ctx: context.Background()}
	meter := commerceOfferTestMeter("Package Management")
	subscription := commerceOfferTestSubscription("Package Management")
	reads.EXPECT().GetCommercePackage(clients.Ctx).Return(&commerce.ICommercePackage{
		OfferMeters:        &[]commerce.OfferMeter{meter},
		OfferSubscriptions: &[]commerce.OfferSubscription{subscription},
		Configuration:      &map[string]string{"key": "value"},
	}, nil).Times(1)

	var out commercePackageDataModel
	resp := commerceOfferTestRead(t, NewCommercePackageDataSource(), clients, &commercePackageDataModel{Configuration: types.MapNull(types.StringType)}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.Equal(t, commercePackageID, out.ID.ValueString())
	require.Len(t, out.OfferMeters, 1)
	commerceOfferTestAssertMeter(t, "Package Management", out.OfferMeters[0])
	require.Len(t, out.OfferSubscriptions, 1)
	commerceOfferTestAssertSubscription(t, "Package Management", out.OfferSubscriptions[0])
	assert.Equal(t, 1, len(out.Configuration.Elements()))
	assert.Equal(t, `"value"`, out.Configuration.Elements()["key"].String())
}

func TestCommercePackageDataSource_Read_EmptyPackage(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockCommercereadsClient(ctrl)
	clients := &client.AggregatedClient{CommerceReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetCommercePackage(clients.Ctx).Return(&commerce.ICommercePackage{}, nil).Times(1)

	var out commercePackageDataModel
	resp := commerceOfferTestRead(t, NewCommercePackageDataSource(), clients, &commercePackageDataModel{Configuration: types.MapNull(types.StringType)}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.NotNil(t, out.OfferMeters)
	assert.Empty(t, out.OfferMeters)
	assert.NotNil(t, out.OfferSubscriptions)
	assert.Empty(t, out.OfferSubscriptions)
	assert.False(t, out.Configuration.IsNull())
	assert.Empty(t, out.Configuration.Elements())
}

func TestCommercePackageDataSource_Read_APIError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockCommercereadsClient(ctrl)
	clients := &client.AggregatedClient{CommerceReadsClient: reads, Ctx: context.Background()}
	status := http.StatusUnauthorized
	reads.EXPECT().GetCommercePackage(clients.Ctx).
		Return(nil, azuredevops.WrappedError{StatusCode: &status, Message: commerceOfferTestStr("denied")}).Times(1)

	resp := commerceOfferTestRead(t, NewCommercePackageDataSource(), clients, &commercePackageDataModel{Configuration: types.MapNull(types.StringType)}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error reading commerce package", resp.Diagnostics.Errors()[0].Summary())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}
