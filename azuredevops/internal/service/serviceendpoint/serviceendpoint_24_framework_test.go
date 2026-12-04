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
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// se24Case describes one of the Black Duck, Checkmarx One and Checkmarx SAST
// resources (import, 404 handling) and its data source.
type se24Case struct {
	name        string
	newResource func() resource.Resource
	setClient   func(r resource.Resource, c *client.AggregatedClient)
	newDS       func() datasource.DataSource
	setDSClient func(d datasource.DataSource, c *client.AggregatedClient)
	wantType    string
	endpoint    func() *serviceendpoint.ServiceEndpoint
	// wantAfterImport: attribute -> value after ImportState + Read.
	wantAfterImport map[string]string
	// wantNullAfterImport: attributes that must stay null (secrets the API never returns).
	wantNullAfterImport []string
	wantScheme          string
	// wantDS: attribute -> value the data source reports.
	wantDS map[string]string
	// computedOnly lists the data source attributes that are read-only.
	computedOnly []string
	// secrets lists the resource attributes the data source must not expose.
	secrets []string
}

func se24Cases() []se24Case {
	return []se24Case{
		{
			name:        "black_duck",
			newResource: NewServiceEndpointBlackDuckResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointBlackDuckResource).client = c
			},
			newDS: NewServiceEndpointBlackDuckDataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointBlackDuckDataSource).client = c
			},
			wantType: "blackducksca",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-bd"), Type: converter.String("blackducksca"),
					Description: converter.String("bd desc"), Url: converter.String("https://bd.example.com"),
					Authorization: &serviceendpoint.EndpointAuthorization{Scheme: converter.String("Token")},
				}
			},
			wantAfterImport: map[string]string{
				"project_id": importTestProjectID.String(), "id": importTestEndpointID.String(),
				"service_endpoint_name": "ep-bd", "description": "bd desc", "server_url": "https://bd.example.com",
			},
			wantNullAfterImport: []string{"api_token"},
			wantScheme:          "Token",
			wantDS: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-bd",
				"description": "bd desc", "server_url": "https://bd.example.com",
			},
			computedOnly: []string{"description", "server_url", "authorization"},
			secrets:      []string{"api_token"},
		},
		{
			name:        "checkmarx_one",
			newResource: NewServiceEndpointCheckMarxOneResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointCheckMarxOneResource).client = c
			},
			newDS: NewServiceEndpointCheckMarxOneDataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointCheckMarxOneDataSource).client = c
			},
			wantType: "CheckmarxASTService",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-cxone"), Type: converter.String("CheckmarxASTService"),
					Description: converter.String("cxone desc"), Url: converter.String("https://cxone.example.com"),
					Authorization: &serviceendpoint.EndpointAuthorization{
						Scheme:     converter.String("UsernamePassword"),
						Parameters: &map[string]string{"authURL": "https://iam.example.com", "username": "client-1"},
					},
				}
			},
			wantAfterImport: map[string]string{
				"project_id": importTestProjectID.String(), "id": importTestEndpointID.String(),
				"service_endpoint_name": "ep-cxone", "description": "cxone desc", "server_url": "https://cxone.example.com",
				"client_id": "client-1", "authorization_url": "https://iam.example.com",
			},
			wantNullAfterImport: []string{"api_key", "client_secret"},
			wantScheme:          "UsernamePassword",
			wantDS: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-cxone",
				"description": "cxone desc", "server_url": "https://cxone.example.com",
				"client_id": "client-1", "authorization_url": "https://iam.example.com",
			},
			computedOnly: []string{"description", "server_url", "client_id", "authorization_url", "authorization"},
			secrets:      []string{"api_key", "client_secret"},
		},
		{
			name:        "checkmarx_sast",
			newResource: NewServiceEndpointCheckMarxSASTResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointCheckMarxSASTResource).client = c
			},
			newDS: NewServiceEndpointCheckMarxSASTDataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointCheckMarxSASTDataSource).client = c
			},
			wantType: "Checkmarx-Endpoint",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-sast"), Type: converter.String("Checkmarx-Endpoint"),
					Description: converter.String("sast desc"), Url: converter.String("https://sast.example.com"),
					Authorization: &serviceendpoint.EndpointAuthorization{
						Scheme:     converter.String("UsernamePassword"),
						Parameters: &map[string]string{"username": "alice", "preset": "All", "teams": "team-a"},
					},
				}
			},
			wantAfterImport: map[string]string{
				"project_id": importTestProjectID.String(), "id": importTestEndpointID.String(),
				"service_endpoint_name": "ep-sast", "description": "sast desc", "server_url": "https://sast.example.com",
				"username": "alice", "preset": "All", "team": "team-a",
			},
			wantNullAfterImport: []string{"password"},
			wantScheme:          "UsernamePassword",
			wantDS: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-sast",
				"description": "sast desc", "server_url": "https://sast.example.com",
				"username": "alice", "preset": "All", "team": "team-a",
			},
			computedOnly: []string{"description", "server_url", "username", "team", "preset", "authorization"},
			secrets:      []string{"password"},
		},
	}
}

func se24ImportID() string {
	return importTestProjectID.String() + "/" + importTestEndpointID.String()
}

func TestSE24Resource_ImplementsImportState(t *testing.T) {
	for _, tc := range se24Cases() {
		_, ok := tc.newResource().(resource.ResourceWithImportState)
		assert.True(t, ok, tc.name)
	}
}

func TestSE24Resource_ImportThenRead(t *testing.T) {
	for _, tc := range se24Cases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String(importTestProjectID.String()),
			}).Return(tc.endpoint(), nil)

			r := tc.newResource()
			tc.setClient(r, agg)

			imp := runImport(t, r, se24ImportID())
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
			assert.Equal(t, tc.wantScheme, auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func TestSE24Resource_ImportRejectsMalformedID(t *testing.T) {
	for _, tc := range se24Cases() {
		t.Run(tc.name, func(t *testing.T) {
			_, _, agg := newImportMocks(t)
			r := tc.newResource()
			tc.setClient(r, agg)
			for _, id := range []string{"", "only-one-part", importTestProjectID.String() + "/not-a-uuid"} {
				imp := runImport(t, r, id)
				assert.True(t, imp.Diagnostics.HasError(), "id %q", id)
			}
		})
	}
}

// TestSE24Resource_ImportStartsEmptyDefaultsAtDefault covers the attributes
// whose schema default is the empty string and that the API may not return:
// they must start at that default so the first plan after import is clean.
func TestSE24Resource_ImportStartsEmptyDefaultsAtDefault(t *testing.T) {
	cases := map[string][]string{
		"checkmarx_one":  {"authorization_url"},
		"checkmarx_sast": {"team", "preset"},
	}
	for _, tc := range se24Cases() {
		attrs, ok := cases[tc.name]
		if !ok {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			_, _, agg := newImportMocks(t)
			r := tc.newResource()
			tc.setClient(r, agg)
			imp := runImport(t, r, se24ImportID())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			for _, a := range attrs {
				got := stringAttr(t, imp.State, a)
				assert.False(t, got.IsNull(), a)
				assert.Equal(t, "", got.ValueString(), a)
			}
		})
	}
}

// TestSE24CheckMarxOne_ImportAPIKeyEndpoint: an endpoint that authenticates
// with an API key (scheme Token) reads back without OAuth values, and the
// OAuth URL keeps its empty default.
func TestSE24CheckMarxOne_ImportAPIKeyEndpoint(t *testing.T) {
	se, _, agg := newImportMocks(t)
	ep := &serviceendpoint.ServiceEndpoint{
		Id: &importTestEndpointID, Name: converter.String("ep-key"), Type: converter.String("CheckmarxASTService"),
		Description: converter.String("d"), Url: converter.String("https://cxone.example.com"),
		Authorization: &serviceendpoint.EndpointAuthorization{Scheme: converter.String("Token")},
	}
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)

	r := NewServiceEndpointCheckMarxOneResource()
	r.(*ServiceEndpointCheckMarxOneResource).client = agg
	imp := runImport(t, r, se24ImportID())
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)

	assert.Equal(t, "", stringAttr(t, read.State, "authorization_url").ValueString())
	for _, a := range []string{"api_key", "client_id", "client_secret"} {
		assert.True(t, stringAttr(t, read.State, a).IsNull(), a)
	}
	var auth types.Map
	require.False(t, read.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
	assert.Equal(t, "Token", auth.Elements()["scheme"].(types.String).ValueString())
}

func TestSE24Resource_ReadHandlesNotFoundAndErrors(t *testing.T) {
	for _, tc := range se24Cases() {
		t.Run(tc.name, func(t *testing.T) {
			cases := map[string]struct {
				ret         func() (*serviceendpoint.ServiceEndpoint, error)
				wantRemoved bool
				wantErr     string
			}{
				"404 means deleted outside Terraform": {
					ret: func() (*serviceendpoint.ServiceEndpoint, error) {
						return nil, azuredevops.WrappedError{StatusCode: converter.Int(404)}
					},
					wantRemoved: true,
				},
				"empty body means deleted": {
					ret:         func() (*serviceendpoint.ServiceEndpoint, error) { return nil, nil },
					wantRemoved: true,
				},
				"any other error is returned": {
					ret: func() (*serviceendpoint.ServiceEndpoint, error) {
						return nil, errors.New("kaboom")
					},
					wantErr: "kaboom",
				},
			}
			for name, c := range cases {
				t.Run(name, func(t *testing.T) {
					se, _, agg := newImportMocks(t)
					se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).DoAndReturn(
						func(context.Context, serviceendpoint.GetServiceEndpointDetailsArgs) (*serviceendpoint.ServiceEndpoint, error) {
							return c.ret()
						},
					)
					r := tc.newResource()
					tc.setClient(r, agg)
					imp := runImport(t, r, se24ImportID())
					require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)

					read := runReadFrom(t, r, imp.State)
					if c.wantRemoved {
						assert.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
						assert.True(t, read.State.Raw.IsNull(), "state must be removed")
						return
					}
					require.True(t, read.Diagnostics.HasError())
					assert.Contains(t, read.Diagnostics.Errors()[0].Detail(), c.wantErr)
					assert.False(t, read.State.Raw.IsNull(), "state must be kept on an error that is not a 404")
				})
			}
		})
	}
}

func TestSE24DataSource_Schema(t *testing.T) {
	for _, tc := range se24Cases() {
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
			for _, n := range tc.secrets {
				_, exposed := attrs[n]
				assert.False(t, exposed, "the API never returns %s, so the data source must not expose it", n)
			}

			var meta datasource.MetadataResponse
			tc.newDS().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, "betterado_serviceendpoint_"+tc.name, meta.TypeName)
		})
	}
}

func TestSE24DataSource_ExactlyOneOfIDAndName(t *testing.T) {
	for _, tc := range se24Cases() {
		t.Run(tc.name, func(t *testing.T) {
			ds := tc.newDS()
			invalid := func(values map[string]string) bool {
				failed := false
				for _, v := range ds.(datasource.DataSourceWithConfigValidators).ConfigValidators(context.Background()) {
					resp := &datasource.ValidateConfigResponse{}
					v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: dataSourceConfig(t, ds, values)}, resp)
					failed = failed || resp.Diagnostics.HasError()
				}
				return failed
			}
			assert.False(t, invalid(map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()}))
			assert.False(t, invalid(map[string]string{"project_id": "p", "service_endpoint_name": "n"}))
			assert.True(t, invalid(map[string]string{"project_id": "p"}))
			assert.True(t, invalid(map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "n"}))
		})
	}
}

func TestSE24DataSource_ReadByID(t *testing.T) {
	for _, tc := range se24Cases() {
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
			for attr, want := range tc.wantDS {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
			var auth types.Map
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.Equal(t, tc.wantScheme, auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func TestSE24DataSource_ReadByName(t *testing.T) {
	for _, tc := range se24Cases() {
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
			for attr, want := range tc.wantDS {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
		})
	}
}

func TestSE24DataSource_Errors(t *testing.T) {
	for _, tc := range se24Cases() {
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
					se, _, agg := newImportMocks(t)
					c.setup(se)
					ds := tc.newDS()
					tc.setDSClient(ds, agg)
					resp := readDS(t, ds, c.cfg)
					require.True(t, resp.Diagnostics.HasError())
					assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), c.want)
				})
			}
		})
	}
}

func TestSE24DataSource_ReadWithoutClient(t *testing.T) {
	for _, tc := range se24Cases() {
		t.Run(tc.name, func(t *testing.T) {
			resp := readDS(t, tc.newDS(), map[string]string{"project_id": "p", "service_endpoint_name": "n"})
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}
