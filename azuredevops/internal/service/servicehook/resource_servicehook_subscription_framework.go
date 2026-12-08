package servicehook

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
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
)

// Ensure interface compliance.
var (
	_ resource.Resource                   = &servicehookSubscriptionResource{}
	_ resource.ResourceWithConfigure      = &servicehookSubscriptionResource{}
	_ resource.ResourceWithImportState    = &servicehookSubscriptionResource{}
	_ resource.ResourceWithValidateConfig = &servicehookSubscriptionResource{}
)

// servicehookSubscriptionResource is betterado_servicehook_subscription: one
// service hooks subscription for any publisher, event type, consumer and
// consumer action.
type servicehookSubscriptionResource struct {
	client *client.AggregatedClient
}

// NewServicehookSubscriptionResource returns a new framework resource.
func NewServicehookSubscriptionResource() resource.Resource {
	return &servicehookSubscriptionResource{}
}

func (r *servicehookSubscriptionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servicehook_subscription"
}

func (r *servicehookSubscriptionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}

	resp.Schema = schema.Schema{
		Description: "Manages a service hooks subscription for any publisher, event type, consumer and consumer action. " +
			"The publisher, event type, consumer and action ids, and the names and values of their inputs, are those " +
			"listed by the service hooks publishers and consumers APIs (`GET _apis/hooks/publishers` and `_apis/hooks/consumers`). " +
			"Subscriptions of the `rm`, `azurecontainerregistry` and `dockerhub` publishers are served by the release host; " +
			"the provider selects it by publisher.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The subscription ID.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"publisher_id": schema.StringAttribute{
				Required:      true,
				Description:   "The publisher of the event, for example `tfs`, `pipelines`, `distributedtask`, `rm` or `github`. Changing it replaces the subscription.",
				PlanModifiers: replace,
				Validators:    nonEmpty,
			},
			"event_type": schema.StringAttribute{
				Required:      true,
				Description:   "The event type of the publisher, for example `git.push` or `agentqueue.created`. Changing it replaces the subscription.",
				PlanModifiers: replace,
				Validators:    nonEmpty,
			},
			"consumer_id": schema.StringAttribute{
				Required:      true,
				Description:   "The consumer that receives the event, for example `webHooks`, `azureStorageQueue` or `slack`. Changing it replaces the subscription.",
				PlanModifiers: replace,
				Validators:    nonEmpty,
			},
			"consumer_action_id": schema.StringAttribute{
				Required:      true,
				Description:   "The action of the consumer, for example `httpRequest` or `enqueue`. Changing it replaces the subscription.",
				PlanModifiers: replace,
				Validators:    nonEmpty,
			},
			"publisher_inputs": schema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Inputs of the publisher event type, for example `projectId` or `repository`. Only the keys set here are tracked: " +
					"inputs the service defaults on its own are not read back into this map.",
			},
			"consumer_inputs": schema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Inputs of the consumer action, for example `url` for `webHooks`. Only the keys set here are tracked. The service stores and returns an input it does not class as secret in clear text, shown in plans and state, even when its value is a credential (the `url` of a Slack, Teams or Zapier subscription, `httpHeaders` of a webhook): set such a value in `sensitive_consumer_inputs`.",
			},
			"sensitive_consumer_inputs": schema.MapAttribute{
				Optional:    true,
				Sensitive:   true,
				ElementType: types.StringType,
				Description: "Consumer action inputs that are secret, for example `accountKey` of `azureStorageQueue` or `basicAuthPassword` of `webHooks`. " +
					"The service never returns them, so they are kept from the configuration and drift in them is not detected. " +
					"A key must not also appear in `consumer_inputs`.",
			},
			"status": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The status of the subscription: " + strings.Join(subscriptionStatuses, ", ") + ". The service sets `enabled` on creation; a user can set `enabled` or `disabledByUser`.",
				Validators: []validator.String{
					stringvalidator.OneOf(subscriptionStatuses...),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"resource_version": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The version of the event payload resource the consumer receives. The service picks the event type's version when unset.",
				Validators:    nonEmpty,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"event_description": schema.StringAttribute{
				Computed:    true,
				Description: "The service's description of the event the subscription listens to.",
			},
			"action_description": schema.StringAttribute{
				Computed:    true,
				Description: "The service's description of the action the subscription performs.",
			},
		},
	}
}

// ValidateConfig rejects a key set in both consumer_inputs and
// sensitive_consumer_inputs: the two are merged into one request.
func (r *servicehookSubscriptionResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var plain, sensitive types.Map
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("consumer_inputs"), &plain)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("sensitive_consumer_inputs"), &sensitive)...)
	if resp.Diagnostics.HasError() || plain.IsNull() || plain.IsUnknown() || sensitive.IsNull() || sensitive.IsUnknown() {
		return
	}

	var overlap []string
	for key := range sensitive.Elements() {
		if _, ok := plain.Elements()[key]; ok {
			overlap = append(overlap, key)
		}
	}
	if len(overlap) > 0 {
		sort.Strings(overlap)
		resp.Diagnostics.AddAttributeError(path.Root("sensitive_consumer_inputs"), "Input set twice",
			fmt.Sprintf("consumer input(s) %s appear in both consumer_inputs and sensitive_consumer_inputs; set each input in one of them", strings.Join(overlap, ", ")))
	}
}

func (r *servicehookSubscriptionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// Create posts the subscription and builds state from the POST response: the
// service is eventually consistent, so a GET straight after the write is not
// trusted.
func (r *servicehookSubscriptionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_subscription Create: provider client not configured")
		return
	}
	var model subscriptionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body, diags := expandSubscription(ctx, model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	hooks, err := hooksClientFor(r.client, model.PublisherID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Create error", err.Error())
		return
	}
	created, err := hooks.CreateSubscription(r.client.Ctx, servicehooks.CreateSubscriptionArgs{Subscription: body})
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("creating servicehook subscription: %s", err))
		return
	}

	resp.Diagnostics.Append(flattenSubscription(ctx, created, &model, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *servicehookSubscriptionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_subscription Read: provider client not configured")
		return
	}
	var model subscriptionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("parsing subscription ID %q: %s", model.ID.ValueString(), err))
		return
	}

	// Only an import leaves the publisher unset: that is when every returned
	// input is kept and both hosts may have to be asked.
	importing := model.PublisherID.IsNull()
	sub, err := getSubscription(r.client.Ctx, r.client, id, model.PublisherID.ValueString())
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading servicehook subscription %s: %s", id, err))
		return
	}

	resp.Diagnostics.Append(flattenSubscription(ctx, sub, &model, importing)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// Update replaces the subscription and builds state from the PUT response.
func (r *servicehookSubscriptionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_subscription Update: provider client not configured")
		return
	}
	var model, prior subscriptionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = prior.ID

	body, diags := expandSubscription(ctx, model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	hooks, err := hooksClientFor(r.client, model.PublisherID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Update error", err.Error())
		return
	}
	updated, err := hooks.ReplaceSubscription(r.client.Ctx, servicehooks.ReplaceSubscriptionArgs{
		Subscription:   body,
		SubscriptionId: body.Id,
	})
	if err != nil {
		resp.Diagnostics.AddError("Update error", fmt.Sprintf("updating servicehook subscription %s: %s", model.ID.ValueString(), err))
		return
	}

	resp.Diagnostics.Append(flattenSubscription(ctx, updated, &model, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *servicehookSubscriptionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_subscription Delete: provider client not configured")
		return
	}
	var model subscriptionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("parsing subscription ID %q: %s", model.ID.ValueString(), err))
		return
	}
	hooks, err := hooksClientFor(r.client, model.PublisherID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Delete error", err.Error())
		return
	}
	if err := hooks.DeleteSubscription(r.client.Ctx, servicehooks.DeleteSubscriptionArgs{SubscriptionId: &id}); err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("deleting servicehook subscription %s: %s", id, err))
	}
}

// ImportState takes the subscription id; Read fills in the rest.
func (r *servicehookSubscriptionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := uuid.Parse(req.ID); err != nil {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("the import ID must be the subscription id (a UUID), got %q: %s", req.ID, err))
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
