//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestServiceEndpointNpmDataSource_Schema(t *testing.T) {
	ds := NewServiceEndpointNpmDataSource()
	sResp, _ := dataSourceSchemaAndType(t, ds)
	attrs := sResp.Schema.Attributes
	assert.True(t, attrs["project_id"].IsRequired())
	for _, n := range []string{"service_endpoint_id", "service_endpoint_name"} {
		assert.True(t, attrs[n].IsOptional(), n)
		assert.True(t, attrs[n].IsComputed(), n)
	}
	for _, n := range []string{"description", "url", "authorization"} {
		assert.True(t, attrs[n].IsComputed(), n)
		assert.False(t, attrs[n].IsOptional(), n)
	}
	for _, secret := range []string{"access_token", "password"} {
		_, found := attrs[secret]
		assert.False(t, found, "the API never returns %s, so the data source must not expose it", secret)
	}
	var meta datasource.MetadataResponse
	ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_serviceendpoint_npm", meta.TypeName)
}

func TestServiceEndpointNpmDataSource_ExactlyOneOfIDAndName(t *testing.T) {
	ds := NewServiceEndpointNpmDataSource()
	validate := func(values map[string]string) bool {
		failed := false
		for _, v := range ds.(datasource.DataSourceWithConfigValidators).ConfigValidators(context.Background()) {
			resp := &datasource.ValidateConfigResponse{}
			v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: dataSourceConfig(t, ds, values)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}
	assert.False(t, validate(map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()}))
	assert.False(t, validate(map[string]string{"project_id": "p", "service_endpoint_name": "n"}))
	assert.True(t, validate(map[string]string{"project_id": "p"}))
	assert.True(t, validate(map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "n"}))
}

func TestServiceEndpointNpmDataSource_ReadByIDAndName(t *testing.T) {
	want := map[string]string{
		"service_endpoint_id":   importTestEndpointID.String(),
		"service_endpoint_name": "npm-ep",
		"description":           "npm desc",
		"url":                   "https://registry.example.com/",
	}
	check := func(t *testing.T, resp *datasource.ReadResponse, scheme string) {
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		for attr, w := range want {
			assert.Equal(t, w, stringAttr(t, resp.State, attr).ValueString(), attr)
		}
		var auth types.Map
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
		assert.Equal(t, scheme, auth.Elements()["scheme"].(types.String).ValueString())
	}
	t.Run("by id", func(t *testing.T) {
		se, _, agg := newImportMocks(t)
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
			EndpointId: &importTestEndpointID, Project: converter.String("some project"),
		}).Return(serviceEndpointNpmAPIEndpoint("UsernamePassword"), nil)
		resp := readDS(t, endpointDataSourceWithClient(serviceEndpointNpmSpec(), agg), map[string]string{"project_id": "some project", "service_endpoint_id": importTestEndpointID.String()})
		check(t, resp, "UsernamePassword")
	})
	t.Run("by name", func(t *testing.T) {
		se, _, agg := newImportMocks(t)
		se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), serviceendpoint.GetServiceEndpointsByNamesArgs{
			Project: converter.String("p"), EndpointNames: &[]string{"the-name"}, Type: converter.String("externalnpmregistry"),
		}).Return(&[]serviceendpoint.ServiceEndpoint{*serviceEndpointNpmAPIEndpoint("Token")}, nil)
		resp := readDS(t, endpointDataSourceWithClient(serviceEndpointNpmSpec(), agg), map[string]string{"project_id": "p", "service_endpoint_name": "the-name"})
		check(t, resp, "Token")
	})
}

func TestServiceEndpointNpmDataSource_ReadWithoutClient(t *testing.T) {
	resp := readDS(t, NewServiceEndpointNpmDataSource(), map[string]string{"project_id": "p", "service_endpoint_name": "n"})
	assert.True(t, resp.Diagnostics.HasError())
}
