package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseinstancereads"
)

// Ensure interface compliance.
var _ datasource.DataSourceWithConfigure = &releaseAgentArtifactsDataSource{}

// releaseAgentArtifactsDataSource is the terraform-plugin-framework data source for
// betterado_release_agent_artifacts: the agent-side artifact list of a release.
type releaseAgentArtifactsDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseAgentArtifactsDataSource returns a new framework data source for betterado_release_agent_artifacts.
func NewReleaseAgentArtifactsDataSource() datasource.DataSource {
	return &releaseAgentArtifactsDataSource{}
}

// releaseAgentArtifactItem is one element of the artifacts list.
type releaseAgentArtifactItem struct {
	Alias        types.String `tfsdk:"alias"`
	ArtifactType types.String `tfsdk:"artifact_type"`
	Name         types.String `tfsdk:"name"`
	Version      types.String `tfsdk:"version"`
	Details      types.String `tfsdk:"details"`
}

// releaseAgentArtifactsDataModel is the tfsdk model for the data source.
type releaseAgentArtifactsDataModel struct {
	ID        types.String               `tfsdk:"id"`
	ProjectID types.String               `tfsdk:"project_id"`
	ReleaseID types.Int64                `tfsdk:"release_id"`
	Artifacts []releaseAgentArtifactItem `tfsdk:"artifacts"`
}

func (d *releaseAgentArtifactsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_agent_artifacts"
}

func (d *releaseAgentArtifactsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the agent artifact definitions of a release: the artifacts, with their versions, that the agents of the release download.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "A stable ID for this data source.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project the release belongs to.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"release_id": schema.Int64Attribute{
				Required:    true,
				Description: "The numeric ID of the release.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"artifacts": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The agent artifact definitions of the release. Empty when the release has no artifacts.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"alias": schema.StringAttribute{
							Computed:    true,
							Description: "The alias of the artifact definition.",
						},
						"artifact_type": schema.StringAttribute{
							Computed:    true,
							Description: "The artifact type, for example `build`, `jenkins`, `gitHub`, `nuget`, `tfGit` or `tfvc`.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the artifact definition.",
						},
						"version": schema.StringAttribute{
							Computed:    true,
							Description: "The version of the artifact the release uses.",
						},
						"details": schema.StringAttribute{
							Computed:    true,
							Description: "The artifact definition details, as the JSON string the service returns.",
						},
					},
				},
			},
		},
	}
}

func (d *releaseAgentArtifactsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	d.client = c
}

func (d *releaseAgentArtifactsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_agent_artifacts data source Read: provider client not configured")
		return
	}

	var model releaseAgentArtifactsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	releaseID := int(model.ReleaseID.ValueInt64())
	artifacts, err := d.client.ReleaseInstanceReadsClient.GetAgentArtifactDefinitions(ctx, releaseinstancereads.GetAgentArtifactDefinitionsArgs{
		Project:   &projectID,
		ReleaseId: &releaseID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading the agent artifacts of release %d (project: %s): %s", releaseID, projectID, err))
		return
	}

	model.Artifacts = releaseAgentArtifactsFlatten(artifacts)
	model.ID = types.StringValue(fmt.Sprintf("release-agent-artifacts-%s-%d", projectID, releaseID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// releaseAgentArtifactsFlatten maps the API artifact definitions to the list element model.
// Absent values are empty strings, never null.
func releaseAgentArtifactsFlatten(artifacts *[]releaseapi.AgentArtifactDefinition) []releaseAgentArtifactItem {
	items := make([]releaseAgentArtifactItem, 0)
	if artifacts == nil {
		return items
	}
	for _, artifact := range *artifacts {
		item := releaseAgentArtifactItem{
			Alias:        types.StringValue(""),
			ArtifactType: types.StringValue(""),
			Name:         types.StringValue(""),
			Version:      types.StringValue(""),
			Details:      types.StringValue(""),
		}
		if artifact.Alias != nil {
			item.Alias = types.StringValue(*artifact.Alias)
		}
		if artifact.ArtifactType != nil {
			item.ArtifactType = types.StringValue(string(*artifact.ArtifactType))
		}
		if artifact.Name != nil {
			item.Name = types.StringValue(*artifact.Name)
		}
		if artifact.Version != nil {
			item.Version = types.StringValue(*artifact.Version)
		}
		if artifact.Details != nil {
			item.Details = types.StringValue(*artifact.Details)
		}
		items = append(items, item)
	}
	return items
}
