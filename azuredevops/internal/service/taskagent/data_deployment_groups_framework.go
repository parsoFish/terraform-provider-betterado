package taskagent

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = (*DeploymentGroupsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*DeploymentGroupsDataSource)(nil)
)

// deploymentGroupsMaxPages bounds the continuation-token loop so a service that
// keeps returning a token cannot hang a plan.
const deploymentGroupsMaxPages = 1000

// DeploymentGroupsDataSource is the framework data source for betterado_deployment_groups.
type DeploymentGroupsDataSource struct {
	client *client.AggregatedClient
}

// NewDeploymentGroupsDataSource returns a new framework data source for betterado_deployment_groups.
func NewDeploymentGroupsDataSource() datasource.DataSource {
	return &DeploymentGroupsDataSource{}
}

// deploymentGroupsDataModel is the tfsdk model of betterado_deployment_groups.
type deploymentGroupsDataModel struct {
	ID               types.String `tfsdk:"id"`
	ProjectID        types.String `tfsdk:"project_id"`
	Name             types.String `tfsdk:"name"`
	Ids              types.Set    `tfsdk:"ids"`
	ActionFilter     types.String `tfsdk:"action_filter"`
	Expand           types.String `tfsdk:"expand"`
	DeploymentGroups types.List   `tfsdk:"deployment_groups"`
}

// deploymentGroupsItemAttrTypes is the object type of one entry of deployment_groups.
var deploymentGroupsItemAttrTypes = map[string]attr.Type{
	"id":            types.Int64Type,
	"name":          types.StringType,
	"description":   types.StringType,
	"pool_id":       types.Int64Type,
	"machine_count": types.Int64Type,
	"machine_tags":  types.ListType{ElemType: types.StringType},
}

func (d *DeploymentGroupsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_deployment_groups"
}

func (d *DeploymentGroupsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the deployment groups of an Azure DevOps project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source (the project ID).",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Description: "Only list deployment groups with this name.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"ids": schema.SetAttribute{
				Optional:    true,
				ElementType: types.Int64Type,
				Description: "Only list the deployment groups with these IDs.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueInt64sAre(int64validator.AtLeast(1)),
				},
			},
			"action_filter": schema.StringAttribute{
				Optional:    true,
				Description: "Only list deployment groups on which the caller can perform this action. Possible values are `none`, `manage` and `use`.",
				Validators: []validator.String{stringvalidator.OneOf(
					string(taskagent.DeploymentGroupActionFilterValues.None),
					string(taskagent.DeploymentGroupActionFilterValues.Manage),
					string(taskagent.DeploymentGroupActionFilterValues.Use),
				)},
			},
			"expand": schema.StringAttribute{
				Optional:    true,
				Description: "Additional detail to return. Possible values are `none` and `tags`; `tags` fills `machine_tags` of every deployment group.",
				Validators: []validator.String{stringvalidator.OneOf(
					string(taskagent.DeploymentGroupExpandsValues.None),
					string(taskagent.DeploymentGroupExpandsValues.Tags),
				)},
			},
			"deployment_groups": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The deployment groups of the project that match the filters.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.Int64Attribute{
							Computed:    true,
							Description: "The ID of the deployment group.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the deployment group.",
						},
						"description": schema.StringAttribute{
							Computed:    true,
							Description: "The description of the deployment group.",
						},
						"pool_id": schema.Int64Attribute{
							Computed:    true,
							Description: "The ID of the deployment pool in which the deployment agents are registered.",
						},
						"machine_count": schema.Int64Attribute{
							Computed:    true,
							Description: "The number of deployment targets in the deployment group.",
						},
						"machine_tags": schema.ListAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The unique tags across all deployment targets of the group. Only filled when `expand` is `tags`.",
						},
					},
				},
			},
		},
	}
}

func (d *DeploymentGroupsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *DeploymentGroupsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model deploymentGroupsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args, diags := deploymentGroupsListArgs(ctx, model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	groups, err := d.listAll(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading deployment groups",
			fmt.Sprintf("listing deployment groups of project %s: %v", model.ProjectID.ValueString(), err))
		return
	}

	items, diags := flattenDeploymentGroupsFramework(groups)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(model.ProjectID.ValueString())
	model.DeploymentGroups = items
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// listAll follows the continuation token until the service has returned every page.
func (d *DeploymentGroupsDataSource) listAll(ctx context.Context, args taskagent.GetDeploymentGroupsArgs) ([]taskagent.DeploymentGroup, error) {
	results := []taskagent.DeploymentGroup{}
	for page := 0; page < deploymentGroupsMaxPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		pageResp, err := d.client.TaskAgentClient.GetDeploymentGroups(ctx, args)
		if err != nil {
			return nil, err
		}
		if pageResp == nil {
			return results, nil
		}
		results = append(results, pageResp.Value...)
		token := pageResp.ContinuationToken
		if token == "" {
			return results, nil
		}
		if args.ContinuationToken != nil && *args.ContinuationToken == token {
			return nil, fmt.Errorf("the service returned the continuation token %q twice", token)
		}
		args.ContinuationToken = &token
	}
	return nil, fmt.Errorf("more than %d pages of deployment groups", deploymentGroupsMaxPages)
}

// deploymentGroupsListArgs builds the request arguments from the configured filters.
func deploymentGroupsListArgs(ctx context.Context, model deploymentGroupsDataModel) (taskagent.GetDeploymentGroupsArgs, diag.Diagnostics) {
	projectID := model.ProjectID.ValueString()
	args := taskagent.GetDeploymentGroupsArgs{Project: &projectID}

	if !model.Name.IsNull() && !model.Name.IsUnknown() {
		name := model.Name.ValueString()
		args.Name = &name
	}
	if !model.ActionFilter.IsNull() && !model.ActionFilter.IsUnknown() {
		filter := taskagent.DeploymentGroupActionFilter(model.ActionFilter.ValueString())
		args.ActionFilter = &filter
	}
	if !model.Expand.IsNull() && !model.Expand.IsUnknown() {
		expand := taskagent.DeploymentGroupExpands(model.Expand.ValueString())
		args.Expand = &expand
	}

	var diags diag.Diagnostics
	if !model.Ids.IsNull() && !model.Ids.IsUnknown() {
		var raw []int64
		diags.Append(model.Ids.ElementsAs(ctx, &raw, false)...)
		if diags.HasError() {
			return args, diags
		}
		sort.Slice(raw, func(i, j int) bool { return raw[i] < raw[j] })
		ids := make([]int, 0, len(raw))
		for _, id := range raw {
			ids = append(ids, int(id))
		}
		args.Ids = &ids
	}
	return args, diags
}

// flattenDeploymentGroupsFramework converts the API deployment groups into the
// deployment_groups attribute value.
func flattenDeploymentGroupsFramework(groups []taskagent.DeploymentGroup) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	objType := types.ObjectType{AttrTypes: deploymentGroupsItemAttrTypes}

	values := make([]attr.Value, 0, len(groups))
	for _, g := range groups {
		id, name, description, poolID, machineCount := types.Int64Null(), types.StringNull(), types.StringValue(""), types.Int64Null(), types.Int64Value(0)
		if g.Id != nil {
			id = types.Int64Value(int64(*g.Id))
		}
		if g.Name != nil {
			name = types.StringValue(*g.Name)
		}
		if g.Description != nil {
			description = types.StringValue(*g.Description)
		}
		if g.Pool != nil && g.Pool.Id != nil {
			poolID = types.Int64Value(int64(*g.Pool.Id))
		}
		if g.MachineCount != nil {
			machineCount = types.Int64Value(int64(*g.MachineCount))
		}

		tags := []attr.Value{}
		if g.MachineTags != nil {
			for _, tag := range *g.MachineTags {
				tags = append(tags, types.StringValue(tag))
			}
		}
		tagList, d := types.ListValue(types.StringType, tags)
		diags.Append(d...)

		obj, d := types.ObjectValue(deploymentGroupsItemAttrTypes, map[string]attr.Value{
			"id":            id,
			"name":          name,
			"description":   description,
			"pool_id":       poolID,
			"machine_count": machineCount,
			"machine_tags":  tagList,
		})
		diags.Append(d...)
		values = append(values, obj)
	}
	if diags.HasError() {
		return types.ListNull(objType), diags
	}

	list, d := types.ListValue(objType, values)
	diags.Append(d...)
	return list, diags
}
