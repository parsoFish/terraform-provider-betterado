//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// se28Case describes one of the Chef, Docker Host, GitHub Enterprise Cloud and
// OCI for Terraform resources and its data source.
type se28Case struct {
	name        string
	newResource func() resource.Resource
	setClient   func(r resource.Resource, c *client.AggregatedClient)
	newDS       func() datasource.DataSource
	setDSClient func(d datasource.DataSource, c *client.AggregatedClient)
	wantType    string
	wantScheme  string
	// config: the configured string attributes of a plan.
	config map[string]string
	// updated: the same plan with every updatable attribute changed.
	updated map[string]string
	// computed: attributes the service or the schema fills in, known in state.
	computed map[string]string
	// wantURL is the URL the request must carry.
	wantURL string
	// wantParams / wantData: what the request must carry (exact maps).
	wantParams map[string]string
	wantData   map[string]string
	// secrets: attributes the service never returns.
	secrets []string
	// endpoint: what the service answers for the configured plan.
	endpoint func() *serviceendpoint.ServiceEndpoint
	// wantRead: attribute -> value after Read of endpoint().
	wantRead map[string]string
	// wantDS: attribute -> value the data source reports for endpoint().
	wantDS map[string]string
}

func se28Cases() []se28Case {
	return []se28Case{
		{
			name:        "chef",
			newResource: NewServiceEndpointChefResource,
			setClient:   func(r resource.Resource, c *client.AggregatedClient) { r.(*ServiceEndpointChefResource).client = c },
			newDS:       NewServiceEndpointChefDataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointChefDataSource).client = c
			},
			wantType:   "chef",
			wantScheme: "UsernamePassword",
			config: map[string]string{
				"service_endpoint_name": "ep-chef", "description": "chef desc", "url": "https://chef.example.com",
				"username": "node-1", "password": "client-key",
			},
			updated: map[string]string{
				"service_endpoint_name": "ep-chef-2", "description": "chef desc 2", "url": "https://chef2.example.com",
				"username": "node-2", "password": "client-key-2",
			},
			wantURL:    "https://chef.example.com",
			wantParams: map[string]string{"username": "node-1", "password": "client-key"},
			secrets:    []string{"password"},
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-chef"), Type: converter.String("chef"),
					Description: converter.String("chef desc"), Url: converter.String("https://chef.example.com"),
					Authorization: &serviceendpoint.EndpointAuthorization{
						Scheme: converter.String("UsernamePassword"), Parameters: &map[string]string{"username": "node-1"},
					},
				}
			},
			wantRead: map[string]string{
				"service_endpoint_name": "ep-chef", "description": "chef desc", "url": "https://chef.example.com",
				"username": "node-1", "password": "client-key",
			},
			wantDS: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-chef",
				"description": "chef desc", "url": "https://chef.example.com", "username": "node-1",
			},
		},
		{
			name:        "dockerhost",
			newResource: NewServiceEndpointDockerhostResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointDockerhostResource).client = c
			},
			newDS: NewServiceEndpointDockerhostDataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointDockerhostDataSource).client = c
			},
			wantType:   "dockerhost",
			wantScheme: "Certificate",
			config: map[string]string{
				"service_endpoint_name": "ep-docker", "description": "docker desc", "url": "tcp://docker.example.com:2376",
				"ca_certificate": "ca-pem", "client_certificate": "cert-pem", "client_key": "key-pem",
			},
			updated: map[string]string{
				"service_endpoint_name": "ep-docker-2", "description": "docker desc 2", "url": "tcp://docker2.example.com:2376",
				"ca_certificate": "ca-pem-2", "client_certificate": "cert-pem-2", "client_key": "key-pem-2",
			},
			wantURL:    "tcp://docker.example.com:2376",
			wantParams: map[string]string{"cacert": "ca-pem", "cert": "cert-pem", "key": "key-pem"},
			secrets:    []string{"ca_certificate", "client_certificate", "client_key"},
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-docker"), Type: converter.String("dockerhost"),
					Description: converter.String("docker desc"), Url: converter.String("tcp://docker.example.com:2376"),
					Authorization: &serviceendpoint.EndpointAuthorization{Scheme: converter.String("Certificate")},
				}
			},
			wantRead: map[string]string{
				"service_endpoint_name": "ep-docker", "description": "docker desc", "url": "tcp://docker.example.com:2376",
				"ca_certificate": "ca-pem", "client_certificate": "cert-pem", "client_key": "key-pem",
			},
			wantDS: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-docker",
				"description": "docker desc", "url": "tcp://docker.example.com:2376",
			},
		},
		{
			name:        "github_enterprise_cloud",
			newResource: NewServiceEndpointGitHubEnterpriseCloudResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointGitHubEnterpriseCloudResource).client = c
			},
			newDS: NewServiceEndpointGitHubEnterpriseCloudDataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointGitHubEnterpriseCloudDataSource).client = c
			},
			wantType:   "githubproximapipelines",
			wantScheme: "OAuth2",
			config: map[string]string{
				"service_endpoint_name": "ep-ghec", "description": "ghec desc", "url": "https://acme.ghe.com",
				"oauth_configuration_id": "44444444-4444-4444-4444-444444444444",
			},
			updated: map[string]string{
				"service_endpoint_name": "ep-ghec-2", "description": "ghec desc 2", "url": "https://acme2.ghe.com",
				"oauth_configuration_id": "55555555-5555-5555-5555-555555555555",
			},
			computed:   map[string]string{"installation_name": ""},
			wantURL:    "https://acme.ghe.com",
			wantParams: map[string]string{"ConfigurationId": "44444444-4444-4444-4444-444444444444", "AccessToken": ""},
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-ghec"), Type: converter.String("githubproximapipelines"),
					Description: converter.String("ghec desc"), Url: converter.String("https://acme.ghe.com"),
					Authorization: &serviceendpoint.EndpointAuthorization{
						Scheme:     converter.String("OAuth2"),
						Parameters: &map[string]string{"ConfigurationId": "44444444-4444-4444-4444-444444444444"},
					},
				}
			},
			wantRead: map[string]string{
				"service_endpoint_name": "ep-ghec", "description": "ghec desc", "url": "https://acme.ghe.com",
				"oauth_configuration_id": "44444444-4444-4444-4444-444444444444", "installation_name": "",
			},
			wantDS: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-ghec",
				"description": "ghec desc", "url": "https://acme.ghe.com",
				"oauth_configuration_id": "44444444-4444-4444-4444-444444444444", "installation_name": "",
			},
		},
		{
			name:        "oci_terraform",
			newResource: NewServiceEndpointOCITerraformResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointOCITerraformResource).client = c
			},
			newDS: NewServiceEndpointOCITerraformDataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*ServiceEndpointOCITerraformDataSource).client = c
			},
			wantType:   "OracleCloudInfrastructureServiceEndpoint",
			wantScheme: "None",
			config: map[string]string{
				"service_endpoint_name": "ep-oci", "description": "oci desc", "user": "ocid1.user..a", "tenancy": "ocid1.tenancy..a",
				"region": "us-ashburn-1", "fingerprint": "aa:bb", "private_key": "pem",
			},
			updated: map[string]string{
				"service_endpoint_name": "ep-oci-2", "description": "oci desc 2", "user": "ocid1.user..b", "tenancy": "ocid1.tenancy..b",
				"region": "eu-frankfurt-1", "fingerprint": "cc:dd", "private_key": "pem-2",
			},
			computed: map[string]string{"url": serviceEndpointOCITerraformFixedURL},
			wantURL:  serviceEndpointOCITerraformFixedURL,
			wantData: map[string]string{
				"user": "ocid1.user..a", "tenancy": "ocid1.tenancy..a", "region": "us-ashburn-1", "fingerprint": "aa:bb", "privatekey": "pem",
			},
			wantParams: map[string]string{},
			secrets:    []string{"private_key"},
			endpoint: func() *serviceendpoint.ServiceEndpoint {
				return &serviceendpoint.ServiceEndpoint{
					Id: &importTestEndpointID, Name: converter.String("ep-oci"), Type: converter.String("OracleCloudInfrastructureServiceEndpoint"),
					Description: converter.String("oci desc"), Url: converter.String(serviceEndpointOCITerraformFixedURL),
					Authorization: &serviceendpoint.EndpointAuthorization{Scheme: converter.String("None")},
					Data: &map[string]string{
						"user": "ocid1.user..a", "tenancy": "ocid1.tenancy..a", "region": "us-ashburn-1", "fingerprint": "aa:bb",
					},
				}
			},
			wantRead: map[string]string{
				"service_endpoint_name": "ep-oci", "description": "oci desc", "url": serviceEndpointOCITerraformFixedURL,
				"user": "ocid1.user..a", "tenancy": "ocid1.tenancy..a", "region": "us-ashburn-1", "fingerprint": "aa:bb", "private_key": "pem",
			},
			wantDS: map[string]string{
				"service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "ep-oci",
				"description": "oci desc", "url": serviceEndpointOCITerraformFixedURL,
				"user": "ocid1.user..a", "tenancy": "ocid1.tenancy..a", "region": "us-ashburn-1", "fingerprint": "aa:bb",
			},
		},
	}
}

// se28ValuesFor builds the tftypes value of a resource object for a map of
// string attributes: attributes in values are set, the ones in unknown are
// unknown, every other string attribute is null; authorization is the given
// scheme or unknown.
func se28ValuesFor(t *testing.T, r resource.Resource, values map[string]string, unknown []string, scheme string) tftypes.Value {
	t.Helper()
	_, typ := resourceSchemaAndType(t, r)
	objType, ok := typ.(tftypes.Object)
	require.True(t, ok)
	unknownSet := map[string]bool{}
	for _, u := range unknown {
		unknownSet[u] = true
	}
	attrs := map[string]tftypes.Value{}
	for name, at := range objType.AttributeTypes {
		switch {
		case name == "authorization":
			if scheme == "" {
				attrs[name] = tftypes.NewValue(at, tftypes.UnknownValue)
			} else {
				attrs[name] = tftypes.NewValue(at, map[string]tftypes.Value{"scheme": tftypes.NewValue(tftypes.String, scheme)})
			}
		case unknownSet[name]:
			attrs[name] = tftypes.NewValue(at, tftypes.UnknownValue)
		default:
			if v, set := values[name]; set {
				attrs[name] = tftypes.NewValue(at, v)
			} else {
				attrs[name] = tftypes.NewValue(at, nil)
			}
		}
	}
	return tftypes.NewValue(typ, attrs)
}

func se28Merge2(base map[string]string, extra map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

// se28Plan is the plan Terraform builds on create: the ID and the computed
// attributes unknown.
func se28Plan(t *testing.T, tc se28Case, r resource.Resource, values map[string]string) tfsdk.Plan {
	t.Helper()
	sResp, _ := resourceSchemaAndType(t, r)
	unknown := []string{"id"}
	for attr := range tc.computed {
		unknown = append(unknown, attr)
	}
	withProject := se28Merge2(values, map[string]string{"project_id": importTestProjectID.String()})
	return tfsdk.Plan{Schema: sResp.Schema, Raw: se28ValuesFor(t, r, withProject, unknown, "")}
}

// se28UpdatePlan is the plan of an update: everything known.
func se28UpdatePlan(t *testing.T, tc se28Case, r resource.Resource, values map[string]string) tfsdk.Plan {
	t.Helper()
	sResp, _ := resourceSchemaAndType(t, r)
	full := se28Merge2(se28Merge2(values, tc.computed), map[string]string{"project_id": importTestProjectID.String(), "id": importTestEndpointID.String()})
	return tfsdk.Plan{Schema: sResp.Schema, Raw: se28ValuesFor(t, r, full, nil, tc.wantScheme)}
}

// se28State is the state after a successful apply of values.
func se28State(t *testing.T, tc se28Case, r resource.Resource, values map[string]string) tfsdk.State {
	t.Helper()
	sResp, _ := resourceSchemaAndType(t, r)
	full := se28Merge2(se28Merge2(values, tc.computed), map[string]string{"project_id": importTestProjectID.String(), "id": importTestEndpointID.String()})
	return tfsdk.State{Schema: sResp.Schema, Raw: se28ValuesFor(t, r, full, nil, tc.wantScheme)}
}

func se28NewResource(t *testing.T, tc se28Case) (resource.Resource, *azdosdkmocks.MockServiceendpointClient) {
	t.Helper()
	se, _, agg := newImportMocks(t)
	r := tc.newResource()
	tc.setClient(r, agg)
	return r, se
}

func se28NewDataSource(t *testing.T, tc se28Case) (datasource.DataSource, *azdosdkmocks.MockServiceendpointClient) {
	t.Helper()
	se, _, agg := newImportMocks(t)
	d := tc.newDS()
	tc.setDSClient(d, agg)
	return d, se
}

func se28RunCreate(t *testing.T, r resource.Resource, plan tfsdk.Plan) *resource.CreateResponse {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, r)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	return resp
}

func TestSE28Schemas_AreValid(t *testing.T) {
	ctx := context.Background()
	for _, tc := range se28Cases() {
		t.Run(tc.name, func(t *testing.T) {
			rs := resource.SchemaResponse{}
			tc.newResource().Schema(ctx, resource.SchemaRequest{}, &rs)
			require.False(t, rs.Diagnostics.HasError(), "%v", rs.Diagnostics)
			assert.False(t, rs.Schema.ValidateImplementation(ctx).HasError())

			ds := datasource.SchemaResponse{}
			tc.newDS().Schema(ctx, datasource.SchemaRequest{}, &ds)
			require.False(t, ds.Diagnostics.HasError(), "%v", ds.Diagnostics)
			assert.False(t, ds.Schema.ValidateImplementation(ctx).HasError())
			for _, secret := range tc.secrets {
				assert.NotContains(t, ds.Schema.Attributes, secret, "the data source must not expose %s", secret)
			}
		})
	}
}

func TestSE28Create_SendsTheEndpointAndBuildsStateWithoutARead(t *testing.T) {
	for _, tc := range se28Cases() {
		t.Run(tc.name, func(t *testing.T) {
			r, se := se28NewResource(t, tc)
			var sent *serviceendpoint.ServiceEndpoint
			// No GetServiceEndpointDetails is expected: a read straight after the write may be stale.
			se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args serviceendpoint.CreateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
					sent = args.Endpoint
					return &serviceendpoint.ServiceEndpoint{Id: &importTestEndpointID}, nil
				},
			)

			resp := se28RunCreate(t, r, se28Plan(t, tc, r, tc.config))
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			require.NotNil(t, sent)
			assert.Equal(t, tc.wantType, *sent.Type)
			assert.Equal(t, "library", *sent.Owner)
			assert.Equal(t, tc.config["service_endpoint_name"], *sent.Name)
			assert.Equal(t, tc.config["description"], *sent.Description)
			assert.Equal(t, tc.wantURL, *sent.Url)
			assert.Equal(t, tc.wantScheme, *sent.Authorization.Scheme)
			assert.Equal(t, tc.wantParams, *sent.Authorization.Parameters)
			if tc.wantData != nil {
				assert.Equal(t, tc.wantData, *sent.Data)
			} else {
				assert.Nil(t, sent.Data)
			}
			refs := *sent.ServiceEndpointProjectReferences
			require.Len(t, refs, 1)
			assert.Equal(t, importTestProjectID, *refs[0].ProjectReference.Id)
			assert.Equal(t, tc.config["service_endpoint_name"], *refs[0].Name)

			assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "id").ValueString())
			for attr, want := range tc.config {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
			var auth types.Map
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.Equal(t, tc.wantScheme, auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func TestSE28Create_ReportsAFailedWriteAndABadProject(t *testing.T) {
	for _, tc := range se28Cases() {
		t.Run(tc.name, func(t *testing.T) {
			r, se := se28NewResource(t, tc)
			se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
			resp := se28RunCreate(t, r, se28Plan(t, tc, r, tc.config))
			assert.True(t, resp.Diagnostics.HasError())
			assert.True(t, resp.State.Raw.IsNull(), "a failed create must not leave state")

			// An answer without an ID is not a success.
			r, se = se28NewResource(t, tc)
			se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(&serviceendpoint.ServiceEndpoint{}, nil)
			resp = se28RunCreate(t, r, se28Plan(t, tc, r, tc.config))
			assert.True(t, resp.Diagnostics.HasError())

			// A project that is not a UUID never reaches the service.
			r, _ = se28NewResource(t, tc)
			sResp, _ := resourceSchemaAndType(t, r)
			bad := se28Merge2(tc.config, map[string]string{"project_id": "not-a-uuid"})
			plan := tfsdk.Plan{Schema: sResp.Schema, Raw: se28ValuesFor(t, r, bad, []string{"id"}, "")}
			resp = se28RunCreate(t, r, plan)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestSE28Update_SendsThePlanAndIgnoresAStaleRead(t *testing.T) {
	for _, tc := range se28Cases() {
		t.Run(tc.name, func(t *testing.T) {
			r, se := se28NewResource(t, tc)
			var sent *serviceendpoint.ServiceEndpoint
			var sentID *string
			// A Get would still return the old values; none is expected.
			se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args serviceendpoint.UpdateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
					sent = args.Endpoint
					id := args.EndpointId.String()
					sentID = &id
					return tc.endpoint(), nil
				},
			)

			plan := se28UpdatePlan(t, tc, r, tc.updated)
			resp := &resource.UpdateResponse{State: se28State(t, tc, r, tc.config)}
			r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: se28State(t, tc, r, tc.config)}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			require.NotNil(t, sent)
			assert.Equal(t, importTestEndpointID.String(), *sentID)
			assert.Equal(t, importTestEndpointID, *sent.Id)
			assert.Equal(t, tc.updated["service_endpoint_name"], *sent.Name)
			for attr, want := range tc.updated {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
			assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "id").ValueString())
		})
	}
}

func TestSE28Update_ReportsAFailedWrite(t *testing.T) {
	for _, tc := range se28Cases() {
		t.Run(tc.name, func(t *testing.T) {
			r, se := se28NewResource(t, tc)
			se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
			plan := se28UpdatePlan(t, tc, r, tc.updated)
			resp := &resource.UpdateResponse{State: se28State(t, tc, r, tc.config)}
			r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: se28State(t, tc, r, tc.config)}, resp)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestSE28Read_FillsFromTheServiceAndKeepsSecrets(t *testing.T) {
	for _, tc := range se28Cases() {
		t.Run(tc.name, func(t *testing.T) {
			r, se := se28NewResource(t, tc)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String(importTestProjectID.String()),
			}).Return(tc.endpoint(), nil)

			resp := runReadFrom(t, r, se28State(t, tc, r, tc.config))
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			for attr, want := range tc.wantRead {
				assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
			}
		})
	}
}

func TestSE28Read_DetectsDriftOfServiceValues(t *testing.T) {
	tc := se28Cases()[0] // chef
	r, se := se28NewResource(t, tc)
	ep := tc.endpoint()
	ep.Name = converter.String("renamed-outside")
	ep.Url = converter.String("https://other.example.com")
	(*ep.Authorization.Parameters)["username"] = "other-node"
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)

	resp := runReadFrom(t, r, se28State(t, tc, r, tc.config))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "renamed-outside", stringAttr(t, resp.State, "service_endpoint_name").ValueString())
	assert.Equal(t, "https://other.example.com", stringAttr(t, resp.State, "url").ValueString())
	assert.Equal(t, "other-node", stringAttr(t, resp.State, "username").ValueString())
	assert.Equal(t, "client-key", stringAttr(t, resp.State, "password").ValueString(), "the secret is never read back")
}

func TestSE28Read_RemovesAnEndpointDeletedOutsideTerraform(t *testing.T) {
	for _, tc := range se28Cases() {
		for name, answer := range map[string]struct {
			ep  *serviceendpoint.ServiceEndpoint
			err error
		}{
			"404":        {err: azuredevops.WrappedError{StatusCode: converter.Int(404)}},
			"empty body": {},
		} {
			t.Run(tc.name+" "+name, func(t *testing.T) {
				r, se := se28NewResource(t, tc)
				se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(answer.ep, answer.err)
				resp := runReadFrom(t, r, se28State(t, tc, r, tc.config))
				require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
				assert.True(t, resp.State.Raw.IsNull())
			})
		}
	}
}

func TestSE28Read_ReturnsOtherErrorsAndKeepsState(t *testing.T) {
	for _, tc := range se28Cases() {
		t.Run(tc.name, func(t *testing.T) {
			r, se := se28NewResource(t, tc)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500)})
			resp := runReadFrom(t, r, se28State(t, tc, r, tc.config))
			assert.True(t, resp.Diagnostics.HasError())
			assert.False(t, resp.State.Raw.IsNull(), "an error other than not-found must not drop the state")
		})
	}
}

func TestSE28Delete_RemovesFromTheProject(t *testing.T) {
	for _, tc := range se28Cases() {
		for name, err := range map[string]error{
			"deleted":         nil,
			"already deleted": azuredevops.WrappedError{StatusCode: converter.Int(404)},
		} {
			t.Run(tc.name+" "+name, func(t *testing.T) {
				r, se := se28NewResource(t, tc)
				se.EXPECT().DeleteServiceEndpoint(gomock.Any(), serviceendpoint.DeleteServiceEndpointArgs{
					EndpointId: &importTestEndpointID,
					ProjectIds: &[]string{importTestProjectID.String()},
				}).Return(err)
				resp := &resource.DeleteResponse{}
				r.Delete(context.Background(), resource.DeleteRequest{State: se28State(t, tc, r, tc.config)}, resp)
				assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			})
		}
		t.Run(tc.name+" failure", func(t *testing.T) {
			r, se := se28NewResource(t, tc)
			se.EXPECT().DeleteServiceEndpoint(gomock.Any(), gomock.Any()).Return(azuredevops.WrappedError{StatusCode: converter.Int(500)})
			resp := &resource.DeleteResponse{}
			r.Delete(context.Background(), resource.DeleteRequest{State: se28State(t, tc, r, tc.config)}, resp)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestSE28Import_ThenRead(t *testing.T) {
	for _, tc := range se28Cases() {
		t.Run(tc.name, func(t *testing.T) {
			r, se := se28NewResource(t, tc)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String(importTestProjectID.String()),
			}).Return(tc.endpoint(), nil)

			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			read := runReadFrom(t, r, imp.State)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
			require.False(t, read.State.Raw.IsNull())

			assert.Equal(t, importTestProjectID.String(), stringAttr(t, read.State, "project_id").ValueString())
			assert.Equal(t, importTestEndpointID.String(), stringAttr(t, read.State, "id").ValueString())
			for attr, want := range tc.wantRead {
				if attr == "password" || attr == "private_key" || attr == "ca_certificate" || attr == "client_certificate" || attr == "client_key" {
					continue
				}
				assert.Equal(t, want, stringAttr(t, read.State, attr).ValueString(), attr)
			}
			for _, secret := range tc.secrets {
				assert.True(t, stringAttr(t, read.State, secret).IsNull(), "%s must stay null: the service never returns it", secret)
			}

			for _, bad := range []string{"", "only-one-part", importTestProjectID.String() + "/not-a-uuid"} {
				assert.True(t, runImport(t, r, bad).Diagnostics.HasError(), "id %q", bad)
			}
		})
	}
}

func TestSE28DataSource_ReadsByIDAndByName(t *testing.T) {
	for _, tc := range se28Cases() {
		for _, byName := range []bool{false, true} {
			name := tc.name + " by id"
			if byName {
				name = tc.name + " by name"
			}
			t.Run(name, func(t *testing.T) {
				d, se := se28NewDataSource(t, tc)
				if byName {
					se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), gomock.Any()).DoAndReturn(
						func(_ context.Context, args serviceendpoint.GetServiceEndpointsByNamesArgs) (*[]serviceendpoint.ServiceEndpoint, error) {
							assert.Equal(t, tc.wantType, *args.Type)
							return &[]serviceendpoint.ServiceEndpoint{*tc.endpoint()}, nil
						},
					)
				} else {
					se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(tc.endpoint(), nil)
				}
				state, diags := se28ReadDataSource(t, d, byName, tc)
				require.False(t, diags.HasError(), "%v", diags)
				for attr, want := range tc.wantDS {
					assert.Equal(t, want, se28DataString(t, state, attr), attr)
				}
				var auth types.Map
				require.False(t, state.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
				assert.Equal(t, tc.wantScheme, auth.Elements()["scheme"].(types.String).ValueString())
			})
		}
	}
}

func TestSE28DataSource_RejectsAnEndpointOfAnotherType(t *testing.T) {
	for _, tc := range se28Cases() {
		t.Run(tc.name, func(t *testing.T) {
			d, se := se28NewDataSource(t, tc)
			ep := tc.endpoint()
			ep.Type = converter.String("something-else")
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
			_, diags := se28ReadDataSource(t, d, false, tc)
			assert.True(t, diags.HasError())
		})
	}
}

func se28DataSourceConfig(t *testing.T, d datasource.DataSource, byName bool, tc se28Case) tfsdk.Config {
	t.Helper()
	ctx := context.Background()
	sResp := datasource.SchemaResponse{}
	d.Schema(ctx, datasource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError())
	typ := sResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	attrs := map[string]tftypes.Value{}
	for name, at := range typ.AttributeTypes {
		attrs[name] = tftypes.NewValue(at, nil)
	}
	attrs["project_id"] = tftypes.NewValue(tftypes.String, importTestProjectID.String())
	if byName {
		attrs["service_endpoint_name"] = tftypes.NewValue(tftypes.String, tc.config["service_endpoint_name"])
	} else {
		attrs["service_endpoint_id"] = tftypes.NewValue(tftypes.String, importTestEndpointID.String())
	}
	return tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, attrs)}
}

// se28ReadDataSource runs the data source's Read with the configuration of a
// lookup by ID or by name and returns the resulting state.
func se28ReadDataSource(t *testing.T, d datasource.DataSource, byName bool, tc se28Case) (tfsdk.State, diag.Diagnostics) {
	t.Helper()
	cfg := se28DataSourceConfig(t, d, byName, tc)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: cfg.Schema, Raw: tftypes.NewValue(cfg.Schema.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	return resp.State, resp.Diagnostics
}

func se28DataString(t *testing.T, state tfsdk.State, attr string) string {
	t.Helper()
	var v types.String
	require.False(t, state.GetAttribute(context.Background(), path.Root(attr), &v).HasError(), attr)
	return v.ValueString()
}
