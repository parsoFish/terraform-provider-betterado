//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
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

// sonarQubeSSHCase describes one of the sonarqube / ssh endpoint types for
// the import and data source tests.
type sonarQubeSSHCase struct {
	name        string
	wantType    string
	newResource func() resource.Resource
	setClient   func(r resource.Resource, c *client.AggregatedClient)
	newDS       func() datasource.DataSource
	setDSClient func(d datasource.DataSource, c *client.AggregatedClient)
	endpoint    func() *serviceendpoint.ServiceEndpoint
	// string attributes expected on the resource after ImportState + Read.
	wantAfterImport map[string]string
	// attributes that must stay null after import (secrets the API never returns).
	wantNullAfterImport []string
	// string attributes expected on the data source.
	wantDataSource map[string]string
	// computed-only attributes of the data source schema.
	computedOnly []string
}

func sonarQubeSSHCases() []sonarQubeSSHCase {
	scheme := converter.String("UsernamePassword")
	return []sonarQubeSSHCase{
		{
			name:        "sonarqube",
			wantType:    "sonarqube",
			newResource: NewServiceEndpointSonarQubeResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*endpointResource).client = c
			},
			newDS: NewServiceEndpointSonarQubeDataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*endpointDataSource).client = c
			},
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-sonar"), Type: converter.String("sonarqube"),
					Description:   converter.String("sonar desc"),
					Url:           converter.String("https://sonar.example.com"),
					Authorization: &serviceendpoint.EndpointAuthorization{Scheme: scheme},
				}
			},
			wantAfterImport: map[string]string{
				"project_id":            importTestProjectID.String(),
				"id":                    importTestEndpointID.String(),
				"service_endpoint_name": "ep-sonar",
				"description":           "sonar desc",
				"url":                   "https://sonar.example.com",
				"token":                 "",
			},
			wantDataSource: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-sonar",
				"description": "sonar desc", "url": "https://sonar.example.com",
			},
			computedOnly: []string{"description", "url", "authorization"},
		},
		{
			name:        "ssh",
			wantType:    "ssh",
			newResource: NewServiceEndpointSSHResource,
			setClient:   func(r resource.Resource, c *client.AggregatedClient) { r.(*endpointResource).client = c },
			newDS:       NewServiceEndpointSSHDataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*endpointDataSource).client = c
			},
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-ssh"), Type: converter.String("ssh"),
					Description: converter.String("ssh desc"),
					Authorization: &serviceendpoint.EndpointAuthorization{
						Scheme: scheme, Parameters: &map[string]string{"username": "dave"},
					},
					Data: &map[string]string{"Host": "10.0.0.1", "Port": "2222"},
				}
			},
			wantAfterImport: map[string]string{
				"project_id":            importTestProjectID.String(),
				"id":                    importTestEndpointID.String(),
				"service_endpoint_name": "ep-ssh",
				"description":           "ssh desc",
				"host":                  "10.0.0.1",
				"username":              "dave",
			},
			wantNullAfterImport: []string{"password", "private_key"},
			wantDataSource: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-ssh",
				"description": "ssh desc", "host": "10.0.0.1", "username": "dave",
			},
			computedOnly: []string{"description", "host", "port", "username", "authorization"},
		},
	}
}

func TestSonarQubeSSH_ImportThenRead(t *testing.T) {
	for _, tc := range sonarQubeSSHCases() {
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
			assert.Equal(t, "UsernamePassword", auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func TestSonarQubeSSH_DataSourceReadByID(t *testing.T) {
	for _, tc := range sonarQubeSSHCases() {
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
			assert.Equal(t, "some project", stringAttr(t, resp.State, "project_id").ValueString())
			for attr, want := range tc.wantDataSource {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
			var auth types.Map
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.Equal(t, "UsernamePassword", auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func TestSonarQubeSSH_DataSourceReadByName(t *testing.T) {
	for _, tc := range sonarQubeSSHCases() {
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
			for attr, want := range tc.wantDataSource {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
		})
	}
}

func TestSSHDataSource_PortHandling(t *testing.T) {
	cfg := map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()}
	read := func(t *testing.T, port *string) *datasource.ReadResponse {
		t.Helper()
		se, _, agg := newImportMocks(t)
		ep := sonarQubeSSHCases()[1].endpoint()
		data := map[string]string{"Host": "h"}
		if port != nil {
			data["Port"] = *port
		}
		ep.Data = &data
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
		ds := endpointDataSourceWithClient(serviceEndpointSSHSpec(), agg)
		return readDS(t, ds, cfg)
	}
	portOf := func(t *testing.T, resp *datasource.ReadResponse) types.Int64 {
		var v types.Int64
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("port"), &v).HasError())
		return v
	}

	t.Run("numeric", func(t *testing.T) {
		resp := read(t, converter.String("2222"))
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, int64(2222), portOf(t, resp).ValueInt64())
	})
	t.Run("absent", func(t *testing.T) {
		resp := read(t, nil)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, portOf(t, resp).IsNull())
	})
	t.Run("not a number", func(t *testing.T) {
		resp := read(t, converter.String("abc"))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not a number")
	})
}
