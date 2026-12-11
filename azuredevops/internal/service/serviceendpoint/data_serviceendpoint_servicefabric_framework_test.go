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

func seServiceFabricDataSource(t *testing.T, ep *serviceendpoint.ServiceEndpoint, cfg map[string]string, byName bool) *datasource.ReadResponse {
	t.Helper()
	se, _, agg := newImportMocks(t)
	if byName {
		se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), serviceendpoint.GetServiceEndpointsByNamesArgs{
			Project:       converter.String("p"),
			EndpointNames: &[]string{"ep-sf"},
			Type:          converter.String("servicefabric"),
		}).Return(&[]serviceendpoint.ServiceEndpoint{*ep}, nil)
	} else {
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
			EndpointId: &importTestEndpointID,
			Project:    converter.String("p"),
		}).Return(ep, nil)
	}
	ds := NewServiceEndpointServiceFabricDataSource()
	ds.(*endpointDataSource).client = agg
	return readDS(t, ds, cfg)
}

func TestServiceEndpointServiceFabricDataSource_SchemaAndValidators(t *testing.T) {
	ds := NewServiceEndpointServiceFabricDataSource()
	sResp, _ := dataSourceSchemaAndType(t, ds)
	attrs := sResp.Schema.Attributes
	assert.True(t, attrs["project_id"].IsRequired())
	for _, n := range []string{"service_endpoint_id", "service_endpoint_name"} {
		assert.True(t, attrs[n].IsOptional() && attrs[n].IsComputed(), n)
	}
	for _, n := range []string{
		"description", "cluster_endpoint", "authorization", "server_certificate_lookup", "server_certificate_thumbprint",
		"server_certificate_common_name", "username", "unsecured", "cluster_spn",
	} {
		require.Contains(t, attrs, n)
		assert.True(t, attrs[n].IsComputed() && !attrs[n].IsOptional(), n)
	}
	for _, secret := range []string{"password", "client_certificate", "client_certificate_password"} {
		assert.NotContains(t, attrs, secret, "the API never returns it")
	}

	var meta datasource.MetadataResponse
	ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_serviceendpoint_servicefabric", meta.TypeName)

	failed := func(values map[string]string) bool {
		bad := false
		for _, v := range ds.(datasource.DataSourceWithConfigValidators).ConfigValidators(context.Background()) {
			resp := &datasource.ValidateConfigResponse{}
			v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: dataSourceConfig(t, ds, values)}, resp)
			bad = bad || resp.Diagnostics.HasError()
		}
		return bad
	}
	assert.False(t, failed(map[string]string{"project_id": "p", "service_endpoint_name": "n"}))
	assert.True(t, failed(map[string]string{"project_id": "p"}))
	assert.True(t, failed(map[string]string{"project_id": "p", "service_endpoint_name": "n", "service_endpoint_id": importTestEndpointID.String()}))
}

func TestServiceEndpointServiceFabricDataSource_ReadByID(t *testing.T) {
	ep := seServiceFabricEndpoint("UsernamePassword", map[string]string{
		"certLookup": "CommonName", "servercertcommonname": "cluster.example.com", "username": "alice",
	})
	resp := seServiceFabricDataSource(t, ep, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()}, false)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	for attr, want := range map[string]string{
		"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-sf", "description": "sf desc",
		"cluster_endpoint": "tcp://cluster:19000", "server_certificate_lookup": "CommonName",
		"server_certificate_common_name": "cluster.example.com", "server_certificate_thumbprint": "", "username": "alice",
	} {
		assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
	}
	var auth types.Map
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
	assert.Equal(t, "UsernamePassword", auth.Elements()["scheme"].(types.String).ValueString())
}

func TestServiceEndpointServiceFabricDataSource_ReadByNameNoneScheme(t *testing.T) {
	ep := seServiceFabricEndpoint("None", map[string]string{"Unsecured": "True", "ClusterSpn": "spn/cluster"})
	resp := seServiceFabricDataSource(t, ep, map[string]string{"project_id": "p", "service_endpoint_name": "ep-sf"}, true)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "spn/cluster", stringAttr(t, resp.State, "cluster_spn").ValueString())
	var unsecured types.Bool
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("unsecured"), &unsecured).HasError())
	assert.True(t, unsecured.ValueBool())
}
