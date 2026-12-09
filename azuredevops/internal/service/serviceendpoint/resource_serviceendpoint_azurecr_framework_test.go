//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	azureCRTestSubscription = "00000000-0000-0000-0000-0000000000aa"
	azureCRTestTenant       = "00000000-0000-0000-0000-0000000000bb"
	azureCRTestPrincipal    = "00000000-0000-0000-0000-0000000000cc"
)

// azureCRTestPlan returns a plan the way Terraform builds it on create: the
// computed attributes unknown, the defaults applied.
func azureCRTestPlan(scheme string, mutate func(*serviceEndpointAzureCRModel)) serviceEndpointAzureCRModel {
	m := serviceEndpointAzureCRModel{
		ID:                                   types.StringUnknown(),
		ProjectID:                            types.StringValue(importTestProjectID.String()),
		ServiceEndpointName:                  types.StringValue("ep-acr"),
		Description:                          types.StringValue("Managed by Terraform"),
		AzureCRSpnTenantID:                   types.StringValue(azureCRTestTenant),
		AzureCRSubscriptionID:                types.StringValue(azureCRTestSubscription),
		AzureCRSubscriptionName:              types.StringValue("sub"),
		AzureCRName:                          types.StringValue("MyRegistry"),
		ResourceGroup:                        types.StringValue("rg1"),
		ServiceEndpointAuthenticationScheme:  types.StringValue(scheme),
		Role:                                 types.StringUnknown(),
		AccessToken:                          types.StringNull(),
		AccessTokenFetchingMethod:            types.StringUnknown(),
		WorkloadIdentityFederationIssuer:     types.StringUnknown(),
		WorkloadIdentityFederationSubject:    types.StringUnknown(),
		WorkloadIdentityFederationIssuerType: types.StringUnknown(),
		AppObjectID:                          types.StringUnknown(),
		SpnObjectID:                          types.StringUnknown(),
		AzSpnRoleAssignmentID:                types.StringUnknown(),
		AzSpnRolePermissions:                 types.StringUnknown(),
		ServicePrincipalID:                   types.StringUnknown(),
		RegistryID:                           types.StringUnknown(),
		LoginServer:                          types.StringUnknown(),
		CreationMode:                         types.StringUnknown(),
		Authorization:                        types.MapUnknown(types.StringType),
	}
	if mutate != nil {
		mutate(&m)
	}
	return m
}

func azureCRManualCredentials(key, cert string) []serviceEndpointAzureCRCredentialsModel {
	return []serviceEndpointAzureCRCredentialsModel{{
		ServicePrincipalID:          types.StringValue(azureCRTestPrincipal),
		ServicePrincipalKey:         types.StringValue(key),
		ServicePrincipalCertificate: types.StringValue(cert),
	}}
}

func azureCRBuild(t *testing.T, plan serviceEndpointAzureCRModel) (*serviceendpoint.ServiceEndpoint, bool) {
	t.Helper()
	ep, diags := seAzureCRBuildEndpoint(context.Background(), &plan, &importTestProjectID, "ep-acr", "Managed by Terraform", false)
	return ep, diags.HasError()
}

func TestAzureCRSchemas_AreValid(t *testing.T) {
	ctx := context.Background()
	rs := resource.SchemaResponse{}
	NewServiceEndpointAzureCRResource().Schema(ctx, resource.SchemaRequest{}, &rs)
	require.False(t, rs.Diagnostics.HasError(), "%v", rs.Diagnostics)
	assert.False(t, rs.Schema.ValidateImplementation(ctx).HasError())
}

func TestAzureCRExpand_Schemes(t *testing.T) {
	scope := "/subscriptions/" + azureCRTestSubscription + "/resourceGroups/rg1/providers/Microsoft.ContainerRegistry/registries/MyRegistry"

	cases := []struct {
		name       string
		plan       serviceEndpointAzureCRModel
		wantParams map[string]string
		absent     []string
		wantData   map[string]string
	}{
		{
			name: "service principal automatic sends role and the on-behalf-of token",
			plan: azureCRTestPlan("ServicePrincipal", func(m *serviceEndpointAzureCRModel) {
				m.Role = types.StringValue("AcrPush")
				m.AccessToken = types.StringValue("obo-token")
				m.AccessTokenFetchingMethod = types.StringValue("Interactive")
			}),
			wantParams: map[string]string{
				"authenticationType": "spnKey", "tenantId": azureCRTestTenant, "loginServer": "myregistry.azurecr.io", "scope": scope,
				"role": "AcrPush", "accessToken": "obo-token", "accessTokenFetchingMethod": "Interactive",
			},
			wantData: map[string]string{"creationMode": "Automatic", "registryId": scope, "registrytype": "ACR", "subscriptionId": azureCRTestSubscription},
		},
		{
			name:       "service principal automatic without role leaves it out",
			plan:       azureCRTestPlan("ServicePrincipal", nil),
			wantParams: map[string]string{"authenticationType": "spnKey"},
			absent:     []string{"role", "accessToken", "accessTokenFetchingMethod"},
			wantData:   map[string]string{"creationMode": "Automatic"},
		},
		{
			name: "service principal manual with a key",
			plan: azureCRTestPlan("ServicePrincipal", func(m *serviceEndpointAzureCRModel) {
				m.Credentials = azureCRManualCredentials("the-key", "")
			}),
			wantParams: map[string]string{
				"authenticationType": "spnKey", "serviceprincipalid": azureCRTestPrincipal, "serviceprincipalkey": "the-key",
				"tenantId": azureCRTestTenant, "scope": scope,
			},
			absent:   []string{"servicePrincipalCertificate", "role", "accessToken"},
			wantData: map[string]string{"creationMode": "Manual", "registryId": scope, "registrytype": "ACR"},
		},
		{
			name: "service principal manual with a certificate",
			plan: azureCRTestPlan("ServicePrincipal", func(m *serviceEndpointAzureCRModel) {
				m.Credentials = azureCRManualCredentials("", "the-cert")
			}),
			wantParams: map[string]string{
				"authenticationType": "spnCertificate", "serviceprincipalid": azureCRTestPrincipal, "servicePrincipalCertificate": "the-cert",
			},
			absent:   []string{"serviceprincipalkey"},
			wantData: map[string]string{"creationMode": "Manual"},
		},
		{
			name: "workload identity federation manual sends the principal id only",
			plan: azureCRTestPlan("WorkloadIdentityFederation", func(m *serviceEndpointAzureCRModel) {
				m.Credentials = azureCRManualCredentials("", "")
			}),
			wantParams: map[string]string{"serviceprincipalid": azureCRTestPrincipal, "tenantId": azureCRTestTenant},
			absent:     []string{"authenticationType", "serviceprincipalkey"},
			wantData:   map[string]string{"creationMode": "Manual"},
		},
		{
			name:       "workload identity federation automatic",
			plan:       azureCRTestPlan("WorkloadIdentityFederation", nil),
			wantParams: map[string]string{"tenantId": azureCRTestTenant, "serviceprincipalid": ""},
			wantData:   map[string]string{"creationMode": "Automatic", "registrytype": "ACR"},
		},
		{
			name:       "managed service identity carries the tenant, the login server and the scope",
			plan:       azureCRTestPlan("ManagedServiceIdentity", nil),
			wantParams: map[string]string{"tenantId": azureCRTestTenant, "loginServer": "myregistry.azurecr.io", "scope": scope},
			absent:     []string{"serviceprincipalid", "authenticationType", "role"},
			wantData:   map[string]string{"registryId": scope, "registrytype": "ACR", "subscriptionId": azureCRTestSubscription, "subscriptionName": "sub"},
		},
		{
			name: "no resource group leaves the segment out of the scope",
			plan: azureCRTestPlan("ManagedServiceIdentity", func(m *serviceEndpointAzureCRModel) {
				m.ResourceGroup = types.StringValue("")
			}),
			wantParams: map[string]string{"scope": "/subscriptions/" + azureCRTestSubscription + "/providers/Microsoft.ContainerRegistry/registries/MyRegistry"},
			wantData:   map[string]string{"registryId": "/subscriptions/" + azureCRTestSubscription + "/providers/Microsoft.ContainerRegistry/registries/MyRegistry"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ep, failed := azureCRBuild(t, tc.plan)
			require.False(t, failed)
			require.NotNil(t, ep.Authorization.Parameters)
			params := *ep.Authorization.Parameters
			for k, v := range tc.wantParams {
				assert.Equal(t, v, params[k], "authorization parameter %s", k)
			}
			for _, k := range tc.absent {
				assert.NotContains(t, params, k)
			}
			for k, v := range tc.wantData {
				assert.Equal(t, v, (*ep.Data)[k], "data %s", k)
			}
			assert.NotContains(t, params["scope"], "resourceGroups//")
			assert.Equal(t, "dockerregistry", *ep.Type)
			assert.Equal(t, "https://myregistry.azurecr.io", *ep.Url)
			assert.Equal(t, tc.plan.ServiceEndpointAuthenticationScheme.ValueString(), *ep.Authorization.Scheme)
		})
	}
}

func TestAzureCRExpand_UpdateSendsNoAuthorizationSecrets(t *testing.T) {
	// The service rejects an update that carries the key, the certificate, the role or the token.
	for name, plan := range map[string]serviceEndpointAzureCRModel{
		"key": azureCRTestPlan("ServicePrincipal", func(m *serviceEndpointAzureCRModel) {
			m.Credentials = azureCRManualCredentials("the-key", "")
		}),
		"certificate": azureCRTestPlan("ServicePrincipal", func(m *serviceEndpointAzureCRModel) {
			m.Credentials = azureCRManualCredentials("", "the-cert")
		}),
		"automatic": azureCRTestPlan("ServicePrincipal", func(m *serviceEndpointAzureCRModel) {
			m.Role = types.StringValue("AcrPush")
			m.AccessToken = types.StringValue("obo-token")
			m.AccessTokenFetchingMethod = types.StringValue("Interactive")
		}),
	} {
		t.Run(name, func(t *testing.T) {
			ep, diags := seAzureCRBuildEndpoint(context.Background(), &plan, &importTestProjectID, "ep-acr", "d", true)
			require.False(t, diags.HasError())
			for _, k := range []string{"serviceprincipalkey", "servicePrincipalCertificate", "role", "accessToken", "accessTokenFetchingMethod"} {
				assert.NotContains(t, *ep.Authorization.Parameters, k)
			}
		})
	}
}

func TestAzureCRCredentialsReplaceModifier(t *testing.T) {
	ctx := context.Background()
	listOf := func(key string) types.List {
		obj := map[string]attr.Type{"serviceprincipalid": types.StringType, "serviceprincipalkey": types.StringType, "serviceprincipalcertificate": types.StringType}
		v, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: obj}, azureCRManualCredentials(key, ""))
		require.False(t, diags.HasError())
		return v
	}
	empty := types.ListNull(types.ObjectType{AttrTypes: map[string]attr.Type{"serviceprincipalid": types.StringType, "serviceprincipalkey": types.StringType, "serviceprincipalcertificate": types.StringType}})

	cases := map[string]struct {
		state, plan types.List
		want        bool
	}{
		"unchanged":                  {state: listOf("k"), plan: listOf("k"), want: false},
		"key changed":                {state: listOf("k"), plan: listOf("other"), want: true},
		"block removed":              {state: listOf("k"), plan: empty, want: true},
		"block added after import":   {state: empty, plan: listOf("k"), want: false},
		"create":                     {state: types.ListNull(empty.ElementType(ctx)), plan: listOf("k"), want: false},
		"plan not known yet is kept": {state: listOf("k"), plan: types.ListUnknown(empty.ElementType(ctx)), want: false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resp := &planmodifier.ListResponse{}
			seAzureCRCredentialsReplace().PlanModifyList(ctx, planmodifier.ListRequest{StateValue: tc.state, PlanValue: tc.plan}, resp)
			assert.Equal(t, tc.want, resp.RequiresReplace)
		})
	}
}

func TestAzureCRExpand_UnsupportedSchemeIsRejected(t *testing.T) {
	_, failed := azureCRBuild(t, azureCRTestPlan("Token", nil))
	assert.True(t, failed)
}

func TestAzureCRFlatten_ServerComputedValues(t *testing.T) {
	ep := &serviceendpoint.ServiceEndpoint{
		Id:          &importTestEndpointID,
		Name:        converter.String("ep-acr"),
		Description: converter.String("desc"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme: converter.String("WorkloadIdentityFederation"),
			Parameters: &map[string]string{
				"tenantid":                             azureCRTestTenant, // the service may lower-case the name
				"serviceprincipalid":                   azureCRTestPrincipal,
				"loginServer":                          "myregistry.azurecr.io",
				"scope":                                "/subscriptions/" + azureCRTestSubscription + "/resourceGroups/rg1/providers/Microsoft.ContainerRegistry/registries/MyRegistry",
				"workloadIdentityFederationIssuer":     "https://issuer.example.com",
				"workloadIdentityFederationSubject":    "sc://org/project/ep",
				"workloadIdentityFederationIssuerType": "EntraID",
				"role":                                 "AcrPush",
				"accessTokenFetchingMethod":            "Interactive",
			},
		},
		Data: &map[string]string{
			"registryId":       "/subscriptions/x/registries/MyRegistry",
			"creationMode":     "Automatic",
			"subscriptionId":   azureCRTestSubscription,
			"subscriptionName": "sub",
		},
	}
	state := azureCRTestPlan("WorkloadIdentityFederation", func(m *serviceEndpointAzureCRModel) {
		m.AccessToken = types.StringValue("obo-token")
	})
	diags := seAzureCRFlattenResponse(context.Background(), ep, &state)
	require.False(t, diags.HasError())

	assert.Equal(t, azureCRTestTenant, state.AzureCRSpnTenantID.ValueString())
	assert.Equal(t, azureCRTestPrincipal, state.ServicePrincipalID.ValueString())
	assert.Equal(t, "myregistry.azurecr.io", state.LoginServer.ValueString())
	assert.Equal(t, "/subscriptions/x/registries/MyRegistry", state.RegistryID.ValueString())
	assert.Equal(t, "Automatic", state.CreationMode.ValueString())
	assert.Equal(t, "EntraID", state.WorkloadIdentityFederationIssuerType.ValueString())
	assert.Equal(t, "https://issuer.example.com", state.WorkloadIdentityFederationIssuer.ValueString())
	assert.Equal(t, "sc://org/project/ep", state.WorkloadIdentityFederationSubject.ValueString())
	assert.Equal(t, "AcrPush", state.Role.ValueString())
	assert.Equal(t, "Interactive", state.AccessTokenFetchingMethod.ValueString())
	assert.Equal(t, "rg1", state.ResourceGroup.ValueString())
	assert.Equal(t, "MyRegistry", state.AzureCRName.ValueString())
	assert.Equal(t, "obo-token", state.AccessToken.ValueString(), "the token is never returned and keeps the configured value")
}

func TestAzureCRFlatten_NoUnknownValueSurvives(t *testing.T) {
	ep := &serviceendpoint.ServiceEndpoint{
		Id:            &importTestEndpointID,
		Authorization: &serviceendpoint.EndpointAuthorization{Scheme: converter.String("ManagedServiceIdentity"), Parameters: &map[string]string{"tenantId": azureCRTestTenant}},
		Data:          &map[string]string{},
	}
	state := azureCRTestPlan("ManagedServiceIdentity", nil)
	require.False(t, seAzureCRFlattenResponse(context.Background(), ep, &state).HasError())

	for name, v := range map[string]types.String{
		"role": state.Role, "access_token_fetching_method": state.AccessTokenFetchingMethod,
		"service_principal_id": state.ServicePrincipalID, "registry_id": state.RegistryID, "login_server": state.LoginServer,
		"creation_mode": state.CreationMode, "issuer_type": state.WorkloadIdentityFederationIssuerType,
		"issuer": state.WorkloadIdentityFederationIssuer, "subject": state.WorkloadIdentityFederationSubject,
	} {
		assert.False(t, v.IsUnknown(), "%s must be known after apply", name)
		assert.False(t, v.IsNull(), "%s must not be null", name)
	}
	assert.False(t, state.Authorization.IsUnknown())
}

func TestAzureCRFlatten_ScopeWithoutResourceGroup(t *testing.T) {
	ep := &serviceendpoint.ServiceEndpoint{
		Id: &importTestEndpointID,
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String("ManagedServiceIdentity"),
			Parameters: &map[string]string{"scope": "/subscriptions/" + azureCRTestSubscription + "/providers/Microsoft.ContainerRegistry/registries/MyRegistry"},
		},
	}
	state := azureCRTestPlan("ManagedServiceIdentity", func(m *serviceEndpointAzureCRModel) {
		m.ResourceGroup = types.StringNull() // as after an import
		m.AzureCRName = types.StringNull()
	})
	require.False(t, seAzureCRFlattenResponse(context.Background(), ep, &state).HasError())
	assert.Equal(t, "", state.ResourceGroup.ValueString())
	assert.False(t, state.ResourceGroup.IsNull())
	assert.Equal(t, "MyRegistry", state.AzureCRName.ValueString())
}

func TestAzureCRFlatten_CredentialsFollowTheServiceExceptTheSecrets(t *testing.T) {
	ep := &serviceendpoint.ServiceEndpoint{
		Id: &importTestEndpointID,
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String("ServicePrincipal"),
			Parameters: &map[string]string{"serviceprincipalid": "00000000-0000-0000-0000-0000000000dd"},
		},
	}
	state := azureCRTestPlan("ServicePrincipal", func(m *serviceEndpointAzureCRModel) {
		m.Credentials = azureCRManualCredentials("the-key", "")
	})
	original := state.Credentials
	require.False(t, seAzureCRFlattenResponse(context.Background(), ep, &state).HasError())
	assert.Equal(t, "00000000-0000-0000-0000-0000000000dd", state.Credentials[0].ServicePrincipalID.ValueString())
	assert.Equal(t, "the-key", state.Credentials[0].ServicePrincipalKey.ValueString())
	assert.Equal(t, azureCRTestPrincipal, original[0].ServicePrincipalID.ValueString(), "the input slice must not be mutated")
}

func TestAzureCRValidateCombination(t *testing.T) {
	str := types.StringValue
	cases := []struct {
		name       string
		scheme     types.String
		creds      azureCRCredentialsConfig
		inputs     map[string]types.String
		wantPaths  []string
		wantNoFlag bool
	}{
		{name: "automatic with role and token", scheme: str("ServicePrincipal"), inputs: map[string]types.String{"role": str("AcrPush"), "access_token": str("t")}, wantNoFlag: true},
		{name: "default scheme with credentials", scheme: types.StringNull(), creds: azureCRCredentialsConfig{present: true, known: true, key: str("k"), cert: str("")}, wantNoFlag: true},
		{name: "manual with role", scheme: str("ServicePrincipal"), creds: azureCRCredentialsConfig{present: true, known: true, key: str("k"), cert: types.StringNull()}, inputs: map[string]types.String{"role": str("AcrPush")}, wantPaths: []string{"role"}},
		{name: "manual with token", scheme: str("WorkloadIdentityFederation"), creds: azureCRCredentialsConfig{present: true, known: true, key: types.StringNull(), cert: types.StringNull()}, inputs: map[string]types.String{"access_token": str("t")}, wantPaths: []string{"access_token"}},
		{name: "msi with credentials", scheme: str("ManagedServiceIdentity"), creds: azureCRCredentialsConfig{present: true, known: true, key: types.StringNull(), cert: types.StringNull()}, wantPaths: []string{"credentials"}},
		{name: "msi with role", scheme: str("ManagedServiceIdentity"), inputs: map[string]types.String{"role": str("AcrPush")}, wantPaths: []string{"role"}},
		{name: "key and certificate", scheme: str("ServicePrincipal"), creds: azureCRCredentialsConfig{present: true, known: true, key: str("k"), cert: str("c")}, wantPaths: []string{"credentials"}},
		{name: "wif with a key", scheme: str("WorkloadIdentityFederation"), creds: azureCRCredentialsConfig{present: true, known: true, key: str("k"), cert: types.StringNull()}, wantPaths: []string{"credentials"}},
		{name: "unknown scheme is not judged", scheme: types.StringUnknown(), creds: azureCRCredentialsConfig{present: true, known: true, key: str("k"), cert: str("c")}, wantNoFlag: true},
		{name: "unknown secret is not judged", scheme: str("ServicePrincipal"), creds: azureCRCredentialsConfig{present: true, known: true, key: types.StringUnknown(), cert: str("c")}, wantNoFlag: true},
		{name: "unknown role is not judged", scheme: str("ManagedServiceIdentity"), inputs: map[string]types.String{"role": types.StringUnknown()}, wantNoFlag: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			errs := azureCRValidateCombination(tc.scheme, tc.creds, tc.inputs)
			if tc.wantNoFlag {
				assert.Empty(t, errs)
				return
			}
			var got []string
			for _, e := range errs {
				got = append(got, e.path.String())
			}
			assert.ElementsMatch(t, tc.wantPaths, got)
		})
	}
}

func TestAzureCRSchemeValidator(t *testing.T) {
	ctx := context.Background()
	rs := resource.SchemaResponse{}
	NewServiceEndpointAzureCRResource().Schema(ctx, resource.SchemaRequest{}, &rs)
	attr, ok := rs.Schema.Attributes["service_endpoint_authentication_scheme"]
	require.True(t, ok)
	validators := attr.(interface{ StringValidators() []validator.String }).StringValidators()
	require.NotEmpty(t, validators, "an unsupported scheme must be rejected at plan time")

	for scheme, wantErr := range map[string]bool{
		"ServicePrincipal": false, "WorkloadIdentityFederation": false, "ManagedServiceIdentity": false,
		"PublishProfile": true, "token": true, "": true,
	} {
		resp := &validator.StringResponse{}
		for _, v := range validators {
			v.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(scheme)}, resp)
		}
		assert.Equal(t, wantErr, resp.Diagnostics.HasError(), "scheme %q", scheme)
	}
}

// ── CRUD against mocks ────────────────────────────────────────────────────────

func azureCRResource(t *testing.T) (*endpointResource, *azdosdkmocks.MockServiceendpointClient) {
	t.Helper()
	se, _, agg := newImportMocks(t)
	r := NewServiceEndpointAzureCRResource().(*endpointResource)
	r.client = agg
	return r, se
}

func azureCRPlanOf(t *testing.T, r resource.Resource, model serviceEndpointAzureCRModel) tfsdk.Plan {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, r)
	plan := tfsdk.Plan{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, plan.Set(context.Background(), &model).HasError())
	return plan
}

func azureCRStateOf(t *testing.T, r resource.Resource, model serviceEndpointAzureCRModel) tfsdk.State {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, r)
	state := tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, state.Set(context.Background(), &model).HasError())
	return state
}

func azureCRKnownState(scheme string) serviceEndpointAzureCRModel {
	m := azureCRTestPlan(scheme, nil)
	m.ID = types.StringValue(importTestEndpointID.String())
	m.Role = types.StringValue("")
	m.AccessTokenFetchingMethod = types.StringValue("")
	m.WorkloadIdentityFederationIssuer = types.StringValue("")
	m.WorkloadIdentityFederationSubject = types.StringValue("")
	m.WorkloadIdentityFederationIssuerType = types.StringValue("")
	m.AppObjectID = types.StringValue("")
	m.SpnObjectID = types.StringValue("")
	m.AzSpnRoleAssignmentID = types.StringValue("")
	m.AzSpnRolePermissions = types.StringValue("")
	m.ServicePrincipalID = types.StringValue("")
	m.RegistryID = types.StringValue("")
	m.LoginServer = types.StringValue("")
	m.CreationMode = types.StringValue("")
	m.Authorization, _ = types.MapValueFrom(context.Background(), types.StringType, map[string]string{"scheme": scheme})
	return m
}

func azureCRResponse(name, scheme string) *serviceendpoint.ServiceEndpoint {
	return &serviceendpoint.ServiceEndpoint{
		Id:          &importTestEndpointID,
		Name:        converter.String(name),
		Type:        converter.String("dockerregistry"),
		Description: converter.String("Managed by Terraform"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme: converter.String(scheme),
			Parameters: &map[string]string{
				"tenantId": azureCRTestTenant, "loginServer": "myregistry.azurecr.io",
				"scope": "/subscriptions/" + azureCRTestSubscription + "/resourceGroups/rg1/providers/Microsoft.ContainerRegistry/registries/MyRegistry",
			},
		},
		Data: &map[string]string{
			"registryId":     "/subscriptions/" + azureCRTestSubscription + "/resourceGroups/rg1/providers/Microsoft.ContainerRegistry/registries/MyRegistry",
			"subscriptionId": azureCRTestSubscription, "subscriptionName": "sub",
		},
	}
}

func TestAzureCRCreate_BuildsStateFromTheWriteResponse(t *testing.T) {
	r, se := azureCRResource(t)
	// No GetServiceEndpointDetails is expected: a read straight after the write may be stale.
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ serviceendpoint.CreateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
			return azureCRResponse("ep-acr", "ManagedServiceIdentity"), nil
		},
	)

	plan := azureCRTestPlan("ManagedServiceIdentity", nil)
	sResp, typ := resourceSchemaAndType(t, r)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: azureCRPlanOf(t, r, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "id").ValueString())
	assert.Equal(t, "myregistry.azurecr.io", stringAttr(t, resp.State, "login_server").ValueString())
	assert.NotEmpty(t, stringAttr(t, resp.State, "registry_id").ValueString())
}

func TestAzureCRUpdate_UsesTheWriteResponseNotAStaleRead(t *testing.T) {
	r, se := azureCRResource(t)
	se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).Return(azureCRResponse("ep-acr-renamed", "ManagedServiceIdentity"), nil)
	// A Get would return the old name; none is expected.

	prior := azureCRKnownState("ManagedServiceIdentity")
	plan := azureCRKnownState("ManagedServiceIdentity")
	plan.ServiceEndpointName = types.StringValue("ep-acr-renamed")

	resp := &resource.UpdateResponse{State: azureCRStateOf(t, r, prior)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: azureCRPlanOf(t, r, plan), State: azureCRStateOf(t, r, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "ep-acr-renamed", stringAttr(t, resp.State, "service_endpoint_name").ValueString())
}

func TestAzureCRCreate_RejectsABadProjectID(t *testing.T) {
	r, _ := azureCRResource(t)
	plan := azureCRTestPlan("ManagedServiceIdentity", func(m *serviceEndpointAzureCRModel) { m.ProjectID = types.StringValue("not-a-uuid") })
	resp := &resource.CreateResponse{State: azureCRStateOf(t, r, azureCRKnownState("ManagedServiceIdentity"))}
	r.Create(context.Background(), resource.CreateRequest{Plan: azureCRPlanOf(t, r, plan)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestAzureCRRead_RemovesAnEndpointDeletedOutsideTerraform(t *testing.T) {
	for name, tc := range map[string]struct {
		ep  *serviceendpoint.ServiceEndpoint
		err error
	}{
		"404":        {err: azuredevops.WrappedError{StatusCode: converter.Int(404)}},
		"empty body": {},
	} {
		t.Run(name, func(t *testing.T) {
			r, se := azureCRResource(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(tc.ep, tc.err)
			state := azureCRStateOf(t, r, azureCRKnownState("ManagedServiceIdentity"))
			resp := runReadFrom(t, r, state)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull())
		})
	}
}

func TestAzureCRRead_ReturnsOtherErrors(t *testing.T) {
	r, se := azureCRResource(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500)})
	resp := runReadFrom(t, r, azureCRStateOf(t, r, azureCRKnownState("ManagedServiceIdentity")))
	assert.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "an error other than not-found must not drop the state")
}

func TestAzureCRImport_ThenRead(t *testing.T) {
	r, se := azureCRResource(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
		EndpointId: &importTestEndpointID,
		Project:    converter.String(importTestProjectID.String()),
	}).Return(azureCRResponse("ep-acr", "ManagedServiceIdentity"), nil)

	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)

	for attr, want := range map[string]string{
		"project_id": importTestProjectID.String(), "id": importTestEndpointID.String(), "service_endpoint_name": "ep-acr",
		"azurecr_spn_tenantid": azureCRTestTenant, "azurecr_subscription_id": azureCRTestSubscription, "azurecr_name": "MyRegistry",
		"resource_group": "rg1", "service_endpoint_authentication_scheme": "ManagedServiceIdentity", "login_server": "myregistry.azurecr.io",
	} {
		assert.Equal(t, want, stringAttr(t, read.State, attr).ValueString(), attr)
	}
	assert.True(t, stringAttr(t, read.State, "access_token").IsNull(), "the token is never returned")
	// What the service does not return reads as "" after an import, as it does after a create.
	for _, attr := range []string{"role", "access_token_fetching_method", "creation_mode", "service_principal_id", "workload_identity_federation_issuer_type"} {
		assert.False(t, stringAttr(t, read.State, attr).IsNull(), attr)
	}
}

func TestAzureCRSchema_SubscriptionChangesReplace(t *testing.T) {
	ctx := context.Background()
	rs := resource.SchemaResponse{}
	NewServiceEndpointAzureCRResource().Schema(ctx, resource.SchemaRequest{}, &rs)
	for _, name := range []string{"azurecr_spn_tenantid", "azurecr_subscription_id", "azurecr_subscription_name", "azurecr_name", "resource_group", "project_id"} {
		attr := rs.Schema.Attributes[name].(interface {
			StringPlanModifiers() []planmodifier.String
		})
		replaces := false
		for _, m := range attr.StringPlanModifiers() {
			resp := &planmodifier.StringResponse{}
			// The framework always hands a modifier the whole state and plan of an update.
			existing := tftypes.NewValue(tftypes.String, "existing")
			m.PlanModifyString(ctx, planmodifier.StringRequest{
				State: tfsdk.State{Raw: existing}, Plan: tfsdk.Plan{Raw: existing},
				StateValue: types.StringValue("a"), PlanValue: types.StringValue("b"),
			}, resp)
			replaces = replaces || resp.RequiresReplace
		}
		assert.True(t, replaces, "%s: the service does not update it, a change must replace the connection", name)
	}
}

func TestAzureCRImport_RejectsABadID(t *testing.T) {
	r, _ := azureCRResource(t)
	for _, bad := range []string{"", "only-one-part", "p/not-a-uuid"} {
		assert.True(t, runImport(t, r, bad).Diagnostics.HasError(), "id %q", bad)
	}
}

func TestAzureCRModifyPlan_ServicePrincipalIDFollowsCredentials(t *testing.T) {
	r, _ := azureCRResource(t)
	ctx := context.Background()

	plan := azureCRTestPlan("ServicePrincipal", func(m *serviceEndpointAzureCRModel) {
		m.Credentials = azureCRManualCredentials("k", "")
	})
	resp := &resource.ModifyPlanResponse{Plan: azureCRPlanOf(t, r, plan)}
	r.ModifyPlan(ctx, resource.ModifyPlanRequest{Plan: azureCRPlanOf(t, r, plan), State: tfsdk.State{Schema: resp.Plan.Schema, Raw: tftypes.NewValue(resp.Plan.Raw.Type(), nil)}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got types.String
	require.False(t, resp.Plan.GetAttribute(ctx, path.Root("service_principal_id"), &got).HasError())
	assert.Equal(t, azureCRTestPrincipal, got.ValueString(), "the planned id is the configured one, not unknown")

	// An update that changes the principal plans the new value, not the stale prior one.
	prior := azureCRKnownState("ServicePrincipal")
	prior.ServicePrincipalID = types.StringValue("00000000-0000-0000-0000-0000000000ee")
	prior.Credentials = azureCRManualCredentials("k", "")
	resp2 := &resource.ModifyPlanResponse{Plan: azureCRPlanOf(t, r, plan)}
	r.ModifyPlan(ctx, resource.ModifyPlanRequest{Plan: azureCRPlanOf(t, r, plan), State: azureCRStateOf(t, r, prior)}, resp2)
	require.False(t, resp2.Diagnostics.HasError(), "%v", resp2.Diagnostics)
	require.False(t, resp2.Plan.GetAttribute(ctx, path.Root("service_principal_id"), &got).HasError())
	assert.Equal(t, azureCRTestPrincipal, got.ValueString())
}

func TestAzureCRDataSource_ExposesDescriptionAndFederationValues(t *testing.T) {
	se, _, agg := newImportMocks(t)
	ep := azureCRResponse("ep-acr", "WorkloadIdentityFederation")
	ep.Description = converter.String("a description")
	(*ep.Authorization.Parameters)["workloadIdentityFederationIssuer"] = "https://issuer.example.com"
	(*ep.Authorization.Parameters)["workloadIdentityFederationSubject"] = "sc://org/project/ep"
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
		EndpointId: &importTestEndpointID,
		Project:    converter.String("some project"),
	}).Return(ep, nil)
	ds := NewServiceEndpointAzureCRDataSource().(*endpointDataSource)
	ds.client = agg

	resp := readDS(t, ds, map[string]string{"project_id": "some project", "service_endpoint_id": importTestEndpointID.String()})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	for attr, want := range map[string]string{
		"description": "a description", "workload_identity_federation_issuer": "https://issuer.example.com",
		"workload_identity_federation_subject": "sc://org/project/ep", "azurecr_name": "MyRegistry", "resource_group": "rg1",
		"azurecr_spn_tenantid": azureCRTestTenant,
	} {
		assert.Equal(t, want, stringAttr(t, resp.State, attr).ValueString(), attr)
	}
}

func TestAzureCRDataSource_RegistryWithoutResourceGroup(t *testing.T) {
	se, _, agg := newImportMocks(t)
	ep := azureCRResponse("ep-acr", "ManagedServiceIdentity")
	(*ep.Authorization.Parameters)["scope"] = "/subscriptions/" + azureCRTestSubscription + "/providers/Microsoft.ContainerRegistry/registries/MyRegistry"
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
	ds := NewServiceEndpointAzureCRDataSource().(*endpointDataSource)
	ds.client = agg

	resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "MyRegistry", stringAttr(t, resp.State, "azurecr_name").ValueString())
	assert.Equal(t, "", stringAttr(t, resp.State, "resource_group").ValueString())
}

func TestAzureCRDataSource_RejectsAnEndpointOfAnotherType(t *testing.T) {
	se, _, agg := newImportMocks(t)
	ep := azureCRResponse("ep-acr", "ManagedServiceIdentity")
	ep.Type = converter.String("generic")
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil)
	ds := NewServiceEndpointAzureCRDataSource().(*endpointDataSource)
	ds.client = agg

	resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
	assert.True(t, resp.Diagnostics.HasError())
}

func TestAzureCRDataSource_ByNameAlsoFindsFailedEndpoints(t *testing.T) {
	se, _, agg := newImportMocks(t)
	failed := true
	se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), serviceendpoint.GetServiceEndpointsByNamesArgs{
		Project:       converter.String("p"),
		EndpointNames: &[]string{"the-name"},
		Type:          converter.String("dockerregistry"),
		IncludeFailed: &failed,
	}).Return(&[]serviceendpoint.ServiceEndpoint{*azureCRResponse("the-name", "ServicePrincipal")}, nil)
	ds := NewServiceEndpointAzureCRDataSource().(*endpointDataSource)
	ds.client = agg

	resp := readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_name": "the-name"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "service_endpoint_id").ValueString())
}

func TestAzureCRModifyPlan_FederationSubjectChangesWithTheName(t *testing.T) {
	r, _ := azureCRResource(t)
	ctx := context.Background()

	prior := azureCRKnownState("WorkloadIdentityFederation")
	prior.WorkloadIdentityFederationSubject = types.StringValue("sc://org/project/ep-acr")

	for name, tc := range map[string]struct {
		newName string
		want    func(types.String) bool
	}{
		"same name keeps the subject":     {newName: "ep-acr", want: func(v types.String) bool { return v.ValueString() == "sc://org/project/ep-acr" }},
		"rename leaves it to the service": {newName: "ep-acr-renamed", want: func(v types.String) bool { return v.IsUnknown() }},
	} {
		t.Run(name, func(t *testing.T) {
			plan := azureCRKnownState("WorkloadIdentityFederation")
			plan.ServiceEndpointName = types.StringValue(tc.newName)
			plan.WorkloadIdentityFederationSubject = types.StringUnknown()
			resp := &resource.ModifyPlanResponse{Plan: azureCRPlanOf(t, r, plan)}
			r.ModifyPlan(ctx, resource.ModifyPlanRequest{Plan: azureCRPlanOf(t, r, plan), State: azureCRStateOf(t, r, prior)}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			var got types.String
			require.False(t, resp.Plan.GetAttribute(ctx, path.Root("workload_identity_federation_subject"), &got).HasError())
			assert.True(t, tc.want(got), "subject is %v", got)
		})
	}
}
