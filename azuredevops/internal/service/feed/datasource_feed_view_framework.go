package feed

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ datasource.DataSource                     = &feedViewDataSource{}
	_ datasource.DataSourceWithConfigValidators = &feedViewDataSource{}
)

// feedViewDataSource implements data.betterado_feed_view.
type feedViewDataSource struct {
	client *client.AggregatedClient
}

// NewFeedViewDataSource returns a new framework data source for data.betterado_feed_view.
func NewFeedViewDataSource() datasource.DataSource {
	return &feedViewDataSource{}
}

type feedViewDataSourceModel struct {
	ID         types.String `tfsdk:"id"`
	FeedID     types.String `tfsdk:"feed_id"`
	ProjectID  types.String `tfsdk:"project_id"`
	ViewID     types.String `tfsdk:"view_id"`
	Name       types.String `tfsdk:"name"`
	Visibility types.String `tfsdk:"visibility"`
	Type       types.String `tfsdk:"type"`
}

func (d *feedViewDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_view"
}

func (d *feedViewDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access a view of an Azure DevOps Artifacts feed, by id or by name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID (UUID) of the view.",
			},
			"feed_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID (UUID) of the feed the view belongs to.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID (UUID) of the project the feed belongs to. Omit for an organisation-scoped feed.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"view_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID (UUID) of the view. Exactly one of view_id or name must be set.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the view, for example Release. Exactly one of view_id or name must be set.",
				Validators:  []validator.String{stringNotWhiteSpace()},
			},
			"visibility": schema.StringAttribute{
				Computed:    true,
				Description: "Who can see the view: private, collection, organization or aadTenant.",
			},
			"type": schema.StringAttribute{
				Computed:    true,
				Description: "The type of the view: none, release or implicit.",
			},
		},
	}
}

func (d *feedViewDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("view_id"), path.MatchRoot("name")),
	}
}

func (d *feedViewDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *feedViewDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg feedViewDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_view.")
		return
	}

	identifier := cfg.ViewID.ValueString()
	if identifier == "" {
		identifier = cfg.Name.ValueString()
	}

	view, err := d.client.FeedClient.GetFeedView(ctx, feedapi.GetFeedViewArgs{
		FeedId:  converter.String(cfg.FeedID.ValueString()),
		ViewId:  &identifier,
		Project: nilIfEmpty(cfg.ProjectID.ValueString()),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Feed view not found",
				fmt.Sprintf("feed %s has no view %q", cfg.FeedID.ValueString(), identifier))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading view %q of feed %s: %s", identifier, cfg.FeedID.ValueString(), err))
		return
	}
	if view == nil || view.Id == nil {
		resp.Diagnostics.AddError("Feed view not found", fmt.Sprintf("the API returned no view %q for feed %s", identifier, cfg.FeedID.ValueString()))
		return
	}

	cfg.ID = types.StringValue(view.Id.String())
	cfg.ViewID = types.StringValue(view.Id.String())
	cfg.Name = types.StringValue(feedViewDeref(view.Name))
	cfg.Visibility = types.StringNull()
	if view.Visibility != nil {
		cfg.Visibility = types.StringValue(string(*view.Visibility))
	}
	cfg.Type = types.StringNull()
	if view.Type != nil {
		cfg.Type = types.StringValue(string(*view.Type))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

func feedViewDeref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
