package taskagent

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// deploymentGroupMaxPages bounds the by-name lookup walk over continuation tokens.
const deploymentGroupMaxPages = 100

// Ensure interface compliance.
var (
	_ datasource.DataSource                     = (*DeploymentGroupDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*DeploymentGroupDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*DeploymentGroupDataSource)(nil)
)

// DeploymentGroupDataSource is the terraform-plugin-framework data source for betterado_deployment_group.
type DeploymentGroupDataSource struct {
	client *client.AggregatedClient
}

// NewDeploymentGroupDataSource returns a new framework data source for betterado_deployment_group.
func NewDeploymentGroupDataSource() datasource.DataSource {
	return &DeploymentGroupDataSource{}
}

// deploymentGroupDataModel is the tfsdk model for the data source.
type deploymentGroupDataModel struct {
	ID                types.String `tfsdk:"id"`
	ProjectID         types.String `tfsdk:"project_id"`
	Name              types.String `tfsdk:"name"`
	DeploymentGroupID types.Int64  `tfsdk:"deployment_group_id"`
	Description       types.String `tfsdk:"description"`
	PoolID            types.Int64  `tfsdk:"pool_id"`
	MachineCount      types.Int64  `tfsdk:"machine_count"`
	MachineTags       types.Set    `tfsdk:"machine_tags"`
	ProjectName       types.String `tfsdk:"project_name"`
	PoolName          types.String `tfsdk:"pool_name"`
	PoolIsHosted      types.Bool   `tfsdk:"pool_is_hosted"`
	PoolIsLegacy      types.Bool   `tfsdk:"pool_is_legacy"`
	PoolType          types.String `tfsdk:"pool_type"`
	PoolOptions       types.String `tfsdk:"pool_options"`
	PoolScope         types.String `tfsdk:"pool_scope"`
	PoolSize          types.Int64  `tfsdk:"pool_size"`
}

// ConfigValidators requires exactly one lookup key: the group name or the group id.
func (d *DeploymentGroupDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("name"), path.MatchRoot("deployment_group_id")),
	}
}

func (d *DeploymentGroupDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_deployment_group"
}

func (d *DeploymentGroupDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing Azure DevOps Deployment Group.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the deployment group.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the deployment group to look up. Exactly one of name and deployment_group_id must be set.",
				Validators:  []validator.String{agentPoolNameNotBlank{}},
			},
			"deployment_group_id": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the deployment group to look up. Exactly one of name and deployment_group_id must be set.",
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The description of the deployment group.",
			},
			"pool_id": schema.Int64Attribute{
				Computed:    true,
				Description: "The ID of the deployment pool in which deployment agents are registered.",
			},
			"machine_count": schema.Int64Attribute{
				Computed:    true,
				Description: "The number of deployment targets in the deployment group.",
			},
			"machine_tags": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The unique tags across all deployment targets in the deployment group.",
			},
			"project_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the project the deployment group belongs to.",
			},
			"pool_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the deployment pool.",
			},
			"pool_is_hosted": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the deployment pool is managed by the service.",
			},
			"pool_is_legacy": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the deployment pool is a legacy pool.",
			},
			"pool_type": schema.StringAttribute{
				Computed:    true,
				Description: "The type of the deployment pool (deployment).",
			},
			"pool_options": schema.StringAttribute{
				Computed:    true,
				Description: "Additional settings of the deployment pool.",
			},
			"pool_scope": schema.StringAttribute{
				Computed:    true,
				Description: "The scope (project collection or project id) the deployment pool belongs to.",
			},
			"pool_size": schema.Int64Attribute{
				Computed:    true,
				Description: "The current number of agents in the deployment pool.",
			},
		},
	}
}

func (d *DeploymentGroupDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *DeploymentGroupDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model deploymentGroupDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	dg, diags := d.lookupDeploymentGroup(ctx, model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Reuse the resource's flattening so both expose exactly the same attributes.
	shared := deploymentGroupModel{PoolID: types.Int64Null()}
	resp.Diagnostics.Append(applyDeploymentGroup(&shared, dg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(strconv.Itoa(*dg.Id))
	model.DeploymentGroupID = types.Int64Value(int64(*dg.Id))
	model.Name = shared.Name
	model.Description = shared.Description
	model.PoolID = shared.PoolID
	model.MachineCount = shared.MachineCount
	model.MachineTags = shared.MachineTags
	model.ProjectName = shared.ProjectName
	model.PoolName = shared.PoolName
	model.PoolIsHosted = shared.PoolIsHosted
	model.PoolIsLegacy = shared.PoolIsLegacy
	model.PoolType = shared.PoolType
	model.PoolOptions = shared.PoolOptions
	model.PoolScope = shared.PoolScope
	model.PoolSize = shared.PoolSize

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// lookupDeploymentGroup finds the group by id when deployment_group_id is set,
// otherwise by exact name.
func (d *DeploymentGroupDataSource) lookupDeploymentGroup(ctx context.Context, model deploymentGroupDataModel) (*taskagent.DeploymentGroup, diag.Diagnostics) {
	var diags diag.Diagnostics

	projectID := model.ProjectID.ValueString()
	expand := taskagent.DeploymentGroupExpandsValues.Tags

	if !model.DeploymentGroupID.IsNull() && !model.DeploymentGroupID.IsUnknown() {
		id := int(model.DeploymentGroupID.ValueInt64())
		dg, err := d.client.TaskAgentClient.GetDeploymentGroup(ctx, taskagent.GetDeploymentGroupArgs{
			Project:           &projectID,
			DeploymentGroupId: &id,
			Expand:            &expand,
		})
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				diags.AddError("Deployment group not found",
					fmt.Sprintf("Unable to find deployment group with id: %d in project: %s", id, projectID))
				return nil, diags
			}
			diags.AddError("Error reading deployment group", err.Error())
			return nil, diags
		}
		if dg == nil || dg.Id == nil {
			diags.AddError("Deployment group not found",
				fmt.Sprintf("Unable to find deployment group with id: %d in project: %s", id, projectID))
			return nil, diags
		}
		return dg, diags
	}

	name := model.Name.ValueString()
	var matches []taskagent.DeploymentGroup
	var token *string
	for page := 0; page < deploymentGroupMaxPages; page++ {
		result, err := d.client.TaskAgentClient.GetDeploymentGroups(ctx, taskagent.GetDeploymentGroupsArgs{
			Project:           &projectID,
			Name:              &name,
			Expand:            &expand,
			ContinuationToken: token,
		})
		if err != nil {
			diags.AddError("Error reading deployment groups", err.Error())
			return nil, diags
		}
		if result == nil {
			break
		}
		// The name filter is a lookup aid, not a guarantee of an exact match.
		for _, candidate := range result.Value {
			if candidate.Name != nil && *candidate.Name == name {
				matches = append(matches, candidate)
			}
		}
		if result.ContinuationToken == "" {
			break
		}
		next := result.ContinuationToken
		token = &next
	}

	switch len(matches) {
	case 0:
		diags.AddError("Deployment group not found",
			fmt.Sprintf("Unable to find deployment group with name: %s in project: %s", name, projectID))
		return nil, diags
	case 1:
		if matches[0].Id == nil {
			diags.AddError("Error reading deployment groups", "the service returned a deployment group without an id")
			return nil, diags
		}
		return &matches[0], diags
	default:
		diags.AddError("Multiple deployment groups found",
			fmt.Sprintf("Found multiple deployment groups for name: %s in project: %s", name, projectID))
		return nil, diags
	}
}
