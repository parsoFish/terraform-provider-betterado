package serviceendpoint

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	azureCRServiceEndpointType = "dockerregistry"
	azureCRRegistryType        = "ACR"
	azureCRLoginServerSuffix   = "azurecr.io"
	azureCRAuthTypeKey         = "spnKey"
	azureCRAuthTypeCertificate = "spnCertificate"
)

// seAzureCRScope returns the ARM scope of the registry. The resource group
// segment is left out when no resource group is configured, instead of being
// sent as an empty "resourceGroups//" segment.
func seAzureCRScope(subscriptionID, resourceGroup, registryName string) string {
	if resourceGroup == "" {
		return fmt.Sprintf("/subscriptions/%s/providers/Microsoft.ContainerRegistry/registries/%s", subscriptionID, registryName)
	}
	return fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.ContainerRegistry/registries/%s",
		subscriptionID, resourceGroup, registryName)
}

// seAzureCRSetIfNotEmpty sets params[key] when value is not empty.
func seAzureCRSetIfNotEmpty(params map[string]string, key, value string) {
	if value != "" {
		params[key] = value
	}
}

// seAzureCRBuildEndpoint builds the service endpoint sent to the service.
//
// The service refuses an update that carries authorization data it holds
// already (the key, the certificate, the role, the access token): they are
// sent on create only. A change of them replaces the connection.
func seAzureCRBuildEndpoint(_ context.Context, plan *serviceEndpointAzureCRModel, projectID *uuid.UUID, name, description string, forUpdate bool) (*serviceendpoint.ServiceEndpoint, diag.Diagnostics) {
	var diags diag.Diagnostics

	scheme := plan.ServiceEndpointAuthenticationScheme.ValueString()
	subscriptionID := plan.AzureCRSubscriptionID.ValueString()
	acrName := plan.AzureCRName.ValueString()
	tenantID := plan.AzureCRSpnTenantID.ValueString()

	scope := seAzureCRScope(subscriptionID, plan.ResourceGroup.ValueString(), acrName)
	loginServer := fmt.Sprintf("%s.%s", strings.ToLower(acrName), azureCRLoginServerSuffix)
	azureContainerRegistryURL := fmt.Sprintf("https://%s", loginServer)

	ep := &serviceendpoint.ServiceEndpoint{
		Name:        converter.String(name),
		Owner:       converter.String("library"),
		Description: converter.String(description),
		Type:        converter.String(azureCRServiceEndpointType),
		Url:         converter.String(azureContainerRegistryURL),
		ServiceEndpointProjectReferences: &[]serviceendpoint.ServiceEndpointProjectReference{
			{
				ProjectReference: &serviceendpoint.ProjectReference{Id: projectID},
				Name:             converter.String(name),
				Description:      converter.String(description),
			},
		},
	}

	params := map[string]string{
		"tenantId":    tenantID,
		"loginServer": loginServer,
		"scope":       scope,
	}
	data := map[string]string{
		"registryId":       scope,
		"registrytype":     azureCRRegistryType,
		"subscriptionId":   subscriptionID,
		"subscriptionName": plan.AzureCRSubscriptionName.ValueString(),
	}

	manual := len(plan.Credentials) > 0
	switch EndpointAuthenticationScheme(scheme) {
	case ServicePrincipal:
		if manual {
			creds := plan.Credentials[0]
			params["serviceprincipalid"] = creds.ServicePrincipalID.ValueString()
			params["authenticationType"] = azureCRAuthTypeKey
			if !forUpdate {
				seAzureCRSetIfNotEmpty(params, "serviceprincipalkey", creds.ServicePrincipalKey.ValueString())
			}
			if cert := creds.ServicePrincipalCertificate.ValueString(); cert != "" {
				params["authenticationType"] = azureCRAuthTypeCertificate
				if !forUpdate {
					params["servicePrincipalCertificate"] = cert
				}
			}
			data["creationMode"] = string(Manual)
		} else {
			params["authenticationType"] = azureCRAuthTypeKey
			params["serviceprincipalid"] = plan.ServicePrincipalID.ValueString()
			seAzureCRAutomaticData(plan, params, data, forUpdate)
		}
	case WorkloadIdentityFederation:
		if manual {
			params["serviceprincipalid"] = plan.Credentials[0].ServicePrincipalID.ValueString()
			data["creationMode"] = string(Manual)
		} else {
			params["serviceprincipalid"] = plan.ServicePrincipalID.ValueString()
			seAzureCRAutomaticData(plan, params, data, forUpdate)
		}
	case ManagedServiceIdentity:
		// Only the tenant, the login server and the scope: the identity is the one of the agent.
	default:
		diags.AddError(
			"Unsupported authentication scheme",
			fmt.Sprintf("Authentication scheme %q is not supported. Use 'ServicePrincipal', 'WorkloadIdentityFederation' or 'ManagedServiceIdentity'.", scheme),
		)
		return ep, diags
	}

	ep.Authorization = &serviceendpoint.EndpointAuthorization{
		Parameters: &params,
		Scheme:     converter.String(scheme),
	}
	ep.Data = &data
	return ep, diags
}

// seAzureCRAutomaticData adds what the automatic creation of the service
// principal needs: the carried-over server computed values, the role and the
// on-behalf-of token.
func seAzureCRAutomaticData(plan *serviceEndpointAzureCRModel, params, data map[string]string, forUpdate bool) {
	data["creationMode"] = string(Automatic)
	data["appObjectId"] = plan.AppObjectID.ValueString()
	data["spnObjectId"] = plan.SpnObjectID.ValueString()
	data["azureSpnPermissions"] = plan.AzSpnRolePermissions.ValueString()
	data["azureSpnRoleAssignmentId"] = plan.AzSpnRoleAssignmentID.ValueString()
	if forUpdate {
		return
	}
	seAzureCRSetIfNotEmpty(params, "role", plan.Role.ValueString())
	seAzureCRSetIfNotEmpty(params, "accessToken", plan.AccessToken.ValueString())
	seAzureCRSetIfNotEmpty(params, "accessTokenFetchingMethod", plan.AccessTokenFetchingMethod.ValueString())
}
