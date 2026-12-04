//go:build all || serviceendpoint

package serviceendpoint

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// Tests of the data sources of the credentialed repository endpoints:
// betterado_serviceendpoint_python_download, _python_upload and _subversion.

type feedRepoDataCase struct {
	name       string
	newDS      func() datasource.DataSource
	setClient  func(ds datasource.DataSource, c *client.AggregatedClient)
	wantType   string
	endpoint   func() *serviceendpoint.ServiceEndpoint
	wantValues map[string]string
	// computedOnly lists the attributes that must be computed and not settable.
	computedOnly []string
}

func feedRepoDataCases() []feedRepoDataCase {
	basic := func() *serviceendpoint.EndpointAuthorization {
		return &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String("UsernamePassword"),
			Parameters: &map[string]string{"username": "alice"},
		}
	}
	return []feedRepoDataCase{
		{
			name:  "python_download",
			newDS: NewServiceEndpointPythonDownloadDataSource,
			setClient: func(ds datasource.DataSource, c *client.AggregatedClient) {
				ds.(*ServiceEndpointPythonDownloadDataSource).client = c
			},
			wantType: "externalPythonDownloadFeed",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-down"), Type: converter.String("externalPythonDownloadFeed"),
					Description: converter.String("down desc"), Url: converter.String("https://pypi.example.com/simple"), Authorization: basic(),
				}
			},
			wantValues: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-down",
				"description": "down desc", "url": "https://pypi.example.com/simple", "username": "alice",
			},
			computedOnly: []string{"description", "url", "username", "authorization"},
		},
		{
			name:  "python_upload",
			newDS: NewServiceEndpointPythonUploadDataSource,
			setClient: func(ds datasource.DataSource, c *client.AggregatedClient) {
				ds.(*ServiceEndpointPythonUploadDataSource).client = c
			},
			wantType: "externalPythonUploadFeed",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-up"), Type: converter.String("externalPythonUploadFeed"),
					Description: converter.String("up desc"), Url: converter.String("https://upload.example.com/legacy"), Authorization: basic(),
					Data: &map[string]string{"EndpointName": "myrepo"},
				}
			},
			wantValues: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-up",
				"description": "up desc", "url": "https://upload.example.com/legacy", "username": "alice", "repository_name": "myrepo",
			},
			computedOnly: []string{"description", "url", "username", "repository_name", "authorization"},
		},
		{
			name:  "subversion",
			newDS: NewServiceEndpointSubversionDataSource,
			setClient: func(ds datasource.DataSource, c *client.AggregatedClient) {
				ds.(*ServiceEndpointSubversionDataSource).client = c
			},
			wantType: "subversion",
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-svn"), Type: converter.String("subversion"),
					Description: converter.String("svn desc"), Url: converter.String("svn://svn.example.com:3690/repo"), Authorization: basic(),
					Data: &map[string]string{"acceptUntrustedCerts": "true", "realmName": "My Realm"},
				}
			},
			wantValues: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-svn",
				"description": "svn desc", "url": "svn://svn.example.com:3690/repo", "username": "alice", "realm_name": "My Realm",
			},
			computedOnly: []string{"description", "url", "username", "realm_name", "accept_untrusted_certs", "authorization"},
		},
	}
}

func TestFeedRepoDataSource_Schema(t *testing.T) {
	for _, tc := range feedRepoDataCases() {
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
			for _, secret := range []string{"password", "personal_access_token"} {
				_, has := attrs[secret]
				assert.False(t, has, "the API never returns %s, so the data source must not expose one", secret)
			}
			var meta datasource.MetadataResponse
			tc.newDS().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, "betterado_serviceendpoint_"+tc.name, meta.TypeName)
		})
	}
}

func TestFeedRepoDataSource_ReadByIDAndByName(t *testing.T) {
	for _, tc := range feedRepoDataCases() {
		t.Run(tc.name+"/by id", func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID, Project: converter.String("some project"),
			}).Return(tc.endpoint(), nil)
			ds := tc.newDS()
			tc.setClient(ds, agg)

			resp := readDS(t, ds, map[string]string{"project_id": "some project", "service_endpoint_id": importTestEndpointID.String()})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			for attr, want := range tc.wantValues {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
			var auth types.Map
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.Equal(t, "UsernamePassword", auth.Elements()["scheme"].(types.String).ValueString())
		})
		t.Run(tc.name+"/by name", func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), serviceendpoint.GetServiceEndpointsByNamesArgs{
				Project: converter.String("p"), EndpointNames: &[]string{"the-name"}, Type: converter.String(tc.wantType),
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

func TestFeedRepoDataSource_RejectsAnEndpointOfAnotherType(t *testing.T) {
	for _, tc := range feedRepoDataCases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			other := tc.endpoint()
			other.Type = converter.String("generic")
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(other, nil)
			ds := tc.newDS()
			tc.setClient(ds, agg)
			resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tc.wantType)
		})
	}
}

func TestFeedRepoDataSource_ExactlyOneOfIDAndName(t *testing.T) {
	for _, tc := range feedRepoDataCases() {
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

func TestFeedRepoDataSource_SubversionReadsTheAcceptFlag(t *testing.T) {
	for data, want := range map[string]bool{"true": true, "True": true, "false": false} {
		se, _, agg := newImportMocks(t)
		ep := feedRepoDataCases()[2].endpoint()
		ep.Data = &map[string]string{"acceptUntrustedCerts": data}
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
		ds := NewServiceEndpointSubversionDataSource()
		ds.(*ServiceEndpointSubversionDataSource).client = agg
		resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got types.Bool
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("accept_untrusted_certs"), &got).HasError())
		assert.Equal(t, want, got.ValueBool(), data)
	}
}

func TestFeedRepoDataSource_ReadWithoutClient(t *testing.T) {
	for _, tc := range feedRepoDataCases() {
		t.Run(tc.name, func(t *testing.T) {
			resp := readDS(t, tc.newDS(), map[string]string{"project_id": "p", "service_endpoint_name": "n"})
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}
