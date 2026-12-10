//go:build all || clientconfig

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organization"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type clientConfigFakeOrganizationClient struct {
	organization.Client
	org     *organization.Organization
	err     error
	gotName string
}

func (f *clientConfigFakeOrganizationClient) GetOrganization(_ context.Context, name string) (*organization.Organization, error) {
	f.gotName = name
	return f.org, f.err
}

func clientConfigStrPtr(s string) *string { return &s }

func clientConfigRead(t *testing.T, orgURL string, fake *clientConfigFakeOrganizationClient) (*datasource.ReadResponse, tfsdk.State) {
	t.Helper()
	ctx := context.Background()
	ds := &ClientConfigDataSource{client: &client.AggregatedClient{
		OrganizationURL:    orgURL,
		OrganizationClient: fake,
	}}
	schemaResp := &datasource.SchemaResponse{}
	ds.Schema(ctx, datasource.SchemaRequest{}, schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())

	objType := schemaResp.Schema.Type().TerraformType(ctx)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, datasource.ReadRequest{}, resp)
	return resp, resp.State
}

func clientConfigAttr(t *testing.T, state tfsdk.State, attr string) (string, bool) {
	t.Helper()
	var v *string
	require.False(t, state.GetAttribute(context.Background(), path.Root(attr), &v).HasError())
	if v == nil {
		return "", false
	}
	return *v, true
}

func TestClientConfigSchema_ExposesTheCollectionFieldsAsComputed(t *testing.T) {
	ds := NewClientConfigDataSource()
	schemaResp := &datasource.SchemaResponse{}
	ds.Schema(context.Background(), datasource.SchemaRequest{}, schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	for _, name := range []string{
		"id", "name", "organization_url", "owner_id", "status", "tenant_id",
		"date_created", "last_updated", "preferred_region", "preferred_geography", "properties", "data",
	} {
		attr, ok := schemaResp.Schema.Attributes[name]
		require.True(t, ok, name)
		assert.True(t, attr.IsComputed(), name)
		assert.False(t, attr.IsRequired(), name)
	}
}

func TestClientConfigRead_MapsEveryField(t *testing.T) {
	fake := &clientConfigFakeOrganizationClient{org: &organization.Organization{
		Id:                 clientConfigStrPtr("0b8c7d5e-0000-4000-8000-000000000001"),
		Name:               clientConfigStrPtr("Fabrikam"),
		Status:             clientConfigStrPtr("Enabled"),
		Owner:              clientConfigStrPtr("0b8c7d5e-0000-4000-8000-000000000002"),
		TenantId:           clientConfigStrPtr("0b8c7d5e-0000-4000-8000-000000000003"),
		DateCreated:        clientConfigStrPtr("2024-06-19T08:45:11.26Z"),
		LastUpdated:        clientConfigStrPtr("2024-06-20T08:45:11.26Z"),
		PreferredRegion:    clientConfigStrPtr("EAU"),
		PreferredGeography: clientConfigStrPtr("AU"),
		Properties:         map[string]interface{}{"plain": "v", "n": float64(3), "nested": map[string]interface{}{"a": true}},
		Data:               map[string]interface{}{},
	}}
	resp, state := clientConfigRead(t, "https://dev.azure.com/Fabrikam/", fake)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "Fabrikam", fake.gotName)

	want := map[string]string{
		"id": "0b8c7d5e-0000-4000-8000-000000000001", "name": "Fabrikam", "status": "Enabled",
		"organization_url": "https://dev.azure.com/Fabrikam/",
		"owner_id":         "0b8c7d5e-0000-4000-8000-000000000002",
		"tenant_id":        "0b8c7d5e-0000-4000-8000-000000000003",
		"date_created":     "2024-06-19T08:45:11.26Z", "last_updated": "2024-06-20T08:45:11.26Z",
		"preferred_region": "EAU", "preferred_geography": "AU",
	}
	for k, v := range want {
		got, ok := clientConfigAttr(t, state, k)
		assert.True(t, ok, k)
		assert.Equal(t, v, got, k)
	}

	var props, data map[string]string
	require.False(t, state.GetAttribute(context.Background(), path.Root("properties"), &props).HasError())
	assert.Equal(t, map[string]string{"plain": "v", "n": "3", "nested": `{"a":true}`}, props)
	require.False(t, state.GetAttribute(context.Background(), path.Root("data"), &data).HasError())
	assert.Empty(t, data)
}

func TestClientConfigRead_AbsentFieldsAreNullNotEmpty(t *testing.T) {
	fake := &clientConfigFakeOrganizationClient{org: &organization.Organization{
		Id:   clientConfigStrPtr("0b8c7d5e-0000-4000-8000-000000000001"),
		Name: clientConfigStrPtr("Fabrikam"),
	}}
	resp, state := clientConfigRead(t, "https://dev.azure.com/Fabrikam", fake)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	for _, k := range []string{"owner_id", "tenant_id", "status", "date_created", "last_updated", "preferred_region", "preferred_geography"} {
		_, ok := clientConfigAttr(t, state, k)
		assert.False(t, ok, "%s must be null when the service omits it", k)
	}
	var props *map[string]string
	require.False(t, state.GetAttribute(context.Background(), path.Root("properties"), &props).HasError())
	assert.Nil(t, props)
}

func TestClientConfigRead_ResponseMissingIDOrNameIsADiagnosticNotAPanic(t *testing.T) {
	cases := map[string]*organization.Organization{
		"nil organization": nil,
		"no id":            {Name: clientConfigStrPtr("Fabrikam")},
		"no name":          {Id: clientConfigStrPtr("0b8c7d5e-0000-4000-8000-000000000001")},
		"empty id":         {Id: clientConfigStrPtr(""), Name: clientConfigStrPtr("Fabrikam")},
	}
	for name, org := range cases {
		t.Run(name, func(t *testing.T) {
			resp, _ := clientConfigRead(t, "https://dev.azure.com/Fabrikam", &clientConfigFakeOrganizationClient{org: org})
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestClientConfigRead_BadBagShapeIsADiagnostic(t *testing.T) {
	fake := &clientConfigFakeOrganizationClient{org: &organization.Organization{
		Id: clientConfigStrPtr("x"), Name: clientConfigStrPtr("Fabrikam"), Properties: []interface{}{"a"},
	}}
	resp, _ := clientConfigRead(t, "https://dev.azure.com/Fabrikam", fake)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestClientConfigRead_ClientErrorIsReturned(t *testing.T) {
	resp, _ := clientConfigRead(t, "https://dev.azure.com/Fabrikam", &clientConfigFakeOrganizationClient{err: errors.New("boom")})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestClientConfigOrganizationName(t *testing.T) {
	good := map[string]string{
		"https://dev.azure.com/Fabrikam":       "Fabrikam",
		"https://dev.azure.com/Fabrikam/":      "Fabrikam",
		"https://dev.azure.com/Fabrikam/extra": "Fabrikam",
		"https://fabrikam.visualstudio.com":    "fabrikam",
		"https://Fabrikam.visualstudio.com/":   "fabrikam",
	}
	for in, want := range good {
		got, err := clientConfigOrganizationName(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got, in)
	}
	for _, bad := range []string{"", "https://dev.azure.com", "https://dev.azure.com/", "Fabrikam", "://x", "https://tfs.fabrikam.example/tfs/DefaultCollection"} {
		_, err := clientConfigOrganizationName(bad)
		assert.Error(t, err, "%q", bad)
	}
}
