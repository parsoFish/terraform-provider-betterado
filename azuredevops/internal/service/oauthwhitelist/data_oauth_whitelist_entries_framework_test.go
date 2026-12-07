//go:build all || oauthwhitelist

package oauthwhitelist

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/oauthwhitelist"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

type oauthWhitelistEntriesFakeClient struct {
	listed *[]oauthwhitelist.Entry
	err    error
}

func (f *oauthWhitelistEntriesFakeClient) ListEntries(context.Context) (*[]oauthwhitelist.Entry, error) {
	return f.listed, f.err
}

func (f *oauthWhitelistEntriesFakeClient) CreateEntry(context.Context, oauthwhitelist.CreateEntryArgs) (*oauthwhitelist.Entry, error) {
	return nil, errors.New("the data source never writes")
}

func (f *oauthWhitelistEntriesFakeClient) DeleteEntry(context.Context, oauthwhitelist.DeleteEntryArgs) error {
	return errors.New("the data source never writes")
}

func oauthWhitelistEntriesRead(t *testing.T, c *client.AggregatedClient) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	ds := NewOAuthWhitelistEntriesDataSource()
	if c != nil {
		var cResp datasource.ConfigureResponse
		ds.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{ProviderData: c}, &cResp)
		require.False(t, cResp.Diagnostics.HasError(), "%v", cResp.Diagnostics)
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

func TestOAuthWhitelistEntriesDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewOAuthWhitelistEntriesDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_oauth_whitelist_entries", resp.TypeName)
}

func TestOAuthWhitelistEntriesDataSource_ListsEntriesAsSortedJSON(t *testing.T) {
	fake := &oauthWhitelistEntriesFakeClient{listed: &[]oauthwhitelist.Entry{
		{"clientId": "bbbb", "name": "Second App"},
		{"name": "First App", "clientId": "aaaa", "nested": map[string]interface{}{"z": 1.0, "a": true}},
	}}
	resp := oauthWhitelistEntriesRead(t, &client.AggregatedClient{OAuthWhitelistClient: fake, OrganizationURL: "https://dev.azure.com/contoso", Ctx: context.Background()})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var id string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, "https://dev.azure.com/contoso", id)

	var entries []string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("entries"), &entries).HasError())
	assert.Equal(t, []string{
		`{"clientId":"aaaa","name":"First App","nested":{"a":true,"z":1}}`,
		`{"clientId":"bbbb","name":"Second App"}`,
	}, entries)
}

func TestOAuthWhitelistEntriesDataSource_EmptyAndNilAreAnEmptyList(t *testing.T) {
	for name, listed := range map[string]*[]oauthwhitelist.Entry{"nil": nil, "empty": {}} {
		t.Run(name, func(t *testing.T) {
			resp := oauthWhitelistEntriesRead(t, &client.AggregatedClient{OAuthWhitelistClient: &oauthWhitelistEntriesFakeClient{listed: listed}, Ctx: context.Background()})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			var entries []string
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("entries"), &entries).HasError())
			assert.NotNil(t, entries)
			assert.Empty(t, entries)
		})
	}
}

func TestOAuthWhitelistEntriesDataSource_ServiceErrorIsReturned(t *testing.T) {
	resp := oauthWhitelistEntriesRead(t, &client.AggregatedClient{OAuthWhitelistClient: &oauthWhitelistEntriesFakeClient{err: errors.New("service says no")}, Ctx: context.Background()})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "service says no")
}

func TestOAuthWhitelistEntriesDataSource_UnconfiguredClientIsAnError(t *testing.T) {
	resp := oauthWhitelistEntriesRead(t, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not configured")
}

func TestOAuthWhitelistEntriesDataSource_WrongProviderDataTypeIsAnError(t *testing.T) {
	ds := NewOAuthWhitelistEntriesDataSource()
	var resp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: "nope"}, &resp)
	require.True(t, resp.Diagnostics.HasError())
}
