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

// Tests for import and the data sources of betterado_serviceendpoint_gcp_terraform
// and betterado_serviceendpoint_generic_git. They reuse the helpers of
// serviceendpoint_import_framework_test.go and keep their own case tables here.

type seGcpGitCase struct {
	name        string
	newResource func() resource.Resource
	newDS       func() datasource.DataSource
	setClient   func(r resource.Resource, c *client.AggregatedClient)
	setDSClient func(d datasource.DataSource, c *client.AggregatedClient)
	endpointTyp string
	endpoint    func() *serviceendpoint.ServiceEndpoint
	// wantResource: attribute -> value after ImportState + Read.
	wantResource map[string]string
	// wantNull: attributes that must stay null after import (secrets the API never returns).
	wantNull []string
	// wantDS: attribute -> value the data source reads.
	wantDS map[string]string
	// dsComputedOnly lists data source attributes that must be computed and not settable.
	dsComputedOnly []string
}

func seGcpGitCases() []seGcpGitCase {
	return []seGcpGitCase{
		{
			name:        "gcp_terraform",
			newResource: NewServiceEndpointGcpTerraformResource,
			newDS:       NewServiceEndpointGcpTerraformDataSource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointGcpTerraformResource).client = c
			},
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointGcpTerraformDataSource).client = c
			},
			endpointTyp: "GoogleCloudServiceEndpoint",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-gcp"), Type: converter.String("GoogleCloudServiceEndpoint"),
					Description: converter.String("gcp desc"), Url: converter.String("https://www.googleapis.com/"),
					Authorization: &serviceendpoint.EndpointAuthorization{
						Scheme:     converter.String("JWT"),
						Parameters: &map[string]string{"Issuer": "svc@example.iam", "Audience": "https://token.example.com", "Scope": "cloud-platform"},
					},
					Data: &map[string]string{"project": "gcp-proj"},
				}
			},
			wantResource: map[string]string{
				"project_id": importTestProjectID.String(), "id": importTestEndpointID.String(),
				"service_endpoint_name": "ep-gcp", "description": "gcp desc",
				"token_uri": "https://token.example.com", "gcp_project_id": "gcp-proj",
				"client_email": "svc@example.iam", "scope": "cloud-platform",
			},
			wantNull: []string{"private_key"},
			wantDS: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-gcp",
				"description": "gcp desc", "token_uri": "https://token.example.com", "gcp_project_id": "gcp-proj",
				"client_email": "svc@example.iam", "scope": "cloud-platform",
			},
			dsComputedOnly: []string{"description", "token_uri", "gcp_project_id", "client_email", "scope", "authorization"},
		},
		{
			name:        "generic_git",
			newResource: NewServiceEndpointGenericGitResource,
			newDS:       NewServiceEndpointGenericGitDataSource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointGenericGitResource).client = c
			},
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointGenericGitDataSource).client = c
			},
			endpointTyp: "git",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-git"), Type: converter.String("git"),
					Description: converter.String("git desc"), Url: converter.String("https://git.example.com/org/repo"),
					Authorization: &serviceendpoint.EndpointAuthorization{
						Scheme:     converter.String("UsernamePassword"),
						Parameters: &map[string]string{"username": "alice"},
					},
					Data: &map[string]string{"accessExternalGitServer": "false"},
				}
			},
			wantResource: map[string]string{
				"project_id": importTestProjectID.String(), "id": importTestEndpointID.String(),
				"service_endpoint_name": "ep-git", "description": "git desc",
				"repository_url": "https://git.example.com/org/repo", "username": "alice", "password": "",
			},
			wantDS: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-git",
				"description": "git desc", "repository_url": "https://git.example.com/org/repo", "username": "alice",
			},
			dsComputedOnly: []string{"description", "repository_url", "username", "enable_pipelines_access", "authorization"},
		},
	}
}

func seGcpGitSetup(t *testing.T, tc seGcpGitCase) (*azdosdkmocks.MockServiceendpointClient, *azdosdkmocks.MockCoreClient, resource.Resource) {
	t.Helper()
	se, co, agg := newImportMocks(t)
	r := tc.newResource()
	tc.setClient(r, agg)
	return se, co, r
}

func TestSeGcpGit_ImplementsImportState(t *testing.T) {
	for _, tc := range seGcpGitCases() {
		_, ok := tc.newResource().(resource.ResourceWithImportState)
		assert.True(t, ok, tc.name)
	}
}

func TestSeGcpGit_ImportThenRead(t *testing.T) {
	for _, tc := range seGcpGitCases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, r := seGcpGitSetup(t, tc)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String(importTestProjectID.String()),
			}).Return(tc.endpoint(), nil)

			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			read := runReadFrom(t, r, imp.State)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
			require.False(t, read.State.Raw.IsNull(), "state must survive Read")

			for attr, want := range tc.wantResource {
				got := stringAttr(t, read.State, attr)
				assert.False(t, got.IsNull(), attr)
				assert.Equal(t, want, got.ValueString(), attr)
			}
			for _, attr := range tc.wantNull {
				assert.True(t, stringAttr(t, read.State, attr).IsNull(), "%s must stay null: the API never returns it", attr)
			}
			var auth types.Map
			require.False(t, read.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.NotEmpty(t, auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func TestSeGcpGit_ImportGitReadsPipelinesAccess(t *testing.T) {
	tc := seGcpGitCases()[1]
	se, _, r := seGcpGitSetup(t, tc)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(tc.endpoint(), nil)
	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError())
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	var access types.Bool
	require.False(t, read.State.GetAttribute(context.Background(), path.Root("enable_pipelines_access"), &access).HasError())
	assert.False(t, access.ValueBool(), "accessExternalGitServer=false must read back as false")
}

func TestSeGcpGit_ImportResolvesProjectName(t *testing.T) {
	for _, tc := range seGcpGitCases() {
		t.Run(tc.name, func(t *testing.T) {
			_, co, r := seGcpGitSetup(t, tc)
			co.EXPECT().GetProject(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args core.GetProjectArgs) (*core.TeamProject, error) {
					require.NotNil(t, args.ProjectId)
					assert.Equal(t, "my project", *args.ProjectId)
					return &core.TeamProject{Id: &importTestProjectID}, nil
				},
			)
			imp := runImport(t, r, "my project/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			assert.Equal(t, importTestProjectID.String(), stringAttr(t, imp.State, "project_id").ValueString())
			assert.Equal(t, importTestEndpointID.String(), stringAttr(t, imp.State, "id").ValueString())
		})
	}
}

func TestSeGcpGit_ImportRejectsBadInput(t *testing.T) {
	for _, tc := range seGcpGitCases() {
		t.Run(tc.name, func(t *testing.T) {
			// A malformed ID must not reach the API: the mocks fail the test on any call.
			_, _, r := seGcpGitSetup(t, tc)
			for _, bad := range []string{"", importTestEndpointID.String(), "p/not-a-uuid", "p/" + importTestEndpointID.String() + "/x"} {
				assert.True(t, runImport(t, r, bad).Diagnostics.HasError(), "id %q", bad)
			}
		})
	}
}

func TestSeGcpGit_ImportProjectLookupFailure(t *testing.T) {
	for _, tc := range seGcpGitCases() {
		t.Run(tc.name, func(t *testing.T) {
			_, co, r := seGcpGitSetup(t, tc)
			co.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
			imp := runImport(t, r, "missing/"+importTestEndpointID.String())
			require.True(t, imp.Diagnostics.HasError())
			assert.Contains(t, imp.Diagnostics.Errors()[0].Detail(), "boom")
		})
	}
}

func TestSeGcpGit_ReadRemovesDeletedEndpoint(t *testing.T) {
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(404)}
	for _, tc := range seGcpGitCases() {
		for name, result := range map[string]struct {
			ep  *serviceendpoint.ServiceEndpoint
			err error
		}{
			"404":        {err: notFound},
			"empty body": {ep: nil},
		} {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				se, _, r := seGcpGitSetup(t, tc)
				se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(result.ep, result.err)
				imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
				require.False(t, imp.Diagnostics.HasError())
				read := runReadFrom(t, r, imp.State)
				require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
				assert.True(t, read.State.Raw.IsNull(), "a deleted endpoint must be removed from state")
			})
		}
	}
}

func TestSeGcpGit_ReadReturnsOtherErrors(t *testing.T) {
	for _, tc := range seGcpGitCases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, r := seGcpGitSetup(t, tc)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).
				Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server error")})
			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError())
			read := runReadFrom(t, r, imp.State)
			assert.True(t, read.Diagnostics.HasError(), "a 500 must be a diagnostic, never treated as gone")
			assert.False(t, read.State.Raw.IsNull())
		})
	}
}

func TestSeGcpGitDataSource_Schema(t *testing.T) {
	for _, tc := range seGcpGitCases() {
		t.Run(tc.name, func(t *testing.T) {
			sResp, _ := dataSourceSchemaAndType(t, tc.newDS())
			attrs := sResp.Schema.Attributes
			assert.True(t, attrs["project_id"].IsRequired())
			for _, n := range []string{"service_endpoint_id", "service_endpoint_name"} {
				assert.True(t, attrs[n].IsOptional(), n)
				assert.True(t, attrs[n].IsComputed(), n)
			}
			for _, n := range tc.dsComputedOnly {
				a, ok := attrs[n]
				require.True(t, ok, n)
				assert.True(t, a.IsComputed(), n)
				assert.False(t, a.IsOptional(), n)
			}
			for _, secret := range []string{"password", "private_key"} {
				_, has := attrs[secret]
				assert.False(t, has, "the API never returns %s, so the data source must not expose it", secret)
			}
			var meta datasource.MetadataResponse
			tc.newDS().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, "betterado_serviceendpoint_"+tc.name, meta.TypeName)
		})
	}
}

func TestSeGcpGitDataSource_ExactlyOneOfIDAndName(t *testing.T) {
	for _, tc := range seGcpGitCases() {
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

func TestSeGcpGitDataSource_ReadByIDAndName(t *testing.T) {
	for _, tc := range seGcpGitCases() {
		t.Run(tc.name+"/by id", func(t *testing.T) {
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
			assert.NotEmpty(t, auth.Elements()["scheme"].(types.String).ValueString())
		})
		t.Run(tc.name+"/by name", func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), serviceendpoint.GetServiceEndpointsByNamesArgs{
				Project:       converter.String("p"),
				EndpointNames: &[]string{"the-name"},
				Type:          converter.String(tc.endpointTyp),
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

func TestSeGcpGitDataSource_GitReadsPipelinesAccess(t *testing.T) {
	tc := seGcpGitCases()[1]
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(tc.endpoint(), nil)
	ds := tc.newDS()
	tc.setDSClient(ds, agg)
	resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var access types.Bool
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("enable_pipelines_access"), &access).HasError())
	assert.False(t, access.IsNull())
	assert.False(t, access.ValueBool())
}

func TestSeGcpGitDataSource_Errors(t *testing.T) {
	for _, tc := range seGcpGitCases() {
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
					tc.setDSClient(ds, agg)
					resp := readDS(t, ds, c.cfg)
					require.True(t, resp.Diagnostics.HasError())
					assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), c.want)
				})
			}
		})
	}
}

func TestSeGcpGitDataSource_ReadWithoutClient(t *testing.T) {
	for _, tc := range seGcpGitCases() {
		t.Run(tc.name, func(t *testing.T) {
			resp := readDS(t, tc.newDS(), map[string]string{"project_id": "p", "service_endpoint_name": "n"})
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}
