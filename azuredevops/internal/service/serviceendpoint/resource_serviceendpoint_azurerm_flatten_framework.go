package serviceendpoint

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
)

// azureRMMapValue returns the value stored under key, and whether the key is present.
func azureRMMapValue(m *map[string]string, key string) (string, bool) {
	if m == nil {
		return "", false
	}
	v, ok := (*m)[key]
	return v, ok
}

// azureRMServerString returns the server's value for key. When the server did not send the
// key it keeps current, except that an unknown current value (a computed attribute during
// apply) becomes null: after apply no attribute may stay unknown.
func azureRMServerString(current types.String, m *map[string]string, key string) types.String {
	if v, ok := azureRMMapValue(m, key); ok {
		return types.StringValue(v)
	}
	if current.IsUnknown() {
		return types.StringNull()
	}
	return current
}

// azureRMServerBool is azureRMServerString for a boolean the service sends as a string.
func azureRMServerBool(current types.Bool, m *map[string]string, key string) (types.Bool, error) {
	if v, ok := azureRMMapValue(m, key); ok {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return current, fmt.Errorf("the service returned %q for %s, which is not a boolean", v, key)
		}
		return types.BoolValue(b), nil
	}
	if current.IsUnknown() {
		return types.BoolNull(), nil
	}
	return current, nil
}

// flattenFromServiceEndpoint copies the service's view of an endpoint into state. Values the
// service never returns (secrets) keep what state already holds.
func (r *ServiceEndpointAzureRMResource) flattenFromServiceEndpoint(ctx context.Context, ep *serviceendpoint.ServiceEndpoint, state *serviceEndpointAzureRMModel) error {
	if ep.Name != nil {
		state.ServiceEndpointName = types.StringValue(*ep.Name)
	}
	if ep.Description != nil {
		state.Description = types.StringValue(*ep.Description)
	}

	authScheme := ""
	if ep.Authorization != nil && ep.Authorization.Scheme != nil {
		authScheme = *ep.Authorization.Scheme
	}
	state.Authorization = azureRMBuildAuth(ctx, authScheme)
	scheme := EndpointAuthenticationScheme(authScheme)
	if authScheme != "" {
		state.ServiceEndpointAuthenticationScheme = types.StringValue(authScheme)
	}

	// WIF fields must always be set to a known value after apply, and after an import.
	// Initialise to empty string; overwrite below if API returns actual values.
	// This prevents Terraform from seeing "unknown after apply" for computed-only fields.
	for _, v := range []*types.String{&state.WorkloadIdentityFederationIssuer, &state.WorkloadIdentityFederationSubject, &state.ServicePrincipalID} {
		if v.IsUnknown() || v.IsNull() {
			*v = types.StringValue("")
		}
	}

	var params *map[string]string
	if ep.Authorization != nil {
		params = ep.Authorization.Parameters
	}
	if params != nil {
		if v, ok := (*params)["tenantid"]; ok {
			state.AzureRMSpnTenantID = types.StringValue(v)
		}
		if v, ok := (*params)["serviceprincipalid"]; ok {
			state.ServicePrincipalID = types.StringValue(v)
		}
		// WIF fields: for WIF scheme, populate from API; for other schemes they stay as
		// empty strings (already set above), which is the correct known value.
		if scheme == WorkloadIdentityFederation {
			if v, ok := (*params)["workloadIdentityFederationIssuer"]; ok {
				state.WorkloadIdentityFederationIssuer = types.StringValue(v)
			}
			if v, ok := (*params)["workloadIdentityFederationSubject"]; ok {
				state.WorkloadIdentityFederationSubject = types.StringValue(v)
			}
		}
		// scope -> resource_group
		if scopeVal, ok := (*params)["scope"]; ok {
			parts := strings.Split(scopeVal, "/")
			if len(parts) == 5 {
				state.ResourceGroup = types.StringValue(parts[4])
			}
		}
		// Preserve credentials.serviceprincipalid from API if manual mode
		if len(state.Credentials) > 0 {
			if spID, ok := (*params)["serviceprincipalid"]; ok {
				state.Credentials[0].ServicePrincipalID = types.StringValue(spID)
			}
			// Note: sensitive fields (key, cert) are never returned by the API — preserve state values.
		}
	}
	state.WorkloadIdentityFederationIssuerType = azureRMServerString(state.WorkloadIdentityFederationIssuerType, params, "workloadIdentityFederationIssuerType")
	state.Role = azureRMServerString(state.Role, params, "role")
	state.AccessTokenFetchingMethod = azureRMServerString(state.AccessTokenFetchingMethod, params, "accessTokenFetchingMethod")

	data := ep.Data
	if data != nil {
		if v, ok := (*data)["environment"]; ok {
			state.Environment = types.StringValue(v)
		}
		if v, ok := (*data)["subscriptionId"]; ok {
			state.AzureRMSubscriptionID = types.StringValue(v)
		}
		if v, ok := (*data)["subscriptionName"]; ok {
			state.AzureRMSubscriptionName = types.StringValue(v)
		}
		if v, ok := (*data)["managementGroupId"]; ok {
			state.AzureRMManagementGroupID = types.StringValue(v)
		}
		if v, ok := (*data)["managementGroupName"]; ok {
			state.AzureRMManagementGroupName = types.StringValue(v)
		}
		if v, ok := (*data)["mlWorkspaceName"]; ok {
			state.AzureRMMLWorkspaceName = types.StringValue(v)
		}
		if v, ok := (*data)["mlWorkspaceLocation"]; ok {
			state.AzureRMMLWorkspaceLocation = types.StringValue(v)
		}
	}
	state.AppObjectID = azureRMServerString(state.AppObjectID, data, "appObjectId")
	state.SpnObjectID = azureRMServerString(state.SpnObjectID, data, "spnObjectId")
	state.AzSpnRoleAssignmentID = azureRMServerString(state.AzSpnRoleAssignmentID, data, "azureSpnRoleAssignmentId")
	state.AzSpnRolePermissions = azureRMServerString(state.AzSpnRolePermissions, data, "azureSpnPermissions")
	state.ResourceID = azureRMServerString(state.ResourceID, data, "resourceId")
	state.IdentityType = azureRMServerString(state.IdentityType, data, "identityType")
	state.ScopeLevel = azureRMServerString(state.ScopeLevel, data, "scopeLevel")
	state.CreationMode = azureRMServerString(state.CreationMode, data, "creationMode")
	state.RevertSchemeDeadline = azureRMServerString(state.RevertSchemeDeadline, data, "revertSchemeDeadline")

	var err error
	if state.IsDraft, err = azureRMServerBool(state.IsDraft, data, "isDraft"); err != nil {
		return err
	}
	if state.OBOAuthorization, err = azureRMServerBool(state.OBOAuthorization, data, "oboAuthorization"); err != nil {
		return err
	}

	if ep.Url != nil {
		state.ServerURL = types.StringValue(*ep.Url)
	}
	return nil
}

// recoverManualCredentials gives a manual-mode connection that has no credentials block in
// state (one just imported) the block it would have been created with, holding the service
// principal id the service returns and empty secrets. The plan against a configured block is
// then an in-place update of the secret, not a block to add. Read only: after a write the
// plan decides whether a credentials block exists.
func recoverManualCredentials(state *serviceEndpointAzureRMModel) {
	if len(state.Credentials) > 0 || state.CreationMode.ValueString() != string(Manual) || state.ServicePrincipalID.ValueString() == "" {
		return
	}
	state.Credentials = []serviceEndpointAzureRMCredentialsModel{{
		ServicePrincipalID:          state.ServicePrincipalID,
		ServicePrincipalKey:         types.StringValue(""),
		ServicePrincipalCertificate: types.StringValue(""),
	}}
}
