package build

// datasource_build_tags_framework.go — terraform-plugin-framework data source
// data.betterado_build_tags: the set of tags in use in a project, on its builds
// and its build definitions (GET {project}/_apis/build/tags).

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*BuildTagsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*BuildTagsDataSource)(nil)
)

// BuildTagsDataSource is the framework data source for data.betterado_build_tags.
type BuildTagsDataSource struct {
	client *client.AggregatedClient
}

// NewBuildTagsDataSource returns the framework data source for betterado_build_tags.
func NewBuildTagsDataSource() datasource.DataSource {
	return &BuildTagsDataSource{}
}

// buildTagsDataModel is the state model for betterado_build_tags.
type buildTagsDataModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Tags      types.Set    `tfsdk:"tags"`
}

func (d *BuildTagsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_tags"
}

func (d *BuildTagsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the tags in use in an Azure DevOps project, on its builds and its build definitions.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project ID the tags were listed for.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project to list tags for.",
			},
			"tags": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The tags in use in the project. Empty when the project has none.",
			},
		},
	}
}

func (d *BuildTagsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *BuildTagsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}

	var config buildTagsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := config.ProjectID.ValueString()
	tags, err := d.client.BuildClient.GetTags(ctx, build.GetTagsArgs{Project: converter.String(projectID)})
	if err != nil {
		resp.Diagnostics.AddError("Error listing build tags", fmt.Sprintf("Listing build tags of project %q failed: %v", projectID, err))
		return
	}

	values := buildTagsDedupe(tags)
	tagSet, diags := types.SetValueFrom(ctx, types.StringType, values)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := buildTagsDataModel{
		ID:        types.StringValue(projectID),
		ProjectID: config.ProjectID,
		Tags:      tagSet,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// buildTagsDedupe returns the tags once each, in first-seen order; a set cannot hold a value twice.
func buildTagsDedupe(tags *[]string) []string {
	values := []string{}
	if tags == nil {
		return values
	}
	seen := make(map[string]struct{}, len(*tags))
	for _, tag := range *tags {
		if _, dup := seen[tag]; dup {
			continue
		}
		seen[tag] = struct{}{}
		values = append(values, tag)
	}
	return values
}
