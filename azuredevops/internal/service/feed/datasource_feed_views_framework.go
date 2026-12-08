package feed

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var _ datasource.DataSource = &feedViewsDataSource{}

// feedViewsDataSource implements data.betterado_feed_views.
type feedViewsDataSource struct {
	client *client.AggregatedClient
}

// NewFeedViewsDataSource returns a new framework data source for
// data.betterado_feed_views.
func NewFeedViewsDataSource() datasource.DataSource {
	return &feedViewsDataSource{}
}

type feedViewsDataSourceModel struct {
	ID        types.String `tfsdk:"id"`
	FeedID    types.String `tfsdk:"feed_id"`
	ProjectID types.String `tfsdk:"project_id"`
	Views     types.List   `tfsdk:"views"`
}

// feedViewsElemAttrTypes is the element type of the views list.
var feedViewsElemAttrTypes = map[string]attr.Type{
	"id":         types.StringType,
	"name":       types.StringType,
	"type":       types.StringType,
	"visibility": types.StringType,
}

func (d *feedViewsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_views"
}

func (d *feedViewsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list every view of an Azure DevOps Artifacts feed, including the Local, " +
			"Prerelease and Release views each feed is created with. The id of one of them is what the feed's default view takes.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The feed_id the views were listed for, as given.",
			},
			"feed_id": schema.StringAttribute{
				Required:    true,
				Description: "The name or ID of the feed.",
				Validators:  []validator.String{stringNotWhiteSpace()},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID (UUID) of the project the feed belongs to. Omit for an organisation-scoped feed.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"views": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The views of the feed, in the order the service returned them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":         schema.StringAttribute{Computed: true, Description: "The ID of the view."},
						"name":       schema.StringAttribute{Computed: true, Description: "The name of the view."},
						"type":       schema.StringAttribute{Computed: true, Description: "The type of the view: release for a view packages are promoted into, implicit for the views the service manages itself."},
						"visibility": schema.StringAttribute{Computed: true, Description: "Who can see the view: private, collection, organization or aadTenant."},
					},
				},
			},
		},
	}
}

func (d *feedViewsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *feedViewsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg feedViewsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_views.")
		return
	}

	feedID := cfg.FeedID.ValueString()
	views, err := d.client.FeedClient.GetFeedViews(ctx, feedapi.GetFeedViewsArgs{
		FeedId:  &feedID,
		Project: nilIfEmpty(cfg.ProjectID.ValueString()),
	})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("listing the views of feed %q: %s", feedID, err))
		return
	}

	list, diags := feedViewsToList(views)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	cfg.Views = list
	cfg.ID = cfg.FeedID
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

// feedViewsToList converts the API views into the views list, in the order the
// service returned them.
func feedViewsToList(views *[]feedapi.FeedView) (types.List, diag.Diagnostics) {
	objType := types.ObjectType{AttrTypes: feedViewsElemAttrTypes}
	elems := []attr.Value{}
	if views != nil {
		for _, v := range *views {
			id, kind, visibility := "", "", ""
			if v.Id != nil {
				id = v.Id.String()
			}
			if v.Type != nil {
				kind = string(*v.Type)
			}
			if v.Visibility != nil {
				visibility = string(*v.Visibility)
			}
			name := ""
			if v.Name != nil {
				name = *v.Name
			}
			obj, diags := types.ObjectValue(feedViewsElemAttrTypes, map[string]attr.Value{
				"id":         types.StringValue(id),
				"name":       types.StringValue(name),
				"type":       types.StringValue(kind),
				"visibility": types.StringValue(visibility),
			})
			if diags.HasError() {
				return types.ListNull(objType), diags
			}
			elems = append(elems, obj)
		}
	}
	return types.ListValue(objType, elems)
}
