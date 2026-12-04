package policytype

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*PolicyTypesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*PolicyTypesDataSource)(nil)
)

// PolicyTypesDataSource is the framework data source for betterado_policy_types:
// every policy type available in a project.
type PolicyTypesDataSource struct {
	client *client.AggregatedClient
}

// policyTypesDataSourceModel is the Terraform model of betterado_policy_types.
type policyTypesDataSourceModel struct {
	ID          types.String       `tfsdk:"id"`
	ProjectID   types.String       `tfsdk:"project_id"`
	PolicyTypes []policyTypeObject `tfsdk:"policy_types"`
}

// NewPolicyTypesDataSource returns a new datasource.DataSource for betterado_policy_types.
func NewPolicyTypesDataSource() datasource.DataSource {
	return &PolicyTypesDataSource{}
}

func (d *PolicyTypesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_policy_types"
}

func (d *PolicyTypesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = policyTypeClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *PolicyTypesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists every policy type available in a project, so a policy configuration can be matched to its type by display name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the project the policy types were read from.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project the policy types are read from.",
			},
			"policy_types": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The policy types, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":           schema.StringAttribute{Computed: true, Description: "The ID (a GUID) of the policy type."},
						"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the policy type."},
						"description":  schema.StringAttribute{Computed: true, Description: "The detailed description of the policy type."},
					},
				},
			},
		},
	}
}

func (d *PolicyTypesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model policyTypesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := model.ProjectID.ValueString()

	got, err := d.client.PolicyClient.GetPolicyTypes(d.client.Ctx, policy.GetPolicyTypesArgs{Project: &projectID})
	if err != nil {
		resp.Diagnostics.AddError("Error reading policy types",
			fmt.Sprintf("listing policy types of project %s: %s", projectID, err))
		return
	}

	model.ID = types.StringValue(projectID)
	model.PolicyTypes = []policyTypeObject{}
	if got != nil {
		for i := range *got {
			model.PolicyTypes = append(model.PolicyTypes, flattenPolicyType(&(*got)[i]))
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
