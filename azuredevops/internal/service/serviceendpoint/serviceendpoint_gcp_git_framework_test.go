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
				r.(*endpointResource).client = c
			},
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*endpointDataSource).client = c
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
				r.(*endpointResource).client = c
			},
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*endpointDataSource).client = c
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
