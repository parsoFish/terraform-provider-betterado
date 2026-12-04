package wiki

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*wikisDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*wikisDataSource)(nil)
)

// NewWikisDataSource returns the framework data source for betterado_wikis.
func NewWikisDataSource() datasource.DataSource {
	return &wikisDataSource{}
}

// wikisDataSource lists the wikis (project wiki and code wikis) of a project.
type wikisDataSource struct {
	client *client.AggregatedClient
}

// wikisDataModel is the state model for betterado_wikis.
type wikisDataModel struct {
	ID        types.String   `tfsdk:"id"`
	ProjectID types.String   `tfsdk:"project_id"`
	Wikis     []wikiDataItem `tfsdk:"wikis"`
}

// wikiDataItem is one wiki in the wikis list.
type wikiDataItem struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Type         types.String `tfsdk:"type"`
	ProjectID    types.String `tfsdk:"project_id"`
	RepositoryID types.String `tfsdk:"repository_id"`
	MappedPath   types.String `tfsdk:"mapped_path"`
	Version      types.String `tfsdk:"version"`
	RemoteURL    types.String `tfsdk:"remote_url"`
	URL          types.String `tfsdk:"url"`
	IsDisabled   types.Bool   `tfsdk:"is_disabled"`
}

func (d *wikisDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_wikis"
}

func (d *wikisDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the wikis (the project wiki and any code wikis) of an Azure DevOps project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project ID the wikis were listed for.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project to list wikis for.",
			},
			"wikis": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The wikis of the project.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":            schema.StringAttribute{Computed: true, Description: "The wiki ID."},
						"name":          schema.StringAttribute{Computed: true, Description: "The wiki name."},
						"type":          schema.StringAttribute{Computed: true, Description: "The wiki type: `projectWiki` or `codeWiki`."},
						"project_id":    schema.StringAttribute{Computed: true, Description: "The ID of the project that owns the wiki."},
						"repository_id": schema.StringAttribute{Computed: true, Description: "The ID of the git repository that backs the wiki."},
						"mapped_path":   schema.StringAttribute{Computed: true, Description: "The folder path inside the repository that is shown as the wiki."},
						"version":       schema.StringAttribute{Computed: true, Description: "The branch of the repository the wiki is published from."},
						"remote_url":    schema.StringAttribute{Computed: true, Description: "The remote web URL of the wiki."},
						"url":           schema.StringAttribute{Computed: true, Description: "The REST URL of the wiki."},
						"is_disabled":   schema.BoolAttribute{Computed: true, Description: "Whether the wiki's backing repository is disabled."},
					},
				},
			},
		},
	}
}

func (d *wikisDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *wikisDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}

	var config wikisDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := config.ProjectID.ValueString()
	wikis, err := d.client.WikiClient.GetAllWikis(ctx, azwiki.GetAllWikisArgs{
		Project: converter.String(projectID),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error listing wikis", fmt.Sprintf("Listing wikis of project %q failed: %v", projectID, err))
		return
	}

	items := make([]wikiDataItem, 0)
	if wikis != nil {
		for i := range *wikis {
			items = append(items, flattenWikiDataItem(&(*wikis)[i]))
		}
	}

	state := wikisDataModel{
		ID:        types.StringValue(projectID),
		ProjectID: config.ProjectID,
		Wikis:     items,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// flattenWikiDataItem maps an API wiki into one list item.
func flattenWikiDataItem(w *azwiki.WikiV2) wikiDataItem {
	item := wikiDataItem{
		ID:           types.StringValue(""),
		Name:         types.StringValue(converter.ToString(w.Name, "")),
		Type:         types.StringValue(""),
		ProjectID:    types.StringValue(""),
		RepositoryID: types.StringValue(""),
		MappedPath:   types.StringValue(converter.ToString(w.MappedPath, "")),
		Version:      types.StringValue(""),
		RemoteURL:    types.StringValue(converter.ToString(w.RemoteUrl, "")),
		URL:          types.StringValue(converter.ToString(w.Url, "")),
		IsDisabled:   types.BoolValue(converter.ToBool(w.IsDisabled, false)),
	}
	if w.Id != nil {
		item.ID = types.StringValue(w.Id.String())
	}
	if w.Type != nil {
		item.Type = types.StringValue(string(*w.Type))
	}
	if w.ProjectId != nil {
		item.ProjectID = types.StringValue(w.ProjectId.String())
	}
	if w.RepositoryId != nil {
		item.RepositoryID = types.StringValue(w.RepositoryId.String())
	}
	if w.Versions != nil && len(*w.Versions) > 0 && (*w.Versions)[0].Version != nil {
		item.Version = types.StringValue(*(*w.Versions)[0].Version)
	}
	return item
}
