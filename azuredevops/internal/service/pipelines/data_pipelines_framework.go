package pipelines

import (
	"context"
	"fmt"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// pipelinesListDataSourcePageSize is how many pipelines one request asks for.
const pipelinesListDataSourcePageSize = 500

// pipelinesListDataSourceMaxPages bounds the paging loop, so a service that
// keeps answering with a continuation token cannot make the read spin.
const pipelinesListDataSourceMaxPages = 1000

// pipelinesListLocationID is the resource location of the pipelines collection route.
var pipelinesListLocationID = uuid.MustParse("28e1305e-2afe-47bf-abaf-cbb0e6a91988")

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*PipelinesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*PipelinesDataSource)(nil)
)

// pipelinesListPageFunc reads one page of the pipelines of a project and
// returns the continuation token of the next page ("" on the last page).
type pipelinesListPageFunc func(ctx context.Context, project string, top int, token string) ([]adoPipelines.Pipeline, string, error)

// PipelinesDataSource is the terraform-plugin-framework data source for
// betterado_pipelines: the Pipelines v2 pipelines of a project.
type PipelinesDataSource struct {
	client   *client.AggregatedClient
	listPage pipelinesListPageFunc
}

// NewPipelinesDataSource returns a new datasource.DataSource for betterado_pipelines.
func NewPipelinesDataSource() datasource.DataSource {
	return &PipelinesDataSource{}
}

// pipelinesListDataModel is the tfsdk state model of the data source.
type pipelinesListDataModel struct {
	ID        types.String        `tfsdk:"id"`
	ProjectID types.String        `tfsdk:"project_id"`
	Pipelines []pipelinesListItem `tfsdk:"pipelines"`
}

// pipelinesListItem is one entry of `pipelines`.
type pipelinesListItem struct {
	ID       types.Int64  `tfsdk:"id"`
	Name     types.String `tfsdk:"name"`
	Folder   types.String `tfsdk:"folder"`
	Revision types.Int64  `tfsdk:"revision"`
}

func (d *PipelinesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipelines"
}

func (d *PipelinesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the Pipelines v2 pipelines (`_apis/pipelines`) of a project, in the order the service returns them (by name).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The ID of the project, set as the data source ID.",
			},
			"project_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The ID or name of the project whose pipelines are listed.",
			},
			"pipelines": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The pipelines of the project.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.Int64Attribute{
							Computed:            true,
							MarkdownDescription: "The integer ID of the pipeline.",
						},
						"name": schema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "The name of the pipeline.",
						},
						"folder": schema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "The folder path of the pipeline.",
						},
						"revision": schema.Int64Attribute{
							Computed:            true,
							MarkdownDescription: "The pipeline revision number.",
						},
					},
				},
			},
		},
	}
}

func (d *PipelinesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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
	d.listPage = func(ctx context.Context, project string, top int, token string) ([]adoPipelines.Pipeline, string, error) {
		return listPipelinesPageRaw(ctx, agg, project, top, token)
	}
}

func (d *PipelinesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.listPage == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_pipelines data source Read: provider client not configured")
		return
	}

	var model pipelinesListDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	all, err := collectPipelinesList(ctx, project, d.listPage)
	if err != nil {
		resp.Diagnostics.AddError("Error listing pipelines", fmt.Sprintf("listing the pipelines of project %q: %+v", project, err))
		return
	}

	model.ID = types.StringValue(project)
	model.Pipelines = flattenPipelinesListItems(all)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// collectPipelinesList reads every page of the project's pipelines, following
// the continuation token until the service stops returning one.
func collectPipelinesList(ctx context.Context, project string, page pipelinesListPageFunc) ([]adoPipelines.Pipeline, error) {
	var all []adoPipelines.Pipeline
	token := ""
	for i := 0; i < pipelinesListDataSourceMaxPages; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		items, next, err := page(ctx, project, pipelinesListDataSourcePageSize, token)
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		if next == "" {
			return all, nil
		}
		if next == token {
			return nil, fmt.Errorf("the service returned the same continuation token %q twice", next)
		}
		token = next
	}
	return nil, fmt.Errorf("more than %d pages of pipelines; giving up", pipelinesListDataSourceMaxPages)
}

// listPipelinesPageRaw reads one page through the SDK's HTTP client so the
// x-ms-continuationtoken response header, which ListPipelines drops, is kept.
func listPipelinesPageRaw(ctx context.Context, agg *client.AggregatedClient, project string, top int, token string) ([]adoPipelines.Pipeline, string, error) {
	impl, ok := agg.PipelinesClient.(*adoPipelines.ClientImpl)
	if !ok {
		return nil, "", fmt.Errorf("listPipelinesPageRaw: cannot access underlying azuredevops.Client")
	}
	query := url.Values{}
	query.Add("$top", strconv.Itoa(top))
	if token != "" {
		query.Add("continuationToken", token)
	}
	routeValues := map[string]string{"project": project}
	resp, err := impl.Client.Send(ctx, "GET", pipelinesListLocationID, "7.1-preview.1", routeValues, query, nil, "", "application/json", nil)
	if err != nil {
		return nil, "", err
	}
	next := resp.Header.Get(azuredevops.HeaderKeyContinuationToken)
	var items []adoPipelines.Pipeline
	if err := impl.Client.UnmarshalCollectionBody(resp, &items); err != nil {
		return nil, "", err
	}
	return items, next, nil
}

// flattenPipelinesListItems maps the API pipelines to state entries, keeping the service's order.
func flattenPipelinesListItems(in []adoPipelines.Pipeline) []pipelinesListItem {
	out := make([]pipelinesListItem, 0, len(in))
	for _, p := range in {
		item := pipelinesListItem{
			ID:       types.Int64Value(0),
			Name:     types.StringValue(""),
			Folder:   types.StringValue(""),
			Revision: types.Int64Value(0),
		}
		if p.Id != nil {
			item.ID = types.Int64Value(int64(*p.Id))
		}
		if p.Name != nil {
			item.Name = types.StringValue(*p.Name)
		}
		if p.Folder != nil {
			item.Folder = types.StringValue(*p.Folder)
		}
		if p.Revision != nil {
			item.Revision = types.Int64Value(int64(*p.Revision))
		}
		out = append(out, item)
	}
	return out
}
