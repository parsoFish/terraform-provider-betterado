//go:build all || data_commerce_offer_meters

package commerce

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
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
	assert.Equal(t, "Artifacts", out.Meters[1].Name.ValueString())
}

// resource_names is required and holds at least one name: the listing route
// is not read, so an absent or empty value is rejected at validation.
func TestCommerceOfferMetersDataSource_ResourceNamesIsRequiredAndNotEmpty(t *testing.T) {
	ctx := context.Background()
	var resp datasource.SchemaResponse
	NewCommerceOfferMetersDataSource().Schema(ctx, datasource.SchemaRequest{}, &resp)
	attr, ok := resp.Schema.Attributes["resource_names"].(schema.ListAttribute)
	require.True(t, ok, "resource_names must stay a list attribute")
	assert.True(t, attr.IsRequired(), "an absent resource_names is rejected by the framework")
	assert.False(t, attr.IsOptional())

	validate := func(names ...string) diag.Diagnostics {
		var out validator.ListResponse
		// A nil slice would become a null list: an empty list is what is under test.
		req := validator.ListRequest{Path: path.Root("resource_names"), ConfigValue: commerceOfferMetersTestNames(t, append([]string{}, names...)...)}
		for _, v := range attr.Validators {
			v.ValidateList(ctx, req, &out)
		}
		return out.Diagnostics
	}
	assert.True(t, validate().HasError(), "an empty resource_names is rejected")
	assert.False(t, validate("Build").HasError())
	assert.False(t, validate("Build", "Artifacts").HasError())
}

// A meters item carries exactly what the named route answers: no offer-meter
// definition attribute that could never be set.
func TestCommerceOfferMetersDataSource_MeterItemAttributes(t *testing.T) {
	var resp datasource.SchemaResponse
	NewCommerceOfferMetersDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	meters, ok := resp.Schema.Attributes["meters"].(schema.ListNestedAttribute)
	require.True(t, ok)
	got := make([]string, 0, len(meters.NestedObject.Attributes))
	for name, attr := range meters.NestedObject.Attributes {
		got = append(got, name)
		assert.True(t, attr.IsComputed(), name)
		assert.NotEmpty(t, attr.GetDescription(), name)
	}
	assert.ElementsMatch(t, []string{
		"name", "included_quantity", "committed_quantity", "maximum_quantity",
		"is_useable", "is_paid_billing_enabled", "disabled_reason", "disabled_resource_action_link", "reset_date",
	}, got)
}

func TestCommerceOfferMetersDataSource_Read_Errors(t *testing.T) {
	status := http.StatusInternalServerError
	wrapped := azuredevops.WrappedError{StatusCode: &status, Message: commerceOfferTestStr("NullReferenceException")}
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
