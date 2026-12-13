package servicehook

import (
	"context"
	"crypto/sha1" //nolint:gosec // an identifier for the filters, not a security measure
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*servicehookSubscriptionsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*servicehookSubscriptionsDataSource)(nil)
)

// NewServicehookSubscriptionsDataSource returns the framework data source for
// betterado_servicehook_subscriptions.
func NewServicehookSubscriptionsDataSource() datasource.DataSource {
	return &servicehookSubscriptionsDataSource{}
}

// servicehookSubscriptionsDataSource lists service hooks subscriptions,
// filtered by publisher, event type, consumer, consumer action, status and inputs.
type servicehookSubscriptionsDataSource struct {
	client *client.AggregatedClient
}

// subscriptionsDataModel is the tfsdk model of betterado_servicehook_subscriptions.
type subscriptionsDataModel struct {
	ID               types.String            `tfsdk:"id"`
	PublisherID      types.String            `tfsdk:"publisher_id"`
	EventType        types.String            `tfsdk:"event_type"`
	ConsumerID       types.String            `tfsdk:"consumer_id"`
	ConsumerActionID types.String            `tfsdk:"consumer_action_id"`
	Status           types.String            `tfsdk:"status"`
	PublisherInputs  types.Map               `tfsdk:"publisher_inputs"`
	ConsumerInputs   types.Map               `tfsdk:"consumer_inputs"`
	Subscriptions    []dataSubscriptionModel `tfsdk:"subscriptions"`
}

func (d *servicehookSubscriptionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servicehook_subscriptions"
}

func (d *servicehookSubscriptionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	filter := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Description: description, Validators: nonEmpty}
	}
	computed := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	resp.Schema = schema.Schema{
		Description: "Lists service hooks subscriptions, including the ones created outside Terraform. " +
			"The publisher, event type, consumer and consumer action filters are applied by the service; " +
			"the status and input filters are applied to what it returns. " +
			"The organisation host and the release host each serve the subscriptions of their own publishers; the data source returns the union, ordered by id, " +
			"or only the serving host's when `publisher_id` is set.",
		Attributes: map[string]schema.Attribute{
			"id":                 computed("An identifier of the filters the data source ran with."),
			"publisher_id":       filter("Only subscriptions to this publisher, for example `tfs`."),
			"event_type":         filter("Only subscriptions to this event type, for example `git.push`."),
			"consumer_id":        filter("Only subscriptions delivered to this consumer, for example `webHooks`."),
			"consumer_action_id": filter("Only subscriptions that run this consumer action, for example `httpRequest`."),
			"status": schema.StringAttribute{
				Optional:    true,
				Description: "Only subscriptions with this status: " + strings.Join(subscriptionStatuses, ", ") + ".",
				Validators:  []validator.String{stringvalidator.OneOf(subscriptionStatuses...)},
			},
			"publisher_inputs": schema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Only subscriptions whose publisher inputs include all of these, for example `projectId`.",
				Validators:  []validator.Map{mapvalidator.KeysAre(stringvalidator.LengthAtLeast(1))},
			},
			"consumer_inputs": schema.MapAttribute{
				Optional:    true,
				Sensitive:   true,
				ElementType: types.StringType,
				Description: "Only subscriptions whose consumer inputs include all of these. The service does not return secret inputs, so they cannot be matched.",
				Validators:  []validator.Map{mapvalidator.KeysAre(stringvalidator.LengthAtLeast(1))},
			},
			"subscriptions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The subscriptions, ordered by id.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":                 computed("The subscription ID."),
					"publisher_id":       computed("The publisher of the event."),
					"event_type":         computed("The event type the subscription listens to."),
					"consumer_id":        computed("The consumer that receives the event."),
					"consumer_action_id": computed("The action of the consumer."),
					"publisher_inputs": schema.MapAttribute{
						Computed: true, ElementType: types.StringType,
						Description: "Every input of the publisher event type the service returns.",
					},
					"consumer_inputs": schema.MapAttribute{
						Computed: true, Sensitive: true, ElementType: types.StringType,
						Description: "Every non-secret input of the consumer action the service returns that has a value. The service returns an input it does not class as secret in clear text even when its value is a credential (the `url` of a Slack, Teams or Zapier subscription, `httpHeaders` of a webhook), so keep such values out of the configuration of the subscription.",
					},
					"status":             computed("The status of the subscription."),
					"resource_version":   computed("The version of the event payload resource the consumer receives."),
					"event_description":  computed("The service's description of the event the subscription listens to."),
					"action_description": computed("The service's description of the action the subscription performs."),
				}},
			},
		},
	}
}

func (d *servicehookSubscriptionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *servicehookSubscriptionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_subscriptions data source: provider client not configured")
		return
	}
	var model subscriptionsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	publisherInputs, diags := stringMapFrom(ctx, model.PublisherInputs)
	resp.Diagnostics.Append(diags...)
	consumerInputs, diags := stringMapFrom(ctx, model.ConsumerInputs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	listed, err := listAllSubscriptions(ctx, d.client, subscriptionFilter{
		publisherID:      model.PublisherID.ValueString(),
		eventType:        model.EventType.ValueString(),
		consumerID:       model.ConsumerID.ValueString(),
		consumerActionID: model.ConsumerActionID.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}

	status := model.Status.ValueString()
	out := make([]dataSubscriptionModel, 0, len(listed))
	for i := range listed {
		sub := &listed[i]
		if !subscriptionMatches(sub, status, publisherInputs, consumerInputs) {
			continue
		}
		flat := subscriptionModel{
			PublisherInputs:         types.MapNull(types.StringType),
			ConsumerInputs:          types.MapNull(types.StringType),
			SensitiveConsumerInputs: types.MapNull(types.StringType),
		}
		resp.Diagnostics.Append(flattenSubscription(ctx, sub, &flat, true)...)
		if resp.Diagnostics.HasError() {
			return
		}
		out = append(out, dataSubscriptionModel{
			ID:                flat.ID,
			PublisherID:       flat.PublisherID,
			EventType:         flat.EventType,
			ConsumerID:        flat.ConsumerID,
			ConsumerActionID:  flat.ConsumerActionID,
			PublisherInputs:   flat.PublisherInputs,
			ConsumerInputs:    flat.ConsumerInputs,
			Status:            flat.Status,
			ResourceVersion:   flat.ResourceVersion,
			EventDescription:  flat.EventDescription,
			ActionDescription: flat.ActionDescription,
		})
	}

	model.ID = types.StringValue(subscriptionsFilterID(model, publisherInputs, consumerInputs))
	model.Subscriptions = out
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// subscriptionFilter holds the filters the service applies to a listing.
type subscriptionFilter struct {
	publisherID, eventType, consumerID, consumerActionID string
}

func (f subscriptionFilter) args() servicehooks.ListSubscriptionsArgs {
	args := servicehooks.ListSubscriptionsArgs{}
	if f.publisherID != "" {
		args.PublisherId = converter.String(f.publisherID)
	}
	if f.eventType != "" {
		args.EventType = converter.String(f.eventType)
	}
	if f.consumerID != "" {
		args.ConsumerId = converter.String(f.consumerID)
	}
	if f.consumerActionID != "" {
		args.ConsumerActionId = converter.String(f.consumerActionID)
	}
	return args
}

// listAllSubscriptions lists the subscriptions the filters select. A
// subscription lives only on the host that serves its publisher: with a
// publisher set that host is asked, without one both hosts are and the results
// are merged. The result is ordered by subscription id.
func listAllSubscriptions(ctx context.Context, c *client.AggregatedClient, filter subscriptionFilter) ([]servicehooks.Subscription, error) {
	if c.ServiceHooksClient == nil {
		return nil, fmt.Errorf("provider has no service hooks client")
	}
	type host struct {
		name   string
		client servicehooks.Client
	}
	var hosts []host
	if filter.publisherID != "" {
		hooks, err := hooksClientFor(c, filter.publisherID)
		if err != nil {
			return nil, err
		}
		hosts = []host{{"serving", hooks}}
	} else {
		hosts = []host{{"organisation", c.ServiceHooksClient}}
		if c.ServiceHooksReleaseClient != nil {
			hosts = append(hosts, host{"release", c.ServiceHooksReleaseClient})
		}
	}

	seen := map[string]struct{}{}
	var out []servicehooks.Subscription
	for _, h := range hosts {
		listed, err := h.client.ListSubscriptions(ctx, filter.args())
		if err != nil {
			return nil, fmt.Errorf("listing the subscriptions of the %s host: %w", h.name, err)
		}
		if listed == nil {
			continue
		}
		for _, sub := range *listed {
			if sub.Id == nil {
				continue
			}
			key := sub.Id.String()
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, sub)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Id.String() < out[j].Id.String() })
	return out, nil
}

// subscriptionMatches applies the filters the service does not: the status and
// the inputs, which must each be present with the given value.
func subscriptionMatches(sub *servicehooks.Subscription, status string, publisherInputs, consumerInputs map[string]string) bool {
	if status != "" && (sub.Status == nil || string(*sub.Status) != status) {
		return false
	}
	return containsAll(sub.PublisherInputs, publisherInputs) && containsAll(sub.ConsumerInputs, consumerInputs)
}

func containsAll(have *map[string]string, want map[string]string) bool {
	for k, v := range want {
		if have == nil {
			return false
		}
		if got, ok := (*have)[k]; !ok || got != v {
			return false
		}
	}
	return true
}

// subscriptionsFilterID is a stable identifier for a set of filters.
func subscriptionsFilterID(model subscriptionsDataModel, publisherInputs, consumerInputs map[string]string) string {
	h := sha1.New() //nolint:gosec // see the import
	fmt.Fprintf(h, "publisher=%q;event=%q;consumer=%q;action=%q;status=%q",
		model.PublisherID.ValueString(), model.EventType.ValueString(), model.ConsumerID.ValueString(),
		model.ConsumerActionID.ValueString(), model.Status.ValueString())
	for _, inputs := range []map[string]string{publisherInputs, consumerInputs} {
		keys := make([]string, 0, len(inputs))
		for k := range inputs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		fmt.Fprint(h, "|")
		for _, k := range keys {
			fmt.Fprintf(h, ";%q=%q", k, inputs[k])
		}
	}
	return fmt.Sprintf("servicehook-subscriptions-%x", h.Sum(nil))
}
