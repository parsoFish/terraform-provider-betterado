//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// Tests for the Azure Service Bus and Docker Registry service endpoints:
// import, a deleted endpoint in Read, and the data source attributes. They
// reuse the harness of serviceendpoint_import_framework_test.go and
// data_serviceendpoint_typed_framework_test.go.

type serviceEndpoint15ResourceCase struct {
	name        string
	newResource func() resource.Resource
	setClient   func(r resource.Resource, c *client.AggregatedClient)
	endpoint    *serviceendpoint.ServiceEndpoint
	scheme      string
	// wantAfterImport: attribute -> value after ImportState + Read.
	wantAfterImport map[string]string
	// wantNullAfterImport: attributes that must stay null (secrets the API never returns).
	wantNullAfterImport []string
}

func serviceEndpoint15ResourceCases() []serviceEndpoint15ResourceCase {
	return []serviceEndpoint15ResourceCase{
		{
			name:        "azure_service_bus",
			newResource: NewServiceEndpointAzureServiceBusResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*endpointResource).client = c
			},
			scheme: "None",
			endpoint: &serviceendpoint.ServiceEndpoint{
				Id:          &importTestEndpointID,
				Name:        converter.String("ep-asb"),
				Description: converter.String("asb desc"),
				Type:        converter.String("AzureServiceBus"),
				Authorization: &serviceendpoint.EndpointAuthorization{
					Scheme: converter.String("None"),
				},
				Data: &map[string]string{"serviceBusQueueName": "myqueue"},
			},
			wantAfterImport: map[string]string{
				"project_id":            importTestProjectID.String(),
				"id":                    importTestEndpointID.String(),
				"service_endpoint_name": "ep-asb",
				"description":           "asb desc",
				"queue_name":            "myqueue",
			},
			wantNullAfterImport: []string{"connection_string"},
		},
		{
			name:        "dockerregistry",
			newResource: NewServiceEndpointDockerRegistryResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*endpointResource).client = c
			},
			scheme: "UsernamePassword",
			endpoint: &serviceendpoint.ServiceEndpoint{
				Id:          &importTestEndpointID,
				Name:        converter.String("ep-docker"),
				Description: converter.String("docker desc"),
				Type:        converter.String("dockerregistry"),
				Authorization: &serviceendpoint.EndpointAuthorization{
					Scheme: converter.String("UsernamePassword"),
					Parameters: &map[string]string{
						"registry": "https://registry.example.com",
						"username": "alice",
						"email":    "alice@example.com",
					},
				},
				Data: &map[string]string{"registrytype": "Others"},
			},
			wantAfterImport: map[string]string{
				"project_id":            importTestProjectID.String(),
				"id":                    importTestEndpointID.String(),
				"service_endpoint_name": "ep-docker",
				"description":           "docker desc",
				"docker_registry":       "https://registry.example.com",
				"docker_username":       "alice",
				"docker_email":          "alice@example.com",
				"docker_password":       "",
				"registry_type":         "Others",
			},
		},
	}
}

func TestServiceEndpoint15_ImportThenRead(t *testing.T) {
	for _, tc := range serviceEndpoint15ResourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String(importTestProjectID.String()),
			}).Return(tc.endpoint, nil)

			r := tc.newResource()
			tc.setClient(r, agg)

			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)

			read := runReadFrom(t, r, imp.State)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
			require.False(t, read.State.Raw.IsNull(), "state must survive Read")

			for attr, want := range tc.wantAfterImport {
				got := stringAttr(t, read.State, attr)
				assert.False(t, got.IsNull(), attr)
				assert.Equal(t, want, got.ValueString(), attr)
			}
			for _, attr := range tc.wantNullAfterImport {
				assert.True(t, stringAttr(t, read.State, attr).IsNull(), "%s must stay null: the API never returns it", attr)
			}
			var auth types.Map
			require.False(t, read.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.Equal(t, tc.scheme, auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func TestServiceEndpoint15_ImportResolvesProjectNameAndRejectsBadInput(t *testing.T) {
	for _, tc := range serviceEndpoint15ResourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			_, co, agg := newImportMocks(t)
			co.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom")).Times(1)
			r := tc.newResource()
			tc.setClient(r, agg)

			for _, bad := range []string{"", importTestEndpointID.String(), "p/not-a-uuid", "p/" + importTestEndpointID.String() + "/x"} {
				assert.True(t, runImport(t, r, bad).Diagnostics.HasError(), "id %q", bad)
			}
			imp := runImport(t, r, "missing/"+importTestEndpointID.String())
			require.True(t, imp.Diagnostics.HasError())
			assert.Contains(t, imp.Diagnostics.Errors()[0].Detail(), "boom")
		})
	}
}

// ── data sources ──────────────────────────────────────────────────────────────

type serviceEndpoint15DataCase struct {
	name         string
	newDS        func() datasource.DataSource
	setClient    func(ds datasource.DataSource, c *client.AggregatedClient)
	wantType     string
	scheme       string
	endpoint     func() *serviceendpoint.ServiceEndpoint
	wantValues   map[string]string
	computedOnly []string
}

func serviceEndpoint15DataCases() []serviceEndpoint15DataCase {
	return []serviceEndpoint15DataCase{
		{
			name:  "azure_service_bus",
			newDS: NewServiceEndpointAzureServiceBusDataSource,
			setClient: func(ds datasource.DataSource, c *client.AggregatedClient) {
				ds.(*endpointDataSource).client = c
			},
			wantType: "AzureServiceBus",
			scheme:   "None",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-asb"), Type: converter.String("AzureServiceBus"),
					Description:   converter.String("asb desc"),
					Authorization: &serviceendpoint.EndpointAuthorization{Scheme: converter.String("None")},
					Data:          &map[string]string{"serviceBusQueueName": "myqueue"},
				}
			},
			wantValues: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-asb",
				"description": "asb desc", "queue_name": "myqueue",
			},
			computedOnly: []string{"description", "queue_name", "authorization"},
		},
	}
}

func TestServiceEndpoint15_DataSourceReadByIDAndName(t *testing.T) {
	for _, tc := range serviceEndpoint15DataCases() {
		t.Run(tc.name+"/by id", func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String("some project"),
			}).Return(tc.endpoint(), nil)
			ds := tc.newDS()
			tc.setClient(ds, agg)

			resp := readDS(t, ds, map[string]string{"project_id": "some project", "service_endpoint_id": importTestEndpointID.String()})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, "some project", stringAttr(t, resp.State, "project_id").ValueString())
			for attr, want := range tc.wantValues {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
			var auth types.Map
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.Equal(t, tc.scheme, auth.Elements()["scheme"].(types.String).ValueString())
		})
		t.Run(tc.name+"/by name", func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), serviceendpoint.GetServiceEndpointsByNamesArgs{
				Project:       converter.String("p"),
				EndpointNames: &[]string{"the-name"},
				Type:          converter.String(tc.wantType),
			}).Return(&[]serviceendpoint.ServiceEndpoint{*tc.endpoint()}, nil)
			ds := tc.newDS()
			tc.setClient(ds, agg)

			resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_name": "the-name"})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			for attr, want := range tc.wantValues {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
		})
	}
}

func TestServiceEndpoint15_DockerRegistryDataSourceExposesDescription(t *testing.T) {
	ds := NewServiceEndpointDockerRegistryDataSource()
	sResp, _ := dataSourceSchemaAndType(t, ds)
	attr, ok := sResp.Schema.Attributes["description"]
	require.True(t, ok, "the data source must expose description, as the resource does")
	assert.True(t, attr.IsComputed())
	assert.False(t, attr.IsOptional())

	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(&serviceendpoint.ServiceEndpoint{
		Id: &importTestEndpointID, Name: converter.String("ep-docker"), Type: converter.String("dockerregistry"), Description: converter.String("docker desc"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String("UsernamePassword"),
			Parameters: &map[string]string{"registry": "https://r.example.com", "username": "u", "email": "e@example.com"},
		},
		Data: &map[string]string{"registrytype": "Others"},
	}, nil)
	ds.(*endpointDataSource).client = agg

	resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "docker desc", stringAttr(t, resp.State, "description").ValueString())
	assert.Equal(t, "Others", stringAttr(t, resp.State, "registry_type").ValueString())
}

// The service never returns the password of a Docker registry connection, so the data source's
// docker_password is always empty; its description says so rather than promising a secret.
func TestServiceEndpointDockerRegistryDataSource_PasswordDescriptionSaysItIsAlwaysEmpty(t *testing.T) {
	var resp datasource.SchemaResponse
	NewServiceEndpointDockerRegistryDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.Contains(t, resp.Schema.Attributes["docker_password"].GetDescription(), "Always empty")
}
