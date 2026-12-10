package feed

import (
	"context"
	"reflect"
	"sort"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var _ datasource.DataSource = &feedIdsDataSource{}

// feedIdsOrganizationID is the data source id when no project is given.
const feedIdsOrganizationID = "organization"

// feedIdsDataSource is data.betterado_feed_ids: the id, name and project of
// every feed in the organisation or in one project.
type feedIdsDataSource struct {
	client *client.AggregatedClient
}

// NewFeedIdsDataSource returns the framework data source for
// data.betterado_feed_ids.
func NewFeedIdsDataSource() datasource.DataSource { return &feedIdsDataSource{} }

type feedIdsDataSourceModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Feeds     types.List   `tfsdk:"feeds"`
}

type feedIdsEntryModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	ProjectID   types.String `tfsdk:"project_id"`
	ProjectName types.String `tfsdk:"project_name"`
}

func feedIdsEntryObjectType() attr.Type {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"id":           types.StringType,
		"name":         types.StringType,
		"project_id":   types.StringType,
		"project_name": types.StringType,
	}}
}

func (d *feedIdsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_ids"
}

func (d *feedIdsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the id, name and project of every Azure DevOps Artifacts feed visible to the caller, in the organisation or in one project. Use it to look a feed id up by name without reading each feed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project id when project_id is set, otherwise \"" + feedIdsOrganizationID + "\".",
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of a project. When set, only that project's feeds are listed. Omit to list the organisation's feeds, which include the feeds of every project the caller can see.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"feeds": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The feeds, ordered by name and then id.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":           schema.StringAttribute{Computed: true, Description: "The ID of the feed."},
						"name":         schema.StringAttribute{Computed: true, Description: "The name of the feed."},
						"project_id":   schema.StringAttribute{Computed: true, Description: "The ID of the project the feed belongs to; null for an organisation-scoped feed."},
						"project_name": schema.StringAttribute{Computed: true, Description: "The name of the project the feed belongs to; null for an organisation-scoped feed."},
					},
				},
			},
		},
	}
}

func (d *feedIdsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = feedPackageClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *feedIdsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state feedIdsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil || d.client.FeedPackagesClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_ids.")
		return
	}

	project := state.ProjectID.ValueString()
	// The list is served from replicas that catch up one at a time, so a feed just created can
	// be missing from one read: read until two reads in a row agree. A wait that runs out is
	// not an error: the last read is what the service serves.
	results, err := retry.UntilAgree(ctx, retry.Options{What: "the feed list to read the same twice", Timeout: 30 * time.Second},
		func(context.Context) ([]feedapi.FeedIdsResult, error) {
			return d.client.FeedPackagesClient.GetFeedIds(d.client.Ctx, project)
		},
		func(a, b []feedapi.FeedIdsResult) bool { return reflect.DeepEqual(a, b) })
	if retry.IsTimeout(err) && !retry.ContextEnded(err) {
		err = nil
	}
	if err != nil {
		resp.Diagnostics.AddError("Error listing feed ids", err.Error())
		return
	}

	entries := feedIdsEntries(results)
	list, diags := types.ListValueFrom(ctx, feedIdsEntryObjectType(), entries)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.Feeds = list
	state.ID = types.StringValue(feedIdsOrganizationID)
	if project != "" {
		state.ID = types.StringValue(project)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// feedIdsEntries converts the API result into a deterministic, name-ordered list.
func feedIdsEntries(results []feedapi.FeedIdsResult) []feedIdsEntryModel {
	entries := make([]feedIdsEntryModel, 0, len(results))
	for _, r := range results {
		e := feedIdsEntryModel{
			ID:          types.StringNull(),
			Name:        feedPackageStringOrNull(r.Name),
			ProjectID:   types.StringNull(),
			ProjectName: feedPackageStringOrNull(r.ProjectName),
		}
		if r.Id != nil {
			e.ID = types.StringValue(r.Id.String())
		}
		if r.ProjectId != nil {
			e.ProjectID = types.StringValue(r.ProjectId.String())
		}
		entries = append(entries, e)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Name.ValueString() != entries[j].Name.ValueString() {
			return entries[i].Name.ValueString() < entries[j].Name.ValueString()
		}
		return entries[i].ID.ValueString() < entries[j].ID.ValueString()
	})
	return entries
}
