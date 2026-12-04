package servicehook

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// releaseHostPublishers are the publishers whose event types the service lists
// only on the release (vsrm) host. A subscription for one of them is created,
// read, replaced and deleted through the service hooks client bound to that
// host; every other publisher uses the organisation host.
var releaseHostPublishers = map[string]struct{}{
	"rm":                     {},
	"azurecontainerregistry": {},
	"dockerhub":              {},
}

// subscriptionStatuses are the values of servicehooks.SubscriptionStatus.
var subscriptionStatuses = []string{
	string(servicehooks.SubscriptionStatusValues.Enabled),
	string(servicehooks.SubscriptionStatusValues.OnProbation),
	string(servicehooks.SubscriptionStatusValues.DisabledByUser),
	string(servicehooks.SubscriptionStatusValues.DisabledBySystem),
	string(servicehooks.SubscriptionStatusValues.DisabledByInactiveIdentity),
}

// subscriptionModel is the tfsdk model shared by betterado_servicehook_subscription
// and its data source (the data source leaves SensitiveConsumerInputs unused).
type subscriptionModel struct {
	ID                      types.String `tfsdk:"id"`
	PublisherID             types.String `tfsdk:"publisher_id"`
	EventType               types.String `tfsdk:"event_type"`
	ConsumerID              types.String `tfsdk:"consumer_id"`
	ConsumerActionID        types.String `tfsdk:"consumer_action_id"`
	PublisherInputs         types.Map    `tfsdk:"publisher_inputs"`
	ConsumerInputs          types.Map    `tfsdk:"consumer_inputs"`
	SensitiveConsumerInputs types.Map    `tfsdk:"sensitive_consumer_inputs"`
	Status                  types.String `tfsdk:"status"`
	ResourceVersion         types.String `tfsdk:"resource_version"`
	EventDescription        types.String `tfsdk:"event_description"`
	ActionDescription       types.String `tfsdk:"action_description"`
}

// usesReleaseHost reports whether the publisher is served only by the vsrm host.
func usesReleaseHost(publisherID string) bool {
	_, ok := releaseHostPublishers[publisherID]
	return ok
}

// hooksClientFor picks the service hooks client for a publisher. An empty
// publisher (an import, where only the id is known) selects the organisation
// host.
func hooksClientFor(c *client.AggregatedClient, publisherID string) (servicehooks.Client, error) {
	if usesReleaseHost(publisherID) {
		if c.ServiceHooksReleaseClient == nil {
			return nil, fmt.Errorf("publisher %q is served by the release host but the provider has no service hooks client for it", publisherID)
		}
		return c.ServiceHooksReleaseClient, nil
	}
	if c.ServiceHooksClient == nil {
		return nil, fmt.Errorf("provider has no service hooks client")
	}
	return c.ServiceHooksClient, nil
}

// getSubscription reads a subscription by id. With a known publisher it asks
// only the host that serves it. With none (an import, or the data source) it
// asks the organisation host and, on a 404, the release host: a subscription
// lives only where its publisher does.
func getSubscription(ctx context.Context, c *client.AggregatedClient, id uuid.UUID, publisherID string) (*servicehooks.Subscription, error) {
	args := servicehooks.GetSubscriptionArgs{SubscriptionId: &id}
	if publisherID != "" {
		hooks, err := hooksClientFor(c, publisherID)
		if err != nil {
			return nil, err
		}
		return hooks.GetSubscription(ctx, args)
	}

	sub, err := c.ServiceHooksClient.GetSubscription(ctx, args)
	if err == nil || !utils.ResponseWasNotFound(err) || c.ServiceHooksReleaseClient == nil {
		return sub, err
	}
	releaseSub, releaseErr := c.ServiceHooksReleaseClient.GetSubscription(ctx, args)
	if releaseErr != nil {
		if utils.ResponseWasNotFound(releaseErr) {
			return nil, err // gone on both hosts: report the organisation host's 404
		}
		return nil, releaseErr
	}
	return releaseSub, nil
}

// stringMapFrom converts a framework map to a Go map. Null and unknown give nil.
func stringMapFrom(ctx context.Context, m types.Map) (map[string]string, diag.Diagnostics) {
	if m.IsNull() || m.IsUnknown() {
		return nil, nil
	}
	out := make(map[string]string, len(m.Elements()))
	diags := m.ElementsAs(ctx, &out, false)
	return out, diags
}

// expandSubscription builds the request body from a plan or state model.
// Optional attributes that are null or unknown are omitted so the service
// applies its own default.
func expandSubscription(ctx context.Context, model subscriptionModel) (*servicehooks.Subscription, diag.Diagnostics) {
	var diags diag.Diagnostics

	publisherInputs, d := stringMapFrom(ctx, model.PublisherInputs)
	diags.Append(d...)
	consumerInputs, d := stringMapFrom(ctx, model.ConsumerInputs)
	diags.Append(d...)
	sensitiveInputs, d := stringMapFrom(ctx, model.SensitiveConsumerInputs)
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags
	}

	mergedConsumer := make(map[string]string, len(consumerInputs)+len(sensitiveInputs))
	for k, v := range consumerInputs {
		mergedConsumer[k] = v
	}
	for k, v := range sensitiveInputs {
		mergedConsumer[k] = v
	}
	if publisherInputs == nil {
		publisherInputs = map[string]string{}
	}

	sub := &servicehooks.Subscription{
		PublisherId:      converter.String(model.PublisherID.ValueString()),
		EventType:        converter.String(model.EventType.ValueString()),
		ConsumerId:       converter.String(model.ConsumerID.ValueString()),
		ConsumerActionId: converter.String(model.ConsumerActionID.ValueString()),
		PublisherInputs:  &publisherInputs,
		ConsumerInputs:   &mergedConsumer,
	}
	if known(model.Status) {
		status := servicehooks.SubscriptionStatus(model.Status.ValueString())
		sub.Status = &status
	}
	if known(model.ResourceVersion) {
		sub.ResourceVersion = converter.String(model.ResourceVersion.ValueString())
	}
	if known(model.ID) {
		id, err := uuid.Parse(model.ID.ValueString())
		if err != nil {
			diags.AddError("Invalid subscription id", fmt.Sprintf("parsing %q: %s", model.ID.ValueString(), err))
			return nil, diags
		}
		sub.Id = &id
	}
	return sub, diags
}

// flattenSubscription writes an API subscription into the model. The model
// holds the prior values (plan, or state): the input maps are narrowed to the
// keys it already carries, because the service adds defaults of its own to the
// inputs and an Optional map must not grow keys the configuration never had.
// When importing, there is no prior value, so every returned input is kept.
// Secret inputs are never returned by the service and are left as they are.
func flattenSubscription(ctx context.Context, sub *servicehooks.Subscription, model *subscriptionModel, importing bool) diag.Diagnostics {
	var diags diag.Diagnostics
	if sub == nil {
		diags.AddError("Empty subscription", "the service returned no subscription")
		return diags
	}

	if sub.Id != nil {
		model.ID = types.StringValue(sub.Id.String())
	}
	model.PublisherID = stringOrNull(sub.PublisherId, model.PublisherID)
	model.EventType = stringOrNull(sub.EventType, model.EventType)
	model.ConsumerID = stringOrNull(sub.ConsumerId, model.ConsumerID)
	model.ConsumerActionID = stringOrNull(sub.ConsumerActionId, model.ConsumerActionID)
	model.ResourceVersion = stringOrNull(sub.ResourceVersion, model.ResourceVersion)
	model.EventDescription = stringOrNull(sub.EventDescription, model.EventDescription)
	model.ActionDescription = stringOrNull(sub.ActionDescription, model.ActionDescription)
	if sub.Status != nil {
		model.Status = types.StringValue(string(*sub.Status))
	} else if model.Status.IsUnknown() {
		model.Status = types.StringNull()
	}

	var d diag.Diagnostics
	model.PublisherInputs, d = narrowInputs(ctx, sub.PublisherInputs, model.PublisherInputs, importing)
	diags.Append(d...)
	model.ConsumerInputs, d = narrowInputs(ctx, sub.ConsumerInputs, model.ConsumerInputs, importing)
	diags.Append(d...)
	if model.SensitiveConsumerInputs.IsUnknown() {
		model.SensitiveConsumerInputs = types.MapNull(types.StringType)
	}
	return diags
}

// narrowInputs builds the state value of an input map from what the service
// returned. A prior map that is set keeps exactly its own keys (so a value
// changed outside Terraform shows as drift and a default added by the service
// does not). Without a prior map the result is null, except when importing,
// where every returned input with a value is kept.
func narrowInputs(ctx context.Context, returned *map[string]string, prior types.Map, importing bool) (types.Map, diag.Diagnostics) {
	var got map[string]string
	if returned != nil {
		got = *returned
	}

	out := map[string]string{}
	switch {
	case !prior.IsNull() && !prior.IsUnknown():
		for key := range prior.Elements() {
			if v, ok := got[key]; ok {
				out[key] = v
			}
		}
	case importing:
		for k, v := range got {
			if v != "" {
				out[k] = v
			}
		}
	default:
		return types.MapNull(types.StringType), nil
	}
	if len(out) == 0 && (prior.IsNull() || prior.IsUnknown()) {
		return types.MapNull(types.StringType), nil
	}
	return types.MapValueFrom(ctx, types.StringType, out)
}

// stringOrNull returns the API string, falling back to the prior value when the
// API returned none; a fallback that is still unknown becomes null.
func stringOrNull(api *string, prior types.String) types.String {
	if api != nil {
		return types.StringValue(*api)
	}
	if prior.IsUnknown() {
		return types.StringNull()
	}
	return prior
}

func known(v types.String) bool {
	return !v.IsNull() && !v.IsUnknown()
}
