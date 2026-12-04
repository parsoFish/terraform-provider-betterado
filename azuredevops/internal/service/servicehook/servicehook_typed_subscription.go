package servicehook

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// This file is the engine of the consumer-specific subscription resources, the
// ones that fix the consumer and the action (betterado_servicehook_bamboo_queue_build,
// betterado_servicehook_azure_service_bus_service_bus_topic_send). Such a
// resource declares its consumer inputs as typed attributes; everything else
// (the subscription itself, its status, the publisher side, create, read,
// replace, delete and import) is the same and lives here, on top of the
// helpers of the generic betterado_servicehook_subscription resource.

const (
	// typedSubscriptionInputBusinessJustification is the consumer input every
	// typed action takes for the free text on the subscription.
	typedSubscriptionInputBusinessJustification = "businessJustification"

	// typedSubscriptionServerInput is an input the service adds to the
	// publisher inputs of a tfs subscription on its own. It is never configured,
	// so it is not tracked (a configuration could not set it back).
	typedSubscriptionServerInput = "tfsSubscriptionId"

	businessJustificationMaxLength = 1024
)

// typedSubscriptionFields are the attributes every typed subscription resource
// has. A resource model embeds them by value.
type typedSubscriptionFields struct {
	ID                    types.String `tfsdk:"id"`
	PublisherID           types.String `tfsdk:"publisher_id"`
	EventType             types.String `tfsdk:"event_type"`
	PublisherInputs       types.Map    `tfsdk:"publisher_inputs"`
	BusinessJustification types.String `tfsdk:"business_justification"`
	Status                types.String `tfsdk:"status"`
	EventDescription      types.String `tfsdk:"event_description"`
	ActionDescription     types.String `tfsdk:"action_description"`
}

// typedSubscriptionModel is implemented by a pointer to each resource's model.
type typedSubscriptionModel interface {
	// fields gives access to the attributes every typed resource has.
	fields() *typedSubscriptionFields
	// consumerInputs returns the inputs of the consumer and of its action to
	// send, secrets included and business justification excluded.
	consumerInputs() map[string]string
	// resourceVersion returns the payload version to request, or "" for the
	// service's own default.
	resourceVersion() string
	// applyService copies what the service returned into the model. returned
	// is nil when the service sent no consumer inputs at all; then the model
	// keeps what it has. Secrets are never taken from the service.
	applyService(returned map[string]string, sub *servicehooks.Subscription)
}

// typedSubscriptionDef describes one typed subscription resource.
type typedSubscriptionDef struct {
	// typeSuffix is the resource type without the provider prefix.
	typeSuffix string
	// consumerID and actionID are the consumer and the action the resource fixes.
	consumerID, actionID string
	description          string
	// fixedPublisher is the publisher when the action only works with one; empty
	// when the publisher is an attribute to set.
	fixedPublisher string
	// eventTypes are the event types the action supports; nil for any.
	eventTypes []string
	// attributes are the attributes of the consumer inputs.
	attributes func() map[string]schema.Attribute
	newModel   func() typedSubscriptionModel
}

// typedSubscriptionResource implements resource.Resource for a definition.
type typedSubscriptionResource struct {
	def    typedSubscriptionDef
	client *client.AggregatedClient
}

var (
	_ resource.Resource                = &typedSubscriptionResource{}
	_ resource.ResourceWithConfigure   = &typedSubscriptionResource{}
	_ resource.ResourceWithImportState = &typedSubscriptionResource{}
)

func (r *typedSubscriptionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.def.typeSuffix
}

func (r *typedSubscriptionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := r.def.attributes()

	eventType := schema.StringAttribute{
		Required:      true,
		Description:   "The event type that triggers the action. Changing it replaces the subscription.",
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
	}
	if r.def.eventTypes != nil {
		eventType.Description = fmt.Sprintf("The event type that triggers the action: %s. Changing it replaces the subscription.",
			strings.Join(r.def.eventTypes, ", "))
		eventType.Validators = []validator.String{stringvalidator.OneOf(r.def.eventTypes...)}
	}
	attrs["event_type"] = eventType

	if r.def.fixedPublisher != "" {
		attrs["publisher_id"] = schema.StringAttribute{
			Computed:      true,
			Description:   fmt.Sprintf("The publisher of the event. Always `%s` for this action.", r.def.fixedPublisher),
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		}
	} else {
		attrs["publisher_id"] = schema.StringAttribute{
			Required: true,
			Description: "The publisher of the event, for example `tfs`, `pipelines` or `rm`. Subscriptions of the `rm`, " +
				"`azurecontainerregistry` and `dockerhub` publishers are served by the release host; the provider selects it. " +
				"Changing it replaces the subscription.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
		}
	}

	attrs["id"] = schema.StringAttribute{
		Computed:      true,
		Description:   "The subscription ID.",
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
	attrs["publisher_inputs"] = schema.MapAttribute{
		Optional:    true,
		ElementType: types.StringType,
		Description: "Inputs of the publisher event type, for example `projectId`, `repository` or `branch` of a `git.push` event. " +
			"Only the keys set here are tracked: inputs the service defaults on its own are not read back into this map.",
	}
	attrs["business_justification"] = schema.StringAttribute{
		Optional:    true,
		Description: "Free text on the subscription, for whoever manages it. At most 1024 characters.",
		Validators:  []validator.String{stringvalidator.LengthBetween(1, businessJustificationMaxLength)},
	}
	attrs["status"] = schema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Description: "The status of the subscription: " + strings.Join(subscriptionStatuses, ", ") + ". The service sets `enabled` on creation; a user can set `enabled` or `disabledByUser`.",
		Validators: []validator.String{
			stringvalidator.OneOf(subscriptionStatuses...),
		},
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
	attrs["event_description"] = schema.StringAttribute{
		Computed:    true,
		Description: "The service's description of the event the subscription listens to.",
	}
	attrs["action_description"] = schema.StringAttribute{
		Computed:    true,
		Description: "The service's description of the action the subscription performs.",
	}

	resp.Schema = schema.Schema{Description: r.def.description, Attributes: attrs}
}

func (r *typedSubscriptionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = c
}

// body builds the request from a plan or state model. Optional values that are
// null are left out so the service applies its own default.
func (r *typedSubscriptionResource) body(ctx context.Context, m typedSubscriptionModel) (*servicehooks.Subscription, diag.Diagnostics) {
	f := m.fields()
	publisherInputs, diags := stringMapFrom(ctx, f.PublisherInputs)
	if diags.HasError() {
		return nil, diags
	}
	if publisherInputs == nil {
		publisherInputs = map[string]string{}
	}

	consumerInputs := m.consumerInputs()
	if known(f.BusinessJustification) {
		consumerInputs[typedSubscriptionInputBusinessJustification] = f.BusinessJustification.ValueString()
	}

	publisher := r.def.fixedPublisher
	if publisher == "" {
		publisher = f.PublisherID.ValueString()
	}
	sub := &servicehooks.Subscription{
		PublisherId:      converter.String(publisher),
		EventType:        converter.String(f.EventType.ValueString()),
		ConsumerId:       converter.String(r.def.consumerID),
		ConsumerActionId: converter.String(r.def.actionID),
		PublisherInputs:  &publisherInputs,
		ConsumerInputs:   &consumerInputs,
	}
	if v := m.resourceVersion(); v != "" {
		sub.ResourceVersion = converter.String(v)
	}
	if known(f.Status) {
		status := servicehooks.SubscriptionStatus(f.Status.ValueString())
		sub.Status = &status
	}
	if known(f.ID) {
		id, err := uuid.Parse(f.ID.ValueString())
		if err != nil {
			diags.AddError("Invalid subscription id", fmt.Sprintf("parsing %q: %s", f.ID.ValueString(), err))
			return nil, diags
		}
		sub.Id = &id
	}
	return sub, diags
}

// apply writes an API subscription into the model, which holds the prior values
// (plan or state). importing is true when there is no prior value.
func (r *typedSubscriptionResource) apply(ctx context.Context, sub *servicehooks.Subscription, m typedSubscriptionModel, importing bool) diag.Diagnostics {
	var diags diag.Diagnostics
	if sub == nil {
		diags.AddError("Empty subscription", "the service returned no subscription")
		return diags
	}
	f := m.fields()

	if sub.Id != nil {
		f.ID = types.StringValue(sub.Id.String())
	}
	f.PublisherID = stringOrNull(sub.PublisherId, f.PublisherID)
	if r.def.fixedPublisher != "" && f.PublisherID.IsNull() {
		f.PublisherID = types.StringValue(r.def.fixedPublisher)
	}
	f.EventType = stringOrNull(sub.EventType, f.EventType)
	f.EventDescription = stringOrNull(sub.EventDescription, f.EventDescription)
	f.ActionDescription = stringOrNull(sub.ActionDescription, f.ActionDescription)
	if sub.Status != nil {
		f.Status = types.StringValue(string(*sub.Status))
	} else if f.Status.IsUnknown() {
		f.Status = types.StringNull()
	}

	var d diag.Diagnostics
	f.PublisherInputs, d = narrowInputs(ctx, withoutServerInputs(sub.PublisherInputs), f.PublisherInputs, importing)
	diags.Append(d...)

	var returned map[string]string
	if sub.ConsumerInputs != nil {
		returned = *sub.ConsumerInputs
		f.BusinessJustification = typedOptionalString(returned, typedSubscriptionInputBusinessJustification)
	} else if f.BusinessJustification.IsUnknown() {
		f.BusinessJustification = types.StringNull()
	}
	m.applyService(returned, sub)
	return diags
}

// withoutServerInputs returns the publisher inputs without the ones the service
// adds itself. The input is not changed.
func withoutServerInputs(in *map[string]string) *map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(*in))
	for k, v := range *in {
		if k != typedSubscriptionServerInput {
			out[k] = v
		}
	}
	return &out
}

// typedOptionalString reads an optional input: absent or empty is null.
func typedOptionalString(returned map[string]string, key string) types.String {
	if v := returned[key]; v != "" {
		return types.StringValue(v)
	}
	return types.StringNull()
}

func (r *typedSubscriptionResource) hooks(m typedSubscriptionModel) (servicehooks.Client, error) {
	publisher := r.def.fixedPublisher
	if publisher == "" {
		publisher = m.fields().PublisherID.ValueString()
	}
	return hooksClientFor(r.client, publisher)
}

func (r *typedSubscriptionResource) notConfigured(op string, diags *diag.Diagnostics) bool {
	if r.client != nil {
		return false
	}
	diags.AddError("Client not configured", fmt.Sprintf("%s %s: provider client not configured", r.def.typeSuffix, op))
	return true
}

// Create posts the subscription and builds state from the POST response: the
// service is eventually consistent, so a GET straight after the write is not
// trusted.
func (r *typedSubscriptionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.notConfigured("Create", &resp.Diagnostics) {
		return
	}
	m := r.def.newModel()
	resp.Diagnostics.Append(req.Plan.Get(ctx, m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, diags := r.body(ctx, m)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	hooks, err := r.hooks(m)
	if err != nil {
		resp.Diagnostics.AddError("Create error", err.Error())
		return
	}
	created, err := hooks.CreateSubscription(r.client.Ctx, servicehooks.CreateSubscriptionArgs{Subscription: body})
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("creating %s subscription: %s", r.def.typeSuffix, err))
		return
	}
	resp.Diagnostics.Append(r.apply(ctx, created, m, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *typedSubscriptionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.notConfigured("Read", &resp.Diagnostics) {
		return
	}
	m := r.def.newModel()
	resp.Diagnostics.Append(req.State.Get(ctx, m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	f := m.fields()
	id, err := uuid.Parse(f.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("parsing subscription ID %q: %s", f.ID.ValueString(), err))
		return
	}

	// Only an import leaves the event type unset: that is when every returned
	// input is kept and, for a publisher that is an attribute, both hosts may
	// have to be asked.
	importing := f.EventType.IsNull()
	publisher := r.def.fixedPublisher
	if publisher == "" {
		publisher = f.PublisherID.ValueString()
	}
	sub, err := getSubscription(r.client.Ctx, r.client, id, publisher)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading %s subscription %s: %s", r.def.typeSuffix, id, err))
		return
	}
	if importing && !r.isOurs(sub) {
		resp.Diagnostics.AddError("Wrong subscription type", fmt.Sprintf(
			"subscription %s is for consumer %q and action %q, not %q and %q: import it into the resource that matches, or into betterado_servicehook_subscription",
			id, deref(sub.ConsumerId), deref(sub.ConsumerActionId), r.def.consumerID, r.def.actionID,
		))
		return
	}

	resp.Diagnostics.Append(r.apply(ctx, sub, m, importing)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

// isOurs reports whether a subscription is for the consumer and action of this resource.
func (r *typedSubscriptionResource) isOurs(sub *servicehooks.Subscription) bool {
	return deref(sub.ConsumerId) == r.def.consumerID && deref(sub.ConsumerActionId) == r.def.actionID
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Update replaces the subscription and builds state from the PUT response.
func (r *typedSubscriptionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.notConfigured("Update", &resp.Diagnostics) {
		return
	}
	m, prior := r.def.newModel(), r.def.newModel()
	resp.Diagnostics.Append(req.Plan.Get(ctx, m)...)
	resp.Diagnostics.Append(req.State.Get(ctx, prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	m.fields().ID = prior.fields().ID

	body, diags := r.body(ctx, m)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	hooks, err := r.hooks(m)
	if err != nil {
		resp.Diagnostics.AddError("Update error", err.Error())
		return
	}
	updated, err := hooks.ReplaceSubscription(r.client.Ctx, servicehooks.ReplaceSubscriptionArgs{
		Subscription:   body,
		SubscriptionId: body.Id,
	})
	if err != nil {
		resp.Diagnostics.AddError("Update error", fmt.Sprintf("updating %s subscription %s: %s", r.def.typeSuffix, m.fields().ID.ValueString(), err))
		return
	}
	resp.Diagnostics.Append(r.apply(ctx, updated, m, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *typedSubscriptionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.notConfigured("Delete", &resp.Diagnostics) {
		return
	}
	m := r.def.newModel()
	resp.Diagnostics.Append(req.State.Get(ctx, m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(m.fields().ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("parsing subscription ID %q: %s", m.fields().ID.ValueString(), err))
		return
	}
	hooks, err := r.hooks(m)
	if err != nil {
		resp.Diagnostics.AddError("Delete error", err.Error())
		return
	}
	if err := hooks.DeleteSubscription(r.client.Ctx, servicehooks.DeleteSubscriptionArgs{SubscriptionId: &id}); err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("deleting %s subscription %s: %s", r.def.typeSuffix, id, err))
	}
}

// ImportState takes the subscription id; Read fills in the rest. The secrets
// are never returned by the service, so they are null after an import.
func (r *typedSubscriptionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := uuid.Parse(req.ID); err != nil {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("the import ID must be the subscription id (a UUID), got %q: %s", req.ID, err))
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
