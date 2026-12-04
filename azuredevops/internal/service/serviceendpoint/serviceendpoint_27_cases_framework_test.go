//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/require"
)

// se27Unknown marks an attribute as unknown (not yet computed) in a test plan.
type se27Unknown struct{}

// se27Object builds a resource or data source object for the given schema
// type: strings, booleans, unknowns and string maps by attribute name, every
// attribute not given null.
func se27Object(t *testing.T, typ tftypes.Type, values map[string]any) tftypes.Value {
	t.Helper()
	obj, ok := typ.(tftypes.Object)
	require.True(t, ok)
	vals := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range values {
		at, known := obj.AttributeTypes[k]
		require.True(t, known, "the schema has no attribute %q", k)
		switch x := v.(type) {
		case string:
			vals[k] = tftypes.NewValue(at, x)
		case bool:
			vals[k] = tftypes.NewValue(at, x)
		case se27Unknown:
			vals[k] = tftypes.NewValue(at, tftypes.UnknownValue)
		case map[string]string:
			elems := map[string]tftypes.Value{}
			for ek, ev := range x {
				elems[ek] = tftypes.NewValue(tftypes.String, ev)
			}
			vals[k] = tftypes.NewValue(at, elems)
		default:
			t.Fatalf("unsupported test value %T for %s", v, k)
		}
	}
	return tftypes.NewValue(typ, vals)
}

func se27Plan(t *testing.T, r resource.Resource, values map[string]any) tfsdk.Plan {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, r)
	return tfsdk.Plan{Schema: sResp.Schema, Raw: se27Object(t, typ, values)}
}

func se27State(t *testing.T, r resource.Resource, values map[string]any) tfsdk.State {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, r)
	return tfsdk.State{Schema: sResp.Schema, Raw: se27Object(t, typ, values)}
}

func se27EmptyState(t *testing.T, r resource.Resource) tfsdk.State {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, r)
	return tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}
}

func se27Config(t *testing.T, r resource.Resource, values map[string]any) tfsdk.Config {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, r)
	return tfsdk.Config{Schema: sResp.Schema, Raw: se27Object(t, typ, values)}
}

func se27BoolAttr(t *testing.T, state tfsdk.State, name string) types.Bool {
	t.Helper()
	var v types.Bool
	require.False(t, state.GetAttribute(context.Background(), path.Root(name), &v).HasError(), name)
	return v
}

func se27AuthScheme(t *testing.T, state tfsdk.State) string {
	t.Helper()
	var auth types.Map
	require.False(t, state.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
	return auth.Elements()["scheme"].(types.String).ValueString()
}

// se27Case is one way of writing one resource: the plan, the request the
// provider must send, the response the service gives, and the state the
// provider must record.
type se27Case struct {
	name       string
	newRes     func() resource.Resource
	setClient  func(r resource.Resource, c *client.AggregatedClient)
	plan       map[string]any
	wantType   string
	wantURL    string
	wantScheme string
	wantParams map[string]string
	wantData   map[string]string
	response   func() *serviceendpoint.ServiceEndpoint
	wantState  map[string]string
	// renamed is the plan for the update test: the plan with a new name and
	// one more changed writable attribute.
	updateChange map[string]any
	// secrets are attributes the service never returns: Read must keep them.
	secrets map[string]string
}

var se27ProjectID = importTestProjectID.String()

func se27Response(typ, scheme string, url string, data, params map[string]string) *serviceendpoint.ServiceEndpoint {
	ep := &serviceendpoint.ServiceEndpoint{
		Id:          &importTestEndpointID,
		Name:        converter.String("ep-name"),
		Type:        converter.String(typ),
		Description: converter.String("ep description"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String(scheme),
			Parameters: &params,
		},
		Data: &data,
	}
	if url != "" {
		ep.Url = converter.String(url)
	}
	return ep
}

func se27Cases() []se27Case {
	return []se27Case{
		{
			name:   "appcenter",
			newRes: NewServiceEndpointAppCenterResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointAppCenterResource).client = c
			},
			plan: map[string]any{
				"id": se27Unknown{}, "project_id": se27ProjectID, "service_endpoint_name": "ep-name", "description": "ep description",
				"url": "https://api.appcenter.ms/v0.1", "api_token": "tok-1", "authorization": se27Unknown{},
			},
			wantType: "vsmobilecenter", wantURL: "https://api.appcenter.ms/v0.1", wantScheme: "Token",
			wantParams: map[string]string{"apitoken": "tok-1"}, wantData: map[string]string{},
			response: func() *serviceendpoint.ServiceEndpoint {
				return se27Response("vsmobilecenter", "Token", "https://api.appcenter.ms/v0.1", nil, map[string]string{})
			},
			wantState:    map[string]string{"id": importTestEndpointID.String(), "url": "https://api.appcenter.ms/v0.1", "api_token": "tok-1", "service_endpoint_name": "ep-name"},
			updateChange: map[string]any{"url": "https://api.appcenter.example.com/v0.1", "api_token": "tok-2"},
			secrets:      map[string]string{"api_token": "tok-1"},
		},
		{
			name:   "aws_terraform",
			newRes: NewServiceEndpointAwsTerraformResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointAwsTerraformResource).client = c
			},
			plan: map[string]any{
				"id": se27Unknown{}, "project_id": se27ProjectID, "service_endpoint_name": "ep-name", "description": "ep description",
				"url": se27Unknown{}, "access_key_id": "AKIAEXAMPLE", "secret_access_key": "secret-1", "region": "eu-west-1", "authorization": se27Unknown{},
			},
			wantType: "AWSServiceEndpoint", wantURL: "https://s3.amazonaws.com/", wantScheme: "UsernamePassword",
			wantParams: map[string]string{"username": "AKIAEXAMPLE", "password": "secret-1", "region": "eu-west-1"}, wantData: map[string]string{},
			response: func() *serviceendpoint.ServiceEndpoint {
				return se27Response("AWSServiceEndpoint", "UsernamePassword", "https://s3.amazonaws.com/", nil,
					map[string]string{"username": "AKIAEXAMPLE", "region": "eu-west-1"})
			},
			wantState:    map[string]string{"id": importTestEndpointID.String(), "url": "https://s3.amazonaws.com/", "access_key_id": "AKIAEXAMPLE", "region": "eu-west-1", "secret_access_key": "secret-1"},
			updateChange: map[string]any{"region": "us-east-2", "secret_access_key": "secret-2"},
			secrets:      map[string]string{"secret_access_key": "secret-1"},
		},
		{
			name:   "azure_classic basic",
			newRes: NewServiceEndpointAzureClassicResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointAzureClassicResource).client = c
			},
			plan: map[string]any{
				"id": se27Unknown{}, "project_id": se27ProjectID, "service_endpoint_name": "ep-name", "description": "ep description",
				"environment": "AzureUSGovernment", "url": se27Unknown{},
				"subscription_id": "33333333-3333-3333-3333-333333333333", "subscription_name": "sub",
				"username": "user@example.com", "password": "pw-1", "authorization": se27Unknown{},
			},
			wantType: "azure", wantURL: "https://management.core.usgovcloudapi.net/", wantScheme: "UsernamePassword",
			wantParams: map[string]string{"username": "user@example.com", "password": "pw-1"},
			wantData:   map[string]string{"environment": "AzureUSGovernment", "subscriptionId": "33333333-3333-3333-3333-333333333333", "subscriptionName": "sub"},
			response: func() *serviceendpoint.ServiceEndpoint {
				return se27Response("azure", "UsernamePassword", "https://management.core.usgovcloudapi.net/",
					map[string]string{"environment": "AzureUSGovernment", "subscriptionId": "33333333-3333-3333-3333-333333333333", "subscriptionName": "sub"},
					map[string]string{"username": "user@example.com"})
			},
			wantState: map[string]string{
				"id": importTestEndpointID.String(), "url": "https://management.core.usgovcloudapi.net/", "environment": "AzureUSGovernment",
				"subscription_name": "sub", "username": "user@example.com", "password": "pw-1",
			},
			updateChange: map[string]any{"environment": "AzureChinaCloud", "subscription_name": "sub2"},
			secrets:      map[string]string{"password": "pw-1"},
		},
		{
			name:   "azure_classic certificate",
			newRes: NewServiceEndpointAzureClassicResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointAzureClassicResource).client = c
			},
			plan: map[string]any{
				"id": se27Unknown{}, "project_id": se27ProjectID, "service_endpoint_name": "ep-name", "description": "ep description",
				"environment": "AzureCloud", "url": se27Unknown{},
				"subscription_id": "33333333-3333-3333-3333-333333333333", "subscription_name": "sub",
				"certificate": "MIIC-cert", "authorization": se27Unknown{},
			},
			wantType: "azure", wantURL: "https://management.core.windows.net/", wantScheme: "Certificate",
			wantParams: map[string]string{"certificate": "MIIC-cert"},
			wantData:   map[string]string{"environment": "AzureCloud", "subscriptionId": "33333333-3333-3333-3333-333333333333", "subscriptionName": "sub"},
			response: func() *serviceendpoint.ServiceEndpoint {
				return se27Response("azure", "Certificate", "https://management.core.windows.net/",
					map[string]string{"environment": "AzureCloud", "subscriptionId": "33333333-3333-3333-3333-333333333333", "subscriptionName": "sub"},
					map[string]string{})
			},
			wantState:    map[string]string{"id": importTestEndpointID.String(), "url": "https://management.core.windows.net/", "certificate": "MIIC-cert"},
			updateChange: map[string]any{"subscription_name": "sub2", "certificate": "MIIC-cert-2"},
			secrets:      map[string]string{"certificate": "MIIC-cert"},
		},
		{
			name:      "cargo token",
			newRes:    NewServiceEndpointCargoResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) { r.(*ServiceEndpointCargoResource).client = c },
			plan: map[string]any{
				"id": se27Unknown{}, "project_id": se27ProjectID, "service_endpoint_name": "ep-name", "description": "ep description",
				"url": "https://crates.example.com/index", "token": "tok-1", "authorization": se27Unknown{},
			},
			wantType: "externalcargorepository", wantURL: "https://crates.example.com/index", wantScheme: "Token",
			wantParams: map[string]string{"apitoken": "tok-1"}, wantData: map[string]string{},
			response: func() *serviceendpoint.ServiceEndpoint {
				return se27Response("externalcargorepository", "Token", "https://crates.example.com/index", nil, map[string]string{})
			},
			wantState:    map[string]string{"id": importTestEndpointID.String(), "url": "https://crates.example.com/index", "token": "tok-1"},
			updateChange: map[string]any{"url": "https://crates2.example.com/index", "token": "tok-2"},
			secrets:      map[string]string{"token": "tok-1"},
		},
		{
			name:      "cargo basic",
			newRes:    NewServiceEndpointCargoResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) { r.(*ServiceEndpointCargoResource).client = c },
			plan: map[string]any{
				"id": se27Unknown{}, "project_id": se27ProjectID, "service_endpoint_name": "ep-name", "description": "ep description",
				"url": "https://crates.example.com/index", "username": "alice", "password": "pw-1", "authorization": se27Unknown{},
			},
			wantType: "externalcargorepository", wantURL: "https://crates.example.com/index", wantScheme: "UsernamePassword",
			wantParams: map[string]string{"username": "alice", "password": "pw-1"}, wantData: map[string]string{},
			response: func() *serviceendpoint.ServiceEndpoint {
				return se27Response("externalcargorepository", "UsernamePassword", "https://crates.example.com/index", nil, map[string]string{"username": "alice"})
			},
			wantState:    map[string]string{"id": importTestEndpointID.String(), "username": "alice", "password": "pw-1"},
			updateChange: map[string]any{"username": "bob", "password": "pw-2"},
			secrets:      map[string]string{"password": "pw-1"},
		},
		{
			name:   "azuredevops_workload_identity",
			newRes: NewServiceEndpointAzureDevOpsWorkloadIdentityResource,
			setClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*ServiceEndpointAzureDevOpsWorkloadIdentityResource).client = c
			},
			plan: map[string]any{
				"id": se27Unknown{}, "project_id": se27ProjectID, "service_endpoint_name": "ep-name", "description": "ep description",
				"url": "https://dev.azure.com/", "object_id": "obj-1", "subject_descriptor": se27Unknown{}, "subscription_id": se27Unknown{}, "subscription_name": se27Unknown{},
				"service_principal_id": "44444444-4444-4444-4444-444444444444", "tenant_id": "55555555-5555-5555-5555-555555555555",
				"is_draft": se27Unknown{}, "workload_identity_federation_service_principal_type": se27Unknown{}, "managed_identity_resource_id": se27Unknown{},
				"is_auto_fic_creation_failed": se27Unknown{}, "federated_credential_draft_state": se27Unknown{},
				"workload_identity_federation_subject": se27Unknown{}, "workload_identity_federation_issuer": se27Unknown{},
				"workload_identity_federation_issuer_type": se27Unknown{}, "authorization": se27Unknown{},
			},
			wantType: "workloadidentityuser", wantURL: "https://dev.azure.com/", wantScheme: "WorkloadIdentityFederation",
			wantParams: map[string]string{"serviceprincipalid": "44444444-4444-4444-4444-444444444444", "tenantid": "55555555-5555-5555-5555-555555555555"},
			wantData:   map[string]string{"objectId": "obj-1"},
			response: func() *serviceendpoint.ServiceEndpoint {
				return se27Response("workloadidentityuser", "WorkloadIdentityFederation", "https://dev.azure.com/",
					map[string]string{
						"objectId": "obj-1", "subjectDescriptor": "aad.xyz", "subscriptionId": "sub-id", "subscriptionName": "sub-name",
						"isDraft": "True", "isAutoFICCreationFailed": "False", "workloadIdentityFederationServicePrincipalType": "Application",
						"managedIdentityResourceId": "/subscriptions/x/mi", "federatedCredentialDraftState": "actionRequired",
					},
					map[string]string{
						"serviceprincipalid": "44444444-4444-4444-4444-444444444444", "tenantid": "55555555-5555-5555-5555-555555555555",
						"workloadIdentityFederationSubject": "sc://org/project/ep", "workloadIdentityFederationIssuer": "https://vstoken.example.com/org",
						"workloadIdentityFederationIssuerType": "EntraID",
					})
			},
			wantState: map[string]string{
				"id": importTestEndpointID.String(), "url": "https://dev.azure.com/", "object_id": "obj-1", "subject_descriptor": "aad.xyz",
				"subscription_id": "sub-id", "subscription_name": "sub-name", "workload_identity_federation_service_principal_type": "Application",
				"managed_identity_resource_id": "/subscriptions/x/mi", "federated_credential_draft_state": "actionRequired",
				"workload_identity_federation_subject": "sc://org/project/ep", "workload_identity_federation_issuer": "https://vstoken.example.com/org",
				"workload_identity_federation_issuer_type": "EntraID",
			},
			updateChange: map[string]any{"tenant_id": "66666666-6666-6666-6666-666666666666"},
		},
	}
}

// se27KnownPlan turns a create plan into the plan of an update: every unknown
// takes the value the create recorded.
func se27KnownPlan(plan map[string]any, known map[string]string) map[string]any {
	out := map[string]any{}
	for k, v := range plan {
		if _, unknown := v.(se27Unknown); unknown {
			if kv, ok := known[k]; ok {
				out[k] = kv
			}
			continue
		}
		out[k] = v
	}
	return out
}
