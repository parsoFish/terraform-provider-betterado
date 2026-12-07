package build

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &BuildArtifactsDataSource{}
	_ datasource.DataSourceWithConfigure = &BuildArtifactsDataSource{}
)

// BuildArtifactsDataSource is the framework data source for betterado_build_artifacts. It reads
// the artifact metadata of one build (GetArtifacts, or GetArtifact when `name` is set). It never
// downloads artifact content.
type BuildArtifactsDataSource struct {
	client *client.AggregatedClient
}

// NewBuildArtifactsDataSource returns a new framework datasource.DataSource for betterado_build_artifacts.
func NewBuildArtifactsDataSource() datasource.DataSource {
	return &BuildArtifactsDataSource{}
}

type buildArtifactsDataSourceModel struct {
	ID        types.String                `tfsdk:"id"`
	ProjectID types.String                `tfsdk:"project_id"`
	BuildID   types.Int64                 `tfsdk:"build_id"`
	Name      types.String                `tfsdk:"name"`
	Artifacts []buildArtifactsArtifactRow `tfsdk:"artifacts"`
}

type buildArtifactsArtifactRow struct {
	ID           types.Int64  `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Source       types.String `tfsdk:"source"`
	ResourceType types.String `tfsdk:"resource_type"`
	ResourceData types.String `tfsdk:"resource_data"`
	DownloadURL  types.String `tfsdk:"download_url"`
	ResourceURL  types.String `tfsdk:"resource_url"`
	Properties   types.Map    `tfsdk:"properties"`
}

func (d *BuildArtifactsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_artifacts"
}

func (d *BuildArtifactsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the artifacts a build (pipeline run) produced: their names, types and download links. " +
			"The artifact content is not downloaded.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<build_id>`, or `<project_id>/<build_id>/<name>` when `name` is set.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project the build ran in.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"build_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the build (run).",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Description: "Restricts the result to the artifact with this name. A name no artifact carries is an error. Without it every artifact of the build is returned.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"artifacts": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The artifacts of the build, empty when the build published none.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":            schema.Int64Attribute{Computed: true, Description: "The artifact ID."},
						"name":          schema.StringAttribute{Computed: true, Description: "The artifact name."},
						"source":        schema.StringAttribute{Computed: true, Description: "The ID of the job that produced the artifact."},
						"resource_type": schema.StringAttribute{Computed: true, Description: "The type of the artifact resource, for example `Container` or `PipelineArtifact`."},
						"resource_data": schema.StringAttribute{Computed: true, Description: "Type-specific data of the artifact resource."},
						"download_url":  schema.StringAttribute{Computed: true, Description: "The link that downloads the artifact."},
						"resource_url":  schema.StringAttribute{Computed: true, Description: "The full link to the artifact resource."},
						"properties": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "Type-specific properties of the artifact resource.",
						},
					},
				},
			},
		},
	}
}

func (d *BuildArtifactsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("betterado_build_artifacts: expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *BuildArtifactsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_artifacts Read: provider client not configured")
		return
	}
	var model buildArtifactsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	buildID := int(model.BuildID.ValueInt64())

	var artifacts []build.BuildArtifact
	id := fmt.Sprintf("%s/%d", project, buildID)
	if name := model.Name.ValueString(); name != "" {
		one, err := d.client.BuildClient.GetArtifact(ctx, build.GetArtifactArgs{
			Project:      converter.String(project),
			BuildId:      converter.Int(buildID),
			ArtifactName: converter.String(name),
		})
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				resp.Diagnostics.AddError("Build artifact not found",
					fmt.Sprintf("Build %d in project %q has no artifact named %q: %s", buildID, project, name, err))
				return
			}
			resp.Diagnostics.AddError("Error reading build artifact", err.Error())
			return
		}
		if one == nil {
			resp.Diagnostics.AddError("Error reading build artifact", "the API returned no artifact")
			return
		}
		artifacts = []build.BuildArtifact{*one}
		id = fmt.Sprintf("%s/%s", id, name)
	} else {
		list, err := d.client.BuildClient.GetArtifacts(ctx, build.GetArtifactsArgs{
			Project: converter.String(project),
			BuildId: converter.Int(buildID),
		})
		if err != nil {
			resp.Diagnostics.AddError("Error reading build artifacts", err.Error())
			return
		}
		if list != nil {
			artifacts = *list
		}
	}

	rows, diags := buildArtifactsFlatten(artifacts)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(id)
	model.Artifacts = rows
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// buildArtifactsFlatten maps the API artifacts to schema rows. It always returns a non-nil slice
// so a build without artifacts reads as an empty list, not null.
func buildArtifactsFlatten(artifacts []build.BuildArtifact) ([]buildArtifactsArtifactRow, diag.Diagnostics) {
	var diags diag.Diagnostics
	rows := make([]buildArtifactsArtifactRow, 0, len(artifacts))
	for _, a := range artifacts {
		row := buildArtifactsArtifactRow{
			ID:           types.Int64Null(),
			Name:         types.StringPointerValue(a.Name),
			Source:       types.StringPointerValue(a.Source),
			ResourceType: types.StringNull(),
			ResourceData: types.StringNull(),
			DownloadURL:  types.StringNull(),
			ResourceURL:  types.StringNull(),
			Properties:   types.MapNull(types.StringType),
		}
		if a.Id != nil {
			row.ID = types.Int64Value(int64(*a.Id))
		}
		if res := a.Resource; res != nil {
			row.ResourceType = types.StringPointerValue(res.Type)
			row.ResourceData = types.StringPointerValue(res.Data)
			row.DownloadURL = types.StringPointerValue(res.DownloadUrl)
			row.ResourceURL = types.StringPointerValue(res.Url)
			if res.Properties != nil {
				props := make(map[string]attr.Value, len(*res.Properties))
				for k, v := range *res.Properties {
					props[k] = types.StringValue(v)
				}
				m, d := types.MapValue(types.StringType, props)
				diags.Append(d...)
				row.Properties = m
			}
		}
		rows = append(rows, row)
	}
	return rows, diags
}
