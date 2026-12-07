package taskagent

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*EnvironmentVirtualMachineGroupDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*EnvironmentVirtualMachineGroupDataSource)(nil)
)

// EnvironmentVirtualMachineGroupDataSource is the terraform-plugin-framework
// data source for betterado_environment_virtual_machine_group.
type EnvironmentVirtualMachineGroupDataSource struct {
	client *client.AggregatedClient
}

// NewEnvironmentVirtualMachineGroupDataSource returns a new framework data source
// for betterado_environment_virtual_machine_group.
func NewEnvironmentVirtualMachineGroupDataSource() datasource.DataSource {
	return &EnvironmentVirtualMachineGroupDataSource{}
}

// environmentVirtualMachineGroupDataModel is the tfsdk model of the data source.
type environmentVirtualMachineGroupDataModel struct {
	ID              types.String `tfsdk:"id"`
	ProjectID       types.String `tfsdk:"project_id"`
	EnvironmentID   types.Int64  `tfsdk:"environment_id"`
	GroupID         types.Int64  `tfsdk:"group_id"`
	Name            types.String `tfsdk:"name"`
	PoolID          types.Int64  `tfsdk:"pool_id"`
	VirtualMachines types.List   `tfsdk:"virtual_machines"`
}

func (d *EnvironmentVirtualMachineGroupDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environment_virtual_machine_group"
}

func (d *EnvironmentVirtualMachineGroupDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing virtual machine group of an Azure DevOps Environment.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the virtual machine group.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
			},
			"environment_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the environment the group belongs to.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"group_id": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the virtual machine group to look up. Exactly one of group_id and name must be set.",
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
					int64validator.ExactlyOneOf(path.MatchRoot("name")),
				},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the virtual machine group to look up. Exactly one of group_id and name must be set.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.ExactlyOneOf(path.MatchRoot("group_id")),
				},
			},
			"pool_id": schema.Int64Attribute{
				Computed:    true,
				Description: "The ID of the agent pool that backs the group.",
			},
			"virtual_machines": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The machines registered in the group, ordered by id.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: environmentVMMachineDataAttributes(),
				},
			},
		},
	}
}

func (d *EnvironmentVirtualMachineGroupDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = environmentVMConfigure(req.ProviderData, &resp.Diagnostics)
}

func (d *EnvironmentVirtualMachineGroupDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model environmentVirtualMachineGroupDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project, environmentID := model.ProjectID.ValueString(), int(model.EnvironmentID.ValueInt64())

	var groupID int
	if !model.GroupID.IsNull() && !model.GroupID.IsUnknown() {
		groupID = int(model.GroupID.ValueInt64())
	} else {
		found, err := d.groupIDByName(project, environmentID, model.Name.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Virtual machine group not found", err.Error())
			return
		}
		groupID = found
	}

	group, err := d.client.EnvironmentVMClient.GetVirtualMachineGroup(d.client.Ctx, project, environmentID, groupID)
	if err != nil {
		if environmentVMIsNotFound(err) {
			resp.Diagnostics.AddError("Virtual machine group not found",
				fmt.Sprintf("environment %d of project %s has no virtual machine group with id %d", environmentID, project, groupID))
			return
		}
		resp.Diagnostics.AddError("Error reading virtual machine group",
			fmt.Sprintf("looking up group %d in environment %d: %+v", groupID, environmentID, err))
		return
	}
	machines, err := d.client.EnvironmentVMClient.ListGroupVirtualMachines(d.client.Ctx, project, environmentID, groupID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the virtual machines of a group",
			fmt.Sprintf("listing machines of group %d: %+v", groupID, err))
		return
	}

	model.ID = types.StringValue(strconv.Itoa(groupID))
	model.GroupID = types.Int64Value(int64(groupID))
	model.Name = types.StringValue(converter.ToString(group.Name, ""))
	model.PoolID = types.Int64Null()
	if group.PoolId != nil {
		model.PoolID = types.Int64Value(int64(*group.PoolId))
	}
	list, diags := environmentVMFlattenMachines(machines)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.VirtualMachines = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// groupIDByName finds the id of the virtual machine group with the given name
// among the resource references of the environment. A group is a resource of
// type virtualMachine; the service cannot list groups directly.
func (d *EnvironmentVirtualMachineGroupDataSource) groupIDByName(project string, environmentID int, name string) (int, error) {
	env, err := d.client.TaskAgentClient.GetEnvironmentById(d.client.Ctx, taskagent.GetEnvironmentByIdArgs{
		EnvironmentId: &environmentID,
		Project:       &project,
		Expands:       &environmentExpandResources,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) || environmentVMIsNotFound(err) {
			return 0, fmt.Errorf("environment %d not found in project %s", environmentID, project)
		}
		return 0, fmt.Errorf("reading environment %d: %+v", environmentID, err)
	}
	ids := []int{}
	if env.Resources != nil {
		for _, ref := range *env.Resources {
			if ref.Id == nil || ref.Name == nil || ref.Type == nil {
				continue
			}
			if *ref.Type == taskagent.EnvironmentResourceTypeValues.VirtualMachine && *ref.Name == name {
				ids = append(ids, *ref.Id)
			}
		}
	}
	switch len(ids) {
	case 0:
		return 0, fmt.Errorf("environment %d has no virtual machine group named %q", environmentID, name)
	case 1:
		return ids[0], nil
	default:
		return 0, fmt.Errorf("environment %d has %d virtual machine resources named %q: set group_id instead", environmentID, len(ids), name)
	}
}
