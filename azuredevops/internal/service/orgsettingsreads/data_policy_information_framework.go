package orgsettingsreads

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	readsclient "github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/orgsettingsreads"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*OrganizationPolicyInformationDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*OrganizationPolicyInformationDataSource)(nil)
	_ datasource.DataSource              = (*TenantPolicyInformationDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TenantPolicyInformationDataSource)(nil)
)

// orgSettingsReadsPolicyNamePattern is the shape of a policy name, for example
// Policy.AllowAnonymousAccess.
var orgSettingsReadsPolicyNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]*$`)

type orgSettingsReadsPolicyInformationModel struct {
	ID           types.String `tfsdk:"id"`
	PolicyName   types.String `tfsdk:"policy_name"`
	Name         types.String `tfsdk:"name"`
	Description  types.String `tfsdk:"description"`
	MoreInfoLink types.String `tfsdk:"more_info_link"`
	IsKnown      types.Bool   `tfsdk:"is_known"`
}

func orgSettingsReadsPolicyInformationSchema(description string) schema.Schema {
	return schema.Schema{
		Description: description,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The policy name.",
			},
			"policy_name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the policy to describe, for example `Policy.AllowAnonymousAccess`.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(orgSettingsReadsPolicyNamePattern, "must start with a letter and contain only letters, digits, dots, underscores and hyphens"),
				},
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the policy as the service reports it.",
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "What the policy controls; empty when the service has no description for the name.",
			},
			"more_info_link": schema.StringAttribute{
				Computed:    true,
				Description: "A documentation link for the policy; empty when the service gives none.",
			},
			"is_known": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the service holds a description for the name, so the name can be used to validate a policy name.",
			},
		},
	}
}

func orgSettingsReadsConfigure(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) *client.AggregatedClient {
	if req.ProviderData == nil {
		return nil
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return nil
	}
	return c
}

// orgSettingsReadsReadPolicyInformation reads the policy_name of the config,
// looks it up with get and sets the state.
func orgSettingsReadsReadPolicyInformation(
	ctx context.Context,
	c *client.AggregatedClient,
	req datasource.ReadRequest,
	resp *datasource.ReadResponse,
	scope string,
	get func(context.Context, readsclient.Client, string) (*readsclient.PolicyInformation, error),
) {
	if c == nil || c.OrgSettingsReadsClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var policyName types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("policy_name"), &policyName)...)
	if resp.Diagnostics.HasError() {
		return
	}

	info, err := get(ctx, c.OrgSettingsReadsClient, policyName.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Error reading the %s policy information of %q", scope, policyName.ValueString()), err.Error())
		return
	}
	state := orgSettingsReadsPolicyInformationModel{
		ID:           policyName,
		PolicyName:   policyName,
		Name:         types.StringValue(info.Name),
		Description:  types.StringValue(info.Description),
		MoreInfoLink: types.StringValue(info.MoreInfoLink),
		IsKnown:      types.BoolValue(info.Description != "" || info.MoreInfoLink != ""),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// NewOrganizationPolicyInformationDataSource is the constructor for the framework provider.
func NewOrganizationPolicyInformationDataSource() datasource.DataSource {
	return &OrganizationPolicyInformationDataSource{}
}

// OrganizationPolicyInformationDataSource is the terraform-plugin-framework
// implementation of the betterado_organization_policy_information data source.
type OrganizationPolicyInformationDataSource struct {
	client *client.AggregatedClient
}

func (d *OrganizationPolicyInformationDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_organization_policy_information"
}

func (d *OrganizationPolicyInformationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = orgSettingsReadsPolicyInformationSchema("Use this data source to read the description the service holds for an organisation policy name. The service answers a name it does not know with no description, which `is_known` reports; use it to validate a policy name.")
}

func (d *OrganizationPolicyInformationDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = orgSettingsReadsConfigure(req, resp)
}

func (d *OrganizationPolicyInformationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	orgSettingsReadsReadPolicyInformation(ctx, d.client, req, resp, "organization",
		func(ctx context.Context, c readsclient.Client, name string) (*readsclient.PolicyInformation, error) {
			return c.GetOrganizationPolicyInformation(ctx, name)
		})
}

// NewTenantPolicyInformationDataSource is the constructor for the framework provider.
func NewTenantPolicyInformationDataSource() datasource.DataSource {
	return &TenantPolicyInformationDataSource{}
}

// TenantPolicyInformationDataSource is the terraform-plugin-framework
// implementation of the betterado_tenant_policy_information data source.
type TenantPolicyInformationDataSource struct {
	client *client.AggregatedClient
}

func (d *TenantPolicyInformationDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tenant_policy_information"
}

func (d *TenantPolicyInformationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = orgSettingsReadsPolicyInformationSchema("Use this data source to read the description the service holds for a tenant policy name. Tenant policies exist only for an organisation connected to a Microsoft Entra tenant: for any other organisation, and for a name the service does not know, the read fails with the service's answer.")
}

func (d *TenantPolicyInformationDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = orgSettingsReadsConfigure(req, resp)
}

func (d *TenantPolicyInformationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	orgSettingsReadsReadPolicyInformation(ctx, d.client, req, resp, "tenant",
		func(ctx context.Context, c readsclient.Client, name string) (*readsclient.PolicyInformation, error) {
			return c.GetTenantPolicyInformation(ctx, name)
		})
}
