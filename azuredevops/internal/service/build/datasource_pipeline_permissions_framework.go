package build

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*PipelinePermissionsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*PipelinePermissionsDataSource)(nil)
)

// PipelinePermissionsDataSource reads the pipelines authorised to use one resource:
// betterado_pipeline_permissions.
type PipelinePermissionsDataSource struct {
	client *client.AggregatedClient
}

// NewPipelinePermissionsDataSource returns the betterado_pipeline_permissions data source.
func NewPipelinePermissionsDataSource() datasource.DataSource {
	return &PipelinePermissionsDataSource{}
}

func (d *PipelinePermissionsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_pipeline_permissions"
}

func (d *PipelinePermissionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *PipelinePermissionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads whether all pipelines, or which pipelines, are authorised to use one resource.",
		Attributes: map[string]schema.Attribute{
			"id":            schema.StringAttribute{Computed: true, Description: "`<project_id>/<resource_type>/<resource_id>`."},
			"project_id":    schema.StringAttribute{Required: true, Description: "The id of the project that holds the resource."},
			"resource_type": schema.StringAttribute{Required: true, Description: "The type of the resource: `endpoint`, `queue`, `variablegroup`, `environment`, `repository` or `securefile`."},
			"resource_id":   schema.StringAttribute{Required: true, Description: "The id of the resource. For a repository, the repository id."},
			"all_pipelines": schema.BoolAttribute{Computed: true, Description: "Whether every pipeline in the organisation may use the resource."},
			"pipeline_ids":  schema.SetAttribute{Computed: true, ElementType: types.Int64Type, Description: "The ids of the pipelines that may use the resource."},
		},
	}
}

func (d *PipelinePermissionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model pipelinePermissionsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, notFound, err := pipelinePermissionsRead(ctx, d.client.PipelinePermissionsClient, model.target())
	if err != nil {
		resp.Diagnostics.AddError("Error reading pipeline permissions", err.Error())
		return
	}
	if notFound {
		resp.Diagnostics.AddError("Resource not found",
			fmt.Sprintf("the service holds no %s %q in project %s", model.ResourceType.ValueString(), model.ResourceID.ValueString(), model.ProjectID.ValueString()))
		return
	}
	model.ID = types.StringValue(pipelinePermissionsID(model.target()))
	model.AllPipelines, model.PipelineIDs = pipelinePermissionsToModelSet(got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
