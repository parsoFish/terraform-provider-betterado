package build

// datasource_pipeline_authorization_framework.go — terraform-plugin-framework implementation of
// data.betterado_pipeline_authorization: reads which pipelines are authorized to use a resource
// (an endpoint, queue, variable group, environment, repository, secure file or agent pool).
//
// No build tag on this production file — only _test.go files carry //go:build.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinepermissions"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &PipelineAuthorizationDataSource{}
	_ datasource.DataSourceWithConfigure = &PipelineAuthorizationDataSource{}
)

// PipelineAuthorizationDataSource is the framework data source for data.betterado_pipeline_authorization.
type PipelineAuthorizationDataSource struct {
	client *client.AggregatedClient
}

// NewPipelineAuthorizationDataSource returns a new framework datasource.DataSource.
func NewPipelineAuthorizationDataSource() datasource.DataSource {
	return &PipelineAuthorizationDataSource{}
}

type pipelineAuthorizationDataSourceModel struct {
	ID                types.String `tfsdk:"id"`
	ProjectID         types.String `tfsdk:"project_id"`
	PipelineProjectID types.String `tfsdk:"pipeline_project_id"`
	ResourceID        types.String `tfsdk:"resource_id"`
	Type              types.String `tfsdk:"type"`
	Authorized        types.Bool   `tfsdk:"authorized"`
	AuthorizedBy      types.String `tfsdk:"authorized_by"`
	AuthorizedOn      types.String `tfsdk:"authorized_on"`
	Pipelines         types.List   `tfsdk:"pipelines"`
}

// pipelineAuthorizationPipelineAttrTypes is the object type of one entry of pipelines.
var pipelineAuthorizationPipelineAttrTypes = map[string]attr.Type{
	"id":            types.Int64Type,
	"authorized":    types.BoolType,
	"authorized_by": types.StringType,
	"authorized_on": types.StringType,
}

func (d *PipelineAuthorizationDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipeline_authorization"
}

func (d *PipelineAuthorizationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads which pipelines are authorized to use a resource of an Azure DevOps project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the authorization: `<project_id>/<type>/<resource_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project that owns the resource.",
			},
			"pipeline_project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the project the authorization is read in (if different from project_id).",
			},
			"resource_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the resource.",
				Validators:  []validator.String{paNotWhitespaceValidator{}},
			},
			"type": schema.StringAttribute{
				Required:    true,
				Description: "The type of the resource. Valid values: " + pipelineAuthorizationTypesText + ".",
				Validators:  []validator.String{paTypeValidator{}},
			},
			"authorized": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether every pipeline is authorized to use the resource.",
			},
			"authorized_by": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the identity that authorized all pipelines. Null when all pipelines are not authorized.",
			},
			"authorized_on": schema.StringAttribute{
				Computed:    true,
				Description: "When all pipelines were authorized, as an RFC 3339 timestamp. Null when all pipelines are not authorized.",
			},
			"pipelines": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The pipelines authorized one by one to use the resource.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":            schema.Int64Attribute{Computed: true, Description: "The ID of the pipeline."},
						"authorized":    schema.BoolAttribute{Computed: true, Description: "Whether the pipeline is authorized."},
						"authorized_by": schema.StringAttribute{Computed: true, Description: "The ID of the identity that authorized the pipeline."},
						"authorized_on": schema.StringAttribute{Computed: true, Description: "When the pipeline was authorized, as an RFC 3339 timestamp."},
					},
				},
			},
		},
	}
}

func (d *PipelineAuthorizationDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *PipelineAuthorizationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg pipelineAuthorizationDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	target := pipelineAuthorizationTargetFor(cfg.ProjectID.ValueString(), cfg.PipelineProjectID, cfg.Type.ValueString(), cfg.ResourceID.ValueString())
	result, err := d.client.PipelinePermissionsClient.GetPipelinePermissionsForResource(ctx, target.getArgs())
	if err != nil {
		resp.Diagnostics.AddError("Error reading pipeline authorization",
			fmt.Sprintf("reading the pipeline permissions of %s %q: %+v", cfg.Type.ValueString(), cfg.ResourceID.ValueString(), err))
		return
	}
	if result == nil {
		resp.Diagnostics.AddError("Error reading pipeline authorization", "the service returned no pipeline permissions")
		return
	}

	state, diags := pipelineAuthorizationDataSourceFlatten(cfg, result)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// pipelineAuthorizationDataSourceFlatten maps the permissions onto the model.
func pipelineAuthorizationDataSourceFlatten(cfg pipelineAuthorizationDataSourceModel, result *pipelinepermissions.ResourcePipelinePermissions) (pipelineAuthorizationDataSourceModel, diag.Diagnostics) {
	all := pipelineAuthorizationPermissionFrom(result, nil)
	cfg.ID = types.StringValue(fmt.Sprintf("%s/%s/%s", cfg.ProjectID.ValueString(), cfg.Type.ValueString(), cfg.ResourceID.ValueString()))
	cfg.Authorized = types.BoolValue(all.authorized)
	cfg.AuthorizedBy = all.authorizedBy
	cfg.AuthorizedOn = all.authorizedOn

	elems := []attr.Value{}
	if result.Pipelines != nil {
		for _, pipe := range *result.Pipelines {
			if pipe.Id == nil {
				continue
			}
			id := *pipe.Id
			perm := pipelineAuthorizationPermissionFrom(result, &id)
			obj, diags := types.ObjectValue(pipelineAuthorizationPipelineAttrTypes, map[string]attr.Value{
				"id":            types.Int64Value(int64(id)),
				"authorized":    types.BoolValue(perm.authorized),
				"authorized_by": perm.authorizedBy,
				"authorized_on": perm.authorizedOn,
			})
			if diags.HasError() {
				return cfg, diags
			}
			elems = append(elems, obj)
		}
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: pipelineAuthorizationPipelineAttrTypes}, elems)
	cfg.Pipelines = list
	return cfg, diags
}
