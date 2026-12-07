//go:build all || data_commerce_offer_subscription

package commerce

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/commercereads"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestCommerceOfferSubscriptionDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewCommerceOfferSubscriptionDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_commerce_offer_subscription", resp.TypeName)
}

func TestCommerceOfferSubscriptionDataSource_Configure(t *testing.T) {
	commerceOfferTestConfigure(t, NewCommerceOfferSubscriptionDataSource().(datasource.DataSourceWithConfigure))
}

func TestCommerceOfferSubscriptionDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockCommercereadsClient(ctrl)
	clients := &client.AggregatedClient{CommerceReadsClient: reads, Ctx: context.Background()}
	subscription := commerceOfferTestSubscription("Artifacts")
	reads.EXPECT().
		GetOfferSubscription(clients.Ctx, commercereads.GetOfferSubscriptionArgs{ResourceName: commerceOfferTestStr("Artifacts")}).
		Return(&subscription, nil).
		Times(1)

	var out commerceOfferSubscriptionDataModel
	resp := commerceOfferTestRead(t, NewCommerceOfferSubscriptionDataSource(), clients, &commerceOfferSubscriptionDataModel{
		ResourceName: types.StringValue("Artifacts"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.Equal(t, "Artifacts", out.ID.ValueString())
	assert.Equal(t, "Artifacts", out.ResourceName.ValueString())
	commerceOfferTestAssertSubscription(t, "Artifacts", out.commerceOfferSubscriptionFields)
}

func TestCommerceOfferSubscriptionDataSource_Read_SparseSubscription(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockCommercereadsClient(ctrl)
	clients := &client.AggregatedClient{CommerceReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetOfferSubscription(clients.Ctx, gomock.Any()).Return(&commerceOfferTestEmptySubscription, nil).Times(1)

	var out commerceOfferSubscriptionDataModel
	resp := commerceOfferTestRead(t, NewCommerceOfferSubscriptionDataSource(), clients, &commerceOfferSubscriptionDataModel{
		ResourceName: types.StringValue("Build"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.Nil(t, out.OfferMeter)
	assert.True(t, out.CommittedQuantity.IsNull())
	assert.True(t, out.TrialExpiryDate.IsNull())
}

func TestCommerceOfferSubscriptionDataSource_Read_Errors(t *testing.T) {
	notFound, deprecated := http.StatusNotFound, http.StatusBadRequest
	for name, tc := range map[string]struct {
		err     error
		summary string
		detail  string
	}{
		"not found": {
			err:     azuredevops.WrappedError{StatusCode: &notFound, Message: commerceOfferTestStr("gone")},
			summary: "Offer subscription not found",
			detail:  "gone",
		},
		"deprecated route": {
			err:     azuredevops.WrappedError{StatusCode: &deprecated, Message: commerceOfferTestStr("Deprecated SPS API")},
			summary: "Error reading offer subscription",
			detail:  "Deprecated SPS API",
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()
			reads := azdosdkmocks.NewMockCommercereadsClient(ctrl)
			clients := &client.AggregatedClient{CommerceReadsClient: reads, Ctx: context.Background()}
			reads.EXPECT().GetOfferSubscription(clients.Ctx, gomock.Any()).Return(nil, tc.err).Times(1)

			resp := commerceOfferTestRead(t, NewCommerceOfferSubscriptionDataSource(), clients, &commerceOfferSubscriptionDataModel{
				ResourceName: types.StringValue("Build"),
			}, nil)
			require.True(t, resp.Diagnostics.HasError())
			assert.Equal(t, tc.summary, resp.Diagnostics.Errors()[0].Summary())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tc.detail)
		})
	}
}
