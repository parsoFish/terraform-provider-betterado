package taskagent

import (
	"context"
	"fmt"
	"log"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// deploymentTargetsMaxPages bounds the continuation-token loop so a service
// that keeps returning a token cannot hang a plan.
const deploymentTargetsMaxPages = 1000

// Ensure interface compliance.
var (
	_ datasource.DataSource              = (*DeploymentTargetsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*DeploymentTargetsDataSource)(nil)
)

// DeploymentTargetsDataSource is the terraform-plugin-framework data source for
// betterado_deployment_targets: the targets registered in one deployment group.
type DeploymentTargetsDataSource struct {
	client *client.AggregatedClient
}

// NewDeploymentTargetsDataSource returns a new framework data source for betterado_deployment_targets.
func NewDeploymentTargetsDataSource() datasource.DataSource {
	return &DeploymentTargetsDataSource{}
}

func (d *DeploymentTargetsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_deployment_targets"
}

func (d *DeploymentTargetsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = deploymentTargetsDataSourceSchema()
}

func deploymentTargetsDataSourceSchema() schema.Schema {
	nonBlank := stringvalidator.RegexMatches(deploymentTargetsNonBlankPattern, "must not be empty or only whitespace")
	return schema.Schema{
		Description: "Use this data source to list the deployment targets (machines) registered in an Azure DevOps deployment group.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source: `<project_id>/<deployment_group_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project that owns the deployment group.",
				Validators:  []validator.String{nonBlank},
			},
			"deployment_group_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the deployment group whose targets are listed.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"tags": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Only return the targets that carry all of these tags.",
				Validators:  []validator.Set{setvalidator.ValueStringsAre(nonBlank)},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Description: "Return only the targets with this name. An exact match, or a pattern when `partial_name_match` is true.",
				Validators:  []validator.String{nonBlank},
			},
			"partial_name_match": schema.BoolAttribute{
				Optional:    true,
				Description: "Treat `name` as a pattern instead of an exact name. Requires `name`.",
				Validators:  []validator.Bool{deploymentTargetsRequiresName()},
			},
			"agent_status": schema.StringAttribute{
				Optional:    true,
				Description: "Only return targets whose agent has this status: `online`, `offline` or `all`.",
				Validators: []validator.String{stringvalidator.OneOf(
					string(taskagent.TaskAgentStatusFilterValues.Online),
					string(taskagent.TaskAgentStatusFilterValues.Offline),
					string(taskagent.TaskAgentStatusFilterValues.All),
				)},
			},
			"agent_job_result": schema.StringAttribute{
				Optional:    true,
				Description: "Only return targets whose last job had this result: `failed`, `passed`, `neverDeployed` or `all`.",
				Validators: []validator.String{stringvalidator.OneOf(
					string(taskagent.TaskAgentJobResultFilterValues.Failed),
					string(taskagent.TaskAgentJobResultFilterValues.Passed),
					string(taskagent.TaskAgentJobResultFilterValues.NeverDeployed),
					string(taskagent.TaskAgentJobResultFilterValues.All),
				)},
			},
			"enabled": schema.BoolAttribute{
				Optional:    true,
				Description: "Only return targets that are enabled (true) or disabled (false). Unset returns both.",
			},
			"expand": schema.StringAttribute{
				Optional: true,
				Description: "Extra detail to include for each target: `none`, `capabilities` (fills `system_capabilities` and `user_capabilities`), " +
					"`assignedRequest` or `lastCompletedRequest` (fills `last_job_result`).",
				Validators: []validator.String{stringvalidator.OneOf(
					string(taskagent.DeploymentTargetExpandsValues.None),
					string(taskagent.DeploymentTargetExpandsValues.Capabilities),
					string(taskagent.DeploymentTargetExpandsValues.AssignedRequest),
					string(taskagent.DeploymentTargetExpandsValues.LastCompletedRequest),
				)},
			},
			"property_filters": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Names of target properties to return in each target's `properties`.",
				Validators:  []validator.List{listvalidator.ValueStringsAre(nonBlank)},
			},
			"targets": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The deployment targets that match the filters.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                  schema.Int64Attribute{Computed: true, Description: "The ID of the deployment target."},
						"agent_id":            schema.Int64Attribute{Computed: true, Description: "The ID of the deployment agent behind the target."},
						"name":                schema.StringAttribute{Computed: true, Description: "The name of the deployment agent."},
						"enabled":             schema.BoolAttribute{Computed: true, Description: "Whether the target accepts jobs."},
						"status":              schema.StringAttribute{Computed: true, Description: "`online` or `offline`."},
						"os_description":      schema.StringAttribute{Computed: true, Description: "The operating system of the target host."},
						"agent_version":       schema.StringAttribute{Computed: true, Description: "The version of the deployment agent."},
						"provisioning_state":  schema.StringAttribute{Computed: true, Description: "The provisioning state of the agent."},
						"last_job_result":     schema.StringAttribute{Computed: true, Description: "The result of the last completed job. Set when `expand` is `lastCompletedRequest`."},
						"tags":                schema.SetAttribute{Computed: true, ElementType: types.StringType, Description: "The tags of the target."},
						"properties":          schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "The properties of the target. Filtered by `property_filters`."},
						"system_capabilities": schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "System capabilities of the agent host. Set when `expand` is `capabilities`."},
						"user_capabilities":   schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "User capabilities of the agent host. Set when `expand` is `capabilities`."},
					},
				},
			},
		},
	}
}

// deploymentTargetsRequiresName rejects partial_name_match without name.
func deploymentTargetsRequiresName() validator.Bool {
	return deploymentTargetsRequiresNameValidator{}
}

func (d *DeploymentTargetsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *DeploymentTargetsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model deploymentTargetsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args, diags := deploymentTargetsExpandArgs(ctx, model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	machines, err := d.listDeploymentTargets(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading deployment targets",
			fmt.Sprintf("listing the targets of deployment group %d in project %s: %v",
				model.DeploymentGroupID.ValueInt64(), model.ProjectID.ValueString(), err))
		return
	}
	log.Printf("[TRACE] plugin.terraform-provider-betterado: Read [%d] deployment targets", len(machines))

	targets, diags := flattenDeploymentTargets(ctx, machines)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(fmt.Sprintf("%s/%d", model.ProjectID.ValueString(), model.DeploymentGroupID.ValueInt64()))
	model.Targets = targets
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// listDeploymentTargets pages through every target that matches args.
func (d *DeploymentTargetsDataSource) listDeploymentTargets(ctx context.Context, args taskagent.GetDeploymentTargetsArgs) ([]taskagent.DeploymentMachine, error) {
	all := []taskagent.DeploymentMachine{}
	previous := ""
	for page := 0; page < deploymentTargetsMaxPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result, err := d.client.TaskAgentClient.GetDeploymentTargets(d.client.Ctx, args)
		if err != nil {
			return nil, err
		}
		if result == nil {
			return all, nil
		}
		all = append(all, result.Value...)
		token := result.ContinuationToken
		if token == "" {
			return all, nil
		}
		if token == previous {
			return nil, fmt.Errorf("the service returned continuation token %q twice", token)
		}
		previous = token
		args.ContinuationToken = &token
	}
	return nil, fmt.Errorf("more than %d pages of deployment targets", deploymentTargetsMaxPages)
}
