package release

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasetracking"
)

var _ datasource.DataSource = &releaseDeploymentResourceDataSource{}

// releaseDeploymentResourceDataSource is the data source for betterado_release_deployment_resource.
type releaseDeploymentResourceDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseDeploymentResourceDataSource returns the data source for betterado_release_deployment_resource.
func NewReleaseDeploymentResourceDataSource() datasource.DataSource {
	return &releaseDeploymentResourceDataSource{}
}

type releaseDeploymentResourceDataModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	ResourceID  types.Int64  `tfsdk:"resource_id"`
	JSONContent types.String `tfsdk:"json_content"`
}

func (d *releaseDeploymentResourceDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_deployment_resource"
}

func (d *releaseDeploymentResourceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a deployment tracking record (a deployment resource) of a release from Azure DevOps. " +
			"The service documents no schema for the record, so it is returned as JSON.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "A stable ID for this data source.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
			},
			"resource_id": schema.Int64Attribute{
				Required:    true,
				Description: "The numeric ID of the deployment resource.",
			},
			"json_content": schema.StringAttribute{
				Computed:    true,
				Description: "The deployment tracking record as the service returned it, compacted JSON.",
			},
		},
	}
}

func (d *releaseDeploymentResourceDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := releaseTrackingConfigure(req, resp); c != nil {
		d.client = c
	}
}

func (d *releaseDeploymentResourceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		releaseTrackingNotConfigured(&resp.Diagnostics, "betterado_release_deployment_resource")
		return
	}
	var model releaseDeploymentResourceDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	resourceID := int(model.ResourceID.ValueInt64())
	body, err := d.client.ReleaseTrackingClient.GetDeploymentResource(d.client.Ctx, releasetracking.GetDeploymentResourceArgs{
		Project:    &projectID,
		ResourceID: &resourceID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading deployment resource %d (project: %s): %+v", resourceID, projectID, err))
		return
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, body); err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("deployment resource %d (project: %s) is not valid JSON: %v", resourceID, projectID, err))
		return
	}

	model.JSONContent = types.StringValue(compact.String())
	model.ID = types.StringValue(fmt.Sprintf("release-deployment-resource-%s-%d", projectID, resourceID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
