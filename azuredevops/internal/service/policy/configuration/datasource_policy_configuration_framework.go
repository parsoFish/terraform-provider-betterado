package configuration

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

var (
	_ datasource.DataSource              = (*policyConfigurationDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*policyConfigurationDataSource)(nil)

	policyConfigurationIDRegexp = policyConfigurationPositiveIntegerRegexp()
)

// policyConfigurationDataSource is the framework implementation of the
// betterado_policy_configuration data source: any single policy configuration
// of a project, whatever its policy type.
type policyConfigurationDataSource struct {
	policyConfigurationDataSourceBase
}

// NewPolicyConfigurationDataSource returns the betterado_policy_configuration data source.
func NewPolicyConfigurationDataSource() datasource.DataSource {
	return &policyConfigurationDataSource{}
}

type policyConfigurationDataModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	TypeID              types.String `tfsdk:"type_id"`
	TypeDisplayName     types.String `tfsdk:"type_display_name"`
	Enabled             types.Bool   `tfsdk:"enabled"`
	Blocking            types.Bool   `tfsdk:"blocking"`
	IsEnterpriseManaged types.Bool   `tfsdk:"is_enterprise_managed"`
	IsDeleted           types.Bool   `tfsdk:"is_deleted"`
	Revision            types.Int64  `tfsdk:"revision"`
	CreatedBy           types.String `tfsdk:"created_by"`
	CreatedDate         types.String `tfsdk:"created_date"`
	Settings            types.String `tfsdk:"settings"`
}

func (d *policyConfigurationDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_policy_configuration"
}

func (d *policyConfigurationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := policyConfigurationCommonAttributes()
	attrs["id"] = schema.StringAttribute{
		Required:    true,
		Description: "The ID of the policy configuration.",
		Validators: []validator.String{
			stringvalidator.RegexMatches(policyConfigurationIDRegexp, "must be a positive integer"),
		},
	}
	attrs["project_id"] = schema.StringAttribute{
		Required:    true,
		Description: "The ID or name of the project the policy configuration belongs to.",
		Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
	}
	attrs["revision"] = schema.Int64Attribute{
		Computed:    true,
		Description: "The current revision number of the policy configuration.",
	}
	resp.Schema = schema.Schema{
		Description: "Reads one policy configuration of a project, whatever its policy type: its type, enabled and blocking flags, revision, creator and its settings as a JSON document.",
		Attributes:  attrs,
	}
}

func (d *policyConfigurationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model policyConfigurationDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	configurationID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil || configurationID < 1 {
		resp.Diagnostics.AddError("Invalid policy configuration ID",
			fmt.Sprintf("the policy configuration ID %q is not a positive integer", model.ID.ValueString()))
		return
	}
	projectID := model.ProjectID.ValueString()

	pc, err := d.client.PolicyClient.GetPolicyConfiguration(d.client.Ctx, policy.GetPolicyConfigurationArgs{
		Project: &projectID, ConfigurationId: &configurationID,
	})
	if utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Policy configuration not found",
			fmt.Sprintf("project %q has no policy configuration %d", projectID, configurationID))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading policy configuration", err.Error())
		return
	}
	view, err := policyConfigurationViewOf(pc)
	if err != nil {
		resp.Diagnostics.AddError("Error reading policy configuration", err.Error())
		return
	}

	model.TypeID = view.TypeID
	model.TypeDisplayName = view.TypeDisplayName
	model.Enabled = view.Enabled
	model.Blocking = view.Blocking
	model.IsEnterpriseManaged = view.IsEnterpriseManaged
	model.IsDeleted = view.IsDeleted
	model.Revision = view.Revision
	model.CreatedBy = view.CreatedBy
	model.CreatedDate = view.CreatedDate
	model.Settings = view.Settings
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
