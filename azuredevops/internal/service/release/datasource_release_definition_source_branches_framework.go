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

var _ datasource.DataSource = &releaseDefinitionSourceBranchesDataSource{}

// releaseDefinitionSourceBranchesDataSource is the data source for
// betterado_release_definition_source_branches.
type releaseDefinitionSourceBranchesDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseDefinitionSourceBranchesDataSource returns the data source for
// betterado_release_definition_source_branches.
func NewReleaseDefinitionSourceBranchesDataSource() datasource.DataSource {
	return &releaseDefinitionSourceBranchesDataSource{}
}

type releaseDefinitionSourceBranchesDataModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	ReleaseDefinitionID types.Int64  `tfsdk:"release_definition_id"`
	SourceBranches      types.List   `tfsdk:"source_branches"`
}

func (d *releaseDefinitionSourceBranchesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_definition_source_branches"
}

func (d *releaseDefinitionSourceBranchesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the source branches of the artifacts of a release definition from Azure DevOps.",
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
				Required:    true,
				Description: "The numeric ID of the release definition.",
			},
			"source_branches": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The source branches the service has recorded for the artifacts of the release definition, as it lists them.",
			},
		},
	}
}

func (d *releaseDefinitionSourceBranchesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := releaseTrackingConfigure(req, resp); c != nil {
		d.client = c
	}
}

func (d *releaseDefinitionSourceBranchesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		releaseTrackingNotConfigured(&resp.Diagnostics, "betterado_release_definition_source_branches")
		return
	}
	var model releaseDefinitionSourceBranchesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	definitionID := int(model.ReleaseDefinitionID.ValueInt64())
	branches, err := d.client.ReleaseTrackingClient.GetSourceBranches(d.client.Ctx, releasetracking.GetSourceBranchesArgs{
		Project:      &projectID,
		DefinitionID: &definitionID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading the source branches of release definition %d (project: %s): %+v", definitionID, projectID, err))
		return
	}

	list, diags := releaseTrackingStringList(ctx, branches)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.SourceBranches = list
	model.ID = types.StringValue(fmt.Sprintf("release-definition-source-branches-%s-%d", projectID, definitionID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
