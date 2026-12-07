package taskagent

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource                     = (*DeploymentTargetDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*DeploymentTargetDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*DeploymentTargetDataSource)(nil)
)

// DeploymentTargetDataSource is the terraform-plugin-framework data source for
// betterado_deployment_target.
type DeploymentTargetDataSource struct {
	client *client.AggregatedClient
}

// NewDeploymentTargetDataSource returns a new framework data source for betterado_deployment_target.
func NewDeploymentTargetDataSource() datasource.DataSource {
	return &DeploymentTargetDataSource{}
}

// deploymentTargetDataModel is the tfsdk model of the data source.
type deploymentTargetDataModel struct {
	ID                types.String `tfsdk:"id"`
	ProjectID         types.String `tfsdk:"project_id"`
	DeploymentGroupID types.Int64  `tfsdk:"deployment_group_id"`
	TargetID          types.Int64  `tfsdk:"target_id"`
	Name              types.String `tfsdk:"name"`
	Tags              types.Set    `tfsdk:"tags"`
	Agent             types.Object `tfsdk:"agent"`
	Properties        types.Map    `tfsdk:"properties"`
}

// ConfigValidators requires exactly one lookup key: the target id or its name.
func (d *DeploymentTargetDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("target_id"), path.MatchRoot("name")),
	}
}

func (d *DeploymentTargetDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_deployment_target"
}

func (d *DeploymentTargetDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about a deployment target registered in an Azure DevOps deployment group.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the deployment target.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project that holds the deployment group.",
			},
			"deployment_group_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the deployment group the target is registered in.",
			},
			"target_id": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the deployment target to look up. Exactly one of target_id and name must be set.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the deployment target to look up (an exact match). Exactly one of target_id and name must be set.",
			},
			"tags": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The tags of the deployment target.",
			},
			"agent": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The deployment agent behind the target.",
				Attributes: map[string]schema.Attribute{
					"id":             schema.Int64Attribute{Computed: true, Description: "The ID of the agent."},
					"name":           schema.StringAttribute{Computed: true, Description: "The name of the agent."},
					"status":         schema.StringAttribute{Computed: true, Description: "Whether the agent is online."},
					"version":        schema.StringAttribute{Computed: true, Description: "The version of the agent."},
					"enabled":        schema.BoolAttribute{Computed: true, Description: "Whether the agent runs jobs."},
					"os_description": schema.StringAttribute{Computed: true, Description: "The operating system of the agent."},
				},
			},
			"properties": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The property bag of the deployment target; values that are not strings are given as JSON text.",
			},
		},
	}
}

func (d *DeploymentTargetDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *DeploymentTargetDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model deploymentTargetDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	groupID := int(model.DeploymentGroupID.ValueInt64())

	var machine *taskagent.DeploymentMachine
	if !model.TargetID.IsNull() && !model.TargetID.IsUnknown() {
		found, err := readDeploymentTarget(ctx, d.client, project, groupID, int(model.TargetID.ValueInt64()))
		if err != nil {
			resp.Diagnostics.AddError("Error reading deployment target",
				fmt.Sprintf("looking up deployment target %d in deployment group %d of project %s: %v",
					model.TargetID.ValueInt64(), groupID, project, err))
			return
		}
		machine = found
	} else {
		name := model.Name.ValueString()
		list, err := d.client.TaskAgentClient.GetDeploymentTargets(ctx, taskagent.GetDeploymentTargetsArgs{
			Project:           &project,
			DeploymentGroupId: &groupID,
			Name:              &name,
		})
		if err != nil {
			resp.Diagnostics.AddError("Error reading deployment targets",
				fmt.Sprintf("looking up deployment target %q in deployment group %d of project %s: %v", name, groupID, project, err))
			return
		}
		found, err := pickDeploymentTargetByName(list, name)
		if err != nil {
			resp.Diagnostics.AddError("Deployment target lookup failed",
				fmt.Sprintf("deployment group %d of project %s: %v", groupID, project, err))
			return
		}
		machine = found
	}

	values, diags := deploymentTargetFlattenMachine(machine)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if values.TargetID.IsNull() {
		resp.Diagnostics.AddError("Deployment target lookup failed", "the service returned a deployment target without an ID")
		return
	}

	model.ID = types.StringValue(strconv.FormatInt(values.TargetID.ValueInt64(), 10))
	model.TargetID = values.TargetID
	model.Name = values.Name
	model.Tags = values.Tags
	model.Agent = values.Agent
	model.Properties = values.Properties
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// pickDeploymentTargetByName returns the one target whose agent carries the name.
func pickDeploymentTargetByName(list *taskagent.GetDeploymentTargetsResponseValue, name string) (*taskagent.DeploymentMachine, error) {
	var matches []*taskagent.DeploymentMachine
	if list != nil {
		for i := range list.Value {
			agent := list.Value[i].Agent
			if agent != nil && agent.Name != nil && *agent.Name == name {
				matches = append(matches, &list.Value[i])
			}
		}
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("no deployment target is named %q", name)
	case 1:
		return matches[0], nil
	default:
		return nil, fmt.Errorf("%d deployment targets are named %q; look it up by target_id", len(matches), name)
	}
}
