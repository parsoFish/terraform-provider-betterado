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
	_ datasource.DataSource              = (*servicehookConsumerDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*servicehookConsumerDataSource)(nil)
)

// NewServicehookConsumerDataSource returns the framework data source for
// betterado_servicehook_consumer.
func NewServicehookConsumerDataSource() datasource.DataSource {
	return &servicehookConsumerDataSource{}
}

// servicehookConsumerDataSource reads one service hooks consumer.
type servicehookConsumerDataSource struct {
	client *client.AggregatedClient
}

type consumerDataModel struct {
	ID                    types.String                `tfsdk:"id"`
	ConsumerID            types.String                `tfsdk:"consumer_id"`
	Name                  types.String                `tfsdk:"name"`
	Description           types.String                `tfsdk:"description"`
	AuthenticationType    types.String                `tfsdk:"authentication_type"`
	ImageURL              types.String                `tfsdk:"image_url"`
	InformationURL        types.String                `tfsdk:"information_url"`
	ExternalConfiguration *externalConfigurationModel `tfsdk:"external_configuration"`
	InputDescriptors      []inputDescriptorModel      `tfsdk:"input_descriptors"`
	Actions               []consumerActionModel       `tfsdk:"actions"`
}

func (d *servicehookConsumerDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servicehook_consumer"
}

func (d *servicehookConsumerDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := consumerAttributes()
	attrs["id"] = consumerComputedString("The consumer id.")
	attrs["consumer_id"] = schema.StringAttribute{
		Required:    true,
		Description: "The consumer id, for example `webHooks`, `azureServiceBus` or `bamboo`.",
		Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
	}
	resp.Schema = schema.Schema{
		Description: "Reads one service hooks consumer: how it authenticates, the inputs it takes and its actions with their inputs.",
		Attributes:  attrs,
	}
}

func (d *servicehookConsumerDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureConsumerClient(req.ProviderData, &resp.Diagnostics)
}

func (d *servicehookConsumerDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_consumer data source: provider client not configured")
		return
	}
	var consumerID types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("consumer_id"), &consumerID)...)
	if resp.Diagnostics.HasError() {
		return
	}

	consumer, err := d.client.ServiceHooksClient.GetConsumer(d.client.Ctx, servicehooks.GetConsumerArgs{
		ConsumerId: converter.String(consumerID.ValueString()),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Consumer not found", "no service hooks consumer with id "+consumerID.ValueString())
			return
		}
		resp.Diagnostics.AddError("Read error", "reading servicehook consumer "+consumerID.ValueString()+": "+err.Error())
		return
	}
	if consumer == nil {
		resp.Diagnostics.AddError("Read error", "the service returned no consumer "+consumerID.ValueString())
		return
	}

	m, diags := flattenConsumer(ctx, *consumer)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &consumerDataModel{
		ID:                    consumerID,
		ConsumerID:            consumerID,
		Name:                  m.Name,
		Description:           m.Description,
		AuthenticationType:    m.AuthenticationType,
		ImageURL:              m.ImageURL,
		InformationURL:        m.InformationURL,
		ExternalConfiguration: m.ExternalConfiguration,
		InputDescriptors:      m.InputDescriptors,
		Actions:               m.Actions,
	})...)
}
