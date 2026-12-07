package commerce

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/commercereads"
)

// commerceOfferMetersAllID is the id of the data source when no resource is named.
const commerceOfferMetersAllID = "all"

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*CommerceOfferMetersDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*CommerceOfferMetersDataSource)(nil)
)

// CommerceOfferMetersDataSource is the terraform-plugin-framework
// implementation of betterado_commerce_offer_meters: the meters route. With
// resource_names it reads each named resource; without, it lists the meters.
type CommerceOfferMetersDataSource struct {
	client *client.AggregatedClient
}

// NewCommerceOfferMetersDataSource returns a new datasource.DataSource for betterado_commerce_offer_meters.
func NewCommerceOfferMetersDataSource() datasource.DataSource {
	return &CommerceOfferMetersDataSource{}
}

// commerceOfferMeterItemModel is one element of meters: the offer meter
// definition fields (set by the list route) and the usage fields (set by the
// named route).
type commerceOfferMeterItemModel struct {
	commerceOfferMeterModel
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
	attrs := commerceOfferMeterAttributes()
	attrs["is_useable"] = schema.BoolAttribute{Computed: true, Description: "Whether the resource can be used (named resources only)."}
	attrs["is_paid_billing_enabled"] = schema.BoolAttribute{Computed: true, Description: "Whether paid billing is enabled on the resource (named resources only)."}
	attrs["disabled_reason"] = schema.StringAttribute{Computed: true, Description: "Why the resource is disabled, or none (named resources only)."}
	attrs["disabled_resource_action_link"] = schema.StringAttribute{Computed: true, Description: "Link to the action that fixes a disabled resource (named resources only)."}
	attrs["reset_date"] = schema.StringAttribute{Computed: true, Description: "When the quantities next reset, RFC 3339 (named resources only)."}
	resp.Schema = schema.Schema{
		Description: "Reads offer meters from the Commerce meters route. With resource_names, each named resource is read and returns its name, quantities and state. Without, the route lists the meter definitions; some organizations answer that listing with a server error, and then the catalogue is in the offer_meters of betterado_commerce_package.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The resource names joined by commas, or " + commerceOfferMetersAllID + " when none are named.",
			},
			"resource_names": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Names of the resources to read, for example Build. Without it the meters route is listed.",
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
	if len(names) == 0 {
		listed, err := d.client.CommerceReadsClient.ListMeters(d.client.Ctx)
		if err != nil {
			resp.Diagnostics.AddError("Error listing offer meters", err.Error())
			return
		}
		for _, meter := range commerceOfferMeterListFlatten(listed) {
			model.Meters = append(model.Meters, commerceOfferMeterItemModel{commerceOfferMeterModel: meter})
		}
		model.ID = types.StringValue(commerceOfferMetersAllID)
	} else {
		for _, name := range names {
			usage, err := d.client.CommerceReadsClient.GetMeter(d.client.Ctx, commercereads.GetMeterArgs{ResourceName: &name})
			if err != nil {
				resp.Diagnostics.AddError("Error reading offer meter", fmt.Sprintf("Resource %q: %s", name, err))
				return
			}
			model.Meters = append(model.Meters, commerceOfferMeterUsageFlatten(usage))
		}
		model.ID = types.StringValue(strings.Join(names, ","))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// commerceOfferMeterUsageFlatten maps the named meter route's answer.
func commerceOfferMeterUsageFlatten(in *commercereads.MeterUsage) commerceOfferMeterItemModel {
	return commerceOfferMeterItemModel{
		commerceOfferMeterModel: commerceOfferMeterModel{
			Name:              types.StringPointerValue(in.Name),
			IncludedQuantity:  commerceOfferInt64(in.IncludedQuantity),
			CommittedQuantity: commerceOfferInt64(in.CommittedQuantity),
			MaximumQuantity:   commerceOfferInt64(in.MaximumQuantity),
		},
		IsUseable:                  types.BoolPointerValue(in.IsUseable),
		IsPaidBillingEnabled:       types.BoolPointerValue(in.IsPaidBillingEnabled),
		DisabledReason:             types.StringPointerValue(in.DisabledReason),
		DisabledResourceActionLink: types.StringPointerValue(in.DisabledResourceActionLink),
		ResetDate:                  commerceOfferTime(in.ResetDate),
	}
}
