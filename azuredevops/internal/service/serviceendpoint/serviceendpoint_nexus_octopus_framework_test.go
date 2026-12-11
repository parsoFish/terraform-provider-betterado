//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// seNexusOctopusCase describes one of the two endpoint types of this package of work.
type seNexusOctopusCase struct {
	name        string
	newResource func() resource.Resource
	setClient   func(r resource.Resource, c *client.AggregatedClient)
	newDS       func() datasource.DataSource
	setDSClient func(d datasource.DataSource, c *client.AggregatedClient)
	endpoint    func() *serviceendpoint.ServiceEndpoint
	wantType    string
	scheme      string
	// strings expected after import + Read, and on the data source.
	wantResource map[string]string
	wantData     map[string]string
	nullSecret   string
}

func seNexusOctopusCases() []seNexusOctopusCase {
	return []seNexusOctopusCase{
		{
			name:        "nexus",
			newResource: NewServiceEndpointNexusResource,
			setClient:   func(r resource.Resource, c *client.AggregatedClient) { r.(*endpointResource).client = c },
			newDS:       NewServiceEndpointNexusDataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*endpointDataSource).client = c
			},
			wantType: "NexusIqServiceConnection",
			scheme:   "UsernamePassword",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-nexus"), Type: converter.String("NexusIqServiceConnection"),
					Description: converter.String("nexus desc"), Url: converter.String("https://nexus.example.com"),
					Authorization: &serviceendpoint.EndpointAuthorization{
						Scheme: converter.String("UsernamePassword"), Parameters: &map[string]string{"username": "alice"},
					},
				}
			},
			wantResource: map[string]string{
				"project_id": importTestProjectID.String(), "id": importTestEndpointID.String(),
				"service_endpoint_name": "ep-nexus", "description": "nexus desc", "url": "https://nexus.example.com", "username": "alice",
			},
			wantData: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-nexus",
				"description": "nexus desc", "url": "https://nexus.example.com", "username": "alice",
			},
			nullSecret: "password",
		},
		{
			name:        "octopusdeploy",
			newResource: NewServiceEndpointOctopusDeployResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*endpointResource).client = c
			},
			newDS: NewServiceEndpointOctopusDeployDataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*endpointDataSource).client = c
			},
			wantType: "OctopusEndpoint",
			scheme:   "Token",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-octo"), Type: converter.String("OctopusEndpoint"),
					Description: converter.String("octo desc"), Url: converter.String("https://octopus.example.com"),
					Authorization: &serviceendpoint.EndpointAuthorization{Scheme: converter.String("Token"), Parameters: &map[string]string{}},
					Data:          &map[string]string{"ignoreSslErrors": "true"},
				}
			},
			wantResource: map[string]string{
				"project_id": importTestProjectID.String(), "id": importTestEndpointID.String(),
				"service_endpoint_name": "ep-octo", "description": "octo desc", "url": "https://octopus.example.com",
			},
			wantData: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-octo",
				"description": "octo desc", "url": "https://octopus.example.com",
			},
			nullSecret: "api_key",
		},
	}
}

func seNexusOctopusBool(t *testing.T, state tfsdk.State, name string) types.Bool {
	t.Helper()
	var v types.Bool
	require.False(t, state.GetAttribute(context.Background(), path.Root(name), &v).HasError(), name)
	return v
}

func seNexusOctopusAuthScheme(t *testing.T, state tfsdk.State) string {
	t.Helper()
	var auth types.Map
	require.False(t, state.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
	return auth.Elements()["scheme"].(types.String).ValueString()
}

func TestServiceEndpointNexusOctopus_ImportThenRead(t *testing.T) {
	for _, tc := range seNexusOctopusCases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String(importTestProjectID.String()),
			}).Return(tc.endpoint(), nil)
			r := tc.newResource()
			tc.setClient(r, agg)

			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			read := runReadFrom(t, r, imp.State)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
			require.False(t, read.State.Raw.IsNull())

			for attr, want := range tc.wantResource {
				assert.Equal(t, want, stringAttr(t, read.State, attr).ValueString(), attr)
			}
			assert.True(t, stringAttr(t, read.State, tc.nullSecret).IsNull(), "%s must stay null: the API never returns it", tc.nullSecret)
			assert.Equal(t, tc.scheme, seNexusOctopusAuthScheme(t, read.State))
		})
	}
}

func TestServiceEndpointOctopusDeploy_ImportKeepsIgnoreSSLDefaultWhenAPIOmitsIt(t *testing.T) {
	se, _, agg := newImportMocks(t)
	ep := seNexusOctopusCases()[1].endpoint()
	ep.Data = &map[string]string{}
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
	r := NewServiceEndpointOctopusDeployResource()
	r.(*endpointResource).client = agg

	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	got := seNexusOctopusBool(t, read.State, "ignore_ssl_error")
	assert.False(t, got.IsNull(), "a null value would plan an update against the schema default")
	assert.False(t, got.ValueBool())
}

func TestServiceEndpointOctopusDeploy_ReadIgnoreSSLTrue(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(seNexusOctopusCases()[1].endpoint(), nil)
	r := NewServiceEndpointOctopusDeployResource()
	r.(*endpointResource).client = agg

	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	assert.True(t, seNexusOctopusBool(t, read.State, "ignore_ssl_error").ValueBool())
}

func TestServiceEndpointNexusOctopusDataSource_ReadByID(t *testing.T) {
	for _, tc := range seNexusOctopusCases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String("some project"),
			}).Return(tc.endpoint(), nil)
			ds := tc.newDS()
			tc.setDSClient(ds, agg)

			resp := readDS(t, ds, map[string]string{"project_id": "some project", "service_endpoint_id": importTestEndpointID.String()})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			for attr, want := range tc.wantData {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
			assert.Equal(t, tc.scheme, seNexusOctopusAuthScheme(t, resp.State))
		})
	}
}

func TestServiceEndpointOctopusDeployDataSource_IgnoreSSLError(t *testing.T) {
	for raw, want := range map[string]bool{"true": true, "false": false, "": false} {
		t.Run("ignoreSslErrors="+raw, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			ep := seNexusOctopusCases()[1].endpoint()
			ep.Data = &map[string]string{"ignoreSslErrors": raw}
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
			ds := NewServiceEndpointOctopusDeployDataSource()
			ds.(*endpointDataSource).client = agg

			resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, want, seNexusOctopusBool(t, resp.State, "ignore_ssl_error").ValueBool())
		})
	}
}

func TestServiceEndpointOctopusDeployDataSource_RejectsMalformedIgnoreSSL(t *testing.T) {
	se, _, agg := newImportMocks(t)
	ep := seNexusOctopusCases()[1].endpoint()
	ep.Data = &map[string]string{"ignoreSslErrors": "maybe"}
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
	ds := NewServiceEndpointOctopusDeployDataSource()
	ds.(*endpointDataSource).client = agg

	resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "maybe")
}

func TestServiceEndpointNexusOctopusDataSource_ReadByName(t *testing.T) {
	for _, tc := range seNexusOctopusCases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), serviceendpoint.GetServiceEndpointsByNamesArgs{
				Project:       converter.String("p"),
				EndpointNames: &[]string{"the-name"},
				Type:          converter.String(tc.wantType),
			}).Return(&[]serviceendpoint.ServiceEndpoint{*tc.endpoint()}, nil)
			ds := tc.newDS()
			tc.setDSClient(ds, agg)

			resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_name": "the-name"})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			for attr, want := range tc.wantData {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
		})
	}
}
