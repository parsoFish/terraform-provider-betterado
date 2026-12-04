//go:build all || serviceendpoint_typed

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

// ── data sources ─────────────────────────────────────────────────────────────

type se27DataCase struct {
	name          string
	newDS         func() datasource.DataSource
	setClient     func(d datasource.DataSource, c *client.AggregatedClient)
	wantType      string
	includeFailed bool
	endpoint      func() *serviceendpoint.ServiceEndpoint
	wantValues    map[string]string
	computedOnly  []string
}

func se27DataCases() []se27DataCase {
	cases := se27Cases()
	byName := map[string]se27Case{}
	for _, c := range cases {
		byName[c.name] = c
	}
	return []se27DataCase{
		{
			name: "appcenter", newDS: NewServiceEndpointAppCenterDataSource,
			setClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointAppCenterDataSource).client = c
			},
			wantType: "vsmobilecenter", endpoint: byName["appcenter"].response,
			wantValues:   map[string]string{"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-name", "description": "ep description", "url": "https://api.appcenter.ms/v0.1"},
			computedOnly: []string{"description", "url", "authorization"},
		},
		{
			name: "aws_terraform", newDS: NewServiceEndpointAwsTerraformDataSource,
			setClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointAwsTerraformDataSource).client = c
			},
			wantType: "AWSServiceEndpoint", endpoint: byName["aws_terraform"].response,
			wantValues:   map[string]string{"service_endpoint_id": importTestEndpointID.String(), "url": "https://s3.amazonaws.com/", "access_key_id": "AKIAEXAMPLE", "region": "eu-west-1"},
			computedOnly: []string{"description", "url", "access_key_id", "region", "authorization"},
		},
		{
			name: "azure_classic", newDS: NewServiceEndpointAzureClassicDataSource,
			setClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointAzureClassicDataSource).client = c
			},
			wantType: "azure", includeFailed: true, endpoint: byName["azure_classic basic"].response,
			wantValues: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "url": "https://management.core.usgovcloudapi.net/", "environment": "AzureUSGovernment",
				"subscription_id": "33333333-3333-3333-3333-333333333333", "subscription_name": "sub", "username": "user@example.com",
			},
			computedOnly: []string{"description", "url", "environment", "subscription_id", "subscription_name", "username", "authorization"},
		},
		{
			name: "cargo", newDS: NewServiceEndpointCargoDataSource,
			setClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointCargoDataSource).client = c
			},
			wantType: "externalcargorepository", endpoint: byName["cargo basic"].response,
			wantValues:   map[string]string{"service_endpoint_id": importTestEndpointID.String(), "url": "https://crates.example.com/index", "username": "alice"},
			computedOnly: []string{"description", "url", "username", "authorization"},
		},
		{
			name: "azuredevops_workload_identity", newDS: NewServiceEndpointAzureDevOpsWorkloadIdentityDataSource,
			setClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointAzureDevOpsWorkloadIdentityDataSource).client = c
			},
			wantType: "workloadidentityuser", includeFailed: true, endpoint: byName["azuredevops_workload_identity"].response,
			wantValues: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "url": "https://vssps.example.com/org", "object_id": "obj-1",
				"subject_descriptor": "aad.xyz", "subscription_id": "sub-id", "subscription_name": "sub-name",
				"service_principal_id": "44444444-4444-4444-4444-444444444444", "tenant_id": "55555555-5555-5555-5555-555555555555",
				"workload_identity_federation_service_principal_type": "Application", "managed_identity_resource_id": "/subscriptions/x/mi",
				"federated_credential_draft_state": "actionRequired", "workload_identity_federation_subject": "sc://org/project/ep",
				"workload_identity_federation_issuer": "https://vstoken.example.com/org", "workload_identity_federation_issuer_type": "EntraID",
			},
			computedOnly: []string{
				"description", "url", "object_id", "subject_descriptor", "subscription_id", "subscription_name", "service_principal_id", "tenant_id",
				"is_draft", "is_auto_fic_creation_failed", "workload_identity_federation_subject", "workload_identity_federation_issuer", "authorization",
			},
		},
	}
}

func TestServiceEndpoint27DataSource_SchemaAndValidators(t *testing.T) {
	for _, tc := range se27DataCases() {
		t.Run(tc.name, func(t *testing.T) {
			ds := tc.newDS()
			var meta datasource.MetadataResponse
			ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, "betterado_serviceendpoint_"+tc.name, meta.TypeName)

			sResp, _ := dataSourceSchemaAndType(t, ds)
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
			for _, secret := range []string{"password", "certificate", "token", "api_token", "secret_access_key"} {
				_, has := attrs[secret]
				assert.False(t, has, "the API never returns %s, so the data source must not expose it", secret)
			}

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

func TestServiceEndpoint27DataSource_ReadByIDAndName(t *testing.T) {
	for _, tc := range se27DataCases() {
		t.Run(tc.name+"/id", func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID, Project: converter.String("some project"),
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
			assert.NotEmpty(t, auth.Elements()["scheme"].(types.String).ValueString())
		})
		t.Run(tc.name+"/name", func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			want := serviceendpoint.GetServiceEndpointsByNamesArgs{
				Project: converter.String("p"), EndpointNames: &[]string{"the-name"}, Type: converter.String(tc.wantType),
			}
			if tc.includeFailed {
				want.IncludeFailed = converter.Bool(true)
			}
			se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), want).Return(&[]serviceendpoint.ServiceEndpoint{*tc.endpoint()}, nil)
			ds := tc.newDS()
			tc.setClient(ds, agg)
			resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_name": "the-name"})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			for attr, want := range tc.wantValues {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
		})
		t.Run(tc.name+"/wrong type", func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			wrong := tc.endpoint()
			wrong.Type = converter.String("someothertype")
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(wrong, nil)
			ds := tc.newDS()
			tc.setClient(ds, agg)
			resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "someothertype")
		})
		t.Run(tc.name+"/without client", func(t *testing.T) {
			resp := readDS(t, tc.newDS(), map[string]string{"project_id": "p", "service_endpoint_name": "n"})
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestServiceEndpoint27DataSource_WorkloadIdentityFlags(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(se27DataCases()[4].endpoint(), nil)
	ds := &ServiceEndpointAzureDevOpsWorkloadIdentityDataSource{client: agg}
	resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, se27BoolAttr(t, resp.State, "is_draft").ValueBool())
	assert.False(t, se27BoolAttr(t, resp.State, "is_auto_fic_creation_failed").ValueBool())

	bad := se27DataCases()[4].endpoint()
	(*bad.Data)["isAutoFICCreationFailed"] = "perhaps"
	se2, _, agg2 := newImportMocks(t)
	se2.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(bad, nil)
	resp = readDS(t, &ServiceEndpointAzureDevOpsWorkloadIdentityDataSource{client: agg2}, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not a boolean")
}
