package commerce

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/commercereads"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*CommerceOfferMetersDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*CommerceOfferMetersDataSource)(nil)
)

// CommerceOfferMetersDataSource is the terraform-plugin-framework
// implementation of betterado_commerce_offer_meters: it reads the meters route
// once for each named resource.
type CommerceOfferMetersDataSource struct {
	client *client.AggregatedClient
}

// NewCommerceOfferMetersDataSource returns a new datasource.DataSource for betterado_commerce_offer_meters.
func NewCommerceOfferMetersDataSource() datasource.DataSource {
	return &CommerceOfferMetersDataSource{}
}

// commerceOfferMeterItemModel is one element of meters: the quantities and the
// usage state of one named resource, as the named meters route answers them.
type commerceOfferMeterItemModel struct {
	Name                       types.String `tfsdk:"name"`
	IncludedQuantity           types.Int64  `tfsdk:"included_quantity"`
	CommittedQuantity          types.Int64  `tfsdk:"committed_quantity"`
	MaximumQuantity            types.Int64  `tfsdk:"maximum_quantity"`
	IsUseable                  types.Bool   `tfsdk:"is_useable"`
	IsPaidBillingEnabled       types.Bool   `tfsdk:"is_paid_billing_enabled"`
	DisabledReason             types.String `tfsdk:"disabled_reason"`
	DisabledResourceActionLink types.String `tfsdk:"disabled_resource_action_link"`
	ResetDate                  types.String `tfsdk:"reset_date"`
}

// commerceOfferMetersDataModel is the Terraform state model of the data source.
type commerceOfferMetersDataModel struct {
	ID            types.String                  `tfsdk:"id"`
	ResourceNames types.List                    `tfsdk:"resource_names"`
	Meters        []commerceOfferMeterItemModel `tfsdk:"meters"`
}

func (d *CommerceOfferMetersDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_commerce_offer_meters"
}

func (d *CommerceOfferMetersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	shared := commerceOfferMeterAttributes()
	attrs := map[string]schema.Attribute{
		"name":                          shared["name"],
		"included_quantity":             shared["included_quantity"],
		"committed_quantity":            shared["committed_quantity"],
		"maximum_quantity":              shared["maximum_quantity"],
		"is_useable":                    schema.BoolAttribute{Computed: true, Description: "Whether the resource can be used."},
		"is_paid_billing_enabled":       schema.BoolAttribute{Computed: true, Description: "Whether paid billing is enabled on the resource."},
		"disabled_reason":               schema.StringAttribute{Computed: true, Description: "Why the resource is disabled, or none."},
		"disabled_resource_action_link": schema.StringAttribute{Computed: true, Description: "Link to the action that fixes a disabled resource."},
		"reset_date":                    schema.StringAttribute{Computed: true, Description: "When the quantities next reset, RFC 3339."},
	}
	resp.Schema = schema.Schema{
		Description: "Reads the named meters from the Commerce meters route: for each name, its quantities and state. For every meter of the organization use betterado_commerce_package (offer_meters).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The resource names joined by commas.",
			},
			"resource_names": schema.ListAttribute{
				Required:    true,
				ElementType: types.StringType,
				Validators:  []validator.List{listvalidator.SizeAtLeast(1)},
				Description: "Names of the resources to read, for example Build. At least one.",
			},
			"meters": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The meters: one per named resource in the order given, or the listing in the order the service returns it.",
				NestedObject: schema.NestedAttributeObject{Attributes: attrs},
			},
		},
	}
}

func (d *CommerceOfferMetersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := commerceOfferClient(req, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *CommerceOfferMetersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model commerceOfferMetersDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var names []string
	if !model.ResourceNames.IsNull() {
		resp.Diagnostics.Append(model.ResourceNames.ElementsAs(ctx, &names, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	model.Meters = make([]commerceOfferMeterItemModel, 0, len(names))
	for _, name := range names {
		usage, err := d.client.CommerceReadsClient.GetMeter(d.client.Ctx, commercereads.GetMeterArgs{ResourceName: &name})
		if err != nil {
			resp.Diagnostics.AddError("Error reading offer meter", fmt.Sprintf("Resource %q: %s", name, err))
			return
		}
		model.Meters = append(model.Meters, commerceOfferMeterUsageFlatten(usage))
	}
	model.ID = types.StringValue(strings.Join(names, ","))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// commerceOfferMeterUsageFlatten maps the named meter route's answer.
func commerceOfferMeterUsageFlatten(in *commercereads.MeterUsage) commerceOfferMeterItemModel {
	return commerceOfferMeterItemModel{
		Name:                       types.StringPointerValue(in.Name),
		IncludedQuantity:           commerceOfferInt64(in.IncludedQuantity),
		CommittedQuantity:          commerceOfferInt64(in.CommittedQuantity),
		MaximumQuantity:            commerceOfferInt64(in.MaximumQuantity),
		IsUseable:                  types.BoolPointerValue(in.IsUseable),
		IsPaidBillingEnabled:       types.BoolPointerValue(in.IsPaidBillingEnabled),
		DisabledReason:             types.StringPointerValue(in.DisabledReason),
		DisabledResourceActionLink: types.StringPointerValue(in.DisabledResourceActionLink),
		ResetDate:                  commerceOfferTime(in.ResetDate),
	}
}
