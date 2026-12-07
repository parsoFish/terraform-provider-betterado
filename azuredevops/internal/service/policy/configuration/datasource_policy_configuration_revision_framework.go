package configuration

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

var (
	_ datasource.DataSource              = (*policyConfigurationRevisionDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*policyConfigurationRevisionDataSource)(nil)
)

// policyConfigurationRevisionDataSource is the framework implementation of the
// betterado_policy_configuration_revision data source: one historical revision
// of a policy configuration.
type policyConfigurationRevisionDataSource struct {
	policyConfigurationDataSourceBase
}

// NewPolicyConfigurationRevisionDataSource returns the betterado_policy_configuration_revision data source.
func NewPolicyConfigurationRevisionDataSource() datasource.DataSource {
	return &policyConfigurationRevisionDataSource{}
}

type policyConfigurationRevisionDataModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	ConfigurationID     types.Int64  `tfsdk:"configuration_id"`
	Revision            types.Int64  `tfsdk:"revision"`
	TypeID              types.String `tfsdk:"type_id"`
	TypeDisplayName     types.String `tfsdk:"type_display_name"`
	Enabled             types.Bool   `tfsdk:"enabled"`
	Blocking            types.Bool   `tfsdk:"blocking"`
	IsEnterpriseManaged types.Bool   `tfsdk:"is_enterprise_managed"`
	IsDeleted           types.Bool   `tfsdk:"is_deleted"`
	CreatedBy           types.String `tfsdk:"created_by"`
	CreatedDate         types.String `tfsdk:"created_date"`
	Settings            types.String `tfsdk:"settings"`
}

func (d *policyConfigurationRevisionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_policy_configuration_revision"
}

func (d *policyConfigurationRevisionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := policyConfigurationCommonAttributes()
	attrs["id"] = schema.StringAttribute{
		Computed:    true,
		Description: "`<project_id>/<configuration_id>/<revision>`.",
	}
	attrs["project_id"] = schema.StringAttribute{
		Required:    true,
		Description: "The ID or name of the project the policy configuration belongs to.",
		Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
	}
	attrs["configuration_id"] = schema.Int64Attribute{
		Required:    true,
		Description: "The ID of the policy configuration.",
		Validators:  []validator.Int64{int64validator.AtLeast(1)},
	}
	attrs["revision"] = schema.Int64Attribute{
		Required:    true,
		Description: "The revision number to read.",
		Validators:  []validator.Int64{int64validator.AtLeast(1)},
	}
	resp.Schema = schema.Schema{
		Description: "Reads one historical revision of a policy configuration.",
		Attributes:  attrs,
	}
}

func (d *policyConfigurationRevisionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model policyConfigurationRevisionDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := model.ProjectID.ValueString()
	configurationID := int(model.ConfigurationID.ValueInt64())
	revision := int(model.Revision.ValueInt64())

	pc, err := d.client.PolicyClient.GetPolicyConfigurationRevision(d.client.Ctx, policy.GetPolicyConfigurationRevisionArgs{
		Project: &projectID, ConfigurationId: &configurationID, RevisionId: &revision,
	})
	if utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Policy configuration revision not found",
			fmt.Sprintf("project %q has no revision %d of policy configuration %d", projectID, revision, configurationID))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading policy configuration revision", err.Error())
		return
	}
	view, err := policyConfigurationViewOf(pc)
	if err != nil {
		resp.Diagnostics.AddError("Error reading policy configuration revision", err.Error())
		return
	}

	model.ID = types.StringValue(fmt.Sprintf("%s/%d/%d", projectID, configurationID, revision))
	model.TypeID = view.TypeID
	model.TypeDisplayName = view.TypeDisplayName
	model.Enabled = view.Enabled
	model.Blocking = view.Blocking
	model.IsEnterpriseManaged = view.IsEnterpriseManaged
	model.IsDeleted = view.IsDeleted
	model.CreatedBy = view.CreatedBy
	model.CreatedDate = view.CreatedDate
	model.Settings = view.Settings
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
