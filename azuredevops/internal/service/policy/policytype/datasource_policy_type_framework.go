package policytype

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*PolicyTypeDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*PolicyTypeDataSource)(nil)
)

// PolicyTypeDataSource is the framework data source for betterado_policy_type:
// one policy type, looked up by its ID.
type PolicyTypeDataSource struct {
	client *client.AggregatedClient
}

// policyTypeDataSourceModel is the Terraform model of betterado_policy_type.
type policyTypeDataSourceModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	DisplayName types.String `tfsdk:"display_name"`
	Description types.String `tfsdk:"description"`
}

// NewPolicyTypeDataSource returns a new datasource.DataSource for betterado_policy_type.
func NewPolicyTypeDataSource() datasource.DataSource {
	return &PolicyTypeDataSource{}
}

func (d *PolicyTypeDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_policy_type"
}

func (d *PolicyTypeDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = policyTypeClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *PolicyTypeDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads one policy type, by its ID. Policy types are the kinds of policy a project can configure (minimum number of reviewers, build, status, and so on).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Required:    true,
				Description: "The ID (a GUID) of the policy type.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project the policy type is read from.",
			},
			"display_name": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the policy type.",
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The detailed description of the policy type.",
			},
		},
	}
}

func (d *PolicyTypeDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model policyTypeDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	typeID, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(pathID, "Invalid policy type ID",
			fmt.Sprintf("id must be the GUID of a policy type, got %q", model.ID.ValueString()))
		return
	}
	projectID := model.ProjectID.ValueString()

	pt, err := d.client.PolicyClient.GetPolicyType(d.client.Ctx, policy.GetPolicyTypeArgs{
		Project: &projectID,
		TypeId:  &typeID,
	})
	if utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Policy type not found",
			fmt.Sprintf("policy type %s not found in project %s", typeID, projectID))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading policy type", err.Error())
		return
	}
	if pt == nil {
		resp.Diagnostics.AddError("Error reading policy type",
			fmt.Sprintf("the service returned no policy type %s in project %s", typeID, projectID))
		return
	}

	out := flattenPolicyType(pt)
	model.DisplayName = out.DisplayName
	model.Description = out.Description
	if pt.Id != nil {
		model.ID = types.StringValue(pt.Id.String())
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
