package servicehook

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Ensure interface compliance.
var (
	_ resource.Resource                     = &servicehookStorageQueuePipelinesResource{}
	_ resource.ResourceWithImportState      = &servicehookStorageQueuePipelinesResource{}
	_ resource.ResourceWithConfigValidators = &servicehookStorageQueuePipelinesResource{}
)

// servicehookStorageQueuePipelinesResource is the terraform-plugin-framework
// implementation of betterado_servicehook_storage_queue_pipelines.
type servicehookStorageQueuePipelinesResource struct {
	client *client.AggregatedClient
}

// NewServicehookStorageQueuePipelinesResource returns a new framework resource.
func NewServicehookStorageQueuePipelinesResource() resource.Resource {
	return &servicehookStorageQueuePipelinesResource{}
}

// ── Provider data injection ───────────────────────────────────────────────────

func (r *servicehookStorageQueuePipelinesResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	r.client = c
}

// ── Create ───────────────────────────────────────────────────────────────────

func (r *servicehookStorageQueuePipelinesResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_storage_queue_pipelines Create: provider client not configured")
		return
	}

	var model servicehookStorageQueuePipelinesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	subscription := r.expandModel(model)
	created, err := r.client.ServiceHooksClient.CreateSubscription(r.client.Ctx, servicehooks.CreateSubscriptionArgs{
		Subscription: subscription,
	})
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("creating servicehook storage queue pipelines subscription: %s", err))
		return
	}

	// The create call may ignore a requested status, so reconcile it with a replace.
	// State is built from the write's own response, never from a read that follows it.
	final := created
	var statusErr error
	if wanted := sqpWantedStatus(model); wanted != "" && !sqpHasStatus(created, wanted) && created.Id != nil {
		subscription.Id = created.Id
		final, statusErr = r.client.ServiceHooksClient.ReplaceSubscription(r.client.Ctx, servicehooks.ReplaceSubscriptionArgs{
			Subscription:   subscription,
			SubscriptionId: created.Id,
		})
		if statusErr != nil {
			final = created
		}
	}

	if final.Id == nil {
		resp.Diagnostics.AddError("Create error", "the service returned a subscription without an id")
		return
	}
	model.ID = types.StringValue(final.Id.String())
	r.flattenSubscription(final, &model)
	if statusErr != nil {
		// The subscription exists: record it (tainted by the error) so it is not orphaned.
		resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("setting the status of servicehook storage queue pipelines subscription %s: %s", model.ID.ValueString(), statusErr))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Read ─────────────────────────────────────────────────────────────────────

func (r *servicehookStorageQueuePipelinesResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_storage_queue_pipelines Read: provider client not configured")
		return
	}

	var model servicehookStorageQueuePipelinesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	subscriptionUUID, subscriptionIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("id"), model.ID.ValueString())
	if !subscriptionIDParsed {
		return
	}
	subscriptionID := &subscriptionUUID
	subscription, err := r.client.ServiceHooksClient.GetSubscription(r.client.Ctx, servicehooks.GetSubscriptionArgs{
		SubscriptionId: subscriptionID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading servicehook storage queue pipelines subscription: %s", err))
		return
	}

	// account_key stays as it is in state (null after an import): the API never returns the secret.
	r.flattenSubscription(subscription, &model)

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Update ───────────────────────────────────────────────────────────────────

func (r *servicehookStorageQueuePipelinesResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_storage_queue_pipelines Update: provider client not configured")
		return
	}

	var model servicehookStorageQueuePipelinesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var stateModel servicehookStorageQueuePipelinesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &stateModel)...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = stateModel.ID

	subscription := r.expandModel(model)
	parsedID, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Update error", fmt.Sprintf("parsing subscription ID: %s", err))
		return
	}
	subscription.Id = &parsedID

	updated, err := r.client.ServiceHooksClient.ReplaceSubscription(r.client.Ctx, servicehooks.ReplaceSubscriptionArgs{
		Subscription:   subscription,
		SubscriptionId: &parsedID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Update error", fmt.Sprintf("updating servicehook storage queue pipelines subscription: %s", err))
		return
	}

	// account_key is not returned by the API; the planned value is kept.
	r.flattenSubscription(updated, &model)

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Delete ───────────────────────────────────────────────────────────────────

func (r *servicehookStorageQueuePipelinesResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_storage_queue_pipelines Delete: provider client not configured")
		return
	}

	var model servicehookStorageQueuePipelinesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	subscriptionUUID, subscriptionIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("id"), model.ID.ValueString())
	if !subscriptionIDParsed {
		return
	}
	subscriptionID := &subscriptionUUID
	if err := r.client.ServiceHooksClient.DeleteSubscription(r.client.Ctx, servicehooks.DeleteSubscriptionArgs{
		SubscriptionId: subscriptionID,
	}); err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("deleting servicehook storage queue pipelines subscription: %s", err))
	}
}

// ── ImportState ───────────────────────────────────────────────────────────────

func (r *servicehookStorageQueuePipelinesResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, parsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("id"), req.ID); !parsed {
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
