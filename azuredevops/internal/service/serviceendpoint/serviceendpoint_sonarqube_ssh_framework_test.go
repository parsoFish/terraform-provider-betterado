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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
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
				r.(*ServiceEndpointSonarQubeResource).client = c
			},
			newDS: NewServiceEndpointSonarQubeDataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointSonarQubeDataSource).client = c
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
			setClient:   func(r resource.Resource, c *client.AggregatedClient) { r.(*ServiceEndpointSSHResource).client = c },
			newDS:       NewServiceEndpointSSHDataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointSSHDataSource).client = c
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

func TestSonarQubeSSH_ImplementsImportState(t *testing.T) {
	for _, tc := range sonarQubeSSHCases() {
		_, ok := tc.newResource().(resource.ResourceWithImportState)
		assert.True(t, ok, tc.name)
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

func TestSonarQubeSSH_ImportResolvesProjectName(t *testing.T) {
	for _, tc := range sonarQubeSSHCases() {
		t.Run(tc.name, func(t *testing.T) {
			_, co, agg := newImportMocks(t)
			co.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
			r := tc.newResource()
			tc.setClient(r, agg)
			imp := runImport(t, r, "missing/"+importTestEndpointID.String())
			require.True(t, imp.Diagnostics.HasError())
			assert.Contains(t, imp.Diagnostics.Errors()[0].Detail(), "boom")
		})
	}
}

func TestSonarQubeSSH_ImportRejectsBadInput(t *testing.T) {
	for _, tc := range sonarQubeSSHCases() {
		t.Run(tc.name, func(t *testing.T) {
			_, _, agg := newImportMocks(t)
			r := tc.newResource()
			tc.setClient(r, agg)
			for _, bad := range []string{"", importTestEndpointID.String(), "p/not-a-uuid", "p/" + importTestEndpointID.String() + "/x"} {
				assert.True(t, runImport(t, r, bad).Diagnostics.HasError(), "id %q", bad)
			}
		})
	}
}

func TestSonarQubeSSH_ReadRemovesDeletedEndpoint(t *testing.T) {
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(404)}
	for _, tc := range sonarQubeSSHCases() {
		for name, result := range map[string]struct {
			ep  *serviceendpoint.ServiceEndpoint
			err error
		}{
			"404":        {err: notFound},
			"empty body": {ep: nil},
		} {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				se, _, agg := newImportMocks(t)
				se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(result.ep, result.err)
				r := tc.newResource()
				tc.setClient(r, agg)
				imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
				require.False(t, imp.Diagnostics.HasError())

				read := runReadFrom(t, r, imp.State)
				require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
				assert.True(t, read.State.Raw.IsNull(), "a deleted endpoint must be removed from state")
			})
		}
	}
}

func TestSonarQubeSSH_ReadReturnsOtherErrors(t *testing.T) {
	for _, tc := range sonarQubeSSHCases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).
				Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server error")})
			r := tc.newResource()
			tc.setClient(r, agg)
			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError())

			read := runReadFrom(t, r, imp.State)
			assert.True(t, read.Diagnostics.HasError(), "a 500 must be a diagnostic, never treated as gone")
			assert.False(t, read.State.Raw.IsNull())
		})
	}
}

func TestSonarQubeSSH_DataSourceSchema(t *testing.T) {
	for _, tc := range sonarQubeSSHCases() {
		t.Run(tc.name, func(t *testing.T) {
			sResp, _ := dataSourceSchemaAndType(t, tc.newDS())
			attrs := sResp.Schema.Attributes
			assert.True(t, attrs["project_id"].IsRequired())
			for _, n := range []string{"service_endpoint_id", "service_endpoint_name"} {
				assert.True(t, attrs[n].IsOptional(), n)
				assert.True(t, attrs[n].IsComputed(), n)
			}
			for _, n := range tc.computedOnly {
				a, ok := attrs[n]
				require.True(t, ok, n)
				assert.True(t, a.IsComputed(), n)
				assert.False(t, a.IsOptional(), n)
			}
			for _, secret := range []string{"password", "private_key", "token"} {
				_, has := attrs[secret]
				assert.False(t, has, "the API never returns %s, so the data source must not expose it", secret)
			}

			var meta datasource.MetadataResponse
			tc.newDS().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, "betterado_serviceendpoint_"+tc.name, meta.TypeName)
		})
	}
}

func TestSonarQubeSSH_DataSourceExactlyOneOfIDAndName(t *testing.T) {
	for _, tc := range sonarQubeSSHCases() {
		t.Run(tc.name, func(t *testing.T) {
			ds := tc.newDS()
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

func TestSonarQubeSSH_DataSourceErrors(t *testing.T) {
	for _, tc := range sonarQubeSSHCases() {
		t.Run(tc.name, func(t *testing.T) {
			wrongType := tc.endpoint()
			wrongType.Type = converter.String("someothertype")

			byID := map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()}
			byName := map[string]string{"project_id": "p", "service_endpoint_name": "n"}

			t.Run("404 by id", func(t *testing.T) {
				se, _, agg := newImportMocks(t)
				se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(404)})
				ds := tc.newDS()
				tc.setDSClient(ds, agg)
				resp := readDS(t, ds, byID)
				require.True(t, resp.Diagnostics.HasError())
				assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no service endpoint with ID")
			})
			t.Run("wrong type by id", func(t *testing.T) {
				se, _, agg := newImportMocks(t)
				se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(wrongType, nil)
				ds := tc.newDS()
				tc.setDSClient(ds, agg)
				resp := readDS(t, ds, byID)
				require.True(t, resp.Diagnostics.HasError())
				assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "someothertype")
			})
			t.Run("no match by name", func(t *testing.T) {
				se, _, agg := newImportMocks(t)
				se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), gomock.Any()).Return(&[]serviceendpoint.ServiceEndpoint{}, nil)
				ds := tc.newDS()
				tc.setDSClient(ds, agg)
				resp := readDS(t, ds, byName)
				require.True(t, resp.Diagnostics.HasError())
				assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "found in project")
			})
			t.Run("api error by name", func(t *testing.T) {
				se, _, agg := newImportMocks(t)
				se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), gomock.Any()).Return(nil, errors.New("kaboom"))
				ds := tc.newDS()
				tc.setDSClient(ds, agg)
				resp := readDS(t, ds, byName)
				require.True(t, resp.Diagnostics.HasError())
				assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "kaboom")
			})
			t.Run("without client", func(t *testing.T) {
				resp := readDS(t, tc.newDS(), byName)
				assert.True(t, resp.Diagnostics.HasError())
			})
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
		ds := &ServiceEndpointSSHDataSource{client: agg}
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
