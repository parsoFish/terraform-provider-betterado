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
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// Tests of the Snyk data source and of the description and url attributes of
// the SonarCloud data source.

type se21DataSourceCase struct {
	name       string
	newDS      func() datasource.DataSource
	wantType   string
	endpoint   func() *serviceendpoint.ServiceEndpoint
	wantValues map[string]string
	// computedOnly lists attributes that must be computed and not settable.
	computedOnly []string
}

func se21DataSourceCases() []se21DataSourceCase {
	token := converter.String("Token")
	return []se21DataSourceCase{
		{
			name:     "snyk",
			newDS:    NewServiceEndpointSnykDataSource,
			wantType: "SnykAuth",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-snyk"), Type: converter.String("SnykAuth"),
					Description: converter.String("snyk desc"), Url: converter.String("https://snyk.example.com/"),
					Authorization: &serviceendpoint.EndpointAuthorization{Scheme: token},
				}
			},
			wantValues: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-snyk",
				"description": "snyk desc", "server_url": "https://snyk.example.com/",
			},
			computedOnly: []string{"description", "server_url", "authorization"},
		},
		{
			name:     "sonarcloud",
			newDS:    NewServiceEndpointSonarCloudDataSource,
			wantType: "sonarcloud",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-sonar"), Type: converter.String("sonarcloud"),
					Description: converter.String("sonar desc"), Url: converter.String("https://sonarcloud.io"),
					Authorization: &serviceendpoint.EndpointAuthorization{Scheme: token},
				}
			},
			wantValues: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-sonar",
				"description": "sonar desc", "url": "https://sonarcloud.io",
			},
			computedOnly: []string{"description", "url"},
		},
	}
}

func se21SetDataSourceClient(t *testing.T, ds datasource.DataSource) *azdosdkmocks.MockServiceendpointClient {
	t.Helper()
	se, _, agg := newImportMocks(t)
	switch d := ds.(type) {
	case *ServiceEndpointSnykDataSource:
		d.client = agg
	case *ServiceEndpointSonarCloudDataSource:
		d.client = agg
	default:
		t.Fatalf("unexpected data source type %T", ds)
	}
	return se
}

func TestSe21DataSource_Schema(t *testing.T) {
	for _, tc := range se21DataSourceCases() {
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
			for _, secret := range []string{"password", "token", "api_token"} {
				_, has := attrs[secret]
				assert.False(t, has, "the API never returns %s, so the data source must not expose it", secret)
			}
			var meta datasource.MetadataResponse
			tc.newDS().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, "betterado_serviceendpoint_"+tc.name, meta.TypeName)
		})
	}
}

func TestSe21DataSource_ReadByID(t *testing.T) {
	for _, tc := range se21DataSourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			ds := tc.newDS()
			se := se21SetDataSourceClient(t, ds)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String("some project"),
			}).Return(tc.endpoint(), nil)

			resp := readDS(t, ds, map[string]string{"project_id": "some project", "service_endpoint_id": importTestEndpointID.String()})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, "some project", stringAttr(t, resp.State, "project_id").ValueString())
			for attr, want := range tc.wantValues {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
		})
	}
}

func TestSe21DataSource_ReadByName(t *testing.T) {
	for _, tc := range se21DataSourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			ds := tc.newDS()
			se := se21SetDataSourceClient(t, ds)
			se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args serviceendpoint.GetServiceEndpointsByNamesArgs) (*[]serviceendpoint.ServiceEndpoint, error) {
					assert.Equal(t, "p", *args.Project)
					assert.Equal(t, []string{"the-name"}, *args.EndpointNames)
					return &[]serviceendpoint.ServiceEndpoint{*tc.endpoint()}, nil
				},
			)

			resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_name": "the-name"})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			for attr, want := range tc.wantValues {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
		})
	}
}

func TestSe21DataSource_SnykAuthorizationAndTypeFilter(t *testing.T) {
	ds := NewServiceEndpointSnykDataSource()
	se := se21SetDataSourceClient(t, ds)
	se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), serviceendpoint.GetServiceEndpointsByNamesArgs{
		Project:       converter.String("p"),
		EndpointNames: &[]string{"n"},
		Type:          converter.String("SnykAuth"),
	}).Return(&[]serviceendpoint.ServiceEndpoint{*se21DataSourceCases()[0].endpoint()}, nil)

	resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_name": "n"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var auth types.Map
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
	assert.Equal(t, "Token", auth.Elements()["scheme"].(types.String).ValueString())
}

func TestSe21DataSource_SnykExactlyOneOfIDAndName(t *testing.T) {
	ds := NewServiceEndpointSnykDataSource()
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

func TestSe21DataSource_SnykErrors(t *testing.T) {
	byID := map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()}
	byName := map[string]string{"project_id": "p", "service_endpoint_name": "n"}
	wrongType := se21DataSourceCases()[0].endpoint()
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
			ds := NewServiceEndpointSnykDataSource()
			c.setup(se21SetDataSourceClient(t, ds))
			resp := readDS(t, ds, c.cfg)
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), c.want)
		})
	}
}

func TestSe21DataSource_ReadWithoutClient(t *testing.T) {
	for _, tc := range se21DataSourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			resp := readDS(t, tc.newDS(), map[string]string{"project_id": "p", "service_endpoint_name": "n"})
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}
