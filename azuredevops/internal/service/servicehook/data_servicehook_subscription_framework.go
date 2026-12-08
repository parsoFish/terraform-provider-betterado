package servicehook

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*servicehookSubscriptionDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*servicehookSubscriptionDataSource)(nil)
)

// NewServicehookSubscriptionDataSource returns the framework data source for
// betterado_servicehook_subscription.
func NewServicehookSubscriptionDataSource() datasource.DataSource {
	return &servicehookSubscriptionDataSource{}
}

// servicehookSubscriptionDataSource looks one subscription up by id.
type servicehookSubscriptionDataSource struct {
	client *client.AggregatedClient
}

func (d *servicehookSubscriptionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servicehook_subscription"
}

func (d *servicehookSubscriptionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	resp.Schema = schema.Schema{
		Description: "Reads one service hooks subscription by id. The provider asks the organisation host and, when it is not found there, the release host.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Required:    true,
				Description: "The subscription ID (a UUID).",
				Validators: []validator.String{
					stringvalidator.RegexMatches(uuidRegexp, "id must be a valid UUID (e.g. 00000000-0000-0000-0000-000000000000)"),
				},
			},
			"publisher_id":       computedString("The publisher of the event."),
			"event_type":         computedString("The event type the subscription listens to."),
			"consumer_id":        computedString("The consumer that receives the event."),
			"consumer_action_id": computedString("The action of the consumer."),
			"publisher_inputs": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Every input of the publisher event type the service returns.",
			},
			"consumer_inputs": schema.MapAttribute{
				Computed:    true,
				Sensitive:   true,
				ElementType: types.StringType,
				Description: "Every non-secret input of the consumer action the service returns that has a value. The service does not return secret inputs. The service returns an input it does not class as secret in clear text even when its value is a credential (the `url` of a Slack, Teams or Zapier subscription, `httpHeaders` of a webhook), so keep such values out of the configuration of the subscription.",
			},
			"status":             computedString("The status of the subscription."),
			"resource_version":   computedString("The version of the event payload resource the consumer receives."),
			"event_description":  computedString("The service's description of the event the subscription listens to."),
			"action_description": computedString("The service's description of the action the subscription performs."),
		},
	}
}

func (d *servicehookSubscriptionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *servicehookSubscriptionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_subscription data source: provider client not configured")
		return
	}
	var id types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	subscriptionID, err := uuid.Parse(id.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid subscription id", fmt.Sprintf("parsing %q: %s", id.ValueString(), err))
		return
	}

	sub, err := getSubscription(d.client.Ctx, d.client, subscriptionID, "")
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Subscription not found", fmt.Sprintf("no service hooks subscription with id %s", subscriptionID))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading servicehook subscription %s: %s", subscriptionID, err))
		return
	}

	model := subscriptionModel{
		PublisherInputs:         types.MapNull(types.StringType),
		ConsumerInputs:          types.MapNull(types.StringType),
		SensitiveConsumerInputs: types.MapNull(types.StringType),
	}
	resp.Diagnostics.Append(flattenSubscription(ctx, sub, &model, true)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out := dataSubscriptionModel{
		ID:                model.ID,
		PublisherID:       model.PublisherID,
		EventType:         model.EventType,
		ConsumerID:        model.ConsumerID,
		ConsumerActionID:  model.ConsumerActionID,
		PublisherInputs:   model.PublisherInputs,
		ConsumerInputs:    model.ConsumerInputs,
		Status:            model.Status,
		ResourceVersion:   model.ResourceVersion,
		EventDescription:  model.EventDescription,
		ActionDescription: model.ActionDescription,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &out)...)
}

// dataSubscriptionModel is the data source's state: the resource model without
// the write-only secret inputs.
type dataSubscriptionModel struct {
	ID                types.String `tfsdk:"id"`
	PublisherID       types.String `tfsdk:"publisher_id"`
	EventType         types.String `tfsdk:"event_type"`
	ConsumerID        types.String `tfsdk:"consumer_id"`
	ConsumerActionID  types.String `tfsdk:"consumer_action_id"`
	PublisherInputs   types.Map    `tfsdk:"publisher_inputs"`
	ConsumerInputs    types.Map    `tfsdk:"consumer_inputs"`
	Status            types.String `tfsdk:"status"`
	ResourceVersion   types.String `tfsdk:"resource_version"`
	EventDescription  types.String `tfsdk:"event_description"`
	ActionDescription types.String `tfsdk:"action_description"`
}
