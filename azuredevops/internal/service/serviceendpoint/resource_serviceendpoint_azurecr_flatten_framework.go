package serviceendpoint

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
)

// seAzureCRLookup returns the value of the first key present in m, compared
// case-insensitively: the service is not consistent about the case of the
// parameter names it echoes back (tenantId / tenantid).
func seAzureCRLookup(m map[string]string, keys ...string) (string, bool) {
	for _, key := range keys {
		for k, v := range m {
			if strings.EqualFold(k, key) {
				return v, true
			}
		}
	}
	return "", false
}

// seAzureCRParseScope extracts the resource group and the registry name from
// an ARM scope. The resource group is empty when the scope has none.
func seAzureCRParseScope(scope string) (resourceGroup, registryName string) {
	segments := strings.Split(scope, "/")
	for i := 0; i+1 < len(segments); i++ {
		switch strings.ToLower(segments[i]) {
		case "resourcegroups":
			resourceGroup = segments[i+1]
		case "registries":
			registryName = segments[i+1]
		}
	}
	return resourceGroup, registryName
}

// seAzureCRSetKnown sets target from the service value when it returned one;
// otherwise an unknown or null target (unknown after a write, null after an
// import) becomes "" so that no value stays unknown after apply and a read
// after import agrees with a read after create, and a known target (what the
// configuration or the state holds) is kept.
func seAzureCRSetKnown(target *types.String, value string, ok bool) {
	switch {
	case ok:
		*target = types.StringValue(value)
	case target.IsUnknown() || target.IsNull():
		*target = types.StringValue("")
	}
}

func seAzureCRFlattenResponse(ctx context.Context, ep *serviceendpoint.ServiceEndpoint, state *serviceEndpointAzureCRModel) diag.Diagnostics {
	if ep.Name != nil {
		state.ServiceEndpointName = types.StringValue(*ep.Name)
	}
	if ep.Description != nil {
		state.Description = types.StringValue(*ep.Description)
	}

	scheme := ""
	if ep.Authorization != nil && ep.Authorization.Scheme != nil {
		scheme = *ep.Authorization.Scheme
		state.ServiceEndpointAuthenticationScheme = types.StringValue(scheme)
	}

	var params map[string]string
	if ep.Authorization != nil && ep.Authorization.Parameters != nil {
		params = *ep.Authorization.Parameters
	}
	data := map[string]string{}
	if ep.Data != nil {
		data = *ep.Data
	}

	if v, ok := seAzureCRLookup(params, "tenantId"); ok {
		state.AzureCRSpnTenantID = types.StringValue(v)
	}
	servicePrincipalID, ok := seAzureCRLookup(params, "serviceprincipalid")
	seAzureCRSetKnown(&state.ServicePrincipalID, servicePrincipalID, ok)
	issuer, _ := seAzureCRLookup(params, "workloadIdentityFederationIssuer")
	state.WorkloadIdentityFederationIssuer = types.StringValue(issuer)
	subject, _ := seAzureCRLookup(params, "workloadIdentityFederationSubject")
	state.WorkloadIdentityFederationSubject = types.StringValue(subject)
	issuerType, ok := seAzureCRLookup(params, "workloadIdentityFederationIssuerType")
	seAzureCRSetKnown(&state.WorkloadIdentityFederationIssuerType, issuerType, ok)
	role, ok := seAzureCRLookup(params, "role")
	seAzureCRSetKnown(&state.Role, role, ok)
	method, ok := seAzureCRLookup(params, "accessTokenFetchingMethod")
	seAzureCRSetKnown(&state.AccessTokenFetchingMethod, method, ok)
	loginServer, ok := seAzureCRLookup(params, "loginServer")
	seAzureCRSetKnown(&state.LoginServer, loginServer, ok)

	scope, hasScope := seAzureCRLookup(params, "scope")
	if hasScope {
		resourceGroup, registryName := seAzureCRParseScope(scope)
		state.ResourceGroup = types.StringValue(resourceGroup)
		if registryName != "" {
			state.AzureCRName = types.StringValue(registryName)
		}
	}
	if state.ResourceGroup.IsNull() || state.ResourceGroup.IsUnknown() {
		state.ResourceGroup = types.StringValue("")
	}

	// A configured credentials block follows the service for the principal id; the key and
	// the certificate are never returned and keep the configured values.
	if len(state.Credentials) > 0 && servicePrincipalID != "" {
		creds := make([]serviceEndpointAzureCRCredentialsModel, len(state.Credentials))
		copy(creds, state.Credentials)
		creds[0].ServicePrincipalID = types.StringValue(servicePrincipalID)
		state.Credentials = creds
	}

	if v, ok := data["subscriptionId"]; ok {
		state.AzureCRSubscriptionID = types.StringValue(v)
	}
	if v, ok := data["subscriptionName"]; ok {
		state.AzureCRSubscriptionName = types.StringValue(v)
	}
	registryID, ok := seAzureCRLookup(data, "registryId")
	seAzureCRSetKnown(&state.RegistryID, registryID, ok)
	creationMode, ok := seAzureCRLookup(data, "creationMode")
	seAzureCRSetKnown(&state.CreationMode, creationMode, ok)
	state.AppObjectID = types.StringValue(data["appObjectId"])
	state.SpnObjectID = types.StringValue(data["spnObjectId"])
	state.AzSpnRolePermissions = types.StringValue(data["azureSpnPermissions"])
	state.AzSpnRoleAssignmentID = types.StringValue(data["azureSpnRoleAssignmentId"])

	authMap := map[string]string{"scheme": scheme}
	m, diags := types.MapValueFrom(ctx, types.StringType, authMap)
	state.Authorization = m
	return diags
}
