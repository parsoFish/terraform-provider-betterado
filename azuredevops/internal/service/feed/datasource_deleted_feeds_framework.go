package feed

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var _ datasource.DataSource = &deletedFeedsDataSource{}

// deletedFeedsDataSource implements data.betterado_deleted_feeds.
type deletedFeedsDataSource struct {
	client *client.AggregatedClient
}

// NewDeletedFeedsDataSource returns a new framework data source for
// data.betterado_deleted_feeds.
func NewDeletedFeedsDataSource() datasource.DataSource {
	return &deletedFeedsDataSource{}
}

type deletedFeedsDataSourceModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Feeds     types.List   `tfsdk:"feeds"`
}

// deletedFeedAttrTypes is the element type of the feeds list.
var deletedFeedAttrTypes = map[string]attr.Type{
	"id":                              types.StringType,
	"name":                            types.StringType,
	"description":                     types.StringType,
	"project_id":                      types.StringType,
	"deleted_date":                    types.StringType,
	"scheduled_permanent_delete_date": types.StringType,
}

func (d *deletedFeedsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_deleted_feeds"
}

func (d *deletedFeedsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the soft-deleted Azure DevOps Artifacts feeds in the recycle bin: " +
			"the feeds that betterado_feed can restore or permanently delete.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project ID, or \"organization\" when no project is given.",
			},
			"project_id": schema.StringAttribute{
				Optional: true,
				Description: "The ID (UUID) of the project whose recycle bin to list. Omit to list the organisation's recycle bin, " +
					"which includes the soft-deleted feeds of every project.",
				Validators: []validator.String{validate.UUIDStringCanonical()},
			},
			"feeds": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The soft-deleted feeds.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":          schema.StringAttribute{Computed: true, Description: "The ID of the deleted feed."},
						"name":        schema.StringAttribute{Computed: true, Description: "The name the feed had when it was deleted."},
						"description": schema.StringAttribute{Computed: true, Description: "The description of the feed."},
						"project_id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the project the feed belonged to; empty for an organisation-scoped feed.",
						},
						"deleted_date": schema.StringAttribute{
							Computed:    true,
							Description: "When the feed was soft-deleted (RFC 3339).",
						},
						"scheduled_permanent_delete_date": schema.StringAttribute{
							Computed:    true,
							Description: "When the service will delete the feed permanently (RFC 3339).",
						},
					},
				},
			},
		},
	}
}

func (d *deletedFeedsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *deletedFeedsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg deletedFeedsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_deleted_feeds.")
		return
	}

	feeds, err := d.client.FeedClient.GetFeedsFromRecycleBin(ctx, feedapi.GetFeedsFromRecycleBinArgs{
		Project: nilIfEmpty(cfg.ProjectID.ValueString()),
	})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("listing the feed recycle bin: %s", err))
		return
	}

	list, diags := deletedFeedsToList(feeds)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	cfg.Feeds = list
	cfg.ID = types.StringValue("organization")
	if !cfg.ProjectID.IsNull() && cfg.ProjectID.ValueString() != "" {
		cfg.ID = cfg.ProjectID
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

// deletedFeedsToList converts the API feeds into the feeds list, in the order
// the service returned them.
func deletedFeedsToList(feeds *[]feedapi.Feed) (types.List, diag.Diagnostics) {
	objType := types.ObjectType{AttrTypes: deletedFeedAttrTypes}
	var elems []attr.Value
	if feeds != nil {
		for _, f := range *feeds {
			projectID := ""
			if f.Project != nil && f.Project.Id != nil {
				projectID = f.Project.Id.String()
			}
			id := ""
			if f.Id != nil {
				id = f.Id.String()
			}
			obj, diags := types.ObjectValue(deletedFeedAttrTypes, map[string]attr.Value{
				"id":                              types.StringValue(id),
				"name":                            types.StringValue(feedViewDeref(f.Name)),
				"description":                     types.StringValue(feedViewDeref(f.Description)),
				"project_id":                      types.StringValue(projectID),
				"deleted_date":                    deletedFeedTime(f.DeletedDate),
				"scheduled_permanent_delete_date": deletedFeedTime(f.ScheduledPermanentDeleteDate),
			})
			if diags.HasError() {
				return types.ListNull(objType), diags
			}
			elems = append(elems, obj)
		}
	}
	return types.ListValue(objType, elems)
}

func deletedFeedTime(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringValue("")
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}
