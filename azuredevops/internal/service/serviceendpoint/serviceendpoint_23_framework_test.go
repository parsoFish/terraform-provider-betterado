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

// se23ResourceCase describes one of the three resources that gained ImportState
// (marketplace publishing, Artifactory, Azure DevOps) and its data source.
type se23ResourceCase struct {
	name        string
	newResource func() resource.Resource
	setClient   func(r resource.Resource, c *client.AggregatedClient)
	newDS       func() datasource.DataSource
	setDSClient func(d datasource.DataSource, c *client.AggregatedClient)
	wantType    string
	endpoint    func() *serviceendpoint.ServiceEndpoint
	// wantAfterImport: attribute -> value after ImportState + Read.
	wantAfterImport map[string]string
	// wantNullAfterImport: secret attributes the API never returns.
	wantNullAfterImport []string
	// wantDS: attribute -> value the data source reports.
	wantDS map[string]string
	// computedOnly lists the data source attributes that are read-only.
	computedOnly []string
}

func se23ResourceCases() []se23ResourceCase {
	return []se23ResourceCase{
		{
			name:        "visualstudiomarketplace",
			newResource: NewServiceEndpointVisualStudioMarketplaceResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointVisualStudioMarketplaceResource).client = c
			},
			newDS: NewServiceEndpointVisualStudioMarketplaceDataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointVisualStudioMarketplaceDataSource).client = c
			},
			wantType: "TFSMarketplacePublishing",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-market"), Type: converter.String("TFSMarketplacePublishing"),
					Description: converter.String("market desc"), Url: converter.String("https://marketplace.example.com"),
					Authorization: &serviceendpoint.EndpointAuthorization{Scheme: converter.String("Token")},
				}
			},
			wantAfterImport: map[string]string{
				"project_id": importTestProjectID.String(), "id": importTestEndpointID.String(),
				"service_endpoint_name": "ep-market", "description": "market desc", "url": "https://marketplace.example.com",
			},
			wantDS: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-market",
				"description": "market desc", "url": "https://marketplace.example.com",
			},
			computedOnly: []string{"description", "url", "authorization"},
		},
		{
			name:        "artifactory",
			newResource: NewServiceEndpointArtifactoryResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointArtifactoryResource).client = c
			},
			newDS: NewServiceEndpointArtifactoryDataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointArtifactoryDataSource).client = c
			},
			wantType: "artifactoryService",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-art"), Type: converter.String("artifactoryService"),
					Description: converter.String("art desc"), Url: converter.String("https://artifactory.example.com"),
					Authorization: &serviceendpoint.EndpointAuthorization{Scheme: converter.String("Token")},
				}
			},
			wantAfterImport: map[string]string{
				"project_id": importTestProjectID.String(), "id": importTestEndpointID.String(),
				"service_endpoint_name": "ep-art", "description": "art desc", "url": "https://artifactory.example.com",
			},
			wantDS: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-art",
				"description": "art desc", "url": "https://artifactory.example.com",
			},
			computedOnly: []string{"description", "url", "authorization"},
		},
		{
			name:        "azuredevops",
			newResource: NewServiceEndpointAzureDevOpsResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointAzureDevOpsResource).client = c
			},
			newDS: NewServiceEndpointAzureDevOpsDataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointAzureDevOpsDataSource).client = c
			},
			wantType: "AZDOAPI",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-azdo"), Type: converter.String("AZDOAPI"),
					Description: converter.String("azdo desc"), Url: converter.String("https://dev.azure.com/example"),
					Authorization: &serviceendpoint.EndpointAuthorization{Scheme: converter.String("Token")},
					Data:          &map[string]string{"releaseUrl": "https://vsrm.dev.azure.com/example"},
				}
			},
			wantAfterImport: map[string]string{
				"project_id": importTestProjectID.String(), "id": importTestEndpointID.String(),
				"service_endpoint_name": "ep-azdo", "description": "azdo desc",
				"org_url": "https://dev.azure.com/example", "release_api_url": "https://vsrm.dev.azure.com/example",
			},
			wantNullAfterImport: []string{"personal_access_token"},
			wantDS: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-azdo",
				"description": "azdo desc", "org_url": "https://dev.azure.com/example",
				"release_api_url": "https://vsrm.dev.azure.com/example",
			},
			computedOnly: []string{"description", "org_url", "release_api_url", "authorization"},
		},
	}
}

func TestServiceEndpoint23_ImplementsImportState(t *testing.T) {
	for _, tc := range se23ResourceCases() {
		_, ok := tc.newResource().(resource.ResourceWithImportState)
		assert.True(t, ok, tc.name)
	}
}

func TestServiceEndpoint23_ImportThenRead(t *testing.T) {
	for _, tc := range se23ResourceCases() {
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
			assert.Equal(t, "Token", auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

// TestServiceEndpoint23_ImportLeavesAuthenticationBlocksEmpty: marketplace and
// Artifactory carry their credentials in blocks, which the API never returns; an
// imported resource starts with empty blocks, not unknown or error values.
func TestServiceEndpoint23_ImportLeavesAuthenticationBlocksEmpty(t *testing.T) {
	for _, tc := range se23ResourceCases() {
		if tc.name == "azuredevops" {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			_, _, agg := newImportMocks(t)
			r := tc.newResource()
			tc.setClient(r, agg)
			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			for _, block := range []string{"authentication_token", "authentication_basic"} {
				var got types.List
				require.False(t, imp.State.GetAttribute(context.Background(), path.Root(block), &got).HasError(), block)
				assert.False(t, got.IsNull(), block)
				assert.False(t, got.IsUnknown(), block)
				assert.Empty(t, got.Elements(), block)
			}
		})
	}
}

func TestServiceEndpoint23_ImportResolvesProjectName(t *testing.T) {
	for _, tc := range se23ResourceCases() {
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

func TestServiceEndpoint23_ImportRejectsBadInput(t *testing.T) {
	for _, tc := range se23ResourceCases() {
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

func TestServiceEndpoint23_ReadRemovesDeletedEndpoint(t *testing.T) {
	for _, tc := range se23ResourceCases() {
		for name, result := range map[string]struct {
			ep  *serviceendpoint.ServiceEndpoint
			err error
		}{
			"404":        {err: azuredevops.WrappedError{StatusCode: converter.Int(404)}},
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

func TestServiceEndpoint23_ReadReturnsOtherErrors(t *testing.T) {
	for _, tc := range se23ResourceCases() {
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

func TestServiceEndpoint23_DataSourceSchema(t *testing.T) {
	for _, tc := range se23ResourceCases() {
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
			for _, secret := range []string{"password", "personal_access_token", "token"} {
				_, has := attrs[secret]
				assert.False(t, has, "the API never returns %s, so the data source must not expose it", secret)
			}
			var meta datasource.MetadataResponse
			tc.newDS().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, "betterado_serviceendpoint_"+tc.name, meta.TypeName)
		})
	}
}

func TestServiceEndpoint23_DataSourceExactlyOneOfIDAndName(t *testing.T) {
	for _, tc := range se23ResourceCases() {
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

func TestServiceEndpoint23_DataSourceReadByID(t *testing.T) {
	for _, tc := range se23ResourceCases() {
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
			assert.Equal(t, "Token", auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func TestServiceEndpoint23_DataSourceReadByName(t *testing.T) {
	for _, tc := range se23ResourceCases() {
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

func TestServiceEndpoint23_DataSourceErrors(t *testing.T) {
	for _, tc := range se23ResourceCases() {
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

func TestServiceEndpoint23_DataSourceReadWithoutClient(t *testing.T) {
	for _, tc := range se23ResourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			resp := readDS(t, tc.newDS(), map[string]string{"project_id": "p", "service_endpoint_name": "n"})
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}
