//go:build all || serviceendpoint

package serviceendpoint

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// oauthConfigurationsFakeClient is a oauthconfigurationlist.Client that records the filters it is given.
type oauthConfigurationsFakeClient struct {
	configurations []serviceendpoint.OAuthConfiguration
	err            error
	gotType        string
	gotAction      string
}

func (f *oauthConfigurationsFakeClient) ListOAuthConfigurations(_ context.Context, endpointType, actionFilter string) ([]serviceendpoint.OAuthConfiguration, error) {
	f.gotType, f.gotAction = endpointType, actionFilter
	return f.configurations, f.err
}

func oauthConfigurationsRead(t *testing.T, cfg map[string]string, fake *oauthConfigurationsFakeClient) *datasource.ReadResponse {
	t.Helper()
	ds := NewServiceEndpointOAuthConfigurationsDataSource().(*ServiceEndpointOAuthConfigurationsDataSource)
	ds.client = &client.AggregatedClient{OAuthConfigurationListClient: fake, Ctx: context.Background()}
	return readDS(t, ds, cfg)
}

func TestOAuthConfigurationsDataSource_ListsOrderedByNameAndSendsFilters(t *testing.T) {
	first, second := uuid.MustParse("aaaaaaaa-0000-0000-0000-000000000001"), uuid.MustParse("bbbbbbbb-0000-0000-0000-000000000002")
	created := azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	fake := &oauthConfigurationsFakeClient{configurations: []serviceendpoint.OAuthConfiguration{
		{Id: &second, Name: converter.String("zeta"), EndpointType: converter.String("github"), Url: converter.String("https://github.com"), ClientId: converter.String("cid-z")},
		{Id: &first, Name: converter.String("alpha"), EndpointType: converter.String("bitbucket"), CreatedOn: &created, ModifiedOn: &created},
	}}

	resp := oauthConfigurationsRead(t, map[string]string{"endpoint_type": "github", "action_filter": "use"}, fake)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "github", fake.gotType)
	assert.Equal(t, "use", fake.gotAction)

	var entries []serviceEndpointOAuthConfigurationsEntry
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("configurations"), &entries).HasError())
	require.Len(t, entries, 2)
	assert.Equal(t, "alpha", entries[0].Name.ValueString())
	assert.Equal(t, first.String(), entries[0].ID.ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", entries[0].CreatedOn.ValueString())
	assert.Equal(t, "zeta", entries[1].Name.ValueString())
	assert.Equal(t, "cid-z", entries[1].ClientID.ValueString())
	assert.Equal(t, "https://github.com", entries[1].URL.ValueString())
	assert.Equal(t, "", entries[1].CreatedOn.ValueString())
}

func TestOAuthConfigurationsDataSource_NoConfigurationsIsAnEmptyList(t *testing.T) {
	resp := oauthConfigurationsRead(t, map[string]string{}, &oauthConfigurationsFakeClient{})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var entries []serviceEndpointOAuthConfigurationsEntry
	diags := resp.State.GetAttribute(context.Background(), path.Root("configurations"), &entries)
	require.False(t, diags.HasError())
	assert.NotNil(t, entries)
	assert.Empty(t, entries)
}

func TestOAuthConfigurationsDataSource_ReturnsTheClientError(t *testing.T) {
	resp := oauthConfigurationsRead(t, map[string]string{}, &oauthConfigurationsFakeClient{err: errors.New("kaboom")})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "kaboom")
}

func TestOAuthConfigurationsDataSource_NeedsAConfiguredClient(t *testing.T) {
	resp := readDS(t, NewServiceEndpointOAuthConfigurationsDataSource(), map[string]string{})
	assert.True(t, resp.Diagnostics.HasError())
}

func TestOAuthConfigurationsDataSource_ActionFilterIsValidated(t *testing.T) {
	sResp, _ := dataSourceSchemaAndType(t, NewServiceEndpointOAuthConfigurationsDataSource())
	assert.Empty(t, sResp.Schema.ValidateImplementation(context.Background()))
	attr, ok := sResp.Schema.Attributes["action_filter"].(schema.StringAttribute)
	require.True(t, ok)
	for value, valid := range map[string]bool{"none": true, "manage": true, "use": true, "Use": false, "admin": false, "": false} {
		failed := false
		for _, v := range attr.Validators {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		assert.Equal(t, valid, !failed, "action_filter %q", value)
	}
}
