package servicehook

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*servicehookConsumerActionsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*servicehookConsumerActionsDataSource)(nil)
)

// NewServicehookConsumerActionsDataSource returns the framework data source for
// betterado_servicehook_consumer_actions.
func NewServicehookConsumerActionsDataSource() datasource.DataSource {
	return &servicehookConsumerActionsDataSource{}
}

// servicehookConsumerActionsDataSource lists the actions of one consumer.
type servicehookConsumerActionsDataSource struct {
	client *client.AggregatedClient
}

type consumerActionsDataModel struct {
	ID          types.String          `tfsdk:"id"`
	ConsumerID  types.String          `tfsdk:"consumer_id"`
	PublisherID types.String          `tfsdk:"publisher_id"`
	Actions     []consumerActionModel `tfsdk:"actions"`
}

func (d *servicehookConsumerActionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servicehook_consumer_actions"
}

func (d *servicehookConsumerActionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the actions of one service hooks consumer, with the event types and resource versions each supports and the inputs each takes.",
		Attributes: map[string]schema.Attribute{
			"id": consumerComputedString("The id of this data source: `<consumer_id>/actions`."),
			"consumer_id": schema.StringAttribute{
				Required:    true,
				Description: "The consumer id, for example `webHooks`, `azureServiceBus` or `bamboo`.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"publisher_id": schema.StringAttribute{
				Optional:    true,
				Description: "Lists only the actions that support at least one event type of this publisher, for example `tfs`.",
			},
			"actions": consumerActionsAttribute("The actions of the consumer, in the order the service returns them."),
		},
	}
}

func (d *servicehookConsumerActionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureConsumerClient(req.ProviderData, &resp.Diagnostics)
}

func (d *servicehookConsumerActionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_consumer_actions data source: provider client not configured")
		return
	}
	var state consumerActionsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := servicehooks.ListConsumerActionsArgs{ConsumerId: converter.String(state.ConsumerID.ValueString())}
	if !state.PublisherID.IsNull() && !state.PublisherID.IsUnknown() {
		args.PublisherId = converter.String(state.PublisherID.ValueString())
	}
	actions, err := d.client.ServiceHooksClient.ListConsumerActions(d.client.Ctx, args)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Consumer not found", "no service hooks consumer (or publisher) found for consumer "+state.ConsumerID.ValueString()+": "+err.Error())
			return
		}
		resp.Diagnostics.AddError("Read error", "listing actions of servicehook consumer "+state.ConsumerID.ValueString()+": "+err.Error())
		return
	}

	flat, diags := flattenConsumerActions(ctx, actions)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.ID = types.StringValue(state.ConsumerID.ValueString() + "/actions")
	state.Actions = flat
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
