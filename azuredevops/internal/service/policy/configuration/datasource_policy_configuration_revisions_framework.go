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
	_ datasource.DataSource              = (*policyConfigurationRevisionsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*policyConfigurationRevisionsDataSource)(nil)
)

// policyConfigurationRevisionsDataSource is the framework implementation of the
// betterado_policy_configuration_revisions data source: the revision history
// of a policy configuration.
type policyConfigurationRevisionsDataSource struct {
	policyConfigurationDataSourceBase
}

// NewPolicyConfigurationRevisionsDataSource returns the betterado_policy_configuration_revisions data source.
func NewPolicyConfigurationRevisionsDataSource() datasource.DataSource {
	return &policyConfigurationRevisionsDataSource{}
}

type policyConfigurationRevisionsDataModel struct {
	ID              types.String `tfsdk:"id"`
	ProjectID       types.String `tfsdk:"project_id"`
	ConfigurationID types.Int64  `tfsdk:"configuration_id"`
	Top             types.Int64  `tfsdk:"top"`
	Skip            types.Int64  `tfsdk:"skip"`
	Revisions       types.List   `tfsdk:"revisions"`
}

func (d *policyConfigurationRevisionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_policy_configuration_revisions"
}

func (d *policyConfigurationRevisionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	itemAttrs := policyConfigurationCommonAttributes()
	itemAttrs["revision"] = schema.Int64Attribute{
		Computed:    true,
		Description: "The revision number.",
	}
	resp.Schema = schema.Schema{
		Description: "Lists the revision history of a policy configuration, as the service returns it (newest revision first).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<configuration_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project the policy configuration belongs to.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"configuration_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the policy configuration.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"top": schema.Int64Attribute{
				Optional:    true,
				Description: "The number of revisions to retrieve. Unset leaves the service's default page size.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"skip": schema.Int64Attribute{
				Optional:    true,
				Description: "The number of revisions to skip, for paging with `top`.",
				Validators:  []validator.Int64{int64validator.AtLeast(0)},
			},
			"revisions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The revisions of the policy configuration.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: itemAttrs,
				},
			},
		},
	}
}

func (d *policyConfigurationRevisionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model policyConfigurationRevisionsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := model.ProjectID.ValueString()
	configurationID := int(model.ConfigurationID.ValueInt64())

	args := policy.GetPolicyConfigurationRevisionsArgs{Project: &projectID, ConfigurationId: &configurationID}
	if !model.Top.IsNull() {
		top := int(model.Top.ValueInt64())
		args.Top = &top
	}
	if !model.Skip.IsNull() {
		skip := int(model.Skip.ValueInt64())
		args.Skip = &skip
	}
	revisions, err := d.client.PolicyClient.GetPolicyConfigurationRevisions(d.client.Ctx, args)
	if utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Policy configuration not found",
			fmt.Sprintf("project %q has no policy configuration %d", projectID, configurationID))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading policy configuration revisions", err.Error())
		return
	}

	items := []policyConfigurationRevisionItemModel{}
	if revisions != nil {
		for i := range *revisions {
			view, err := policyConfigurationViewOf(&(*revisions)[i])
			if err != nil {
				resp.Diagnostics.AddError("Error reading policy configuration revisions",
					fmt.Sprintf("revision entry %d: %s", i, err))
				return
			}
			items = append(items, policyConfigurationRevisionItemOf(view))
		}
	}
	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: policyConfigurationRevisionItemAttrTypes()}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(fmt.Sprintf("%s/%d", projectID, configurationID))
	model.Revisions = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
