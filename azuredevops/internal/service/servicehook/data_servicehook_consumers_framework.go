package servicehook

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*servicehookConsumersDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*servicehookConsumersDataSource)(nil)
)

// NewServicehookConsumersDataSource returns the framework data source for
// betterado_servicehook_consumers.
func NewServicehookConsumersDataSource() datasource.DataSource {
	return &servicehookConsumersDataSource{}
}

// servicehookConsumersDataSource lists the service hooks consumers.
type servicehookConsumersDataSource struct {
	client *client.AggregatedClient
}

type consumersDataModel struct {
	ID          types.String    `tfsdk:"id"`
	PublisherID types.String    `tfsdk:"publisher_id"`
	Consumers   []consumerModel `tfsdk:"consumers"`
}

func (d *servicehookConsumersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servicehook_consumers"
}

func (d *servicehookConsumersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	consumerAttrs := consumerAttributes()
	consumerAttrs["id"] = consumerComputedString("The consumer id, as it is set in `consumer_id` of a subscription.")

	resp.Schema = schema.Schema{
		Description: "Lists the service hooks consumers: the services an event can be sent to, with how each authenticates, " +
			"the inputs it takes and its actions.",
		Attributes: map[string]schema.Attribute{
			"id": consumerComputedString("The id of this data source: `consumers`, or `consumers/<publisher_id>` when filtered."),
			"publisher_id": schema.StringAttribute{
				Optional:    true,
				Description: "Lists only the consumers that support at least one event type of this publisher, for example `tfs`. An unknown publisher is an error.",
			},
			"consumers": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The consumers, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{Attributes: consumerAttrs},
			},
		},
	}
}

func (d *servicehookConsumersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureConsumerClient(req.ProviderData, &resp.Diagnostics)
}

func (d *servicehookConsumersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_consumers data source: provider client not configured")
		return
	}
	var state consumersDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := servicehooks.ListConsumersArgs{}
	state.ID = types.StringValue("consumers")
	if !state.PublisherID.IsNull() && !state.PublisherID.IsUnknown() {
		args.PublisherId = converter.String(state.PublisherID.ValueString())
		state.ID = types.StringValue("consumers/" + state.PublisherID.ValueString())
	}

	consumers, err := d.client.ServiceHooksClient.ListConsumers(d.client.Ctx, args)
	if err != nil {
		if utils.ResponseWasNotFound(err) && !state.PublisherID.IsNull() {
			resp.Diagnostics.AddError("Publisher not found", "no service hooks publisher with id "+state.PublisherID.ValueString()+": "+err.Error())
			return
		}
		resp.Diagnostics.AddError("Read error", "listing servicehook consumers: "+err.Error())
		return
	}

	state.Consumers = []consumerModel{}
	if consumers != nil {
		for _, c := range *consumers {
			m, diags := flattenConsumer(ctx, c)
			resp.Diagnostics.Append(diags...)
			state.Consumers = append(state.Consumers, m)
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
