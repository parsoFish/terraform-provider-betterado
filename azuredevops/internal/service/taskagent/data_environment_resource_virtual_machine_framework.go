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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/environmentvm"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*EnvironmentResourceVirtualMachineDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*EnvironmentResourceVirtualMachineDataSource)(nil)
)

// EnvironmentResourceVirtualMachineDataSource is the terraform-plugin-framework
// data source for betterado_environment_resource_virtual_machine.
type EnvironmentResourceVirtualMachineDataSource struct {
	client *client.AggregatedClient
}

// NewEnvironmentResourceVirtualMachineDataSource returns a new framework data
// source for betterado_environment_resource_virtual_machine.
func NewEnvironmentResourceVirtualMachineDataSource() datasource.DataSource {
	return &EnvironmentResourceVirtualMachineDataSource{}
}

// environmentResourceVirtualMachineDataModel is the tfsdk model of the data source.
type environmentResourceVirtualMachineDataModel struct {
	ID            types.String `tfsdk:"id"`
	ProjectID     types.String `tfsdk:"project_id"`
	EnvironmentID types.Int64  `tfsdk:"environment_id"`
	ResourceID    types.Int64  `tfsdk:"resource_id"`
	Name          types.String `tfsdk:"name"`
	AgentID       types.Int64  `tfsdk:"agent_id"`
	AgentName     types.String `tfsdk:"agent_name"`
	AgentVersion  types.String `tfsdk:"agent_version"`
	Tags          types.Set    `tfsdk:"tags"`
	PoolID        types.Int64  `tfsdk:"pool_id"`
}

func (d *EnvironmentResourceVirtualMachineDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environment_resource_virtual_machine"
}

func (d *EnvironmentResourceVirtualMachineDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing virtual machine resource of an Azure DevOps Environment.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the virtual machine resource.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
			},
			"environment_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the environment the machine belongs to.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"resource_id": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the virtual machine resource to look up. Exactly one of resource_id and name must be set.",
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
					int64validator.ExactlyOneOf(path.MatchRoot("name")),
				},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the virtual machine resource to look up. Exactly one of resource_id and name must be set.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.ExactlyOneOf(path.MatchRoot("resource_id")),
				},
			},
			"agent_id": schema.Int64Attribute{
				Computed:    true,
				Description: "The ID of the agent registered on the machine.",
			},
			"agent_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the agent registered on the machine.",
			},
			"agent_version": schema.StringAttribute{
				Computed:    true,
				Description: "The version of the agent registered on the machine.",
			},
			"tags": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Tags of the virtual machine resource.",
			},
			"pool_id": schema.Int64Attribute{
				Computed:    true,
				Description: "The ID of the agent pool that backs the virtual machines of the environment.",
			},
		},
	}
}

func (d *EnvironmentResourceVirtualMachineDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = environmentVMConfigure(req.ProviderData, &resp.Diagnostics)
}

func (d *EnvironmentResourceVirtualMachineDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model environmentResourceVirtualMachineDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project, environmentID := model.ProjectID.ValueString(), int(model.EnvironmentID.ValueInt64())

	// The service answers a single-machine GET with 501 Not Implemented, so the
	// environment's machine list is searched.
	machines, err := d.client.EnvironmentVMClient.ListVirtualMachineResources(d.client.Ctx, project, environmentID)
	if err != nil {
		if environmentVMIsNotFound(err) {
			resp.Diagnostics.AddError("Environment not found",
				fmt.Sprintf("environment %d not found in project %s", environmentID, project))
			return
		}
		resp.Diagnostics.AddError("Error reading virtual machine resources",
			fmt.Sprintf("listing the machines of environment %d: %+v", environmentID, err))
		return
	}

	byID := !model.ResourceID.IsNull() && !model.ResourceID.IsUnknown()
	var matches []taskagent.VirtualMachineResource
	for _, machine := range machines {
		switch {
		case byID && machine.Id != nil && int64(*machine.Id) == model.ResourceID.ValueInt64():
			matches = append(matches, machine)
		case !byID && machine.Name != nil && *machine.Name == model.Name.ValueString():
			matches = append(matches, machine)
		}
	}
	selector := fmt.Sprintf("named %q", model.Name.ValueString())
	if byID {
		selector = fmt.Sprintf("with id %d", model.ResourceID.ValueInt64())
	}
	switch len(matches) {
	case 0:
		resp.Diagnostics.AddError("Virtual machine resource not found",
			fmt.Sprintf("environment %d of project %s has no virtual machine resource %s", environmentID, project, selector))
		return
	case 1:
	default:
		resp.Diagnostics.AddError("Ambiguous virtual machine resource",
			fmt.Sprintf("environment %d has %d virtual machine resources %s: set resource_id instead", environmentID, len(matches), selector))
		return
	}
	machine := matches[0]
	if machine.Id == nil {
		resp.Diagnostics.AddError("Error reading virtual machine resources", "the service returned a machine without an id")
		return
	}

	model.ID = types.StringValue(strconv.Itoa(*machine.Id))
	model.ResourceID = types.Int64Value(int64(*machine.Id))
	model.Name = types.StringValue(converter.ToString(machine.Name, ""))
	model.AgentID, model.AgentName, model.AgentVersion = types.Int64Null(), types.StringNull(), types.StringNull()
	if agent := machine.Agent; agent != nil {
		if agent.Id != nil {
			model.AgentID = types.Int64Value(int64(*agent.Id))
		}
		model.AgentName = types.StringPointerValue(agent.Name)
		model.AgentVersion = types.StringPointerValue(agent.Version)
	}
	tags, diags := environmentVMTagSet(machine.Tags)
	resp.Diagnostics.Append(diags...)
	model.Tags = tags

	model.PoolID = types.Int64Null()
	pool, err := d.client.EnvironmentVMClient.GetVirtualMachinePool(d.client.Ctx, project, environmentID)
	switch {
	case err == nil:
		if pool != nil && pool.Id != nil {
			model.PoolID = types.Int64Value(int64(*pool.Id))
		}
	case environmentvm.IsPoolNotConfigured(err):
	default:
		resp.Diagnostics.AddError("Error reading the virtual machine pool of the environment",
			fmt.Sprintf("looking up the pool of environment %d: %+v", environmentID, err))
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
