package feed

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Ensure interface compliance at compile time.
var (
	_ datasource.DataSource                     = &feedDataSource{}
	_ datasource.DataSourceWithConfigValidators = &feedDataSource{}
)

// feedDataSource is the terraform-plugin-framework implementation of
// data.betterado_feed.
type feedDataSource struct {
	client *client.AggregatedClient
}

// NewFeedDataSource returns a new framework data source for data.betterado_feed.
func NewFeedDataSource() datasource.DataSource {
	return &feedDataSource{}
}

// ── Model ─────────────────────────────────────────────────────────────────────

type feedDataSourceModel struct {
	ID                         types.String `tfsdk:"id"`
	Name                       types.String `tfsdk:"name"`
	FeedID                     types.String `tfsdk:"feed_id"`
	ProjectID                  types.String `tfsdk:"project_id"`
	Description                types.String `tfsdk:"description"`
	BadgesEnabled              types.Bool   `tfsdk:"badges_enabled"`
	Capabilities               types.String `tfsdk:"capabilities"`
	DefaultViewID              types.String `tfsdk:"default_view_id"`
	DeletedDate                types.String `tfsdk:"deleted_date"`
	FullyQualifiedID           types.String `tfsdk:"fully_qualified_id"`
	FullyQualifiedName         types.String `tfsdk:"fully_qualified_name"`
	HideDeletedPackageVersions types.Bool   `tfsdk:"hide_deleted_package_versions"`
	IsEnabled                  types.Bool   `tfsdk:"is_enabled"`
	IsReadOnly                 types.Bool   `tfsdk:"is_read_only"`
	PermanentDeletedDate       types.String `tfsdk:"permanent_deleted_date"`
	ProjectName                types.String `tfsdk:"project_name"`
	ProjectVisibility          types.String `tfsdk:"project_visibility"`
	ScheduledPermanentDelete   types.String `tfsdk:"scheduled_permanent_delete_date"`
	UpstreamEnabled            types.Bool   `tfsdk:"upstream_enabled"`
	UpstreamEnabledChangedDate types.String `tfsdk:"upstream_enabled_changed_date"`
	UpstreamSource             types.List   `tfsdk:"upstream_source"`
	View                       types.Object `tfsdk:"view"`
	ViewID                     types.String `tfsdk:"view_id"`
	ViewName                   types.String `tfsdk:"view_name"`
}

// ── Metadata / Schema ─────────────────────────────────────────────────────────

func (d *feedDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed"
}

func (d *feedDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing Azure DevOps Artifacts feed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the feed.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the feed. Exactly one of name or feed_id must be set. Give `<feed>@<view>` to read the feed through one of its views, which fills the view attributes.",
				Validators: []validator.String{
					stringNotWhiteSpace(),
				},
			},
			"feed_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The UUID of the feed. Exactly one of name or feed_id must be set.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the project the feed belongs to. Omit for an org-scoped feed.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The description of the feed; null when it has none.",
			},
			"badges_enabled": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the feed supports generation of package badges.",
			},
			"capabilities": schema.StringAttribute{
				Computed:    true,
				Description: "The capabilities of the feed: none, upstreamV2, underMaintenance or defaultCapabilities.",
			},
			"default_view_id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the view that is the default experience for readers of the feed.",
			},
			"deleted_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the feed was soft-deleted (RFC 3339); null while it exists.",
			},
			"fully_qualified_id": schema.StringAttribute{
				Computed:    true,
				Description: "The feed GUID, or the feed and view GUIDs when addressed through a view.",
			},
			"fully_qualified_name": schema.StringAttribute{
				Computed:    true,
				Description: "The feed name, or feed@view when addressed through a view.",
			},
			"hide_deleted_package_versions": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the feed hides deleted and unpublished package versions.",
			},
			"is_enabled": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the feed is enabled.",
			},
			"is_read_only": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether every package in the feed is immutable (always true for a view).",
			},
			"permanent_deleted_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the feed was permanently deleted (RFC 3339); null while it exists.",
			},
			"project_name":                    feedDataSourceComputedString("The name of the project the feed belongs to; null for an org-scoped feed."),
			"project_visibility":              feedDataSourceComputedString("The visibility of the project the feed belongs to; null for an org-scoped feed."),
			"scheduled_permanent_delete_date": feedDataSourceComputedString("When the feed is scheduled to be permanently deleted (RFC 3339); null while it exists."),
			"upstream_enabled": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the feed can fetch packages from its upstream sources.",
			},
			"upstream_enabled_changed_date": feedDataSourceComputedString("When `upstream_enabled` last changed (RFC 3339); null if it never did."),
			"upstream_source": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The upstream sources the feed fetches packages from; empty when it has none.",
				NestedObject: feedDataSourceUpstreamSourceNestedObject(),
			},
			"view":      feedDataSourceViewAttribute(),
			"view_id":   feedDataSourceComputedString("The ID of the view the feed was addressed through; null when read by feed name or ID alone."),
			"view_name": feedDataSourceComputedString("The name of the view the feed was addressed through; null when read by feed name or ID alone."),
		},
	}
}

// ── ConfigValidators ──────────────────────────────────────────────────────────

// ConfigValidators implements datasource.DataSourceWithConfigValidators.
// It enforces that 'name' and 'feed_id' are mutually exclusive at plan time
// using datasourcevalidator.Conflicting from terraform-plugin-framework-validators,
// replacing the SDKv2 ConflictsWith behaviour that was dropped during migration.
func (d *feedDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.Conflicting(
			path.MatchRoot("name"),
			path.MatchRoot("feed_id"),
		),
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (d *feedDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (d *feedDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state feedDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed.")
		return
	}

	// Validate: at least one of name/feed_id must be set.
	name := state.Name.ValueString()
	feedID := state.FeedID.ValueString()
	if name == "" && feedID == "" {
		resp.Diagnostics.AddError(
			"Missing required attribute",
			"At least one of 'name' or 'feed_id' must be set.",
		)
		return
	}

	// Prefer feed_id (UUID) over name when both are set, matching SDKv2 behaviour.
	identifier := feedID
	if identifier == "" {
		identifier = name
	}

	projectID := state.ProjectID.ValueString()

	getFeed, err := d.client.FeedClient.GetFeed(d.client.Ctx, feedapi.GetFeedArgs{
		FeedId:  &identifier,
		Project: nilIfEmpty(projectID),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Feed not found", fmt.Sprintf("feed %q was not found: %+v", identifier, err))
			return
		}
		resp.Diagnostics.AddError("Error reading feed", fmt.Sprintf("reading feed %q: %+v", identifier, err))
		return
	}
	if getFeed == nil || getFeed.Id == nil || getFeed.Name == nil {
		resp.Diagnostics.AddError("Feed not found", fmt.Sprintf("the service returned no feed for %q", identifier))
		return
	}

	model, diags := feedDataSourceFlatten(ctx, state, getFeed)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, model)...)
}

// feedDataSourceFlatten builds the data source model from an API feed. The
// input model is not modified; `config` supplies the project the practitioner
// asked about when the response omits it.
func feedDataSourceFlatten(ctx context.Context, config feedDataSourceModel, f *feedapi.Feed) (*feedDataSourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	m := config
	m.ID = feedUUIDValue(f.Id)
	m.FeedID = feedUUIDValue(f.Id)
	m.Name = feedStringValue(f.Name)
	if feedDataSourceViewAddressed(config.Name, f) {
		// The practitioner asked for `<feed>@<view>`; the name they gave is the
		// value Terraform expects back.
		m.Name = config.Name
	}
	m.ProjectName, m.ProjectVisibility = types.StringNull(), types.StringNull()
	if f.Project != nil {
		m.ProjectName = feedStringValue(f.Project.Name)
		m.ProjectVisibility = feedStringValue(f.Project.Visibility)
	}
	switch {
	case f.Project != nil && f.Project.Id != nil:
		m.ProjectID = types.StringValue(f.Project.Id.String())
	case config.ProjectID.IsNull() || config.ProjectID.IsUnknown() || config.ProjectID.ValueString() == "":
		// Org-scoped feed: no project; set the computed field to null.
		m.ProjectID = types.StringNull()
	}
	m.Description = feedStringValue(f.Description)
	if f.Description != nil && *f.Description == "" {
		m.Description = types.StringNull()
	}
	m.BadgesEnabled = feedBoolValue(f.BadgesEnabled)
	m.HideDeletedPackageVersions = feedBoolValue(f.HideDeletedPackageVersions)
	m.IsEnabled = feedBoolValue(f.IsEnabled)
	m.IsReadOnly = feedBoolValue(f.IsReadOnly)
	m.DefaultViewID = feedUUIDValue(f.DefaultViewId)
	m.Capabilities = types.StringNull()
	if f.Capabilities != nil {
		m.Capabilities = types.StringValue(string(*f.Capabilities))
	}
	m.DeletedDate = feedTimeValue(f.DeletedDate)
	m.PermanentDeletedDate = feedTimeValue(f.PermanentDeletedDate)
	m.FullyQualifiedID = feedStringValue(f.FullyQualifiedId)
	m.FullyQualifiedName = feedStringValue(f.FullyQualifiedName)
	m.ScheduledPermanentDelete = feedTimeValue(f.ScheduledPermanentDeleteDate)
	m.UpstreamEnabled = feedBoolValue(f.UpstreamEnabled)
	m.UpstreamEnabledChangedDate = feedTimeValue(f.UpstreamEnabledChangedDate)
	m.ViewID = feedUUIDValue(f.ViewId)
	m.ViewName = feedStringValue(f.ViewName)

	view, d := feedViewValue(ctx, f.View)
	diags.Append(d...)
	m.View = view

	sources, d := feedUpstreamSourcesValue(ctx, types.ListNull(types.ObjectType{AttrTypes: feedUpstreamSourceAttrTypes}), f.UpstreamSources)
	diags.Append(d...)
	m.UpstreamSource = sources
	return &m, diags
}

// feedDataSourceViewAddressed reports whether the configured name is the
// `<feed>@<view>` form the service resolved to this feed.
func feedDataSourceViewAddressed(name types.String, f *feedapi.Feed) bool {
	return feedKnownString(name) && strings.Contains(name.ValueString(), "@") &&
		f.FullyQualifiedName != nil && strings.EqualFold(*f.FullyQualifiedName, name.ValueString())
}
