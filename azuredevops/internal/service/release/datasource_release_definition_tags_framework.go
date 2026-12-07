package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasetracking"
)

var _ datasource.DataSource = &releaseDefinitionTagsDataSource{}

// releaseDefinitionTagsDataSource is the data source for betterado_release_definition_tags.
type releaseDefinitionTagsDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseDefinitionTagsDataSource returns the data source for betterado_release_definition_tags.
func NewReleaseDefinitionTagsDataSource() datasource.DataSource {
	return &releaseDefinitionTagsDataSource{}
}

type releaseDefinitionTagsDataModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	ReleaseDefinitionID types.Int64  `tfsdk:"release_definition_id"`
	Tags                types.List   `tfsdk:"tags"`
}

func (d *releaseDefinitionTagsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_definition_tags"
}

func (d *releaseDefinitionTagsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the tags of release definitions from Azure DevOps: every tag in use in a project, or the tags of one release definition.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "A stable ID for this data source.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
			},
			"release_definition_id": schema.Int64Attribute{
				Optional:    true,
				Description: "The numeric ID of a release definition. When set, only the tags of that release definition are listed; otherwise every tag in use in the project.",
			},
			"tags": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The tags, as the service lists them.",
			},
		},
	}
}

func (d *releaseDefinitionTagsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := releaseTrackingConfigure(req, resp); c != nil {
		d.client = c
	}
}

func (d *releaseDefinitionTagsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		releaseTrackingNotConfigured(&resp.Diagnostics, "betterado_release_definition_tags")
		return
	}
	var model releaseDefinitionTagsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	var (
		tags []string
		err  error
		id   string
	)
	if model.ReleaseDefinitionID.IsNull() {
		tags, err = d.client.ReleaseTrackingClient.GetProjectTags(d.client.Ctx, releasetracking.GetProjectTagsArgs{Project: &projectID})
		id = fmt.Sprintf("release-definition-tags-%s", projectID)
		if err != nil {
			err = fmt.Errorf("reading the release definition tags of project %s: %w", projectID, err)
		}
	} else {
		definitionID := int(model.ReleaseDefinitionID.ValueInt64())
		tags, err = d.client.ReleaseTrackingClient.GetDefinitionTags(d.client.Ctx, releasetracking.GetDefinitionTagsArgs{Project: &projectID, DefinitionID: &definitionID})
		id = fmt.Sprintf("release-definition-tags-%s-%d", projectID, definitionID)
		if err != nil {
			err = fmt.Errorf("reading the tags of release definition %d (project: %s): %w", definitionID, projectID, err)
		}
	}
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("%+v", err))
		return
	}

	list, diags := releaseTrackingStringList(ctx, tags)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.Tags = list
	model.ID = types.StringValue(id)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
