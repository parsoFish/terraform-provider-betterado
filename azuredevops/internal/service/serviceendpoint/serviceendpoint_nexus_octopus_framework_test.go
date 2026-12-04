//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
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

// seNexusOctopusCase describes one of the two endpoint types of this package of work.
type seNexusOctopusCase struct {
	name        string
	newResource func() resource.Resource
	setClient   func(r resource.Resource, c *client.AggregatedClient)
	newDS       func() datasource.DataSource
	setDSClient func(d datasource.DataSource, c *client.AggregatedClient)
	endpoint    func() *serviceendpoint.ServiceEndpoint
	wantType    string
	scheme      string
	// strings expected after import + Read, and on the data source.
	wantResource map[string]string
	wantData     map[string]string
	nullSecret   string
}

func seNexusOctopusCases() []seNexusOctopusCase {
	return []seNexusOctopusCase{
		{
			name:        "nexus",
			newResource: NewServiceEndpointNexusResource,
			setClient:   func(r resource.Resource, c *client.AggregatedClient) { r.(*ServiceEndpointNexusResource).client = c },
			newDS:       NewServiceEndpointNexusDataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointNexusDataSource).client = c
			},
			wantType: "NexusIqServiceConnection",
			scheme:   "UsernamePassword",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-nexus"), Type: converter.String("NexusIqServiceConnection"),
					Description: converter.String("nexus desc"), Url: converter.String("https://nexus.example.com"),
					Authorization: &serviceendpoint.EndpointAuthorization{
						Scheme: converter.String("UsernamePassword"), Parameters: &map[string]string{"username": "alice"},
					},
				}
			},
			wantResource: map[string]string{
				"project_id": importTestProjectID.String(), "id": importTestEndpointID.String(),
				"service_endpoint_name": "ep-nexus", "description": "nexus desc", "url": "https://nexus.example.com", "username": "alice",
			},
			wantData: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-nexus",
				"description": "nexus desc", "url": "https://nexus.example.com", "username": "alice",
			},
			nullSecret: "password",
		},
		{
			name:        "octopusdeploy",
			newResource: NewServiceEndpointOctopusDeployResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointOctopusDeployResource).client = c
			},
			newDS: NewServiceEndpointOctopusDeployDataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointOctopusDeployDataSource).client = c
			},
			wantType: "OctopusEndpoint",
			scheme:   "Token",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-octo"), Type: converter.String("OctopusEndpoint"),
					Description: converter.String("octo desc"), Url: converter.String("https://octopus.example.com"),
					Authorization: &serviceendpoint.EndpointAuthorization{Scheme: converter.String("Token"), Parameters: &map[string]string{}},
					Data:          &map[string]string{"ignoreSslErrors": "true"},
				}
			},
			wantResource: map[string]string{
				"project_id": importTestProjectID.String(), "id": importTestEndpointID.String(),
				"service_endpoint_name": "ep-octo", "description": "octo desc", "url": "https://octopus.example.com",
			},
			wantData: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-octo",
				"description": "octo desc", "url": "https://octopus.example.com",
			},
			nullSecret: "api_key",
		},
	}
}

func seNexusOctopusBool(t *testing.T, state tfsdk.State, name string) types.Bool {
	t.Helper()
	var v types.Bool
	require.False(t, state.GetAttribute(context.Background(), path.Root(name), &v).HasError(), name)
	return v
}

func seNexusOctopusAuthScheme(t *testing.T, state tfsdk.State) string {
	t.Helper()
	var auth types.Map
	require.False(t, state.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
	return auth.Elements()["scheme"].(types.String).ValueString()
}

func TestServiceEndpointNexusOctopus_ImplementsImportState(t *testing.T) {
	for _, tc := range seNexusOctopusCases() {
		_, ok := tc.newResource().(resource.ResourceWithImportState)
		assert.True(t, ok, tc.name)
	}
}

func TestServiceEndpointNexusOctopus_ImportThenRead(t *testing.T) {
	for _, tc := range seNexusOctopusCases() {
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
			require.False(t, read.State.Raw.IsNull())

			for attr, want := range tc.wantResource {
				assert.Equal(t, want, stringAttr(t, read.State, attr).ValueString(), attr)
			}
			assert.True(t, stringAttr(t, read.State, tc.nullSecret).IsNull(), "%s must stay null: the API never returns it", tc.nullSecret)
			assert.Equal(t, tc.scheme, seNexusOctopusAuthScheme(t, read.State))
		})
	}
}

func TestServiceEndpointOctopusDeploy_ImportKeepsIgnoreSSLDefaultWhenAPIOmitsIt(t *testing.T) {
	se, _, agg := newImportMocks(t)
	ep := seNexusOctopusCases()[1].endpoint()
	ep.Data = &map[string]string{}
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
	r := NewServiceEndpointOctopusDeployResource()
	r.(*ServiceEndpointOctopusDeployResource).client = agg

	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	got := seNexusOctopusBool(t, read.State, "ignore_ssl_error")
	assert.False(t, got.IsNull(), "a null value would plan an update against the schema default")
	assert.False(t, got.ValueBool())
}

func TestServiceEndpointOctopusDeploy_ReadIgnoreSSLTrue(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(seNexusOctopusCases()[1].endpoint(), nil)
	r := NewServiceEndpointOctopusDeployResource()
	r.(*ServiceEndpointOctopusDeployResource).client = agg

	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	assert.True(t, seNexusOctopusBool(t, read.State, "ignore_ssl_error").ValueBool())
}

func TestServiceEndpointNexusOctopus_ImportResolvesProjectName(t *testing.T) {
	for _, tc := range seNexusOctopusCases() {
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
		})
	}
}

func TestServiceEndpointNexusOctopus_ImportRejectsBadInput(t *testing.T) {
	for _, tc := range seNexusOctopusCases() {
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

func TestServiceEndpointNexusOctopus_ReadRemovesDeletedEndpoint(t *testing.T) {
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(404)}
	for _, tc := range seNexusOctopusCases() {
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

func TestServiceEndpointNexusOctopus_ReadReturnsOtherErrors(t *testing.T) {
	for _, tc := range seNexusOctopusCases() {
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

func TestServiceEndpointNexusOctopusDataSource_Schema(t *testing.T) {
	for _, tc := range seNexusOctopusCases() {
		t.Run(tc.name, func(t *testing.T) {
			sResp, _ := dataSourceSchemaAndType(t, tc.newDS())
			attrs := sResp.Schema.Attributes
			assert.True(t, attrs["project_id"].IsRequired())
			for _, n := range []string{"service_endpoint_id", "service_endpoint_name"} {
				assert.True(t, attrs[n].IsOptional(), n)
				assert.True(t, attrs[n].IsComputed(), n)
			}
			for _, n := range []string{"description", "url", "authorization"} {
				assert.True(t, attrs[n].IsComputed(), n)
				assert.False(t, attrs[n].IsOptional(), n)
			}
			_, hasSecret := attrs[tc.nullSecret]
			assert.False(t, hasSecret, "the API never returns %s, so the data source must not expose it", tc.nullSecret)

			var meta datasource.MetadataResponse
			tc.newDS().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, "betterado_serviceendpoint_"+tc.name, meta.TypeName)
		})
	}
}

func TestServiceEndpointNexusOctopusDataSource_ExactlyOneOfIDAndName(t *testing.T) {
	for _, tc := range seNexusOctopusCases() {
		t.Run(tc.name, func(t *testing.T) {
			ds := tc.newDS()
			failed := func(values map[string]string) bool {
				bad := false
				for _, v := range ds.(datasource.DataSourceWithConfigValidators).ConfigValidators(context.Background()) {
					resp := &datasource.ValidateConfigResponse{}
					v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: dataSourceConfig(t, ds, values)}, resp)
					bad = bad || resp.Diagnostics.HasError()
				}
				return bad
			}
			assert.False(t, failed(map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()}))
			assert.False(t, failed(map[string]string{"project_id": "p", "service_endpoint_name": "n"}))
			assert.True(t, failed(map[string]string{"project_id": "p"}))
			assert.True(t, failed(map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "n"}))
		})
	}
}

func TestServiceEndpointNexusOctopusDataSource_ReadByID(t *testing.T) {
	for _, tc := range seNexusOctopusCases() {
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
			for attr, want := range tc.wantData {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
			assert.Equal(t, tc.scheme, seNexusOctopusAuthScheme(t, resp.State))
		})
	}
}

func TestServiceEndpointOctopusDeployDataSource_IgnoreSSLError(t *testing.T) {
	for raw, want := range map[string]bool{"true": true, "false": false, "": false} {
		t.Run("ignoreSslErrors="+raw, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			ep := seNexusOctopusCases()[1].endpoint()
			ep.Data = &map[string]string{"ignoreSslErrors": raw}
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
			ds := NewServiceEndpointOctopusDeployDataSource()
			ds.(*ServiceEndpointOctopusDeployDataSource).client = agg

			resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, want, seNexusOctopusBool(t, resp.State, "ignore_ssl_error").ValueBool())
		})
	}
}

func TestServiceEndpointOctopusDeployDataSource_RejectsMalformedIgnoreSSL(t *testing.T) {
	se, _, agg := newImportMocks(t)
	ep := seNexusOctopusCases()[1].endpoint()
	ep.Data = &map[string]string{"ignoreSslErrors": "maybe"}
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
	ds := NewServiceEndpointOctopusDeployDataSource()
	ds.(*ServiceEndpointOctopusDeployDataSource).client = agg

	resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "maybe")
}

func TestServiceEndpointNexusOctopusDataSource_ReadByName(t *testing.T) {
	for _, tc := range seNexusOctopusCases() {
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
			for attr, want := range tc.wantData {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
		})
	}
}

func TestServiceEndpointNexusOctopusDataSource_Errors(t *testing.T) {
	for _, tc := range seNexusOctopusCases() {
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
				"404 by id": {byID, func(se *azdosdkmocks.MockServiceendpointClient) {
					se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(404)})
				}, "no service endpoint with ID"},
				"api error by id": {byID, func(se *azdosdkmocks.MockServiceendpointClient) {
					se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, errors.New("kaboom"))
				}, "kaboom"},
				"wrong type by id": {byID, func(se *azdosdkmocks.MockServiceendpointClient) {
					se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(wrongType, nil)
				}, "someothertype"},
				"no match by name": {byName, func(se *azdosdkmocks.MockServiceendpointClient) {
					se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), gomock.Any()).Return(&[]serviceendpoint.ServiceEndpoint{}, nil)
				}, "found in project"},
				"api error by name": {byName, func(se *azdosdkmocks.MockServiceendpointClient) {
					se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), gomock.Any()).Return(nil, errors.New("kaboom"))
				}, "kaboom"},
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

func TestServiceEndpointNexusOctopusDataSource_ReadWithoutClient(t *testing.T) {
	for _, tc := range seNexusOctopusCases() {
		t.Run(tc.name, func(t *testing.T) {
			resp := readDS(t, tc.newDS(), map[string]string{"project_id": "p", "service_endpoint_name": "n"})
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}
