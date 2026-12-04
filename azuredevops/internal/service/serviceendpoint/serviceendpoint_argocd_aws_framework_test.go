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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// seArgoCDAwsResourceCase describes one of the two resources for the import tests.
type seArgoCDAwsResourceCase struct {
	name        string
	newResource func() resource.Resource
	setClient   func(r resource.Resource, c *client.AggregatedClient)
	endpoint    *serviceendpoint.ServiceEndpoint
	// wantAfterImport: string attribute -> value after ImportState + Read.
	wantAfterImport map[string]string
}

func seArgoCDAwsResourceCases() []seArgoCDAwsResourceCase {
	return []seArgoCDAwsResourceCase{
		{
			name:        "argocd",
			newResource: NewServiceEndpointArgoCDResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointArgoCDResource).client = c
			},
			endpoint: &serviceendpoint.ServiceEndpoint{
				Id:          &importTestEndpointID,
				Name:        converter.String("ep-argocd"),
				Description: converter.String("argocd desc"),
				Url:         converter.String("https://argocd.example.com"),
				Authorization: &serviceendpoint.EndpointAuthorization{
					Scheme:     converter.String("Token"),
					Parameters: &map[string]string{},
				},
			},
			wantAfterImport: map[string]string{
				"project_id":            importTestProjectID.String(),
				"id":                    importTestEndpointID.String(),
				"service_endpoint_name": "ep-argocd",
				"description":           "argocd desc",
				"url":                   "https://argocd.example.com",
			},
		},
		{
			name:        "aws",
			newResource: NewServiceEndpointAwsResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointAwsResource).client = c
			},
			endpoint: &serviceendpoint.ServiceEndpoint{
				Id:          &importTestEndpointID,
				Name:        converter.String("ep-aws"),
				Description: converter.String("aws desc"),
				Url:         converter.String("https://aws.amazon.com/"),
				Authorization: &serviceendpoint.EndpointAuthorization{
					Scheme: converter.String("UsernamePassword"),
					Parameters: &map[string]string{
						"username":        "AKIAEXAMPLE",
						"assumeRoleArn":   "arn:aws:iam::123456789012:role/example",
						"roleSessionName": "session",
						"externalId":      "ext",
						"useOIDC":         "True",
					},
				},
			},
			wantAfterImport: map[string]string{
				"project_id":            importTestProjectID.String(),
				"id":                    importTestEndpointID.String(),
				"service_endpoint_name": "ep-aws",
				"description":           "aws desc",
				"access_key_id":         "AKIAEXAMPLE",
				"role_to_assume":        "arn:aws:iam::123456789012:role/example",
				"role_session_name":     "session",
				"external_id":           "ext",
				// The API never returns these: they start at their schema default.
				"secret_access_key": "",
				"session_token":     "",
			},
		},
	}
}

func TestSeArgoCDAws_ImplementsImportState(t *testing.T) {
	for _, tc := range seArgoCDAwsResourceCases() {
		_, ok := tc.newResource().(resource.ResourceWithImportState)
		assert.True(t, ok, tc.name)
	}
}

func TestSeArgoCDAws_ImportThenRead(t *testing.T) {
	for _, tc := range seArgoCDAwsResourceCases() {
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
			var auth types.Map
			require.False(t, read.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.Equal(t, *tc.endpoint.Authorization.Scheme, auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

// An imported AWS endpoint whose API response omits useOIDC and the optional
// role fields must still plan clean: every attribute has its schema default.
func TestSeArgoCDAws_ImportAwsWithoutOptionalParameters(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(&serviceendpoint.ServiceEndpoint{
		Id:   &importTestEndpointID,
		Name: converter.String("ep-aws"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String("UsernamePassword"),
			Parameters: &map[string]string{"username": "AKIAEXAMPLE"},
		},
	}, nil)
	r := NewServiceEndpointAwsResource()
	r.(*ServiceEndpointAwsResource).client = agg

	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)

	for _, attr := range []string{"role_to_assume", "role_session_name", "external_id", "secret_access_key", "session_token"} {
		got := stringAttr(t, read.State, attr)
		assert.False(t, got.IsNull(), attr)
		assert.Equal(t, "", got.ValueString(), attr)
	}
	var oidc types.Bool
	require.False(t, read.State.GetAttribute(context.Background(), path.Root("use_oidc"), &oidc).HasError())
	assert.False(t, oidc.IsNull())
	assert.False(t, oidc.ValueBool())
}

func TestSeArgoCDAws_ImportAwsReadsUseOIDC(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(seArgoCDAwsResourceCases()[1].endpoint, nil)
	r := NewServiceEndpointAwsResource()
	r.(*ServiceEndpointAwsResource).client = agg

	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)

	var oidc types.Bool
	require.False(t, read.State.GetAttribute(context.Background(), path.Root("use_oidc"), &oidc).HasError())
	assert.True(t, oidc.ValueBool())
}

func TestSeArgoCDAws_ImportResolvesProjectName(t *testing.T) {
	for _, tc := range seArgoCDAwsResourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			_, co, agg := newImportMocks(t)
			co.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(&core.TeamProject{Id: &importTestProjectID}, nil)
			r := tc.newResource()
			tc.setClient(r, agg)
			imp := runImport(t, r, "my project/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			assert.Equal(t, importTestProjectID.String(), stringAttr(t, imp.State, "project_id").ValueString())
		})
	}
}

func TestSeArgoCDAws_ImportRejectsBadInput(t *testing.T) {
	for _, tc := range seArgoCDAwsResourceCases() {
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

func TestSeArgoCDAws_ReadRemovesDeletedEndpoint(t *testing.T) {
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(404)}
	for _, tc := range seArgoCDAwsResourceCases() {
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

func TestSeArgoCDAws_ReadReturnsOtherErrors(t *testing.T) {
	for _, tc := range seArgoCDAwsResourceCases() {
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

// ── data sources ─────────────────────────────────────────────────────────────

type seArgoCDAwsDataSourceCase struct {
	name       string
	newDS      func() datasource.DataSource
	setClient  func(ds datasource.DataSource, c *client.AggregatedClient)
	wantType   string
	endpoint   func() *serviceendpoint.ServiceEndpoint
	wantValues map[string]string
	// computedOnly lists attributes that must be computed and not settable.
	computedOnly []string
}

func seArgoCDAwsDataSourceCases() []seArgoCDAwsDataSourceCase {
	return []seArgoCDAwsDataSourceCase{
		{
			name:  "argocd",
			newDS: NewServiceEndpointArgoCDDataSource,
			setClient: func(ds datasource.DataSource, c *client.AggregatedClient) {
				ds.(*ServiceEndpointArgoCDDataSource).client = c
			},
			wantType: "argocd",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-argocd"), Type: converter.String("argocd"),
					Description: converter.String("argocd desc"), Url: converter.String("https://argocd.example.com"),
					Authorization: &serviceendpoint.EndpointAuthorization{Scheme: converter.String("Token"), Parameters: &map[string]string{}},
				}
			},
			wantValues: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-argocd",
				"description": "argocd desc", "url": "https://argocd.example.com",
			},
			computedOnly: []string{"description", "url", "authorization"},
		},
		{
			name:  "aws",
			newDS: NewServiceEndpointAwsDataSource,
			setClient: func(ds datasource.DataSource, c *client.AggregatedClient) {
				ds.(*ServiceEndpointAwsDataSource).client = c
			},
			wantType: "AWS",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-aws"), Type: converter.String("AWS"),
					Description: converter.String("aws desc"), Url: converter.String("https://aws.amazon.com/"),
					Authorization: &serviceendpoint.EndpointAuthorization{
						Scheme: converter.String("UsernamePassword"),
						Parameters: &map[string]string{
							"username": "AKIAEXAMPLE", "assumeRoleArn": "arn:aws:iam::123456789012:role/example",
							"roleSessionName": "session", "externalId": "ext", "useOIDC": "True",
						},
					},
				}
			},
			wantValues: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-aws",
				"description": "aws desc", "access_key_id": "AKIAEXAMPLE",
				"role_to_assume": "arn:aws:iam::123456789012:role/example", "role_session_name": "session", "external_id": "ext",
			},
			computedOnly: []string{"description", "access_key_id", "role_to_assume", "role_session_name", "external_id", "use_oidc", "authorization"},
		},
	}
}

func TestSeArgoCDAwsDataSource_Schema(t *testing.T) {
	for _, tc := range seArgoCDAwsDataSourceCases() {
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
			for _, secret := range []string{"password", "token", "secret_access_key", "session_token", "authentication_token", "authentication_basic"} {
				_, has := attrs[secret]
				assert.False(t, has, "the API never returns %s, so the data source must not expose it", secret)
			}

			var meta datasource.MetadataResponse
			tc.newDS().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, "betterado_serviceendpoint_"+tc.name, meta.TypeName)
		})
	}
}

func TestSeArgoCDAwsDataSource_ExactlyOneOfIDAndName(t *testing.T) {
	for _, tc := range seArgoCDAwsDataSourceCases() {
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

func TestSeArgoCDAwsDataSource_ReadByIDAndName(t *testing.T) {
	for _, tc := range seArgoCDAwsDataSourceCases() {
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
			assert.Equal(t, *tc.endpoint().Authorization.Scheme, auth.Elements()["scheme"].(types.String).ValueString())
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

func TestSeArgoCDAwsDataSource_AwsUseOIDC(t *testing.T) {
	for value, want := range map[string]bool{"True": true, "false": false, "": false} {
		se, _, agg := newImportMocks(t)
		ep := seArgoCDAwsDataSourceCases()[1].endpoint()
		(*ep.Authorization.Parameters)["useOIDC"] = value
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
		ds := NewServiceEndpointAwsDataSource()
		ds.(*ServiceEndpointAwsDataSource).client = agg

		resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var oidc types.Bool
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("use_oidc"), &oidc).HasError())
		assert.Equal(t, want, oidc.ValueBool(), "useOIDC=%q", value)
	}
}

func TestSeArgoCDAwsDataSource_Errors(t *testing.T) {
	for _, tc := range seArgoCDAwsDataSourceCases() {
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
					tc.setClient(ds, agg)
					resp := readDS(t, ds, c.cfg)
					require.True(t, resp.Diagnostics.HasError())
					assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), c.want)
				})
			}
		})
	}
}

func TestSeArgoCDAwsDataSource_ReadWithoutClient(t *testing.T) {
	for _, tc := range seArgoCDAwsDataSourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			resp := readDS(t, tc.newDS(), map[string]string{"project_id": "p", "service_endpoint_name": "n"})
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

// The service keeps the type spelling an endpoint was created with: the
// resource creates "aws" while the catalogue lists "AWS". The data source reads both.
func TestSeArgoCDAwsDataSource_AwsTypeMatchIgnoresCase(t *testing.T) {
	for _, spelling := range []string{"aws", "AWS", "Aws"} {
		t.Run(spelling, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			ep := seArgoCDAwsDataSourceCases()[1].endpoint()
			ep.Type = converter.String(spelling)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
			ds := NewServiceEndpointAwsDataSource()
			ds.(*ServiceEndpointAwsDataSource).client = agg

			resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, "ep-aws", stringAttr(t, resp.State, "service_endpoint_name").ValueString())
		})
	}
}
