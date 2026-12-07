//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

type typedDataSourceCase struct {
	name       string
	newDS      func() datasource.DataSource
	wantType   string
	endpoint   func() *serviceendpoint.ServiceEndpoint
	wantValues map[string]string
	// computedOnly lists attributes that must be computed and not settable (no secrets).
	computedOnly []string
}

func typedDataSourceCases() []typedDataSourceCase {
	scheme := converter.String("UsernamePassword")
	return []typedDataSourceCase{
		{
			name:     "generic",
			newDS:    NewServiceEndpointGenericDataSource,
			wantType: "generic",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-generic"), Type: converter.String("generic"),
					Description: converter.String("generic desc"), Url: converter.String("https://generic.example.com"),
					Authorization: &serviceendpoint.EndpointAuthorization{Scheme: scheme, Parameters: &map[string]string{"username": "alice"}},
				}
			},
			wantValues: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-generic",
				"description": "generic desc", "server_url": "https://generic.example.com", "username": "alice",
			},
			computedOnly: []string{"description", "server_url", "username", "authorization"},
		},
		{
			name:     "checkmarx_sca",
			newDS:    NewServiceEndpointCheckMarxSCADataSource,
			wantType: "SCA-Endpoint",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-sca"), Type: converter.String("SCA-Endpoint"),
					Description: converter.String("sca desc"), Url: converter.String("https://sca.example.com"),
					Authorization: &serviceendpoint.EndpointAuthorization{Scheme: scheme, Parameters: &map[string]string{"username": "bob"}},
					Data: &map[string]string{
						"dependencyAccessControlURL": "https://ac.example.com", "dependencyWebAppURL": "https://web.example.com",
						"dependencyTenant": "acct", "teams": "team-a",
					},
				}
			},
			wantValues: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-sca",
				"description": "sca desc", "server_url": "https://sca.example.com",
				"access_control_url": "https://ac.example.com", "web_app_url": "https://web.example.com",
				"account": "acct", "team": "team-a", "username": "bob",
			},
			computedOnly: []string{"description", "server_url", "access_control_url", "web_app_url", "account", "team", "username", "authorization"},
		},
		{
			name:     "dynamics_lifecycle_services",
			newDS:    NewServiceEndpointDynamicsLifecycleServicesDataSource,
			wantType: "lcsserviceendpoint",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-lcs"), Type: converter.String("lcsserviceendpoint"),
					Description: converter.String("lcs desc"), Url: converter.String("https://login.example.com/org"),
					Authorization: &serviceendpoint.EndpointAuthorization{Scheme: scheme, Parameters: &map[string]string{"username": "carol", "clientid": "cid"}},
					Data:          &map[string]string{"apiurl": "https://lcsapi.example.com"},
				}
			},
			wantValues: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-lcs",
				"description": "lcs desc", "authorization_endpoint": "https://login.example.com/org",
				"lifecycle_services_api_endpoint": "https://lcsapi.example.com", "client_id": "cid", "username": "carol",
			},
			computedOnly: []string{"description", "authorization_endpoint", "lifecycle_services_api_endpoint", "client_id", "username", "authorization"},
		},
	}
}

func dataSourceSchemaAndType(t *testing.T, ds datasource.DataSource) (datasource.SchemaResponse, tftypes.Type) {
	t.Helper()
	ctx := context.Background()
	sResp := datasource.SchemaResponse{}
	ds.Schema(ctx, datasource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError(), "schema: %v", sResp.Diagnostics)
	return sResp, sResp.Schema.Type().TerraformType(ctx)
}

// dataSourceConfig builds a config with the given string values and every other attribute null.
func dataSourceConfig(t *testing.T, ds datasource.DataSource, values map[string]string) tfsdk.Config {
	t.Helper()
	sResp, typ := dataSourceSchemaAndType(t, ds)
	obj, ok := typ.(tftypes.Object)
	require.True(t, ok)
	vals := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range values {
		vals[k] = tftypes.NewValue(tftypes.String, v)
	}
	return tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}
}

func readDS(t *testing.T, ds datasource.DataSource, cfg map[string]string) *datasource.ReadResponse {
	t.Helper()
	sResp, typ := dataSourceSchemaAndType(t, ds)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: dataSourceConfig(t, ds, cfg)}, resp)
	return resp
}

func setDataSourceClient(ds datasource.DataSource, c *client.AggregatedClient) {
	switch d := ds.(type) {
	case *ServiceEndpointGenericDataSource:
		d.client = c
	case *ServiceEndpointCheckMarxSCADataSource:
		d.client = c
	case *ServiceEndpointDynamicsLifecycleServicesDataSource:
		d.client = c
	}
}

func TestTypedServiceEndpointDataSource_Schema(t *testing.T) {
	for _, tc := range typedDataSourceCases() {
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
			_, hasPassword := attrs["password"]
			assert.False(t, hasPassword, "the API never returns the password, so the data source must not expose one")

			var meta datasource.MetadataResponse
			tc.newDS().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, "betterado_serviceendpoint_"+tc.name, meta.TypeName)
		})
	}
}

func TestTypedServiceEndpointDataSource_ExactlyOneOfIDAndName(t *testing.T) {
	for _, tc := range typedDataSourceCases() {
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

func TestTypedServiceEndpointDataSource_ReadByID(t *testing.T) {
	for _, tc := range typedDataSourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String("some project"),
			}).Return(tc.endpoint(), nil)
			ds := tc.newDS()
			setDataSourceClient(ds, agg)

			resp := readDS(t, ds, map[string]string{"project_id": "some project", "service_endpoint_id": importTestEndpointID.String()})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, "some project", stringAttr(t, resp.State, "project_id").ValueString())
			for attr, want := range tc.wantValues {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
			var auth types.Map
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.Equal(t, "UsernamePassword", auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func TestTypedServiceEndpointDataSource_ReadByName(t *testing.T) {
	for _, tc := range typedDataSourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), serviceendpoint.GetServiceEndpointsByNamesArgs{
				Project:       converter.String("p"),
				EndpointNames: &[]string{"the-name"},
				Type:          converter.String(tc.wantType),
			}).Return(&[]serviceendpoint.ServiceEndpoint{*tc.endpoint()}, nil)
			ds := tc.newDS()
			setDataSourceClient(ds, agg)

			resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_name": "the-name"})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			for attr, want := range tc.wantValues {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
		})
	}
}

func TestTypedServiceEndpointDataSource_Errors(t *testing.T) {
	for _, tc := range typedDataSourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			byID := map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()}
			byName := map[string]string{"project_id": "p", "service_endpoint_name": "n"}

			wrongType := tc.endpoint()
			wrongType.Type = converter.String("someothertype")

			cases := map[string]struct {
				cfg   map[string]string
				setup func(se *azdosdkmocks.MockServiceendpointClient)
				want  string
			}{
				"invalid id": {
					cfg:   map[string]string{"project_id": "p", "service_endpoint_id": "nope"},
					setup: func(*azdosdkmocks.MockServiceendpointClient) {},
					want:  "invalid service endpoint ID",
				},
				"404 by id": {
					cfg: byID,
					setup: func(se *azdosdkmocks.MockServiceendpointClient) {
						se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(404)})
					},
					want: "no service endpoint with ID",
				},
				"empty body by id": {
					cfg: byID,
					setup: func(se *azdosdkmocks.MockServiceendpointClient) {
						se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, nil)
					},
					want: "was not found",
				},
				"api error by id": {
					cfg: byID,
					setup: func(se *azdosdkmocks.MockServiceendpointClient) {
						se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, errors.New("kaboom"))
					},
					want: "kaboom",
				},
				"wrong type by id": {
					cfg: byID,
					setup: func(se *azdosdkmocks.MockServiceendpointClient) {
						se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(wrongType, nil)
					},
					want: "someothertype",
				},
				"no match by name": {
					cfg: byName,
					setup: func(se *azdosdkmocks.MockServiceendpointClient) {
						se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), gomock.Any()).Return(&[]serviceendpoint.ServiceEndpoint{}, nil)
					},
					want: "found in project",
				},
				"api error by name": {
					cfg: byName,
					setup: func(se *azdosdkmocks.MockServiceendpointClient) {
						se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), gomock.Any()).Return(nil, errors.New("kaboom"))
					},
					want: "kaboom",
				},
			}
			for name, c := range cases {
				t.Run(name, func(t *testing.T) {
					se, _, agg := newImportMocks(t)
					c.setup(se)
					ds := tc.newDS()
					setDataSourceClient(ds, agg)
					resp := readDS(t, ds, c.cfg)
					require.True(t, resp.Diagnostics.HasError())
					assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), c.want)
				})
			}
		})
	}
}

func TestTypedServiceEndpointDataSource_ReadWithoutClient(t *testing.T) {
	for _, tc := range typedDataSourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			resp := readDS(t, tc.newDS(), map[string]string{"project_id": "p", "service_endpoint_name": "n"})
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}
