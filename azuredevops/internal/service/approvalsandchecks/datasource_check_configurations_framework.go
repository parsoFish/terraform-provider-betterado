package approvalsandchecks

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

var (
	_ datasource.DataSource              = (*CheckConfigurationsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*CheckConfigurationsDataSource)(nil)
)

// CheckConfigurationsDataSource lists every check configured on one resource.
type CheckConfigurationsDataSource struct {
	client *client.AggregatedClient
}

func NewCheckConfigurationsDataSource() datasource.DataSource {
	return &CheckConfigurationsDataSource{}
}

func (d *CheckConfigurationsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_check_configurations"
}

func (d *CheckConfigurationsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := checkConfigDataClient(req, resp); agg != nil {
		d.client = agg
	}
}

func (d *CheckConfigurationsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists every check configuration (of any type) configured on one resource: an endpoint, environment, queue, repository, secure file or variable group.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "A synthetic id: `<project_id>/<target_resource_type>/<target_resource_id>`."},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id or name of the project.",
				Validators:  checkConfigNotBlankValidators(),
			},
			"target_resource_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the resource the checks are configured on. For a repository it is `<project id>.<repository id>`.",
				Validators:  checkConfigNotBlankValidators(),
			},
			"target_resource_type": schema.StringAttribute{
				Required:    true,
				Description: "The type of the resource: endpoint, environment, queue, repository, securefile or variablegroup.",
				Validators:  checkConfigNotBlankValidators(),
			},
			"checks": checkConfigListAttribute(),
		},
	}
}

// checkConfigurationsDataModel is the state of betterado_check_configurations.
type checkConfigurationsDataModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	TargetResourceID   types.String `tfsdk:"target_resource_id"`
	TargetResourceType types.String `tfsdk:"target_resource_type"`
	Checks             types.List   `tfsdk:"checks"`
}

func (d *CheckConfigurationsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model checkConfigurationsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := model.ProjectID.ValueString()
	targetID := model.TargetResourceID.ValueString()
	targetType := model.TargetResourceType.ValueString()

	expand := pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings
	checks, err := d.client.PipelinesChecksClientExtras.GetCheckConfigurationsOnResource(d.client.Ctx, pipelineschecksextras.GetCheckConfigurationsOnResourceArgs{
		Project: &projectID, ResourceType: &targetType, ResourceId: &targetID, Expand: &expand,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error listing check configurations", err.Error())
		return
	}
	var found []pipelineschecksextras.CheckConfiguration
	if checks != nil {
		found = *checks
	}
	list, err := flattenCheckConfigList(found)
	if err != nil {
		resp.Diagnostics.AddError("Error flattening check configurations", err.Error())
		return
	}
	model.ID = types.StringValue(fmt.Sprintf("%s/%s/%s", projectID, targetType, targetID))
	model.Checks = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
