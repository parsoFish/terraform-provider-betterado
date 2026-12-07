package organizationpolicy

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adoorganizationpolicy "github.com/microsoft/azure-devops-go-api/azuredevops/v7/organizationpolicy"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*organizationPoliciesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*organizationPoliciesDataSource)(nil)
)

// organizationPoliciesNamePattern is the shape of a policy name; it is put
// into the request path, so nothing else is accepted.
var organizationPoliciesNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]*$`)

// NewOrganizationPoliciesDataSource is the constructor for the framework provider.
func NewOrganizationPoliciesDataSource() datasource.DataSource {
	return &organizationPoliciesDataSource{}
}

// organizationPoliciesDataSource implements the betterado_organization_policies
// data source: the values of several organisation policies in one read.
//
// The service documents a batch route (PoliciesBatch) but answers it 404 to
// every request, so the data source reads the policies one by one.
type organizationPoliciesDataSource struct {
	policies adoorganizationpolicy.Client
}

type organizationPoliciesDataModel struct {
	ID          types.String                `tfsdk:"id"`
	PolicyNames types.Set                   `tfsdk:"policy_names"`
	Policies    []organizationPoliciesEntry `tfsdk:"policies"`
}

type organizationPoliciesEntry struct {
	Name             types.String `tfsdk:"name"`
	Value            types.String `tfsdk:"value"`
	EffectiveValue   types.String `tfsdk:"effective_value"`
	IsValueUndefined types.Bool   `tfsdk:"is_value_undefined"`
}

func (d *organizationPoliciesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_organization_policies"
}

func (d *organizationPoliciesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the values of several policies of the Azure DevOps organization in one go " +
			"(public projects, third-party OAuth access, SSH access, audit logging, ...). The service documents a batch read but " +
			"does not serve it, so the policies are read one at a time. A name the service does not know reads as its default, " +
			"flagged by `is_value_undefined`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The policy names read, sorted and joined with a comma.",
			},
			"policy_names": schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "The names of the policies to read, for example `Policy.DisallowOAuthAuthentication`, `Policy.DisallowSecureShell`, `Policy.AllowAnonymousAccess` or `Policy.LogAuditEvents`.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(
						stringvalidator.LengthAtLeast(1),
						stringvalidator.RegexMatches(organizationPoliciesNamePattern, "must be a policy name such as Policy.DisallowSecureShell (letters, digits, '.', '_' and '-')"),
					),
				},
			},
			"policies": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The policies, ordered by name.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{Computed: true, Description: "The policy name."},
						"value": schema.StringAttribute{
							Computed:    true,
							Description: "The value set for the organization, as the service sends it (`True` or `false`); for a `Disallow` policy `true` means disallowed. When `is_value_undefined` is true this is the default.",
						},
						"effective_value": schema.StringAttribute{
							Computed:    true,
							Description: "The value the service enforces after the policy of the parent scope is applied, as the service sends it.",
						},
						"is_value_undefined": schema.BoolAttribute{
							Computed:    true,
							Description: "True while the organization has set no value of its own and the policy follows its default.",
						},
					},
				},
			},
		},
	}
}

func (d *organizationPoliciesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.policies = c.OrganizationPolicyClient
}

func (d *organizationPoliciesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.policies == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_organization_policies: provider client not configured")
		return
	}

	var config organizationPoliciesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var names []string
	resp.Diagnostics.Append(config.PolicyNames.ElementsAs(ctx, &names, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sort.Strings(names)

	entries := make([]organizationPoliciesEntry, 0, len(names))
	for _, name := range names {
		policy, err := d.policies.GetPolicy(ctx, adoorganizationpolicy.GetPolicyArgs{PolicyName: &name})
		if err != nil {
			resp.Diagnostics.AddError("Error reading organization policy", fmt.Sprintf("%s: %s", name, err))
			return
		}
		entries = append(entries, organizationPoliciesFlatten(name, policy))
	}

	state := organizationPoliciesDataModel{
		ID:          types.StringValue(strings.Join(names, ",")),
		PolicyNames: config.PolicyNames,
		Policies:    entries,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// organizationPoliciesFlatten turns a policy as read into its list entry. The
// name asked for is used when the service leaves the name out.
func organizationPoliciesFlatten(asked string, policy *adoorganizationpolicy.Policy) organizationPoliciesEntry {
	entry := organizationPoliciesEntry{
		Name:             types.StringValue(asked),
		Value:            types.StringValue(""),
		EffectiveValue:   types.StringValue(""),
		IsValueUndefined: types.BoolValue(false),
	}
	if policy == nil {
		return entry
	}
	if policy.Name != nil && *policy.Name != "" {
		entry.Name = types.StringValue(*policy.Name)
	}
	if policy.Value != nil {
		entry.Value = types.StringValue(string(*policy.Value))
	}
	if policy.EffectiveValue != nil {
		entry.EffectiveValue = types.StringValue(string(*policy.EffectiveValue))
	}
	if policy.IsValueUndefined != nil {
		entry.IsValueUndefined = types.BoolValue(*policy.IsValueUndefined)
	}
	return entry
}
