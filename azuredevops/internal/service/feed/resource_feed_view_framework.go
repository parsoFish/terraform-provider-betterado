package feed

import (
	"context"
	"fmt"
	"strings"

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

var (
	_ resource.Resource                = &feedViewResource{}
	_ resource.ResourceWithImportState = &feedViewResource{}
)

// feedViewVisibilities are the visibility values the packaging service accepts
// for a view.
var feedViewVisibilities = []string{
	string(feedapi.FeedVisibilityValues.Private),
	string(feedapi.FeedVisibilityValues.Collection),
	string(feedapi.FeedVisibilityValues.Organization),
	string(feedapi.FeedVisibilityValues.AadTenant),
}

// feedViewResource implements betterado_feed_view.
type feedViewResource struct {
	client *client.AggregatedClient
}

// NewFeedViewResource returns a new framework resource for betterado_feed_view.
func NewFeedViewResource() resource.Resource {
	return &feedViewResource{}
}

type feedViewModel struct {
	ID         types.String `tfsdk:"id"`
	FeedID     types.String `tfsdk:"feed_id"`
	ProjectID  types.String `tfsdk:"project_id"`
	Name       types.String `tfsdk:"name"`
	Visibility types.String `tfsdk:"visibility"`
	Type       types.String `tfsdk:"type"`
}

func (r *feedViewResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_view"
}

func (r *feedViewResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a view on an Azure DevOps Artifacts feed. A view is a filtered window onto a feed, " +
			"typically a promotion target such as Prerelease or Release.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID (UUID) of the view.",
				PlanModifiers: []planmodifier.String{useStateForUnknown()},
			},
			"feed_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID (UUID) of the feed the view belongs to. Changing it recreates the view.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{validate.UUIDStringCanonical()},
			},
			"project_id": schema.StringAttribute{
				Optional:      true,
				Description:   "The ID (UUID) of the project the feed belongs to. Omit for an organisation-scoped feed. Changing it recreates the view.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{validate.UUIDStringCanonical()},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the view.",
				Validators:  []validator.String{stringNotWhiteSpace()},
			},
			"visibility": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Who can see the view: private, collection, organization or aadTenant. The service picks a default when omitted.",
				PlanModifiers: []planmodifier.String{useStateForUnknown()},
				Validators:    []validator.String{stringOneOf(feedViewVisibilities...)},
			},
			"type": schema.StringAttribute{
				Computed: true,
				Description: "The type of the view. The service accepts only release for a view created through the API, " +
					"which is what the provider sends.",
				PlanModifiers: []planmodifier.String{useStateForUnknown()},
			},
		},
	}
}

func (r *feedViewResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = c
}

// feedViewToModel returns the model the API object describes, keeping the
// planned or prior feed and project of the model it is built from.
func feedViewToModel(base feedViewModel, view *feedapi.FeedView) feedViewModel {
	out := base
	if view.Id != nil {
		out.ID = types.StringValue(view.Id.String())
	}
	if view.Name != nil {
		out.Name = types.StringValue(*view.Name)
	}
	if view.Visibility != nil {
		out.Visibility = types.StringValue(string(*view.Visibility))
	} else if out.Visibility.IsUnknown() {
		out.Visibility = types.StringNull()
	}
	if view.Type != nil {
		out.Type = types.StringValue(string(*view.Type))
	} else if out.Type.IsUnknown() {
		out.Type = types.StringNull()
	}
	return out
}

func feedViewFromPlan(plan feedViewModel) *feedapi.FeedView {
	view := &feedapi.FeedView{Name: converter.String(plan.Name.ValueString())}
	// The service rejects every type but release for a view created through the API.
	release := feedapi.FeedViewTypeValues.Release
	view.Type = &release
	if !plan.Visibility.IsNull() && !plan.Visibility.IsUnknown() {
		v := feedapi.FeedVisibility(plan.Visibility.ValueString())
		view.Visibility = &v
	}
	return view
}

func (r *feedViewResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_view Create: provider client not configured")
		return
	}
	var plan feedViewModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	feedID := plan.FeedID.ValueString()
	created, err := r.client.FeedClient.CreateFeedView(ctx, feedapi.CreateFeedViewArgs{
		View:    feedViewFromPlan(plan),
		FeedId:  &feedID,
		Project: nilIfEmpty(plan.ProjectID.ValueString()),
	})
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("creating view %q on feed %s: %s", plan.Name.ValueString(), feedID, err))
		return
	}
	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("the API returned no view id for %q on feed %s", plan.Name.ValueString(), feedID))
		return
	}

	// State is built from the write's own response.
	resp.Diagnostics.Append(resp.State.Set(ctx, feedViewToModel(plan, created))...)
}

func (r *feedViewResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_view Read: provider client not configured")
		return
	}
	var state feedViewModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	view, err := r.client.FeedClient.GetFeedView(ctx, feedapi.GetFeedViewArgs{
		FeedId:  converter.String(state.FeedID.ValueString()),
		ViewId:  converter.String(state.ID.ValueString()),
		Project: nilIfEmpty(state.ProjectID.ValueString()),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading view %s of feed %s: %s", state.ID.ValueString(), state.FeedID.ValueString(), err))
		return
	}
	if view == nil || view.Id == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, feedViewToModel(state, view))...)
}

func (r *feedViewResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_view Update: provider client not configured")
		return
	}
	var plan, state feedViewModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	updated, err := r.client.FeedClient.UpdateFeedView(ctx, feedapi.UpdateFeedViewArgs{
		View:    feedViewFromPlan(plan),
		FeedId:  converter.String(state.FeedID.ValueString()),
		ViewId:  converter.String(state.ID.ValueString()),
		Project: nilIfEmpty(state.ProjectID.ValueString()),
	})
	if err != nil {
		resp.Diagnostics.AddError("Update error", fmt.Sprintf("updating view %s of feed %s: %s", state.ID.ValueString(), state.FeedID.ValueString(), err))
		return
	}
	if updated == nil || updated.Id == nil {
		resp.Diagnostics.AddError("Update error", fmt.Sprintf("the API returned no view for %s of feed %s", state.ID.ValueString(), state.FeedID.ValueString()))
		return
	}

	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, feedViewToModel(plan, updated))...)
}

func (r *feedViewResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_view Delete: provider client not configured")
		return
	}
	var state feedViewModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.FeedClient.DeleteFeedView(ctx, feedapi.DeleteFeedViewArgs{
		FeedId:  converter.String(state.FeedID.ValueString()),
		ViewId:  converter.String(state.ID.ValueString()),
		Project: nilIfEmpty(state.ProjectID.ValueString()),
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("deleting view %s of feed %s: %s", state.ID.ValueString(), state.FeedID.ValueString(), err))
	}
}

// ImportState accepts "<feedId>/<viewId>" or "<projectId>/<feedId>/<viewId>".
func (r *feedViewResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	model := feedViewModel{
		ProjectID:  types.StringNull(),
		Name:       types.StringNull(),
		Visibility: types.StringNull(),
		Type:       types.StringNull(),
	}
	switch len(parts) {
	case 2:
		model.FeedID, model.ID = types.StringValue(parts[0]), types.StringValue(parts[1])
	case 3:
		model.ProjectID, model.FeedID, model.ID = types.StringValue(parts[0]), types.StringValue(parts[1]), types.StringValue(parts[2])
	default:
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Unexpected ID %q. Expected <feedId>/<viewId> or <projectId>/<feedId>/<viewId>", req.ID))
		return
	}
	for _, p := range parts {
		if strings.TrimSpace(p) == "" {
			resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Import ID %q has an empty part", req.ID))
			return
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
