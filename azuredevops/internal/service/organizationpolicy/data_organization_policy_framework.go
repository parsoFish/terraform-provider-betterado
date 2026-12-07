package organizationpolicy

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
	_ datasource.DataSource              = (*OrganizationPolicyDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*OrganizationPolicyDataSource)(nil)
)

// NewOrganizationPolicyDataSource is the constructor for the framework provider.
func NewOrganizationPolicyDataSource() datasource.DataSource {
	return &OrganizationPolicyDataSource{}
}

// OrganizationPolicyDataSource is the terraform-plugin-framework implementation
// of the betterado_organization_policy data source.
type OrganizationPolicyDataSource struct {
	client *client.AggregatedClient
}

type organizationPolicyDataModel struct {
	ID               types.String `tfsdk:"id"`
	PolicyName       types.String `tfsdk:"policy_name"`
	Value            types.Bool   `tfsdk:"value"`
	EffectiveValue   types.Bool   `tfsdk:"effective_value"`
	IsValueUndefined types.Bool   `tfsdk:"is_value_undefined"`
	Description      types.String `tfsdk:"description"`
	MoreInfoLink     types.String `tfsdk:"more_info_link"`
}

func (d *OrganizationPolicyDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_organization_policy"
}

func (d *OrganizationPolicyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read one organization policy, such as `Policy.AllowAnonymousAccess` (public projects) or `Policy.DisallowOAuthAuthentication` (third-party application access via OAuth). " +
			"Only the policies the organization settings page lists can be read.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The policy name."},
			"policy_name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the policy, for example `Policy.AllowAnonymousAccess`.",
				Validators:  []validator.String{stringvalidator.RegexMatches(organizationPolicyNamePattern, "must look like Policy.<Name>")},
			},
			"value": schema.BoolAttribute{
				Computed:    true,
				Description: "The value set for the organization, as the service stores it: for a `Policy.Disallow*` policy `true` means the thing is disallowed.",
			},
			"effective_value": schema.BoolAttribute{
				Computed:    true,
				Description: "The value the service enforces after the policy inherited from the parent scope is applied. The service reports it for a `Policy.Disallow*` policy as the negation of `value`.",
			},
			"is_value_undefined": schema.BoolAttribute{
				Computed:    true,
				Description: "True while the organization has not set a value of its own and the policy follows its default.",
			},
			"description":    schema.StringAttribute{Computed: true, Description: "What the policy controls; empty for a policy name the service does not describe."},
			"more_info_link": schema.StringAttribute{Computed: true, Description: "The documentation link of the policy; empty when the service has none."},
		},
	}
}

func (d *OrganizationPolicyDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *OrganizationPolicyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config organizationPolicyDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	pc, err := organizationPolicyClient(d.client)
	if err != nil {
		resp.Diagnostics.AddError("Provider not configured", err.Error())
		return
	}
	name := config.PolicyName.ValueString()
	read, err := organizationPolicyFetch(ctx, pc, name)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Error reading organization policy %q", name), err.Error())
		return
	}
	state := organizationPolicyDataModel{
		ID:               types.StringValue(name),
		PolicyName:       types.StringValue(name),
		Value:            types.BoolValue(read.Policy.Value),
		EffectiveValue:   types.BoolValue(read.Policy.EffectiveValue),
		IsValueUndefined: types.BoolValue(read.Policy.IsValueUndefined),
		Description:      types.StringValue(read.Description),
		MoreInfoLink:     types.StringValue(read.MoreInfo),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
