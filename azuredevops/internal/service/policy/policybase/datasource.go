package policybase

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

var (
	_ datasource.DataSource              = (*policyDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*policyDataSource)(nil)
)

// policyDataSource reads one configuration of a policy type, decoded to the
// attributes of the matching resource.
type policyDataSource struct {
	spec      Spec
	client    *client.AggregatedClient
	attrTypes map[string]attr.Type
}

// NewDataSource returns the data source of a policy type.
func NewDataSource(spec Spec) datasource.DataSource {
	return &policyDataSource{spec: spec, attrTypes: spec.dataAttrTypes()}
}

func (d *policyDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + d.spec.TypeSuffix
}

func (d *policyDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *policyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = d.spec.dataSchema()
}

func (d *policyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	config, diags := load(ctx, req.Config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	spec := d.spec

	rawID := config.String(attrID).ValueString()
	policyID, err := strconv.Atoi(rawID)
	switch {
	case spec.DataRequiresPositiveID && (err != nil || policyID < 1):
		resp.Diagnostics.AddError("Invalid policy ID",
			fmt.Sprintf("the policy configuration ID %q is not a positive integer", rawID))
		return
	case err != nil:
		resp.Diagnostics.AddError("Invalid policy ID",
			fmt.Sprintf("id must be the integer ID of a policy configuration, got %q", rawID))
		return
	}
	projectID := config.String(attrProjectID).ValueString()

	cfg, err := d.client.PolicyClient.GetPolicyConfiguration(d.client.Ctx, policy.GetPolicyConfigurationArgs{
		Project: &projectID, ConfigurationId: &policyID,
	})
	if utils.ResponseWasNotFound(err) {
		if spec.DataRequiresPositiveID {
			resp.Diagnostics.AddError("Policy configuration not found",
				fmt.Sprintf("project %q has no policy configuration %d", projectID, policyID))
			return
		}
		resp.Diagnostics.AddError("Policy configuration not found",
			fmt.Sprintf("policy configuration %d not found in project %s", policyID, projectID))
		return
	}
	if err == nil && !spec.DataRequiresPositiveID && cfg != nil && cfg.IsDeleted != nil && *cfg.IsDeleted {
		resp.Diagnostics.AddError("Policy configuration not found",
			fmt.Sprintf("policy configuration %d not found in project %s", policyID, projectID))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+spec.Subject, err.Error())
		return
	}
	if spec.RefuseOtherType == nil && (cfg == nil || cfg.Type == nil || cfg.Type.Id == nil || *cfg.Type.Id != spec.TypeID) {
		resp.Diagnostics.AddError("Wrong policy type",
			fmt.Sprintf("policy configuration %d is not a %s policy (type %s)", policyID, spec.Noun, spec.TypeID))
		return
	}

	values, diags := spec.Flatten(ctx, config, cfg, projectID)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(store(ctx, &resp.State, d.attrTypes, values)...)
}
