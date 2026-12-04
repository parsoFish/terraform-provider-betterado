package pipelines

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/cix"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*PipelineRepositoryConfigurationsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*PipelineRepositoryConfigurationsDataSource)(nil)
)

// PipelineRepositoryConfigurationsDataSource is the data source betterado_pipeline_repository_configurations:
// the YAML configuration files the service finds in a repository branch.
type PipelineRepositoryConfigurationsDataSource struct {
	client *client.AggregatedClient
}

// NewPipelineRepositoryConfigurationsDataSource returns the data source betterado_pipeline_repository_configurations.
func NewPipelineRepositoryConfigurationsDataSource() datasource.DataSource {
	return &PipelineRepositoryConfigurationsDataSource{}
}

type pipelineRepositoryConfigurationsModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	RepositoryType      types.String `tfsdk:"repository_type"`
	RepositoryID        types.String `tfsdk:"repository_id"`
	Branch              types.String `tfsdk:"branch"`
	ServiceConnectionID types.String `tfsdk:"service_connection_id"`
	Configurations      types.List   `tfsdk:"configurations"`
}

var pipelineRepositoryConfigurationType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"path":              types.StringType,
	"content":           types.StringType,
	"is_base64_encoded": types.BoolType,
}}

func (d *PipelineRepositoryConfigurationsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipeline_repository_configurations"
}

func (d *PipelineRepositoryConfigurationsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := pipelineRepositorySourceAttributes(true)
	attributes["id"] = schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "The ID of the data source: the project, the repository and the branch it was read for.",
	}
	attributes["configurations"] = schema.ListNestedAttribute{
		Computed:            true,
		MarkdownDescription: "The candidate pipeline configuration files found in the branch. Empty when there are none.",
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"path":              schema.StringAttribute{Computed: true, MarkdownDescription: "The full path of the file, from the root of the repository."},
			"content":           schema.StringAttribute{Computed: true, MarkdownDescription: "The content of the file; base64 when `is_base64_encoded` is true."},
			"is_base64_encoded": schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether `content` is base64 encoded."},
		}},
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads the candidate YAML pipeline configurations of a repository branch " +
			"(`_apis/pipelines/configurations`). It is a read-only analysis.",
		Attributes: attributes,
	}
}

func (d *PipelineRepositoryConfigurationsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := pipelineAnalysisClientFromProviderData(req.ProviderData, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *PipelineRepositoryConfigurationsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_pipeline_repository_configurations data source Read: provider client not configured")
		return
	}
	var model pipelineRepositoryConfigurationsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	source, err := pipelineRepositorySourceFrom(model.ProjectID, model.RepositoryType, model.RepositoryID, model.Branch, model.ServiceConnectionID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}
	files, err := d.client.CixClient.GetConfigurations(ctx, cix.GetConfigurationsArgs{
		Project:             &source.ProjectID,
		RepositoryType:      &source.RepositoryType,
		RepositoryId:        &source.RepositoryID,
		Branch:              source.Branch,
		ServiceConnectionId: source.ServiceConnectionID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading repository pipeline configurations",
			fmt.Sprintf("reading the configurations of repository %q (%s) in project %q: %+v", source.RepositoryID, source.RepositoryType, source.ProjectID, err))
		return
	}

	list, diags := flattenPipelineRepositoryConfigurations(files)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(source.id("configurations"))
	model.Configurations = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenPipelineRepositoryConfigurations turns the service's files into the state list.
func flattenPipelineRepositoryConfigurations(files *[]cix.ConfigurationFile) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	elements := []attr.Value{}
	if files != nil {
		for _, file := range *files {
			encoded := false
			if file.IsBase64Encoded != nil {
				encoded = *file.IsBase64Encoded
			}
			object, d := types.ObjectValue(pipelineRepositoryConfigurationType.AttrTypes, map[string]attr.Value{
				"path":              types.StringValue(pipelineStringOrEmpty(file.Path)),
				"content":           types.StringValue(pipelineStringOrEmpty(file.Content)),
				"is_base64_encoded": types.BoolValue(encoded),
			})
			diags.Append(d...)
			elements = append(elements, object)
		}
	}
	if diags.HasError() {
		return types.ListNull(pipelineRepositoryConfigurationType), diags
	}
	list, d := types.ListValue(pipelineRepositoryConfigurationType, elements)
	diags.Append(d...)
	return list, diags
}
