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

// Import and data source tests of the JFrog Artifactory V2 and JFrog
// Distribution V2 service endpoints. Everything here is prefixed jfrogAD so it
// cannot collide with helpers other service endpoint packages add.

type jfrogADCase struct {
	name         string // artifactory | distribution
	endpointType string
	newResource  func() resource.Resource
	setResClient func(r resource.Resource, c *client.AggregatedClient)
	newDS        func() datasource.DataSource
	setDSClient  func(d datasource.DataSource, c *client.AggregatedClient)
}

func jfrogADCases() []jfrogADCase {
	return []jfrogADCase{
		{
			name:         "artifactory",
			endpointType: "jfrogArtifactoryService",
			newResource:  NewServiceEndpointJFrogArtifactoryV2Resource,
			setResClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointJFrogArtifactoryV2Resource).client = c
			},
			newDS: NewServiceEndpointJFrogArtifactoryV2DataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointJFrogArtifactoryV2DataSource).client = c
			},
		},
		{
			name:         "distribution",
			endpointType: "jfrogDistributionService",
			newResource:  NewServiceEndpointJFrogDistributionV2Resource,
			setResClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointJFrogDistributionV2Resource).client = c
			},
			newDS: NewServiceEndpointJFrogDistributionV2DataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointJFrogDistributionV2DataSource).client = c
			},
		},
	}
}

func (c jfrogADCase) endpoint() *serviceendpoint.ServiceEndpoint {
	return &serviceendpoint.ServiceEndpoint{
		Id:          &importTestEndpointID,
		Name:        converter.String("ep-" + c.name),
		Type:        converter.String(c.endpointType),
		Description: converter.String(c.name + " desc"),
		Url:         converter.String("https://" + c.name + ".example.com"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String("Token"),
			Parameters: &map[string]string{},
		},
	}
}

func TestJFrogADResource_ImplementsImportState(t *testing.T) {
	for _, tc := range jfrogADCases() {
		_, ok := tc.newResource().(resource.ResourceWithImportState)
		assert.True(t, ok, tc.name)
	}
}

func TestJFrogADResource_ImportThenRead(t *testing.T) {
	for _, tc := range jfrogADCases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String(importTestProjectID.String()),
			}).Return(tc.endpoint(), nil)

			r := tc.newResource()
			tc.setResClient(r, agg)

			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)

			read := runReadFrom(t, r, imp.State)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
			require.False(t, read.State.Raw.IsNull(), "state must survive Read")

			want := map[string]string{
				"project_id":            importTestProjectID.String(),
				"id":                    importTestEndpointID.String(),
				"service_endpoint_name": "ep-" + tc.name,
				"description":           tc.name + " desc",
				"url":                   "https://" + tc.name + ".example.com",
			}
			for attr, value := range want {
				got := stringAttr(t, read.State, attr)
				assert.False(t, got.IsNull(), attr)
				assert.Equal(t, value, got.ValueString(), attr)
			}
			var auth types.Map
			require.False(t, read.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.Equal(t, "Token", auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func TestJFrogADResource_ImportResolvesProjectName(t *testing.T) {
	for _, tc := range jfrogADCases() {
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
			tc.setResClient(r, agg)
			imp := runImport(t, r, "my project/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			assert.Equal(t, importTestProjectID.String(), stringAttr(t, imp.State, "project_id").ValueString())
			assert.Equal(t, importTestEndpointID.String(), stringAttr(t, imp.State, "id").ValueString())
		})
	}
}

func TestJFrogADResource_ImportRejectsBadInput(t *testing.T) {
	for _, tc := range jfrogADCases() {
		t.Run(tc.name, func(t *testing.T) {
			// A malformed ID makes no API call: the mocks fail the test on any call.
			_, _, agg := newImportMocks(t)
			r := tc.newResource()
			tc.setResClient(r, agg)
			for _, bad := range []string{"", importTestEndpointID.String(), "p/not-a-uuid", "p/" + importTestEndpointID.String() + "/x"} {
				assert.True(t, runImport(t, r, bad).Diagnostics.HasError(), "id %q", bad)
			}
		})
	}
}

func TestJFrogADResource_ReadRemovesDeletedEndpoint(t *testing.T) {
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(404)}
	for _, tc := range jfrogADCases() {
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
				tc.setResClient(r, agg)
				imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
				require.False(t, imp.Diagnostics.HasError())

				read := runReadFrom(t, r, imp.State)
				require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
				assert.True(t, read.State.Raw.IsNull(), "a deleted endpoint must be removed from state")
			})
		}
	}
}

func TestJFrogADResource_ReadReturnsOtherErrors(t *testing.T) {
	for _, tc := range jfrogADCases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).
				Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server error")})
			r := tc.newResource()
			tc.setResClient(r, agg)
			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError())

			read := runReadFrom(t, r, imp.State)
			assert.True(t, read.Diagnostics.HasError(), "a 500 must be a diagnostic, never treated as gone")
			assert.False(t, read.State.Raw.IsNull())
		})
	}
}

func TestJFrogADDataSource_Schema(t *testing.T) {
	for _, tc := range jfrogADCases() {
		t.Run(tc.name, func(t *testing.T) {
			sResp, _ := dataSourceSchemaAndType(t, tc.newDS())
			attrs := sResp.Schema.Attributes
			assert.True(t, attrs["project_id"].IsRequired())
			for _, n := range []string{"service_endpoint_id", "service_endpoint_name"} {
				assert.True(t, attrs[n].IsOptional(), n)
				assert.True(t, attrs[n].IsComputed(), n)
			}
			for _, n := range []string{"description", "url", "authorization"} {
				a, ok := attrs[n]
				require.True(t, ok, n)
				assert.True(t, a.IsComputed(), n)
				assert.False(t, a.IsOptional(), n)
			}
			for _, secret := range []string{"password", "token", "username"} {
				_, present := attrs[secret]
				assert.False(t, present, "the API never returns %s, so the data source must not expose one", secret)
			}

			var meta datasource.MetadataResponse
			tc.newDS().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, "betterado_serviceendpoint_jfrog_"+tc.name+"_v2", meta.TypeName)
		})
	}
}

func TestJFrogADDataSource_ExactlyOneOfIDAndName(t *testing.T) {
	for _, tc := range jfrogADCases() {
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

func jfrogADAssertDataSourceState(t *testing.T, tc jfrogADCase, resp *datasource.ReadResponse) {
	t.Helper()
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	want := map[string]string{
		"service_endpoint_id":   importTestEndpointID.String(),
		"service_endpoint_name": "ep-" + tc.name,
		"description":           tc.name + " desc",
		"url":                   "https://" + tc.name + ".example.com",
	}
	for attr, value := range want {
		assert.Equal(t, value, stringAttr(t, resp.State, attr).ValueString(), attr)
	}
	var auth types.Map
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
	assert.Equal(t, "Token", auth.Elements()["scheme"].(types.String).ValueString())
}

func TestJFrogADDataSource_ReadByID(t *testing.T) {
	for _, tc := range jfrogADCases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String("some project"),
			}).Return(tc.endpoint(), nil)
			ds := tc.newDS()
			tc.setDSClient(ds, agg)

			resp := readDS(t, ds, map[string]string{"project_id": "some project", "service_endpoint_id": importTestEndpointID.String()})
			jfrogADAssertDataSourceState(t, tc, resp)
			assert.Equal(t, "some project", stringAttr(t, resp.State, "project_id").ValueString())
		})
	}
}

func TestJFrogADDataSource_ReadByName(t *testing.T) {
	for _, tc := range jfrogADCases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), serviceendpoint.GetServiceEndpointsByNamesArgs{
				Project:       converter.String("p"),
				EndpointNames: &[]string{"the-name"},
				Type:          converter.String(tc.endpointType),
			}).Return(&[]serviceendpoint.ServiceEndpoint{*tc.endpoint()}, nil)
			ds := tc.newDS()
			tc.setDSClient(ds, agg)

			jfrogADAssertDataSourceState(t, tc, readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_name": "the-name"}))
		})
	}
}

func TestJFrogADDataSource_Errors(t *testing.T) {
	for _, tc := range jfrogADCases() {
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

func TestJFrogADDataSource_ReadWithoutClient(t *testing.T) {
	for _, tc := range jfrogADCases() {
		t.Run(tc.name, func(t *testing.T) {
			resp := readDS(t, tc.newDS(), map[string]string{"project_id": "p", "service_endpoint_name": "n"})
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}
