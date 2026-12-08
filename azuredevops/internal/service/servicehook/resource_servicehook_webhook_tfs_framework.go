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
	_ resource.Resource                     = &servicehookWebhookTfsResource{}
	_ resource.ResourceWithImportState      = &servicehookWebhookTfsResource{}
	_ resource.ResourceWithConfigValidators = &servicehookWebhookTfsResource{}
)

// servicehookWebhookTfsResource is the terraform-plugin-framework implementation
// of betterado_servicehook_webhook_tfs.
type servicehookWebhookTfsResource struct {
	client *client.AggregatedClient
}

// NewServicehookWebhookTfsResource returns a new framework resource.
func NewServicehookWebhookTfsResource() resource.Resource {
	return &servicehookWebhookTfsResource{}
}

// ── Models ─────────────────────────────────────────────────────────────────────

// buildCompletedModel holds the optional build_completed event block.
type buildCompletedModel struct {
	DefinitionName types.String `tfsdk:"definition_name"`
	BuildStatus    types.String `tfsdk:"build_status"`
}

// gitPullRequestCommentedModel holds the optional git_pull_request_commented event block.
type gitPullRequestCommentedModel struct {
	RepositoryID types.String `tfsdk:"repository_id"`
	Branch       types.String `tfsdk:"branch"`
}

// gitPullRequestCreatedModel holds the optional git_pull_request_created event block.
type gitPullRequestCreatedModel struct {
	RepositoryID                 types.String `tfsdk:"repository_id"`
	PullRequestCreatedBy         types.String `tfsdk:"pull_request_created_by"`
	PullRequestReviewersContains types.String `tfsdk:"pull_request_reviewers_contains"`
	Branch                       types.String `tfsdk:"branch"`
}

// gitPullRequestMergeAttemptedModel holds the optional git_pull_request_merge_attempted event block.
type gitPullRequestMergeAttemptedModel struct {
	RepositoryID                 types.String `tfsdk:"repository_id"`
	PullRequestCreatedBy         types.String `tfsdk:"pull_request_created_by"`
	PullRequestReviewersContains types.String `tfsdk:"pull_request_reviewers_contains"`
	Branch                       types.String `tfsdk:"branch"`
	MergeResult                  types.String `tfsdk:"merge_result"`
}

// gitPullRequestUpdatedModel holds the optional git_pull_request_updated event block.
type gitPullRequestUpdatedModel struct {
	NotificationType             types.String `tfsdk:"notification_type"`
	RepositoryID                 types.String `tfsdk:"repository_id"`
	PullRequestCreatedBy         types.String `tfsdk:"pull_request_created_by"`
	PullRequestReviewersContains types.String `tfsdk:"pull_request_reviewers_contains"`
	Branch                       types.String `tfsdk:"branch"`
}

// gitPushModel holds the optional git_push event block.
type gitPushModel struct {
	Branch       types.String `tfsdk:"branch"`
	PushedBy     types.String `tfsdk:"pushed_by"`
	RepositoryID types.String `tfsdk:"repository_id"`
}

// repositoryCreatedModel holds the optional repository_created event block.
type repositoryCreatedModel struct {
	ProjectID types.String `tfsdk:"project_id"`
}

// repositoryDeletedModel holds the optional repository_deleted event block.
type repositoryDeletedModel struct {
	RepositoryID types.String `tfsdk:"repository_id"`
}

// repositoryForkedModel holds the optional repository_forked event block.
type repositoryForkedModel struct {
	RepositoryID types.String `tfsdk:"repository_id"`
}

// repositoryRenamedModel holds the optional repository_renamed event block.
type repositoryRenamedModel struct {
	RepositoryID types.String `tfsdk:"repository_id"`
}

// repositoryStatusChangedModel holds the optional repository_status_changed event block.
type repositoryStatusChangedModel struct {
	RepositoryID types.String `tfsdk:"repository_id"`
}

// serviceConnectionCreatedModel holds the optional service_connection_created event block.
type serviceConnectionCreatedModel struct {
	ProjectID types.String `tfsdk:"project_id"`
}

// serviceConnectionUpdatedModel holds the optional service_connection_updated event block.
type serviceConnectionUpdatedModel struct {
	ProjectID types.String `tfsdk:"project_id"`
}

// tfvcCheckinModel holds the optional tfvc_checkin event block.
type tfvcCheckinModel struct {
	Path types.String `tfsdk:"path"`
}

// workItemCommentedModel holds the optional work_item_commented event block.
type workItemCommentedModel struct {
	AreaPath       types.String `tfsdk:"area_path"`
	CommentPattern types.String `tfsdk:"comment_pattern"`
	WorkItemType   types.String `tfsdk:"work_item_type"`
	Tag            types.String `tfsdk:"tag"`
}

// workItemCreatedModel holds the optional work_item_created event block.
type workItemCreatedModel struct {
	AreaPath     types.String `tfsdk:"area_path"`
	WorkItemType types.String `tfsdk:"work_item_type"`
	LinksChanged types.Bool   `tfsdk:"links_changed"`
	Tag          types.String `tfsdk:"tag"`
}

// workItemDeletedModel holds the optional work_item_deleted event block.
type workItemDeletedModel struct {
	AreaPath     types.String `tfsdk:"area_path"`
	WorkItemType types.String `tfsdk:"work_item_type"`
	Tag          types.String `tfsdk:"tag"`
}

// workItemRestoredModel holds the optional work_item_restored event block.
type workItemRestoredModel struct {
	AreaPath     types.String `tfsdk:"area_path"`
	WorkItemType types.String `tfsdk:"work_item_type"`
	Tag          types.String `tfsdk:"tag"`
}

// workItemUpdatedModel holds the optional work_item_updated event block.
type workItemUpdatedModel struct {
	AreaPath      types.String `tfsdk:"area_path"`
	ChangedFields types.String `tfsdk:"changed_fields"`
	WorkItemType  types.String `tfsdk:"work_item_type"`
	LinksChanged  types.Bool   `tfsdk:"links_changed"`
	Tag           types.String `tfsdk:"tag"`
}

// servicehookWebhookTfsModel is the tfsdk model.
type servicehookWebhookTfsModel struct {
	ID                           types.String                        `tfsdk:"id"`
	ProjectID                    types.String                        `tfsdk:"project_id"`
	URL                          types.String                        `tfsdk:"url"`
	AcceptUntrustedCerts         types.Bool                          `tfsdk:"accept_untrusted_certs"`
	BasicAuthUsername            types.String                        `tfsdk:"basic_auth_username"`
	BasicAuthPassword            types.String                        `tfsdk:"basic_auth_password"`
	HttpHeaders                  types.Map                           `tfsdk:"http_headers"`
	ResourceDetailsToSend        types.String                        `tfsdk:"resource_details_to_send"`
	MessagesToSend               types.String                        `tfsdk:"messages_to_send"`
	DetailedMessagesToSend       types.String                        `tfsdk:"detailed_messages_to_send"`
	BusinessJustification        types.String                        `tfsdk:"business_justification"`
	ActionDescription            types.String                        `tfsdk:"action_description"`
	EventDescription             types.String                        `tfsdk:"event_description"`
	CreatedDate                  types.String                        `tfsdk:"created_date"`
	CreatedBy                    types.Object                        `tfsdk:"created_by"`
	Status                       types.String                        `tfsdk:"status"`
	TeamID                       types.String                        `tfsdk:"team_id"`
	SubscriberID                 types.String                        `tfsdk:"subscriber_id"`
	TfsSubscriptionID            types.String                        `tfsdk:"tfs_subscription_id"`
	ModifiedDate                 types.String                        `tfsdk:"modified_date"`
	ModifiedBy                   types.Object                        `tfsdk:"modified_by"`
	Subscriber                   types.Object                        `tfsdk:"subscriber"`
	ProbationRetries             types.Int64                         `tfsdk:"probation_retries"`
	LastProbationRetryDate       types.String                        `tfsdk:"last_probation_retry_date"`
	ResourceVersion              types.String                        `tfsdk:"resource_version"`
	BuildCompleted               []buildCompletedModel               `tfsdk:"build_completed"`
	GitPullRequestCommented      []gitPullRequestCommentedModel      `tfsdk:"git_pull_request_commented"`
	GitPullRequestCreated        []gitPullRequestCreatedModel        `tfsdk:"git_pull_request_created"`
	GitPullRequestMergeAttempted []gitPullRequestMergeAttemptedModel `tfsdk:"git_pull_request_merge_attempted"`
	GitPullRequestUpdated        []gitPullRequestUpdatedModel        `tfsdk:"git_pull_request_updated"`
	GitPush                      []gitPushModel                      `tfsdk:"git_push"`
	RepositoryCreated            []repositoryCreatedModel            `tfsdk:"repository_created"`
	RepositoryDeleted            []repositoryDeletedModel            `tfsdk:"repository_deleted"`
	RepositoryForked             []repositoryForkedModel             `tfsdk:"repository_forked"`
	RepositoryRenamed            []repositoryRenamedModel            `tfsdk:"repository_renamed"`
	RepositoryStatusChanged      []repositoryStatusChangedModel      `tfsdk:"repository_status_changed"`
	ServiceConnectionCreated     []serviceConnectionCreatedModel     `tfsdk:"service_connection_created"`
	ServiceConnectionUpdated     []serviceConnectionUpdatedModel     `tfsdk:"service_connection_updated"`
	TfvcCheckin                  []tfvcCheckinModel                  `tfsdk:"tfvc_checkin"`
	WorkItemCommented            []workItemCommentedModel            `tfsdk:"work_item_commented"`
	WorkItemCreated              []workItemCreatedModel              `tfsdk:"work_item_created"`
	WorkItemDeleted              []workItemDeletedModel              `tfsdk:"work_item_deleted"`
	WorkItemRestored             []workItemRestoredModel             `tfsdk:"work_item_restored"`
	WorkItemUpdated              []workItemUpdatedModel              `tfsdk:"work_item_updated"`
}

// ── Metadata / Schema ──────────────────────────────────────────────────────────

func (r *servicehookWebhookTfsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servicehook_webhook_tfs"
}

// ── Provider data injection ───────────────────────────────────────────────────

func (r *servicehookWebhookTfsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ── Create ────────────────────────────────────────────────────────────────────

func (r *servicehookWebhookTfsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_webhook_tfs Create: provider client not configured")
		return
	}

	var model servicehookWebhookTfsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	subscription, err := r.expandModel(ctx, model)
	if err != nil {
		resp.Diagnostics.AddError("Expand error", fmt.Sprintf("expanding servicehook webhook tfs model: %s", err))
		return
	}

	created, err := r.client.ServiceHooksClient.CreateSubscription(r.client.Ctx, servicehooks.CreateSubscriptionArgs{
		Subscription: subscription,
	})
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("creating servicehook webhook tfs subscription: %s", err))
		return
	}

	model.ID = types.StringValue(created.Id.String())
	// State is built from the write's own response: a read straight after the
	// write may still return the previous subscription.
	if err := r.flattenSubscription(ctx, created, &model); err != nil {
		resp.Diagnostics.AddError("Flatten error", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (r *servicehookWebhookTfsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_webhook_tfs Read: provider client not configured")
		return
	}

	var model servicehookWebhookTfsModel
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
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading servicehook webhook tfs subscription: %s", err))
		return
	}

	// Preserve basic_auth_password from state — the API never returns the secret.
	// After an import there is none: the attribute's default, so that the first
	// plan of an unauthenticated hook is empty.
	savedPassword := model.BasicAuthPassword
	if savedPassword.IsNull() || savedPassword.IsUnknown() {
		savedPassword = types.StringValue("")
	}

	if err := r.flattenSubscription(ctx, subscription, &model); err != nil {
		resp.Diagnostics.AddError("Flatten error", err.Error())
		return
	}
	model.BasicAuthPassword = savedPassword

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Update ────────────────────────────────────────────────────────────────────

func (r *servicehookWebhookTfsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_webhook_tfs Update: provider client not configured")
		return
	}

	var model servicehookWebhookTfsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var stateModel servicehookWebhookTfsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &stateModel)...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = stateModel.ID

	subscription, err := r.expandModel(ctx, model)
	if err != nil {
		resp.Diagnostics.AddError("Expand error", fmt.Sprintf("expanding servicehook webhook tfs model: %s", err))
		return
	}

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
		resp.Diagnostics.AddError("Update error", fmt.Sprintf("updating servicehook webhook tfs subscription: %s", err))
		return
	}

	// The replace response does not carry the subscriber identity (it follows
	// subscriber_id): take it from the subscription itself, so that the state
	// does not hold null until the next refresh. A failed read leaves it null.
	if updated != nil && updated.Subscriber == nil {
		if current, getErr := r.client.ServiceHooksClient.GetSubscription(r.client.Ctx, servicehooks.GetSubscriptionArgs{
			SubscriptionId: &parsedID,
		}); getErr != nil {
			resp.Diagnostics.AddWarning("Subscriber not read",
				fmt.Sprintf("the subscriber of servicehook webhook tfs subscription %s was not returned by the update and could not be read: %s", parsedID, getErr))
		} else if current != nil {
			copied := *updated
			copied.Subscriber = current.Subscriber
			updated = &copied
		}
	}

	// Preserve basic_auth_password — not returned by API.
	savedPassword := model.BasicAuthPassword

	// State is built from the write's own response (see Create).
	if err := r.flattenSubscription(ctx, updated, &model); err != nil {
		resp.Diagnostics.AddError("Flatten error", err.Error())
		return
	}
	model.BasicAuthPassword = savedPassword

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Delete ────────────────────────────────────────────────────────────────────

func (r *servicehookWebhookTfsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_webhook_tfs Delete: provider client not configured")
		return
	}

	var model servicehookWebhookTfsModel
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
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("deleting servicehook webhook tfs subscription: %s", err))
	}
}

// ── ImportState ───────────────────────────────────────────────────────────────

func (r *servicehookWebhookTfsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, parsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("id"), req.ID); !parsed {
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
