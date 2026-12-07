package commerce

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// commercePackageID is the id of the commerce package data source: the
// package is one object per organization.
const commercePackageID = "commerce-package"

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*CommercePackageDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*CommercePackageDataSource)(nil)
)

// CommercePackageDataSource is the terraform-plugin-framework implementation of
// betterado_commerce_package: the offer meter catalogue and the offer
// subscriptions of the organization.
type CommercePackageDataSource struct {
	client *client.AggregatedClient
}

// NewCommercePackageDataSource returns a new datasource.DataSource for betterado_commerce_package.
func NewCommercePackageDataSource() datasource.DataSource {
	return &CommercePackageDataSource{}
}

// commercePackageDataModel is the Terraform state model of the data source.
type commercePackageDataModel struct {
	ID                 types.String                      `tfsdk:"id"`
	OfferMeters        []commerceOfferMeterModel         `tfsdk:"offer_meters"`
	OfferSubscriptions []commerceOfferSubscriptionFields `tfsdk:"offer_subscriptions"`
	Configuration      types.Map                         `tfsdk:"configuration"`
}

func (d *CommercePackageDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_commerce_package"
}

func (d *CommercePackageDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the commerce package of the Azure DevOps organization: the catalogue of offer meters and the offer subscriptions (committed, included and maximum quantities, trial dates).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Always " + commercePackageID + ": the package is one object per organization.",
			},
			"offer_meters": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The offer meter catalogue, in the order the service returns it.",
				NestedObject: schema.NestedAttributeObject{Attributes: commerceOfferMeterAttributes()},
			},
			"offer_subscriptions": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The offer subscriptions of the organization, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{Attributes: commerceOfferSubscriptionAttributes()},
			},
			"configuration": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The configuration the service attaches to the package.",
			},
		},
	}
}

func (d *CommercePackageDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := commerceOfferClient(req, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *CommercePackageDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	pkg, err := d.client.CommerceReadsClient.GetCommercePackage(d.client.Ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading commerce package", err.Error())
		return
	}

	model := commercePackageDataModel{
		ID:                 types.StringValue(commercePackageID),
		OfferMeters:        commerceOfferMeterListFlatten(pkg.OfferMeters),
		OfferSubscriptions: commerceOfferSubscriptionListFlatten(pkg.OfferSubscriptions),
	}
	configuration := map[string]string{}
	if pkg.Configuration != nil {
		configuration = *pkg.Configuration
	}
	mapValue, diags := types.MapValueFrom(ctx, types.StringType, configuration)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.Configuration = mapValue
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
