package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseruntimereads"
)

var (
	_ datasource.DataSource              = &releaseTagsDataSource{}
	_ datasource.DataSourceWithConfigure = &releaseTagsDataSource{}
)

// releaseTagsDataSource is the data source betterado_release_tags: the tags of one release.
type releaseTagsDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseTagsDataSource returns a new framework data source for betterado_release_tags.
func NewReleaseTagsDataSource() datasource.DataSource {
	return &releaseTagsDataSource{}
}

type releaseTagsDataModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	ReleaseID types.Int64  `tfsdk:"release_id"`
	Tags      types.List   `tfsdk:"tags"`
}

func (d *releaseTagsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_tags"
}

func (d *releaseTagsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the tags of a release from Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id":         releaseRuntimeIDAttribute(),
			"project_id": releaseRuntimeProjectIDAttribute(),
			"release_id": releaseRuntimeRequiredIDAttribute("The numeric ID of the release."),
			"tags": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The tags of the release, in the order the service returns them.",
			},
		},
	}
}

func (d *releaseTagsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := releaseRuntimeConfigure(req.ProviderData, &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *releaseTagsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.ReleaseRuntimeReadsClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_tags data source Read: provider client not configured")
		return
	}

	var model releaseTagsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	releaseID := int(model.ReleaseID.ValueInt64())
	tags, err := d.client.ReleaseRuntimeReadsClient.GetReleaseTags(ctx, releaseruntimereads.GetReleaseTagsArgs{
		Project:   &projectID,
		ReleaseId: &releaseID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading the tags of release %d (project: %s): %+v", releaseID, projectID, err))
		return
	}

	values := []string{}
	if tags != nil {
		values = *tags
	}
	list, diags := types.ListValueFrom(ctx, types.StringType, values)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.Tags = list
	model.ID = types.StringValue(fmt.Sprintf("release-tags-%s-%d", projectID, releaseID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
