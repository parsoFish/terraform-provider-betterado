package wiki

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// wikiPagesBatchSize is the page size requested from the pagesBatch API (the
// service caps a batch at 100 pages).
const wikiPagesBatchSize = 100

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*wikiPagesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*wikiPagesDataSource)(nil)
)

// NewWikiPagesDataSource returns the framework data source for betterado_wiki_pages.
func NewWikiPagesDataSource() datasource.DataSource {
	return &wikiPagesDataSource{}
}

// wikiPagesDataSource lists the ids and paths of every page of a wiki.
type wikiPagesDataSource struct {
	client *client.AggregatedClient
}

// wikiPagesDataModel is the state model for betterado_wiki_pages.
type wikiPagesDataModel struct {
	ID        types.String       `tfsdk:"id"`
	ProjectID types.String       `tfsdk:"project_id"`
	WikiID    types.String       `tfsdk:"wiki_id"`
	Version   types.String       `tfsdk:"version"`
	Pages     []wikiPageDataItem `tfsdk:"pages"`
}

// wikiPageDataItem is one page in the pages list.
type wikiPageDataItem struct {
	ID   types.Int64  `tfsdk:"id"`
	Path types.String `tfsdk:"path"`
}

func (d *wikiPagesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_wiki_pages"
}

func (d *wikiPagesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the ids and paths of all pages of a wiki. The provider follows the service's continuation token, so the list is complete.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<wiki_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project that owns the wiki.",
			},
			"wiki_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the wiki.",
			},
			"version": schema.StringAttribute{
				Optional:    true,
				Description: "The branch of the backing repository to list pages from. Required for code wikis, optional for the project wiki.",
			},
			"pages": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The pages of the wiki, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":   schema.Int64Attribute{Computed: true, Description: "The permanent ID of the page."},
						"path": schema.StringAttribute{Computed: true, Description: "The path of the page."},
					},
				},
			},
		},
	}
}

func (d *wikiPagesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *wikiPagesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}

	var config wikiPagesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := config.ProjectID.ValueString()
	wikiID := config.WikiID.ValueString()

	args := azwiki.GetPagesBatchArgs{
		Project:        converter.String(projectID),
		WikiIdentifier: converter.String(wikiID),
	}
	if v := config.Version.ValueString(); v != "" {
		args.VersionDescriptor = &git.GitVersionDescriptor{
			Version:     converter.String(v),
			VersionType: &git.GitVersionTypeValues.Branch,
		}
	}

	pages, err := listAllWikiPages(ctx, d.client.WikiClient, args)
	if err != nil {
		resp.Diagnostics.AddError("Error listing wiki pages", fmt.Sprintf("Listing pages of wiki %q in project %q failed: %v", wikiID, projectID, err))
		return
	}

	state := wikiPagesDataModel{
		ID:        types.StringValue(projectID + "/" + wikiID),
		ProjectID: config.ProjectID,
		WikiID:    config.WikiID,
		Version:   config.Version,
		Pages:     pages,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// listAllWikiPages pages through the pagesBatch API until the service stops
// returning a continuation token. A token that repeats would loop forever, so
// it is reported as an error.
func listAllWikiPages(ctx context.Context, wc azwiki.Client, args azwiki.GetPagesBatchArgs) ([]wikiPageDataItem, error) {
	pages := make([]wikiPageDataItem, 0)
	seen := map[string]bool{}
	token := ""
	for {
		batch := &azwiki.WikiPagesBatchRequest{Top: converter.Int(wikiPagesBatchSize)}
		if token != "" {
			batch.ContinuationToken = converter.String(token)
		}
		callArgs := args
		callArgs.PagesBatchRequest = batch

		result, err := wc.GetPagesBatch(ctx, callArgs)
		if err != nil {
			return nil, err
		}
		if result == nil {
			return pages, nil
		}
		for _, p := range result.Value {
			item := wikiPageDataItem{ID: types.Int64Value(0), Path: types.StringValue(converter.ToString(p.Path, ""))}
			if p.Id != nil {
				item.ID = types.Int64Value(int64(*p.Id))
			}
			pages = append(pages, item)
		}

		token = result.ContinuationToken
		if token == "" {
			return pages, nil
		}
		if seen[token] {
			return nil, fmt.Errorf("the service returned the continuation token %q twice", token)
		}
		seen[token] = true
	}
}
