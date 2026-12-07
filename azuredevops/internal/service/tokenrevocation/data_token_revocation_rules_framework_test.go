//go:build all || tokenrevocation

package tokenrevocation

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/tokenrevocationrules"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type tokenRevocationRulesFakeClient struct {
	rules []tokenrevocationrules.Rule
	err   error
}

func (f *tokenRevocationRulesFakeClient) ListRevocationRules(context.Context) ([]tokenrevocationrules.Rule, error) {
	return f.rules, f.err
}

func (f *tokenRevocationRulesFakeClient) CreateRevocationRule(context.Context, tokenrevocationrules.NewRule) error {
	return errors.New("not used by the data source")
}

func (f *tokenRevocationRulesFakeClient) DeleteRevocationRule(context.Context, string) error {
	return errors.New("not used by the data source")
}

func tokenRevocationRulesRead(t *testing.T, c *client.AggregatedClient) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	ds := NewTokenRevocationRulesDataSource()
	if c != nil {
		ds.(*TokenRevocationRulesDataSource).client = c
	}
	var sResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError(), "%v", sResp.Diagnostics)
	require.Empty(t, sResp.Schema.ValidateImplementation(ctx))
	typ := sResp.Schema.Type().TerraformType(ctx)
	vals := map[string]tftypes.Value{}
	for name, at := range typ.(tftypes.Object).AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}}, resp)
	return resp
}

func TestTokenRevocationRulesDataSource_ListsOrderedByID(t *testing.T) {
	fake := &tokenRevocationRulesFakeClient{rules: []tokenrevocationrules.Rule{
		{ID: "rule-b", Scopes: "vso.work", CreatedBefore: "2026-02-03T04:05:06Z"},
		{ID: "rule-a", Scopes: "vso.code vso.build"},
	}}
	resp := tokenRevocationRulesRead(t, &client.AggregatedClient{TokenRevocationRulesClient: fake, OrganizationURL: "https://dev.azure.com/contoso", Ctx: context.Background()})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var id string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, "https://dev.azure.com/contoso", id)

	var rules []tokenRevocationRuleEntry
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("rules"), &rules).HasError())
	require.Len(t, rules, 2)
	assert.Equal(t, "rule-a", rules[0].ID.ValueString())
	assert.Equal(t, "vso.code vso.build", rules[0].Scopes.ValueString())
	assert.Equal(t, "", rules[0].CreatedBefore.ValueString())
	assert.Equal(t, "rule-b", rules[1].ID.ValueString())
	assert.Equal(t, "2026-02-03T04:05:06Z", rules[1].CreatedBefore.ValueString())
}

func TestTokenRevocationRulesDataSource_NoRulesIsAnEmptyList(t *testing.T) {
	resp := tokenRevocationRulesRead(t, &client.AggregatedClient{TokenRevocationRulesClient: &tokenRevocationRulesFakeClient{}, Ctx: context.Background()})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var rules []tokenRevocationRuleEntry
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("rules"), &rules).HasError())
	assert.NotNil(t, rules)
	assert.Empty(t, rules)
}

func TestTokenRevocationRulesDataSource_ReturnsTheClientError(t *testing.T) {
	resp := tokenRevocationRulesRead(t, &client.AggregatedClient{TokenRevocationRulesClient: &tokenRevocationRulesFakeClient{err: errors.New("kaboom")}, Ctx: context.Background()})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "kaboom")
}

func TestTokenRevocationRulesDataSource_NeedsAConfiguredClient(t *testing.T) {
	resp := tokenRevocationRulesRead(t, nil)
	assert.True(t, resp.Diagnostics.HasError())
}
