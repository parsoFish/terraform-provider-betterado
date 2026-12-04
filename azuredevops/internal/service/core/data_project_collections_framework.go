package core

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ProjectCollectionsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ProjectCollectionsDataSource)(nil)
)

const (
	// projectCollectionsPageSize is the page size used to list collections.
	projectCollectionsPageSize = 100
	// projectCollectionsMaxPages bounds the listing if the service ignores $skip.
	projectCollectionsMaxPages = 100
	// projectCollectionsDataSourceID is the fixed id of the list data source.
	projectCollectionsDataSourceID = "project-collections"
)

// ProjectCollectionsDataSource is the terraform-plugin-framework implementation
// of data.betterado_project_collections.
type ProjectCollectionsDataSource struct {
	client *client.AggregatedClient
}

// NewProjectCollectionsDataSource returns a new datasource.DataSource.
func NewProjectCollectionsDataSource() datasource.DataSource {
	return &ProjectCollectionsDataSource{}
}

type projectCollectionsDataModel struct {
	ID          types.String `tfsdk:"id"`
	Collections types.List   `tfsdk:"collections"`
}

type projectCollectionRefModel struct {
	CollectionID types.String `tfsdk:"collection_id"`
	Name         types.String `tfsdk:"name"`
	AvatarURL    types.String `tfsdk:"avatar_url"`
}

var projectCollectionRefAttrTypes = map[string]attr.Type{
	"collection_id": types.StringType,
	"name":          types.StringType,
	"avatar_url":    types.StringType,
}

func (d *ProjectCollectionsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_project_collections"
}

func (d *ProjectCollectionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the project collections of the organization. On Azure DevOps Services that is the organization itself.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true},
			"collections": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The project collections.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"collection_id": schema.StringAttribute{Computed: true, Description: "The collection id."},
						"name":          schema.StringAttribute{Computed: true, Description: "The collection name."},
						"avatar_url":    schema.StringAttribute{Computed: true, Description: "The URL of the collection avatar."},
					},
				},
			},
		},
	}
}

func (d *ProjectCollectionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *ProjectCollectionsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	refs, err := listProjectCollections(ctx, d.client)
	if err != nil {
		resp.Diagnostics.AddError("listing project collections", fmt.Sprintf("Error listing project collections: %v", err))
		return
	}

	objs := make([]attr.Value, 0, len(refs))
	for _, ref := range refs {
		m := projectCollectionRefModel{
			CollectionID: types.StringNull(),
			Name:         types.StringPointerValue(ref.Name),
			AvatarURL:    types.StringPointerValue(ref.AvatarUrl),
		}
		if ref.Id != nil {
			m.CollectionID = types.StringValue(ref.Id.String())
		}
		obj, diags := types.ObjectValueFrom(ctx, projectCollectionRefAttrTypes, m)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		objs = append(objs, obj)
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: projectCollectionRefAttrTypes}, objs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model := projectCollectionsDataModel{ID: types.StringValue(projectCollectionsDataSourceID), Collections: list}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// listProjectCollections pages through the collection list. The page loop is
// bounded: it stops on a short page, and errors out rather than looping forever
// if the service never returns a short page.
func listProjectCollections(ctx context.Context, agg *client.AggregatedClient) ([]core.TeamProjectCollectionReference, error) {
	var all []core.TeamProjectCollectionReference
	for page := 0; page < projectCollectionsMaxPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		top, skip := projectCollectionsPageSize, page*projectCollectionsPageSize
		got, err := agg.CoreClient.GetProjectCollections(agg.Ctx, core.GetProjectCollectionsArgs{Top: &top, Skip: &skip})
		if err != nil {
			return nil, err
		}
		if got == nil || len(*got) == 0 {
			return all, nil
		}
		all = append(all, *got...)
		if len(*got) < projectCollectionsPageSize {
			return all, nil
		}
	}
	return nil, fmt.Errorf("more than %d pages of project collections", projectCollectionsMaxPages)
}
