package feed

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Ensure interface compliance at compile time.
var (
	_ resource.Resource                = &feedRetentionPolicyFrameworkResource{}
	_ resource.ResourceWithImportState = &feedRetentionPolicyFrameworkResource{}
)

// feedRetentionPolicyFrameworkResource is the terraform-plugin-framework
// implementation of betterado_feed_retention_policy.
type feedRetentionPolicyFrameworkResource struct {
	client         *client.AggregatedClient
	settleInterval time.Duration
	settleTimeout  time.Duration
}

// NewFeedRetentionPolicyResource returns a new framework resource for
// betterado_feed_retention_policy.
func NewFeedRetentionPolicyResource() resource.Resource {
	return &feedRetentionPolicyFrameworkResource{
		settleInterval: feedRetentionPolicySettleInterval,
		settleTimeout:  feedRetentionPolicySettleTimeout,
	}
}

// ── Model ──────────────────────────────────────────────────────────────────────

type feedRetentionPolicyModel struct {
	ID                                   types.String `tfsdk:"id"`
	FeedID                               types.String `tfsdk:"feed_id"`
	ProjectID                            types.String `tfsdk:"project_id"`
	CountLimit                           types.Int64  `tfsdk:"count_limit"`
	DaysToKeepRecentlyDownloadedPackages types.Int64  `tfsdk:"days_to_keep_recently_downloaded_packages"`
}

// ── Metadata / Schema ──────────────────────────────────────────────────────────

func (r *feedRetentionPolicyFrameworkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_retention_policy"
}

func (r *feedRetentionPolicyFrameworkResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the retention policy for an Azure DevOps Artifacts feed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The feed ID (same as feed_id), used as the resource identifier.",
				PlanModifiers: []planmodifier.String{
					useStateForUnknown(),
				},
			},
			"feed_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the feed to set the retention policy on.",
				PlanModifiers: []planmodifier.String{
					requiresReplace(),
				},
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The project ID (UUID) for a project-scoped feed. Omit for org-scoped feeds.",
				PlanModifiers: []planmodifier.String{
					requiresReplace(),
				},
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"count_limit": schema.Int64Attribute{
				Required:    true,
				Description: "The maximum number of versions per package to keep (1–5000).",
				Validators: []validator.Int64{
					int64Between(1, 5000),
				},
			},
			"days_to_keep_recently_downloaded_packages": schema.Int64Attribute{
				Required:    true,
				Description: "The number of days to keep recently downloaded packages (1–4000).",
				Validators: []validator.Int64{
					int64Between(1, 4000),
				},
			},
		},
	}
}

// ── Configure ──────────────────────────────────────────────────────────────────

func (r *feedRetentionPolicyFrameworkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ── Create ─────────────────────────────────────────────────────────────────────

func (r *feedRetentionPolicyFrameworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_retention_policy Create: provider client not configured")
		return
	}

	var model feedRetentionPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	feedID := model.FeedID.ValueString()
	projectID := model.ProjectID.ValueString()
	countLimit := int(model.CountLimit.ValueInt64())
	days := int(model.DaysToKeepRecentlyDownloadedPackages.ValueInt64())

	written, err := r.writePolicy(ctx, feedID, projectID, countLimit, days)
	if err != nil {
		resp.Diagnostics.AddError("Create error",
			fmt.Sprintf("creating feed retention policy for feed %s: %s", feedID, err))
		return
	}

	model.ID = types.StringValue(feedID)
	applyFeedRetentionPolicy(&model, written)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// writePolicy sets the retention policy and returns the policy as applied. State
// is built from the write's own response; only when the response does not carry
// both values is the read polled until it reflects what was written.
func (r *feedRetentionPolicyFrameworkResource) writePolicy(ctx context.Context, feedID, projectID string, countLimit, days int) (*feedapi.FeedRetentionPolicy, error) {
	written, err := r.client.FeedClient.SetFeedRetentionPolicies(r.client.Ctx, feedapi.SetFeedRetentionPoliciesArgs{
		Policy: &feedapi.FeedRetentionPolicy{
			CountLimit:                           converter.Int(countLimit),
			DaysToKeepRecentlyDownloadedPackages: converter.Int(days),
		},
		FeedId:  &feedID,
		Project: nilIfEmpty(projectID),
	})
	if err != nil {
		return nil, err
	}
	if feedRetentionPolicyComplete(written) {
		return written, nil
	}
	return feedRetentionPolicySettle(ctx, r.client.FeedClient, feedID, projectID, countLimit, days, r.settleInterval, r.settleTimeout)
}

// applyFeedRetentionPolicy copies the policy values onto the model.
func applyFeedRetentionPolicy(model *feedRetentionPolicyModel, policy *feedapi.FeedRetentionPolicy) {
	if policy.CountLimit != nil {
		model.CountLimit = types.Int64Value(int64(*policy.CountLimit))
	}
	if policy.DaysToKeepRecentlyDownloadedPackages != nil {
		model.DaysToKeepRecentlyDownloadedPackages = types.Int64Value(int64(*policy.DaysToKeepRecentlyDownloadedPackages))
	}
}

// ── Read ───────────────────────────────────────────────────────────────────────

func (r *feedRetentionPolicyFrameworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_retention_policy Read: provider client not configured")
		return
	}

	var model feedRetentionPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	feedID := model.ID.ValueString()
	if feedID == "" {
		feedID = model.FeedID.ValueString()
	}
	projectID := model.ProjectID.ValueString()

	policy, err := feedRetentionPolicyFetch(ctx, r.client.FeedClient, feedID, projectID)
	if err != nil && !errors.Is(err, errFeedRetentionPolicyFeedNotFound) {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	if policy == nil {
		// The feed (404) or its policy (empty answer) was deleted outside Terraform.
		resp.State.RemoveResource(ctx)
		return
	}

	model.FeedID = types.StringValue(feedID)
	if model.ID.IsNull() || model.ID.IsUnknown() || model.ID.ValueString() == "" {
		model.ID = types.StringValue(feedID)
	}
	applyFeedRetentionPolicy(&model, policy)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Update ─────────────────────────────────────────────────────────────────────

func (r *feedRetentionPolicyFrameworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_retention_policy Update: provider client not configured")
		return
	}

	var plan feedRetentionPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state feedRetentionPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	feedID := state.ID.ValueString()
	projectID := state.ProjectID.ValueString()
	countLimit := int(plan.CountLimit.ValueInt64())
	days := int(plan.DaysToKeepRecentlyDownloadedPackages.ValueInt64())

	written, err := r.writePolicy(ctx, feedID, projectID, countLimit, days)
	if err != nil {
		resp.Diagnostics.AddError("Update error",
			fmt.Sprintf("updating feed retention policy for feed %s: %s", feedID, err))
		return
	}

	plan.ID = state.ID
	plan.FeedID = state.FeedID
	plan.ProjectID = state.ProjectID
	applyFeedRetentionPolicy(&plan, written)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ── Delete ─────────────────────────────────────────────────────────────────────

func (r *feedRetentionPolicyFrameworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_retention_policy Delete: provider client not configured")
		return
	}

	var model feedRetentionPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	feedID := model.ID.ValueString()
	projectID := model.ProjectID.ValueString()

	err := r.client.FeedClient.DeleteFeedRetentionPolicies(r.client.Ctx, feedapi.DeleteFeedRetentionPoliciesArgs{
		FeedId:  &feedID,
		Project: nilIfEmpty(projectID),
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Delete error",
			fmt.Sprintf("deleting feed retention policy for feed %s: %s", feedID, err))
	}
}

// ── ImportState ────────────────────────────────────────────────────────────────

func (r *feedRetentionPolicyFrameworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Import format: "<feedId>" or "<projectId>/<feedId>"
	parts := strings.Split(req.ID, "/")
	model := feedRetentionPolicyModel{}

	for _, part := range parts {
		if _, err := uuid.Parse(part); err != nil {
			resp.Diagnostics.AddError("Invalid import ID",
				fmt.Sprintf("Unexpected ID format (%q). Expected: <feedId> or <projectId>/<feedId>, each a UUID", req.ID))
			return
		}
	}

	switch len(parts) {
	case 1:
		model.ID = types.StringValue(parts[0])
		model.FeedID = types.StringValue(parts[0])
	case 2:
		model.ProjectID = types.StringValue(parts[0])
		model.ID = types.StringValue(parts[1])
		model.FeedID = types.StringValue(parts[1])
	default:
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Unexpected ID format (%q). Expected: <feedId> or <projectId>/<feedId>", req.ID))
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
