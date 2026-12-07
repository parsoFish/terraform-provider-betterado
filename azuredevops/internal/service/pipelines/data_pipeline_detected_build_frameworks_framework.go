package pipelines

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	schemavalidator "github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/cix"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*PipelineDetectedBuildFrameworksDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*PipelineDetectedBuildFrameworksDataSource)(nil)
)

// PipelineDetectedBuildFrameworksDataSource is the data source betterado_pipeline_detected_build_frameworks:
// the build frameworks the service detects from the contents of a repository.
type PipelineDetectedBuildFrameworksDataSource struct {
	client *client.AggregatedClient
}

// NewPipelineDetectedBuildFrameworksDataSource returns the data source betterado_pipeline_detected_build_frameworks.
func NewPipelineDetectedBuildFrameworksDataSource() datasource.DataSource {
	return &PipelineDetectedBuildFrameworksDataSource{}
}

type pipelineDetectedBuildFrameworksModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	RepositoryType      types.String `tfsdk:"repository_type"`
	RepositoryID        types.String `tfsdk:"repository_id"`
	Branch              types.String `tfsdk:"branch"`
	DetectionType       types.String `tfsdk:"detection_type"`
	ServiceConnectionID types.String `tfsdk:"service_connection_id"`
	Frameworks          types.List   `tfsdk:"frameworks"`
}

var (
	pipelineDetectedBuildTargetType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"type":     types.StringType,
		"path":     types.StringType,
		"settings": types.MapType{ElemType: types.StringType},
	}}
	pipelineDetectedBuildFrameworkType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"id":            types.StringType,
		"version":       types.StringType,
		"settings":      types.MapType{ElemType: types.StringType},
		"build_targets": types.ListType{ElemType: pipelineDetectedBuildTargetType},
	}}
)

func (d *PipelineDetectedBuildFrameworksDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipeline_detected_build_frameworks"
}

func (d *PipelineDetectedBuildFrameworksDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := pipelineRepositorySourceAttributes(false)
	attributes["id"] = schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "The ID of the data source: the project, the repository and the branch it was read for.",
	}
	attributes["detection_type"] = schema.StringAttribute{
		Optional: true,
		MarkdownDescription: "How thoroughly the repository is inspected: `shallow` or `full`. " +
			"The service picks its own default when unset.",
		Validators: []schemavalidator.String{stringvalidator.OneOf(
			string(cix.BuildFrameworkDetectionTypeValues.Shallow), string(cix.BuildFrameworkDetectionTypeValues.Full),
		)},
	}
	attributes["frameworks"] = schema.ListNestedAttribute{
		Computed: true,
		MarkdownDescription: "The build frameworks detected in the repository, best match first as the service orders them. " +
			"Empty when the repository holds no recognisable project files.",
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"id":       schema.StringAttribute{Computed: true, MarkdownDescription: "The identifier of the build framework."},
			"version":  schema.StringAttribute{Computed: true, MarkdownDescription: "The version of the framework when the sources show it, else empty."},
			"settings": schema.MapAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Further settings detected for the framework."},
			"build_targets": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The build targets found for the framework.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"type":     schema.StringAttribute{Computed: true, MarkdownDescription: "The type of the build target."},
					"path":     schema.StringAttribute{Computed: true, MarkdownDescription: "The path of the build target in the repository."},
					"settings": schema.MapAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Further settings detected for the target."},
				}},
			},
		}},
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads the build frameworks the service detects from the contents of a repository " +
			"(`_apis/pipelines/RepositoryAnalysis/detectedbuildframeworks`). It is a read-only analysis.",
		Attributes: attributes,
	}
}

func (d *PipelineDetectedBuildFrameworksDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := pipelineAnalysisClientFromProviderData(req.ProviderData, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *PipelineDetectedBuildFrameworksDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_pipeline_detected_build_frameworks data source Read: provider client not configured")
		return
	}
	var model pipelineDetectedBuildFrameworksModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	source, err := pipelineRepositorySourceFrom(model.ProjectID, model.RepositoryType, model.RepositoryID, model.Branch, model.ServiceConnectionID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}
	args := cix.GetDetectedBuildFrameworksArgs{
		Project:             &source.ProjectID,
		RepositoryType:      &source.RepositoryType,
		RepositoryId:        &source.RepositoryID,
		Branch:              source.Branch,
		ServiceConnectionId: source.ServiceConnectionID,
	}
	if !model.DetectionType.IsNull() && !model.DetectionType.IsUnknown() {
		detectionType := cix.BuildFrameworkDetectionType(model.DetectionType.ValueString())
		args.DetectionType = &detectionType
	}

	frameworks, err := d.client.CixClient.GetDetectedBuildFrameworks(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading detected build frameworks",
			fmt.Sprintf("reading the build frameworks of repository %q (%s) in project %q: %+v", source.RepositoryID, source.RepositoryType, source.ProjectID, err))
		return
	}

	list, diags := flattenPipelineDetectedBuildFrameworks(ctx, frameworks)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(source.id("detectedbuildframeworks"))
	model.Frameworks = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenPipelineDetectedBuildFrameworks turns the service's frameworks into the state list; a field
// the service leaves out becomes an empty string or map.
func flattenPipelineDetectedBuildFrameworks(ctx context.Context, frameworks *[]cix.DetectedBuildFramework) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	elements := []attr.Value{}
	if frameworks != nil {
		for _, framework := range *frameworks {
			targets := []attr.Value{}
			if framework.BuildTargets != nil {
				for _, target := range *framework.BuildTargets {
					settings, d := pipelineStringMapValue(ctx, target.Settings)
					diags.Append(d...)
					object, d := types.ObjectValue(pipelineDetectedBuildTargetType.AttrTypes, map[string]attr.Value{
						"type":     types.StringValue(pipelineStringOrEmpty(target.Type)),
						"path":     types.StringValue(pipelineStringOrEmpty(target.Path)),
						"settings": settings,
					})
					diags.Append(d...)
					targets = append(targets, object)
				}
			}
			targetList, d := types.ListValue(pipelineDetectedBuildTargetType, targets)
			diags.Append(d...)
			settings, d := pipelineStringMapValue(ctx, framework.Settings)
			diags.Append(d...)
			object, d := types.ObjectValue(pipelineDetectedBuildFrameworkType.AttrTypes, map[string]attr.Value{
				"id":            types.StringValue(pipelineStringOrEmpty(framework.Id)),
				"version":       types.StringValue(pipelineStringOrEmpty(framework.Version)),
				"settings":      settings,
				"build_targets": targetList,
			})
			diags.Append(d...)
			elements = append(elements, object)
		}
	}
	if diags.HasError() {
		return types.ListNull(pipelineDetectedBuildFrameworkType), diags
	}
	list, d := types.ListValue(pipelineDetectedBuildFrameworkType, elements)
	diags.Append(d...)
	return list, diags
}

// pipelineStringMapValue converts an optional map to a state map (empty when absent).
func pipelineStringMapValue(ctx context.Context, in *map[string]string) (types.Map, diag.Diagnostics) {
	out := map[string]string{}
	if in != nil {
		for k, v := range *in {
			out[k] = v
		}
	}
	return types.MapValueFrom(ctx, types.StringType, out)
}

func pipelineStringOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
