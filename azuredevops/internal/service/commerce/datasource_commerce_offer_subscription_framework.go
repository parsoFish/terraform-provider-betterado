package commerce

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/commercereads"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*CommerceOfferSubscriptionDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*CommerceOfferSubscriptionDataSource)(nil)
)

// CommerceOfferSubscriptionDataSource is the terraform-plugin-framework
// implementation of betterado_commerce_offer_subscription: the offer
// subscription of one resource, read from the dedicated route. Organizations
// whose service answers that route with 400 "Deprecated SPS API" can read the
// same data from the offer_subscriptions of betterado_commerce_package.
type CommerceOfferSubscriptionDataSource struct {
	client *client.AggregatedClient
}

// NewCommerceOfferSubscriptionDataSource returns a new datasource.DataSource for betterado_commerce_offer_subscription.
func NewCommerceOfferSubscriptionDataSource() datasource.DataSource {
	return &CommerceOfferSubscriptionDataSource{}
}

// commerceOfferSubscriptionDataModel is the Terraform state model of the data source.
type commerceOfferSubscriptionDataModel struct {
	ID           types.String `tfsdk:"id"`
	ResourceName types.String `tfsdk:"resource_name"`
	commerceOfferSubscriptionFields
}

func (d *CommerceOfferSubscriptionDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_commerce_offer_subscription"
}

func (d *CommerceOfferSubscriptionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := commerceOfferSubscriptionAttributes()
	attrs["id"] = schema.StringAttribute{
		Computed:    true,
		Description: "The resource_name.",
	}
	attrs["resource_name"] = schema.StringAttribute{
		Required:    true,
		Description: "Name of the resource whose offer subscription to read, for example Build.",
	}
	resp.Schema = schema.Schema{
		Description: "Reads the offer subscription of one resource of the Azure DevOps organization. The service marks this route deprecated on some organizations (400 \"Deprecated SPS API\"); betterado_commerce_package carries the same offer subscriptions.",
		Attributes:  attrs,
	}
}

func (d *CommerceOfferSubscriptionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := commerceOfferClient(req, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *CommerceOfferSubscriptionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model commerceOfferSubscriptionDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := model.ResourceName.ValueString()
	subscription, err := d.client.CommerceReadsClient.GetOfferSubscription(d.client.Ctx, commercereads.GetOfferSubscriptionArgs{ResourceName: &name})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Offer subscription not found", fmt.Sprintf("No offer subscription for resource %q: %s", name, err))
			return
		}
		resp.Diagnostics.AddError("Error reading offer subscription", fmt.Sprintf("Resource %q: %s", name, err))
		return
	}

	model.ID = model.ResourceName
	model.commerceOfferSubscriptionFields = commerceOfferSubscriptionFlatten(subscription)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
