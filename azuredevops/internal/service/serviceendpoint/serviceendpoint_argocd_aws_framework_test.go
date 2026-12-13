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
				r.(*endpointResource).client = c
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
				r.(*endpointResource).client = c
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
	r.(*endpointResource).client = agg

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
	r.(*endpointResource).client = agg

	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)

	var oidc types.Bool
	require.False(t, read.State.GetAttribute(context.Background(), path.Root("use_oidc"), &oidc).HasError())
	assert.True(t, oidc.ValueBool())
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
				ds.(*endpointDataSource).client = c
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
				ds.(*endpointDataSource).client = c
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
		ds.(*endpointDataSource).client = agg

		resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var oidc types.Bool
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("use_oidc"), &oidc).HasError())
		assert.Equal(t, want, oidc.ValueBool(), "useOIDC=%q", value)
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
			ds.(*endpointDataSource).client = agg

			resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, "ep-aws", stringAttr(t, resp.State, "service_endpoint_name").ValueString())
		})
	}
}
