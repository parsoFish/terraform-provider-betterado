package tokenrevocation

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TokenRevocationRulesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TokenRevocationRulesDataSource)(nil)
)

// NewTokenRevocationRulesDataSource is the constructor for the framework provider.
func NewTokenRevocationRulesDataSource() datasource.DataSource {
	return &TokenRevocationRulesDataSource{}
}

// TokenRevocationRulesDataSource is the terraform-plugin-framework
// implementation of the betterado_token_revocation_rules data source: the rules
// that reject tokens of an organisation.
type TokenRevocationRulesDataSource struct {
	client *client.AggregatedClient
}

type tokenRevocationRulesDataModel struct {
	ID    types.String               `tfsdk:"id"`
	Rules []tokenRevocationRuleEntry `tfsdk:"rules"`
}

type tokenRevocationRuleEntry struct {
	ID            types.String `tfsdk:"id"`
	Scopes        types.String `tfsdk:"scopes"`
	CreatedBefore types.String `tfsdk:"created_before"`
}

func (d *TokenRevocationRulesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_token_revocation_rules"
}

func (d *TokenRevocationRulesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the token revocation rules of the organisation. A rule rejects the tokens that carry one of its scopes and were created before its cutoff.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The organisation URL the rules were read from.",
			},
			"rules": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The rules, ordered by ID.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":             schema.StringAttribute{Computed: true, Description: "The ID of the rule; empty when the service does not report one."},
						"scopes":         schema.StringAttribute{Computed: true, Description: "The space-delimited OAuth scopes of the rule; a token matching any one of them is rejected."},
						"created_before": schema.StringAttribute{Computed: true, Description: "The cutoff of the rule: tokens created before this time are rejected, as an RFC 3339 timestamp."},
					},
				},
			},
		},
	}
}

func (d *TokenRevocationRulesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *TokenRevocationRulesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.TokenRevocationRulesClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}

	found, err := d.client.TokenRevocationRulesClient.ListRevocationRules(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading token revocation rules", err.Error())
		return
	}

	rules := make([]tokenRevocationRuleEntry, 0, len(found))
	for _, r := range found {
		rules = append(rules, tokenRevocationRuleEntry{
			ID:            types.StringValue(r.ID),
			Scopes:        types.StringValue(r.Scopes),
			CreatedBefore: types.StringValue(r.CreatedBefore),
		})
	}
	sort.SliceStable(rules, func(i, j int) bool { return rules[i].ID.ValueString() < rules[j].ID.ValueString() })

	state := tokenRevocationRulesDataModel{ID: types.StringValue(d.client.OrganizationURL), Rules: rules}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
