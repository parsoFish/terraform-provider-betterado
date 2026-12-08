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

var _ datasource.DataSource = &feedsDataSource{}

// feedsDataSource implements data.betterado_feeds.
type feedsDataSource struct {
	client *client.AggregatedClient
}

// NewFeedsDataSource returns a new framework data source for data.betterado_feeds.
func NewFeedsDataSource() datasource.DataSource {
	return &feedsDataSource{}
}

type feedsDataSourceModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	FeedRole  types.String `tfsdk:"feed_role"`
	Feeds     types.List   `tfsdk:"feeds"`
}

// feedsListOrganizationID is the data source id when no project is given.
const feedsListOrganizationID = "organization"

// feedsListElemAttrTypes is the element type of the feeds list.
var feedsListElemAttrTypes = map[string]attr.Type{
	"id":                   types.StringType,
	"name":                 types.StringType,
	"description":          types.StringType,
	"project_id":           types.StringType,
	"fully_qualified_name": types.StringType,
	"default_view_id":      types.StringType,
	"upstream_enabled":     types.BoolType,
	"capabilities":         types.StringType,
}

func (d *feedsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feeds"
}

func (d *feedsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the Azure DevOps Artifacts feeds of an organisation or of one project, " +
			"optionally only those the caller holds a given role on.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project ID, or \"organization\" when no project is given.",
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID (UUID) of the project whose feeds to list. Omit to list every feed of the organisation: its own and those of its projects.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"feed_role": schema.StringAttribute{
				Optional: true,
				Description: "Only list the feeds the caller holds at least this role on: reader, collaborator, contributor or " +
					"administrator.",
				Validators: []validator.String{stringOneOf(
					string(feedapi.FeedRoleValues.Reader),
					string(feedapi.FeedRoleValues.Collaborator),
					string(feedapi.FeedRoleValues.Contributor),
					string(feedapi.FeedRoleValues.Administrator),
				)},
			},
			"feeds": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The feeds, in the order the service returned them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                   schema.StringAttribute{Computed: true, Description: "The ID of the feed."},
						"name":                 schema.StringAttribute{Computed: true, Description: "The name of the feed."},
						"description":          schema.StringAttribute{Computed: true, Description: "The description of the feed; empty when it has none."},
						"project_id":           schema.StringAttribute{Computed: true, Description: "The ID of the project the feed belongs to; empty for an organisation-scoped feed."},
						"fully_qualified_name": schema.StringAttribute{Computed: true, Description: "The name of the feed, in feed@view form when it was read through a view."},
						"default_view_id":      schema.StringAttribute{Computed: true, Description: "The ID of the view readers get by default; empty when the service reports none."},
						"upstream_enabled":     schema.BoolAttribute{Computed: true, Description: "Whether the feed fetches packages from its upstream sources. Null when the service does not report it."},
						"capabilities":         schema.StringAttribute{Computed: true, Description: "The capabilities of the feed, as the service names them; empty when it reports none."},
					},
				},
			},
		},
	}
}

func (d *feedsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *feedsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg feedsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feeds.")
		return
	}

	args := feedapi.GetFeedsArgs{Project: nilIfEmpty(cfg.ProjectID.ValueString())}
	if v := cfg.FeedRole.ValueString(); v != "" {
		role := feedapi.FeedRole(v)
		args.FeedRole = &role
	}

	feeds, err := d.client.FeedClient.GetFeeds(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("listing the feeds: %s", err))
		return
	}

	list, diags := feedsListToList(feeds)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	cfg.Feeds = list
	cfg.ID = types.StringValue(feedsListOrganizationID)
	if cfg.ProjectID.ValueString() != "" {
		cfg.ID = cfg.ProjectID
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

// feedsListToList converts the API feeds into the feeds list, in the order the
// service returned them.
func feedsListToList(feeds *[]feedapi.Feed) (types.List, diag.Diagnostics) {
	objType := types.ObjectType{AttrTypes: feedsListElemAttrTypes}
	elems := []attr.Value{}
	if feeds != nil {
		for _, f := range *feeds {
			projectID, id, defaultView := "", "", ""
			if f.Project != nil && f.Project.Id != nil {
				projectID = f.Project.Id.String()
			}
			if f.Id != nil {
				id = f.Id.String()
			}
			if f.DefaultViewId != nil {
				defaultView = f.DefaultViewId.String()
			}
			capabilities := ""
			if f.Capabilities != nil {
				capabilities = string(*f.Capabilities)
			}
			upstream := types.BoolNull()
			if f.UpstreamEnabled != nil {
				upstream = types.BoolValue(*f.UpstreamEnabled)
			}
			obj, diags := types.ObjectValue(feedsListElemAttrTypes, map[string]attr.Value{
				"id":                   types.StringValue(id),
				"name":                 types.StringValue(feedsListDeref(f.Name)),
				"description":          types.StringValue(feedsListDeref(f.Description)),
				"project_id":           types.StringValue(projectID),
				"fully_qualified_name": types.StringValue(feedsListDeref(f.FullyQualifiedName)),
				"default_view_id":      types.StringValue(defaultView),
				"upstream_enabled":     upstream,
				"capabilities":         types.StringValue(capabilities),
			})
			if diags.HasError() {
				return types.ListNull(objType), diags
			}
			elems = append(elems, obj)
		}
	}
	return types.ListValue(objType, elems)
}

func feedsListDeref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
