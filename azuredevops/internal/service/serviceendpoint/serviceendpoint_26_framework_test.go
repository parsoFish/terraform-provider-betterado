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

// Import and data source tests for betterado_serviceendpoint_gitlab,
// _incomingwebhook and _jenkins. The helpers (runImport, runReadFrom,
// stringAttr, newImportMocks, readDS) are the shared ones of the typed
// service endpoint tests.

type se26Case struct {
	name         string
	newResource  func() resource.Resource
	newDataSrc   func() datasource.DataSource
	setClient    func(r resource.Resource, c *client.AggregatedClient)
	setDSClient  func(d datasource.DataSource, c *client.AggregatedClient)
	endpointType string
	endpoint     func() *serviceendpoint.ServiceEndpoint
	// wantAfterImport: string attribute -> value after ImportState + Read.
	wantAfterImport map[string]string
	// wantNullAfterImport: secrets the API never returns.
	wantNullAfterImport []string
	// wantDataValues: string attribute -> value of the data source.
	wantDataValues map[string]string
	// computedOnly: data source attributes that must be computed and not settable.
	computedOnly []string
	// secretAttr: the resource's write-only attribute the data source must not expose.
	secretAttr string
}

func se26Cases() []se26Case {
	return []se26Case{
		{
			name:        "gitlab",
			newResource: NewServiceEndpointGitLabResource,
			newDataSrc:  NewServiceEndpointGitLabDataSource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointGitLabResource).client = c
			},
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointGitLabDataSource).client = c
			},
			endpointType: "gitlab",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id:          &importTestEndpointID,
					Name:        converter.String("ep-gitlab"),
					Type:        converter.String("gitlab"),
					Description: converter.String("gitlab desc"),
					Url:         converter.String("https://gitlab.example.com"),
					Authorization: &serviceendpoint.EndpointAuthorization{
						Scheme: converter.String("Token"),
					},
					Data: &map[string]string{"username": "alice"},
				}
			},
			wantAfterImport: map[string]string{
				"project_id":            importTestProjectID.String(),
				"id":                    importTestEndpointID.String(),
				"service_endpoint_name": "ep-gitlab",
				"description":           "gitlab desc",
				"url":                   "https://gitlab.example.com",
				"username":              "alice",
			},
			wantNullAfterImport: []string{"api_token"},
			wantDataValues: map[string]string{
				"service_endpoint_id":   importTestEndpointID.String(),
				"service_endpoint_name": "ep-gitlab",
				"description":           "gitlab desc",
				"url":                   "https://gitlab.example.com",
				"username":              "alice",
			},
			computedOnly: []string{"description", "url", "username", "authorization"},
			secretAttr:   "api_token",
		},
		{
			name:        "incomingwebhook",
			newResource: NewServiceEndpointIncomingWebhookResource,
			newDataSrc:  NewServiceEndpointIncomingWebhookDataSource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointIncomingWebhookResource).client = c
			},
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointIncomingWebhookDataSource).client = c
			},
			endpointType: "incomingwebhook",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id:          &importTestEndpointID,
					Name:        converter.String("ep-hook"),
					Type:        converter.String("incomingwebhook"),
					Description: converter.String("hook desc"),
					Url:         converter.String("https://dev.azure.com"),
					Authorization: &serviceendpoint.EndpointAuthorization{
						Scheme:     converter.String("None"),
						Parameters: &map[string]string{"webhookname": "my-hook", "header": "X-Header"},
					},
				}
			},
			wantAfterImport: map[string]string{
				"project_id":            importTestProjectID.String(),
				"id":                    importTestEndpointID.String(),
				"service_endpoint_name": "ep-hook",
				"description":           "hook desc",
				"webhook_name":          "my-hook",
				"http_header":           "X-Header",
				"secret":                "",
			},
			wantDataValues: map[string]string{
				"service_endpoint_id":   importTestEndpointID.String(),
				"service_endpoint_name": "ep-hook",
				"description":           "hook desc",
				"webhook_name":          "my-hook",
				"http_header":           "X-Header",
			},
			computedOnly: []string{"description", "webhook_name", "http_header", "authorization"},
			secretAttr:   "secret",
		},
		{
			name:        "jenkins",
			newResource: NewServiceEndpointJenkinsResource,
			newDataSrc:  NewServiceEndpointJenkinsDataSource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointJenkinsResource).client = c
			},
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointJenkinsDataSource).client = c
			},
			endpointType: "Jenkins",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id:          &importTestEndpointID,
					Name:        converter.String("ep-jenkins"),
					Type:        converter.String("Jenkins"),
					Description: converter.String("jenkins desc"),
					Url:         converter.String("https://jenkins.example.com"),
					Authorization: &serviceendpoint.EndpointAuthorization{
						Scheme:     converter.String("UsernamePassword"),
						Parameters: &map[string]string{"username": "bob"},
					},
					Data: &map[string]string{"AcceptUntrustedCerts": "true"},
				}
			},
			wantAfterImport: map[string]string{
				"project_id":            importTestProjectID.String(),
				"id":                    importTestEndpointID.String(),
				"service_endpoint_name": "ep-jenkins",
				"description":           "jenkins desc",
				"url":                   "https://jenkins.example.com",
				"username":              "bob",
			},
			wantNullAfterImport: []string{"password"},
			wantDataValues: map[string]string{
				"service_endpoint_id":   importTestEndpointID.String(),
				"service_endpoint_name": "ep-jenkins",
				"description":           "jenkins desc",
				"url":                   "https://jenkins.example.com",
				"username":              "bob",
			},
			computedOnly: []string{"description", "url", "username", "accept_untrusted_certs", "authorization"},
			secretAttr:   "password",
		},
	}
}

func se26Scheme(ep *serviceendpoint.ServiceEndpoint) string {
	return *ep.Authorization.Scheme
}

func TestServiceEndpoint26_ImplementsImportState(t *testing.T) {
	for _, tc := range se26Cases() {
		_, ok := tc.newResource().(resource.ResourceWithImportState)
		assert.True(t, ok, tc.name)
	}
}

func TestServiceEndpoint26_ImportThenRead(t *testing.T) {
	for _, tc := range se26Cases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			ep := tc.endpoint()
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String(importTestProjectID.String()),
			}).Return(ep, nil)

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
			assert.Equal(t, se26Scheme(ep), auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

// A Jenkins endpoint whose data map lacks AcceptUntrustedCerts imports with the
// schema default (false), so the first plan after import shows no diff.
func TestServiceEndpoint26_JenkinsImportWithoutAcceptUntrustedCerts(t *testing.T) {
	se, _, agg := newImportMocks(t)
	ep := se26Cases()[2].endpoint()
	ep.Data = nil
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)

	r := NewServiceEndpointJenkinsResource()
	r.(*ServiceEndpointJenkinsResource).client = agg
	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)

	var accept types.Bool
	require.False(t, read.State.GetAttribute(context.Background(), path.Root("accept_untrusted_certs"), &accept).HasError())
	assert.False(t, accept.IsNull())
	assert.False(t, accept.ValueBool())
}

func TestServiceEndpoint26_JenkinsImportReadsAcceptUntrustedCerts(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(se26Cases()[2].endpoint(), nil)

	r := NewServiceEndpointJenkinsResource()
	r.(*ServiceEndpointJenkinsResource).client = agg
	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)

	var accept types.Bool
	require.False(t, read.State.GetAttribute(context.Background(), path.Root("accept_untrusted_certs"), &accept).HasError())
	assert.True(t, accept.ValueBool())
}

func TestServiceEndpoint26_ImportResolvesProjectName(t *testing.T) {
	for _, tc := range se26Cases() {
		t.Run(tc.name, func(t *testing.T) {
			_, co, agg := newImportMocks(t)
			co.EXPECT().GetProject(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args core.GetProjectArgs) (*core.TeamProject, error) {
					require.NotNil(t, args.ProjectId)
					assert.Equal(t, "my project", *args.ProjectId)
					return &core.TeamProject{Id: &importTestProjectID}, nil
				},
			)
			r := tc.newResource()
			tc.setClient(r, agg)
			imp := runImport(t, r, "my project/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			assert.Equal(t, importTestProjectID.String(), stringAttr(t, imp.State, "project_id").ValueString())
			assert.Equal(t, importTestEndpointID.String(), stringAttr(t, imp.State, "id").ValueString())
		})
	}
}

func TestServiceEndpoint26_ImportRejectsBadInput(t *testing.T) {
	for _, tc := range se26Cases() {
		t.Run(tc.name, func(t *testing.T) {
			// A malformed ID makes no API call: the mocks fail the test on any call.
			_, _, agg := newImportMocks(t)
			r := tc.newResource()
			tc.setClient(r, agg)
			for _, bad := range []string{"", importTestEndpointID.String(), "p/not-a-uuid", "p/" + importTestEndpointID.String() + "/x"} {
				assert.True(t, runImport(t, r, bad).Diagnostics.HasError(), "id %q", bad)
			}
		})
	}
}

func TestServiceEndpoint26_ImportProjectLookupFailure(t *testing.T) {
	for _, tc := range se26Cases() {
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

func TestServiceEndpoint26_ReadRemovesDeletedEndpoint(t *testing.T) {
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(404)}
	for _, tc := range se26Cases() {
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

func TestServiceEndpoint26_ReadReturnsOtherErrors(t *testing.T) {
	for _, tc := range se26Cases() {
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

func TestServiceEndpoint26_DataSourceSchema(t *testing.T) {
	for _, tc := range se26Cases() {
		t.Run(tc.name, func(t *testing.T) {
			sResp, _ := dataSourceSchemaAndType(t, tc.newDataSrc())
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
			_, exposesSecret := attrs[tc.secretAttr]
			assert.False(t, exposesSecret, "the API never returns %s, so the data source must not expose it", tc.secretAttr)

			var meta datasource.MetadataResponse
			tc.newDataSrc().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, "betterado_serviceendpoint_"+tc.name, meta.TypeName)
		})
	}
}

func TestServiceEndpoint26_DataSourceExactlyOneOfIDAndName(t *testing.T) {
	for _, tc := range se26Cases() {
		t.Run(tc.name, func(t *testing.T) {
			ds := tc.newDataSrc()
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

func se26AssertDataSourceState(t *testing.T, tc se26Case, resp *datasource.ReadResponse) {
	t.Helper()
	for attr, want := range tc.wantDataValues {
		assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
	}
	var auth types.Map
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
	assert.Equal(t, se26Scheme(tc.endpoint()), auth.Elements()["scheme"].(types.String).ValueString())
	if tc.name == "jenkins" {
		var accept types.Bool
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("accept_untrusted_certs"), &accept).HasError())
		assert.True(t, accept.ValueBool())
	}
}

func TestServiceEndpoint26_DataSourceReadByID(t *testing.T) {
	for _, tc := range se26Cases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String("some project"),
			}).Return(tc.endpoint(), nil)
			ds := tc.newDataSrc()
			tc.setDSClient(ds, agg)

			resp := readDS(t, ds, map[string]string{"project_id": "some project", "service_endpoint_id": importTestEndpointID.String()})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, "some project", stringAttr(t, resp.State, "project_id").ValueString())
			se26AssertDataSourceState(t, tc, resp)
		})
	}
}

func TestServiceEndpoint26_DataSourceReadByName(t *testing.T) {
	for _, tc := range se26Cases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), serviceendpoint.GetServiceEndpointsByNamesArgs{
				Project:       converter.String("p"),
				EndpointNames: &[]string{"the-name"},
				Type:          converter.String(tc.endpointType),
			}).Return(&[]serviceendpoint.ServiceEndpoint{*tc.endpoint()}, nil)
			ds := tc.newDataSrc()
			tc.setDSClient(ds, agg)

			resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_name": "the-name"})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			se26AssertDataSourceState(t, tc, resp)
		})
	}
}

func TestServiceEndpoint26_DataSourceErrors(t *testing.T) {
	for _, tc := range se26Cases() {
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
					ds := tc.newDataSrc()
					tc.setDSClient(ds, agg)
					resp := readDS(t, ds, c.cfg)
					require.True(t, resp.Diagnostics.HasError())
					assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), c.want)
				})
			}
		})
	}
}

func TestServiceEndpoint26_DataSourceReadWithoutClient(t *testing.T) {
	for _, tc := range se26Cases() {
		t.Run(tc.name, func(t *testing.T) {
			resp := readDS(t, tc.newDataSrc(), map[string]string{"project_id": "p", "service_endpoint_name": "n"})
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestServiceEndpoint26_JenkinsDataSourceRejectsMalformedAcceptUntrustedCerts(t *testing.T) {
	se, _, agg := newImportMocks(t)
	ep := se26Cases()[2].endpoint()
	ep.Data = &map[string]string{"AcceptUntrustedCerts": "maybe"}
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
	ds := NewServiceEndpointJenkinsDataSource()
	ds.(*ServiceEndpointJenkinsDataSource).client = agg

	resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "AcceptUntrustedCerts")
}
