package feed

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Ensure interface compliance at compile time.
var (
	_ resource.Resource                = &feedFrameworkResource{}
	_ resource.ResourceWithImportState = &feedFrameworkResource{}
)

// feedFrameworkResource is the terraform-plugin-framework implementation of
// betterado_feed.
type feedFrameworkResource struct {
	client *client.AggregatedClient
}

// NewFeedResource returns a new framework resource for betterado_feed.
func NewFeedResource() resource.Resource {
	return &feedFrameworkResource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *feedFrameworkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed"
}

// ── Provider data injection ───────────────────────────────────────────────────

func (r *feedFrameworkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *feedFrameworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed Create: provider client not configured")
		return
	}

	var plan feedModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	projectID := plan.ProjectID.ValueString()

	// Restore path: if restore=true and a soft-deleted feed exists, restore it,
	// then bring it to the planned settings.
	if len(plan.Features) > 0 && plan.Features[0].Restore.ValueBool() && r.isFeedRestorable(name, projectID) {
		if err := r.restoreFeed(name, projectID); err != nil {
			resp.Diagnostics.AddError("Restore error", fmt.Sprintf("restoring feed %s: %s", name, err))
			return
		}
		restored, err := r.waitFeedRestored(ctx, name, projectID)
		if err != nil {
			resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading feed after restore %s: %s", name, err))
			return
		}
		current, d := feedFlatten(ctx, plan, restored)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		final, d := r.applyUpdate(ctx, plan, current)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		resp.Diagnostics.Append(resp.State.Set(ctx, &final)...)
		return
	}

	body, d := feedCreateBody(ctx, plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	created, err := r.client.FeedClient.CreateFeed(r.client.Ctx, feedapi.CreateFeedArgs{
		Feed:    body,
		Project: nilIfEmpty(projectID),
	})
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("creating feed %s: %s", name, err))
		return
	}
	if created == nil || created.Id == nil || created.Name == nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("creating feed %s: the service returned no feed", name))
		return
	}

	// State is built from the write's own response, never from a read issued
	// straight after it: the service is eventually consistent.
	current, d := feedFlatten(ctx, plan, created)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The create body cannot carry every writable field (allow_upstream_name_conflict,
	// default_view_id) nor disable the feed; send those as an update.
	desired := plan
	desired.Name = current.Name
	final, d := r.applyFollowUp(ctx, desired, current)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		// The feed exists but is not at the planned settings: persist what was
		// created so the next apply updates it instead of failing on the name.
		resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &final)...)
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (r *feedFrameworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed Read: provider client not configured")
		return
	}

	var model feedModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	feedID := model.ID.ValueString()
	projectID := model.ProjectID.ValueString()

	feedDetail, err := r.client.FeedClient.GetFeed(r.client.Ctx, feedapi.GetFeedArgs{
		FeedId:  &feedID,
		Project: nilIfEmpty(projectID),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading feed %s: %s", feedID, err))
		return
	}
	// ADO soft-deletes feeds: GetFeed still returns them after DeleteFeed is
	// called, but with DeletedDate set. Treat a soft-deleted feed the same as
	// 404 — remove it from state so Terraform will recreate it.
	if feedDetail == nil || feedDetail.DeletedDate != nil {
		resp.State.RemoveResource(ctx)
		return
	}

	flat, d := feedFlatten(ctx, model, feedDetail)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &flat)...)
}

// ── Update ────────────────────────────────────────────────────────────────────

func (r *feedFrameworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed Update: provider client not configured")
		return
	}

	// project_id is ForceNew; everything else, name included, updates in place.
	var plan, state feedModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	final, d := r.applyUpdate(ctx, plan, state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &final)...)
}

// ── Delete ────────────────────────────────────────────────────────────────────

func (r *feedFrameworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed Delete: provider client not configured")
		return
	}

	var model feedModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Address the feed by ID: a name can be stale right after a rename.
	name := model.ID.ValueString()
	projectID := model.ProjectID.ValueString()

	if err := r.client.FeedClient.DeleteFeed(r.client.Ctx, feedapi.DeleteFeedArgs{
		FeedId:  &name,
		Project: nilIfEmpty(projectID),
	}); err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("deleting feed %s: %s", name, err))
		return
	}

	if len(model.Features) > 0 && model.Features[0].PermanentDelete.ValueBool() {
		if err := r.client.FeedClient.PermanentDeleteFeed(r.client.Ctx, feedapi.PermanentDeleteFeedArgs{
			FeedId:  &name,
			Project: nilIfEmpty(projectID),
		}); err != nil {
			resp.Diagnostics.AddError("Permanent delete error", fmt.Sprintf("permanently deleting feed %s: %s", name, err))
		}
	}
}

// ── ImportState ───────────────────────────────────────────────────────────────

func (r *feedFrameworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Import format: "<feedId>" (org-scoped) or "<projectId>/<feedId>" (project-scoped).
	model := feedNullModel()
	feedID := req.ID
	if projectID, id, found := strings.Cut(req.ID, "/"); found {
		if projectID == "" || id == "" {
			resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("expected <feedId> or <projectId>/<feedId>, got %q", req.ID))
			return
		}
		model.ProjectID = types.StringValue(projectID)
		feedID = id
	}
	// Read refreshes every other attribute from the service.
	model.ID = types.StringValue(feedID)
	model.Name = types.StringValue(feedID)

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func (r *feedFrameworkResource) isFeedRestorable(name, projectID string) bool {
	change, err := r.client.FeedClient.GetFeedChange(r.client.Ctx, feedapi.GetFeedChangeArgs{
		FeedId:  &name,
		Project: nilIfEmpty(projectID),
	})
	return err == nil && change != nil && change.ChangeType != nil &&
		*change.ChangeType == feedapi.ChangeTypeValues.Delete
}

func (r *feedFrameworkResource) restoreFeed(name, projectID string) error {
	return r.client.FeedClient.RestoreDeletedFeed(r.client.Ctx, feedapi.RestoreDeletedFeedArgs{
		FeedId:  &name,
		Project: nilIfEmpty(projectID),
		PatchJson: &[]webapi.JsonPatchOperation{{
			From:  nil,
			Path:  converter.String("/isDeleted"),
			Op:    &webapi.OperationValues.Replace,
			Value: false,
		}},
	})
}

// nilIfEmpty returns nil if s is empty string, otherwise &s.
// Used to distinguish org-scoped API calls (no project parameter) from
// project-scoped ones (non-empty project ID).
func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
