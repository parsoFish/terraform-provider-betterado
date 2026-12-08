//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func serviceEndpointMavenDataWant() map[string]string {
	return map[string]string{
		"service_endpoint_id":   importTestEndpointID.String(),
		"service_endpoint_name": "ep-maven",
		"description":           "maven desc",
		"url":                   "https://maven.example.com/repo",
		"repository_id":         "central",
	}
}

func TestServiceEndpointMavenDataSource_Schema(t *testing.T) {
	ds := NewServiceEndpointMavenDataSource()
	sResp, _ := dataSourceSchemaAndType(t, ds)
	attrs := sResp.Schema.Attributes
	assert.True(t, attrs["project_id"].IsRequired())
	for _, n := range []string{"service_endpoint_id", "service_endpoint_name"} {
		assert.True(t, attrs[n].IsOptional(), n)
		assert.True(t, attrs[n].IsComputed(), n)
	}
	for _, n := range []string{"description", "url", "repository_id", "authorization"} {
		assert.True(t, attrs[n].IsComputed(), n)
		assert.False(t, attrs[n].IsOptional(), n)
	}
	for _, secret := range []string{"token", "password", "authentication_token", "authentication_basic"} {
		_, found := attrs[secret]
		assert.False(t, found, "the API never returns %s, so the data source must not expose it", secret)
	}
	var meta datasource.MetadataResponse
	ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_serviceendpoint_maven", meta.TypeName)
}

func TestServiceEndpointMavenDataSource_ExactlyOneOfIDAndName(t *testing.T) {
	ds := NewServiceEndpointMavenDataSource()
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

func TestServiceEndpointMavenDataSource_ReadByIDAndName(t *testing.T) {
	t.Run("by id", func(t *testing.T) {
		se, _, agg := newImportMocks(t)
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
			EndpointId: &importTestEndpointID,
			Project:    converter.String("some project"),
		}).Return(serviceEndpointMavenTestEndpoint("UsernamePassword"), nil)
		ds := endpointDataSourceWithClient(serviceEndpointMavenSpec(), agg)

		resp := readDS(t, ds, map[string]string{"project_id": "some project", "service_endpoint_id": importTestEndpointID.String()})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		for attr, want := range serviceEndpointMavenDataWant() {
			assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
		}
		var auth types.Map
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
		assert.Equal(t, "UsernamePassword", auth.Elements()["scheme"].(types.String).ValueString())
	})
	t.Run("by name", func(t *testing.T) {
		se, _, agg := newImportMocks(t)
		se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), serviceendpoint.GetServiceEndpointsByNamesArgs{
			Project:       converter.String("p"),
			EndpointNames: &[]string{"the-name"},
			Type:          converter.String(serviceEndpointMavenType),
		}).Return(&[]serviceendpoint.ServiceEndpoint{*serviceEndpointMavenTestEndpoint("Token")}, nil)
		ds := endpointDataSourceWithClient(serviceEndpointMavenSpec(), agg)

		resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_name": "the-name"})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		for attr, want := range serviceEndpointMavenDataWant() {
			assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
		}
	})
}

func TestServiceEndpointMavenDataSource_Errors(t *testing.T) {
	byID := map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()}
	byName := map[string]string{"project_id": "p", "service_endpoint_name": "n"}
	wrongType := serviceEndpointMavenTestEndpoint("Token")
	wrongType.Type = converter.String("someothertype")

	tests := []struct {
		name  string
		cfg   map[string]string
		byID  bool
		ep    *serviceendpoint.ServiceEndpoint
		eps   *[]serviceendpoint.ServiceEndpoint
		err   error
		noAPI bool
		want  string
	}{
		{name: "invalid id", cfg: map[string]string{"project_id": "p", "service_endpoint_id": "nope"}, noAPI: true, want: "invalid service endpoint ID"},
		{name: "404 by id", cfg: byID, byID: true, err: azuredevops.WrappedError{StatusCode: converter.Int(404)}, want: "no service endpoint with ID"},
		{name: "empty body by id", cfg: byID, byID: true, want: "was not found"},
		{name: "api error by id", cfg: byID, byID: true, err: errors.New("kaboom"), want: "kaboom"},
		{name: "wrong type by id", cfg: byID, byID: true, ep: wrongType, want: "someothertype"},
		{name: "no match by name", cfg: byName, eps: &[]serviceendpoint.ServiceEndpoint{}, want: "found in project"},
		{name: "api error by name", cfg: byName, err: errors.New("kaboom"), want: "kaboom"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			switch {
			case tc.noAPI:
			case tc.byID:
				se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(tc.ep, tc.err)
			default:
				se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), gomock.Any()).Return(tc.eps, tc.err)
			}
			resp := readDS(t, endpointDataSourceWithClient(serviceEndpointMavenSpec(), agg), tc.cfg)
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tc.want)
		})
	}
}

func TestServiceEndpointMavenDataSource_ReadWithoutClient(t *testing.T) {
	resp := readDS(t, NewServiceEndpointMavenDataSource(), map[string]string{"project_id": "p", "service_endpoint_name": "n"})
	assert.True(t, resp.Diagnostics.HasError())
}
