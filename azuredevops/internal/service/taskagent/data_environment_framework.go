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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = (*EnvironmentDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*EnvironmentDataSource)(nil)
)

// EnvironmentDataSource is the terraform-plugin-framework data source for
// betterado_environment.
type EnvironmentDataSource struct {
	client *client.AggregatedClient
}

// NewEnvironmentDataSource returns a new framework data source for betterado_environment.
func NewEnvironmentDataSource() datasource.DataSource {
	return &EnvironmentDataSource{}
}

// environmentDataModel is the tfsdk model for the betterado_environment data source.
type environmentDataModel struct {
	ID            types.String `tfsdk:"id"`
	ProjectID     types.String `tfsdk:"project_id"`
	EnvironmentID types.Int64  `tfsdk:"environment_id"`
	Name          types.String `tfsdk:"name"`
	Description   types.String `tfsdk:"description"`

	CreatedBy      types.String `tfsdk:"created_by"`
	CreatedOn      types.String `tfsdk:"created_on"`
	LastModifiedBy types.String `tfsdk:"last_modified_by"`
	LastModifiedOn types.String `tfsdk:"last_modified_on"`
	Resources      types.List   `tfsdk:"resources"`
}

func (d *EnvironmentDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environment"
}

func (d *EnvironmentDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing Azure DevOps Environment.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the environment.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"environment_id": schema.Int64Attribute{
				Optional:    true,
				Description: "The ID of the environment to look up. Exactly one of environment_id and name must be set.",
				Validators: []validator.Int64{
					int64validator.AtLeast(0),
					int64validator.ExactlyOneOf(path.MatchRoot("name")),
				},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the environment. Exactly one of environment_id and name must be set.",
				Validators: []validator.String{
					environmentNonBlankValidator(),
					stringvalidator.ExactlyOneOf(path.MatchRoot("environment_id")),
				},
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The description of the environment.",
			},
			"created_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that created the environment.",
			},
			"created_on": schema.StringAttribute{
				Computed:    true,
				Description: "The creation time of the environment (RFC 3339, UTC).",
			},
			"last_modified_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that last modified the environment.",
			},
			"last_modified_on": schema.StringAttribute{
				Computed:    true,
				Description: "The last modification time of the environment (RFC 3339, UTC).",
			},
			"resources": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The resources registered in the environment (for example Kubernetes or virtual machine resources), ordered by id.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.Int64Attribute{
							Computed:    true,
							Description: "The ID of the resource.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the resource.",
						},
						"type": schema.StringAttribute{
							Computed:    true,
							Description: "The type of the resource, for example kubernetes or virtualMachine.",
						},
						"tags": schema.SetAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The tags of the resource.",
						},
					},
				},
			},
		},
	}
}

func (d *EnvironmentDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *EnvironmentDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model environmentDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()

	var env *taskagent.EnvironmentInstance

	if !model.EnvironmentID.IsNull() && !model.EnvironmentID.IsUnknown() {
		envID := int(model.EnvironmentID.ValueInt64())
		result, err := d.client.TaskAgentClient.GetEnvironmentById(d.client.Ctx, taskagent.GetEnvironmentByIdArgs{
			EnvironmentId: &envID,
			Project:       &projectID,
			Expands:       &environmentExpandResources,
		})
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				resp.Diagnostics.AddError("Environment not found",
					fmt.Sprintf("Environment with ID %d not found in project %s", envID, projectID))
				return
			}
			resp.Diagnostics.AddError("Error reading environment",
				fmt.Sprintf("reading environment by ID: %+v", err))
			return
		}
		env = result
	} else {
		name := model.Name.ValueString()
		response, err := d.client.TaskAgentClient.GetEnvironments(d.client.Ctx, taskagent.GetEnvironmentsArgs{
			Name:    converter.String(name),
			Project: &projectID,
			Top:     converter.Int(1),
		})
		if err != nil {
			resp.Diagnostics.AddError("Error reading environments",
				fmt.Sprintf("listing environments: %+v", err))
			return
		}
		if len(response.Value) == 0 {
			resp.Diagnostics.AddError("Environment not found",
				fmt.Sprintf("Unable to find environment with name: %s", name))
			return
		}
		if response.Value[0].Id == nil {
			resp.Diagnostics.AddError("Error reading environments",
				fmt.Sprintf("the environment %q was returned without an id", name))
			return
		}
		// The list endpoint cannot expand resource references: fetch the environment itself.
		envID := *response.Value[0].Id
		result, err := d.client.TaskAgentClient.GetEnvironmentById(d.client.Ctx, taskagent.GetEnvironmentByIdArgs{
			EnvironmentId: &envID,
			Project:       &projectID,
			Expands:       &environmentExpandResources,
		})
		if err != nil {
			resp.Diagnostics.AddError("Error reading environment",
				fmt.Sprintf("reading environment %d by name %q: %+v", envID, name, err))
			return
		}
		env = result
	}

	model.ID = types.StringValue(strconv.Itoa(*env.Id))
	model.EnvironmentID = types.Int64Value(int64(*env.Id))
	if env.Name != nil {
		model.Name = types.StringValue(*env.Name)
	}
	model.Description = types.StringValue(converter.ToString(env.Description, ""))
	if env.Project != nil && env.Project.Id != nil {
		model.ProjectID = types.StringValue(env.Project.Id.String())
	}

	computed, diags := flattenEnvironmentComputed(env)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.CreatedBy = computed.CreatedBy
	model.CreatedOn = computed.CreatedOn
	model.LastModifiedBy = computed.LastModifiedBy
	model.LastModifiedOn = computed.LastModifiedOn
	model.Resources = computed.Resources

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
