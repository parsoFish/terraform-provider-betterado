package servicehook

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*servicehookConsumerActionDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*servicehookConsumerActionDataSource)(nil)
)

// NewServicehookConsumerActionDataSource returns the framework data source for
// betterado_servicehook_consumer_action.
func NewServicehookConsumerActionDataSource() datasource.DataSource {
	return &servicehookConsumerActionDataSource{}
}

// servicehookConsumerActionDataSource reads one action of one consumer.
type servicehookConsumerActionDataSource struct {
	client *client.AggregatedClient
}

type consumerActionDataModel struct {
	ID                           types.String           `tfsdk:"id"`
	ConsumerID                   types.String           `tfsdk:"consumer_id"`
	ConsumerActionID             types.String           `tfsdk:"consumer_action_id"`
	Name                         types.String           `tfsdk:"name"`
	Description                  types.String           `tfsdk:"description"`
	SupportedEventTypes          types.List             `tfsdk:"supported_event_types"`
	SupportedResourceVersions    types.Map              `tfsdk:"supported_resource_versions"`
	AllowResourceVersionOverride types.Bool             `tfsdk:"allow_resource_version_override"`
	InputDescriptors             []inputDescriptorModel `tfsdk:"input_descriptors"`
}

func (d *servicehookConsumerActionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servicehook_consumer_action"
}

func (d *servicehookConsumerActionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	attrs := consumerActionAttributes()
	attrs["id"] = consumerComputedString("The id of this data source: `<consumer_id>/<consumer_action_id>`.")
	attrs["consumer_id"] = schema.StringAttribute{
		Required:    true,
		Description: "The consumer id, for example `azureServiceBus` or `bamboo`.",
		Validators:  nonEmpty,
	}
	attrs["consumer_action_id"] = schema.StringAttribute{
		Required:    true,
		Description: "The action id, for example `serviceBusTopicSend` or `queueBuild`.",
		Validators:  nonEmpty,
	}
	resp.Schema = schema.Schema{
		Description: "Reads one action of a service hooks consumer: the event types and resource versions it supports and the inputs it takes.",
		Attributes:  attrs,
	}
}

func (d *servicehookConsumerActionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureConsumerClient(req.ProviderData, &resp.Diagnostics)
}

func (d *servicehookConsumerActionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_consumer_action data source: provider client not configured")
		return
	}
	var consumerID, actionID types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("consumer_id"), &consumerID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("consumer_action_id"), &actionID)...)
	if resp.Diagnostics.HasError() {
		return
	}

	action, err := d.client.ServiceHooksClient.GetConsumerAction(d.client.Ctx, servicehooks.GetConsumerActionArgs{
		ConsumerId:       converter.String(consumerID.ValueString()),
		ConsumerActionId: converter.String(actionID.ValueString()),
	})
	label := consumerID.ValueString() + "/" + actionID.ValueString()
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Consumer action not found", "no service hooks consumer action "+label)
			return
		}
		resp.Diagnostics.AddError("Read error", "reading servicehook consumer action "+label+": "+err.Error())
		return
	}
	if action == nil {
		resp.Diagnostics.AddError("Read error", "the service returned no consumer action "+label)
		return
	}

	m, diags := flattenConsumerAction(ctx, *action)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &consumerActionDataModel{
		ID:                           types.StringValue(label),
		ConsumerID:                   consumerID,
		ConsumerActionID:             actionID,
		Name:                         m.Name,
		Description:                  m.Description,
		SupportedEventTypes:          m.SupportedEventTypes,
		SupportedResourceVersions:    m.SupportedResourceVersions,
		AllowResourceVersionOverride: m.AllowResourceVersionOverride,
		InputDescriptors:             m.InputDescriptors,
	})...)
}
