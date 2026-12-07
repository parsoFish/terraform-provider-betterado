package tenantpolicy

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TenantPolicyDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TenantPolicyDataSource)(nil)
)

// NewTenantPolicyDataSource is the constructor for the framework provider.
func NewTenantPolicyDataSource() datasource.DataSource {
	return &TenantPolicyDataSource{}
}

// TenantPolicyDataSource is the terraform-plugin-framework implementation of
// the betterado_tenant_policy data source.
type TenantPolicyDataSource struct {
	client *client.AggregatedClient
}

type tenantPolicyValueDataModel struct {
	ID         types.String `tfsdk:"id"`
	PolicyName types.String `tfsdk:"policy_name"`
	IsSet      types.Bool   `tfsdk:"is_set"`
	Value      types.Bool   `tfsdk:"value"`
}

func (d *TenantPolicyDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tenant_policy"
}

func (d *TenantPolicyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the value of one tenant policy of the Microsoft Entra tenant that backs the organization, such as `Policy.AllowOrgAccessOutsideTenant`. " +
			"An organization that is not backed by an Entra tenant has no value for any tenant policy.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The policy name."},
			"policy_name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the tenant policy, for example `Policy.AllowOrgAccessOutsideTenant`.",
				Validators:  []validator.String{stringvalidator.RegexMatches(tenantPolicyValueNamePattern, "must look like Policy.<Name>")},
			},
			"is_set": schema.BoolAttribute{
				Computed:    true,
				Description: "True when the tenant has set a value for the policy.",
			},
			"value": schema.BoolAttribute{
				Computed:    true,
				Description: "The value the tenant set. It is null while `is_set` is false.",
			},
		},
	}
}

func (d *TenantPolicyDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *TenantPolicyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config tenantPolicyValueDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tc, err := tenantPolicyValueClient(d.client)
	if err != nil {
		resp.Diagnostics.AddError("Provider not configured", err.Error())
		return
	}
	name := config.PolicyName.ValueString()
	policy, err := tc.GetPolicy(ctx, name)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Error reading tenant policy %q", name), err.Error())
		return
	}
	state := tenantPolicyValueDataModel{
		ID:         types.StringValue(name),
		PolicyName: types.StringValue(name),
		IsSet:      types.BoolValue(policy != nil),
		Value:      types.BoolNull(),
	}
	if policy != nil {
		state.Value = types.BoolValue(policy.Value)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
