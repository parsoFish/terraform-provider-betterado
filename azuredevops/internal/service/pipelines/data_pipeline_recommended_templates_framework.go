package pipelines

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelinestemplates"
)

var (
	_ datasource.DataSource              = (*PipelineRecommendedTemplatesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*PipelineRecommendedTemplatesDataSource)(nil)
)

// PipelineRecommendedTemplatesDataSource is the data source betterado_pipeline_recommended_templates:
// the YAML pipeline templates the service recommends for a repository.
type PipelineRecommendedTemplatesDataSource struct {
	client *client.AggregatedClient
}

// NewPipelineRecommendedTemplatesDataSource returns the data source betterado_pipeline_recommended_templates.
func NewPipelineRecommendedTemplatesDataSource() datasource.DataSource {
	return &PipelineRecommendedTemplatesDataSource{}
}

type pipelineRecommendedTemplatesModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	RepositoryType      types.String `tfsdk:"repository_type"`
	RepositoryID        types.String `tfsdk:"repository_id"`
	Branch              types.String `tfsdk:"branch"`
	ServiceConnectionID types.String `tfsdk:"service_connection_id"`
	Templates           types.List   `tfsdk:"templates"`
}

var pipelineRecommendedTemplateType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"id":          types.StringType,
	"name":        types.StringType,
	"description": types.StringType,
	"json":        types.StringType,
}}

func (d *PipelineRecommendedTemplatesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipeline_recommended_templates"
}

func (d *PipelineRecommendedTemplatesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := pipelineRepositorySourceAttributes(false)
	attributes["id"] = schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "The ID of the data source: the project, the repository and the branch it was read for.",
	}
	attributes["templates"] = schema.ListNestedAttribute{
		Computed:            true,
		MarkdownDescription: "The templates the service recommends, in the order it returns them. Empty when it recommends none.",
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"id":          schema.StringAttribute{Computed: true, MarkdownDescription: "The identifier of the template, when the service gives one as a string."},
			"name":        schema.StringAttribute{Computed: true, MarkdownDescription: "The name of the template, when the service gives one."},
			"description": schema.StringAttribute{Computed: true, MarkdownDescription: "The description of the template, when the service gives one."},
			"json":        schema.StringAttribute{Computed: true, MarkdownDescription: "The complete template as the service returned it, as JSON."},
		}},
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads the YAML pipeline templates the service recommends for a repository " +
			"(`_apis/pipelines/Templates/recommendedtemplates`). It is a read-only analysis.\n\n" +
			"~> The service publishes no model for a template, so beyond `id`, `name` and `description` " +
			"each template is exposed whole as `json`.",
		Attributes: attributes,
	}
}

func (d *PipelineRecommendedTemplatesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := pipelineAnalysisClientFromProviderData(req.ProviderData, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *PipelineRecommendedTemplatesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_pipeline_recommended_templates data source Read: provider client not configured")
		return
	}
	var model pipelineRecommendedTemplatesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	source, err := pipelineRepositorySourceFrom(model.ProjectID, model.RepositoryType, model.RepositoryID, model.Branch, model.ServiceConnectionID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}
	templates, err := d.client.PipelinesTemplatesClient.GetRecommendedTemplates(ctx, pipelinestemplates.GetRecommendedTemplatesArgs{
		Project:             &source.ProjectID,
		RepositoryType:      &source.RepositoryType,
		RepositoryID:        &source.RepositoryID,
		Branch:              source.Branch,
		ServiceConnectionID: source.ServiceConnectionID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading recommended pipeline templates",
			fmt.Sprintf("reading the recommended templates of repository %q (%s) in project %q: %+v", source.RepositoryID, source.RepositoryType, source.ProjectID, err))
		return
	}

	list, diags := flattenPipelineRecommendedTemplates(templates)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(source.id("recommendedtemplates"))
	model.Templates = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenPipelineRecommendedTemplates turns the service's templates into the state list.
func flattenPipelineRecommendedTemplates(templates *[]pipelinestemplates.RecommendedTemplate) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	elements := []attr.Value{}
	if templates != nil {
		for _, template := range *templates {
			object, d := types.ObjectValue(pipelineRecommendedTemplateType.AttrTypes, map[string]attr.Value{
				"id":          types.StringValue(pipelineStringOrEmpty(template.ID)),
				"name":        types.StringValue(pipelineStringOrEmpty(template.Name)),
				"description": types.StringValue(pipelineStringOrEmpty(template.Description)),
				"json":        types.StringValue(template.JSON),
			})
			diags.Append(d...)
			elements = append(elements, object)
		}
	}
	if diags.HasError() {
		return types.ListNull(pipelineRecommendedTemplateType), diags
	}
	list, d := types.ListValue(pipelineRecommendedTemplateType, elements)
	diags.Append(d...)
	return list, diags
}
