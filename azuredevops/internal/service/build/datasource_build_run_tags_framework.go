package build

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &BuildRunTagsDataSource{}
	_ datasource.DataSourceWithConfigure = &BuildRunTagsDataSource{}
)

// BuildRunTagsDataSource is the framework data source for betterado_build_run_tags. It reads the
// tags of one run (a build).
type BuildRunTagsDataSource struct {
	client *client.AggregatedClient
}

// NewBuildRunTagsDataSource returns a new framework datasource.DataSource for betterado_build_run_tags.
func NewBuildRunTagsDataSource() datasource.DataSource {
	return &BuildRunTagsDataSource{}
}

type buildRunTagsModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	BuildID   types.Int64  `tfsdk:"build_id"`
	Tags      []string     `tfsdk:"tags"`
}

func (d *BuildRunTagsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_run_tags"
}

func (d *BuildRunTagsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the tags of one run (a build). The tags of a pipeline definition are an " +
			"attribute of `betterado_build_definition`; these are the tags added to a single run.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<build_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project the run belongs to.",
				Validators:  build06NonEmptyValidators(),
			},
			"build_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the run.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"tags": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The tags of the run; empty when it has none.",
			},
		},
	}
}

func (d *BuildRunTagsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = build06ConfigureClient(req, resp, "betterado_build_run_tags")
}

func (d *BuildRunTagsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_run_tags Read: provider client not configured")
		return
	}
	var model buildRunTagsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tags, err := d.client.BuildClient.GetBuildTags(ctx, build.GetBuildTagsArgs{
		Project: converter.String(model.ProjectID.ValueString()),
		BuildId: converter.Int(int(model.BuildID.ValueInt64())),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading build run tags", err.Error())
		return
	}

	model.ID = types.StringValue(fmt.Sprintf("%s/%d", model.ProjectID.ValueString(), model.BuildID.ValueInt64()))
	model.Tags = []string{}
	if tags != nil {
		model.Tags = append(model.Tags, *tags...)
	}
	sort.Strings(model.Tags)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
