package serviceendpoint

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// ── helpers ───────────────────────────────────────────────────────────────────

func azureRMEndpointURL(environment, serverURL string) (string, error) {
	switch environment {
	case "AzureCloud":
		return "https://management.azure.com/", nil
	case "AzureChinaCloud":
		return "https://management.chinacloudapi.cn/", nil
	case "AzureUSGovernment":
		return "https://management.usgovcloudapi.net/", nil
	case "AzureGermanCloud":
		return "https://management.microsoftazure.de", nil
	case "AzureStack":
		if serverURL == "" {
			return "", fmt.Errorf("`server_url` is required when `environment` is `AzureStack`")
		}
		return serverURL, nil
	default:
		return "https://management.azure.com/", nil
	}
}

func azureRMBuildAuth(ctx context.Context, scheme string) types.Map {
	elems := map[string]string{"scheme": scheme}
	m, _ := types.MapValueFrom(ctx, types.StringType, elems)
	return m
}

// Data and authorization keys of the azurerm service endpoint type.
const (
	azureRMScopeSubscription    = "Subscription"
	azureRMScopeResourceGroup   = "ResourceGroup"
	azureRMScopeManagementGroup = "ManagementGroup"
	azureRMScopeMLWorkspace     = "AzureMLWorkspace"
)

func (r *ServiceEndpointAzureRMResource) expandToServiceEndpoint(plan *serviceEndpointAzureRMModel) (*serviceendpoint.ServiceEndpoint, error) {
	projectID, err := uuid.Parse(plan.ProjectID.ValueString())
	if err != nil {
		return nil, fmt.Errorf("project_id %q is not a UUID (it takes the project's ID, not its name; read it from data.betterado_project): %w",
			plan.ProjectID.ValueString(), err)
	}
	name := plan.ServiceEndpointName.ValueString()
	description := plan.Description.ValueString()
	scheme := EndpointAuthenticationScheme(plan.ServiceEndpointAuthenticationScheme.ValueString())
	environment := plan.Environment.ValueString()
	subID := plan.AzureRMSubscriptionID.ValueString()
	subName := plan.AzureRMSubscriptionName.ValueString()
	mgmtGrpID := plan.AzureRMManagementGroupID.ValueString()
	mgmtGrpName := plan.AzureRMManagementGroupName.ValueString()
	mlName := plan.AzureRMMLWorkspaceName.ValueString()
	mlLocation := plan.AzureRMMLWorkspaceLocation.ValueString()
	tenantID := plan.AzureRMSpnTenantID.ValueString()
	resourceGroup := plan.ResourceGroup.ValueString()
	serverURL := plan.ServerURL.ValueString()

	if scheme == PublishProfile {
		// A publish-profile connection is scoped by resource_id and labelled with the
		// subscription name; the service rejects the subscription id, management group and
		// workload scope fields.
		if subName == "" {
			return nil, fmt.Errorf("`azurerm_subscription_name` is required when `service_endpoint_authentication_scheme` is `PublishProfile`")
		}
		for attr, value := range map[string]string{
			"azurerm_subscription_id":     subID,
			"azurerm_management_group_id": mgmtGrpID, "azurerm_management_group_name": mgmtGrpName,
			"azurerm_ml_workspace_name": mlName, "azurerm_ml_workspace_location": mlLocation, "resource_group": resourceGroup,
		} {
			if value != "" {
				return nil, fmt.Errorf("`%s` cannot be set when `service_endpoint_authentication_scheme` is `PublishProfile`: the connection is scoped by `resource_id`", attr)
			}
		}
	} else {
		// Validate scope: at least one of subscription or managementGroup must be set.
		scopeMap := map[string][]string{
			"subscription":    {subID, subName},
			"managementGroup": {mgmtGrpID, mgmtGrpName},
		}
		if err := validateScopeLevel(scopeMap); err != nil {
			return nil, err
		}
		if err := validateMLWorkspaceScope(mlName, mlLocation, subID, resourceGroup, mgmtGrpID); err != nil {
			return nil, err
		}
	}

	endpointURL, err := azureRMEndpointURL(environment, serverURL)
	if err != nil {
		return nil, err
	}

	hasCredentials := len(plan.Credentials) > 0
	schemeHasCreationMode := scheme == ServicePrincipal || scheme == WorkloadIdentityFederation
	var creationMode EndpointCreationMode
	if schemeHasCreationMode {
		if hasCredentials {
			creationMode = Manual
		} else {
			creationMode = Automatic
		}
	}

	var scopeLevel string
	var scope string
	if subID != "" {
		scope = fmt.Sprintf("/subscriptions/%s", subID)
		scopeLevel = azureRMScopeSubscription
		if schemeHasCreationMode && resourceGroup != "" {
			scope += fmt.Sprintf("/resourcegroups/%s", resourceGroup)
			scopeLevel = azureRMScopeResourceGroup
		}
	}

	var authParams *map[string]string
	var data *map[string]string

	switch scheme {
	case ServicePrincipal:
		if creationMode == Automatic {
			authParams = &map[string]string{
				"authenticationType":  "spnKey",
				"serviceprincipalid":  "",
				"serviceprincipalkey": "",
				"tenantid":            tenantID,
			}
		} else {
			creds := plan.Credentials[0]
			params := map[string]string{
				"serviceprincipalid": creds.ServicePrincipalID.ValueString(),
				"tenantid":           tenantID,
			}
			if spnKey := creds.ServicePrincipalKey.ValueString(); spnKey != "" {
				params["authenticationType"] = "spnKey"
				params["serviceprincipalkey"] = spnKey
			}
			if spnCert := creds.ServicePrincipalCertificate.ValueString(); spnCert != "" {
				params["authenticationType"] = "spnCertificate"
				params["servicePrincipalCertificate"] = spnCert
			}
			authParams = &params
		}
		data = &map[string]string{
			"creationMode": string(creationMode),
			"environment":  environment,
		}

	case ManagedServiceIdentity:
		authParams = &map[string]string{"tenantid": tenantID}
		data = &map[string]string{"environment": environment}

	case PublishProfile:
		publishProfile := plan.PublishProfile.ValueString()
		if publishProfile == "" {
			return nil, fmt.Errorf("`publish_profile` is required when `service_endpoint_authentication_scheme` is `PublishProfile`")
		}
		authParams = &map[string]string{
			"publishProfile": publishProfile,
			"tenantid":       tenantID,
		}
		resourceID := plan.ResourceID.ValueString()
		if resourceID == "" {
			return nil, fmt.Errorf("`resource_id` is required when `service_endpoint_authentication_scheme` is `PublishProfile`")
		}
		data = &map[string]string{"environment": environment, "resourceId": resourceID, "subscriptionName": subName}

	case WorkloadIdentityFederation:
		if creationMode == Automatic {
			authParams = &map[string]string{
				"serviceprincipalid": "",
				"tenantid":           tenantID,
			}
		} else {
			creds := plan.Credentials[0]
			spID := creds.ServicePrincipalID.ValueString()
			if spID == "" {
				return nil, fmt.Errorf("serviceprincipalid is required for WorkloadIdentityFederation")
			}
			authParams = &map[string]string{
				"serviceprincipalid": spID,
				"tenantid":           tenantID,
			}
		}
		data = &map[string]string{
			"creationMode": string(creationMode),
			"environment":  environment,
		}

	default:
		return nil, fmt.Errorf("unsupported `service_endpoint_authentication_scheme` %q", scheme)
	}

	// Automatic creation (and publish-profile fetching) parameters, sent only when configured.
	if scheme == PublishProfile || creationMode == Automatic {
		setIfNotEmpty(*authParams, "role", plan.Role.ValueString())
		setIfNotEmpty(*authParams, "accessToken", plan.AccessToken.ValueString())
		setIfNotEmpty(*authParams, "accessTokenFetchingMethod", plan.AccessTokenFetchingMethod.ValueString())
	}
	if resourceID := plan.ResourceID.ValueString(); resourceID != "" {
		(*data)["resourceId"] = resourceID
	}
	if !plan.OBOAuthorization.IsNull() && !plan.OBOAuthorization.IsUnknown() {
		(*data)["oboAuthorization"] = strconv.FormatBool(plan.OBOAuthorization.ValueBool())
	}

	if scopeLevel == azureRMScopeSubscription || scopeLevel == azureRMScopeResourceGroup {
		(*data)["scopeLevel"] = azureRMScopeSubscription
		(*data)["subscriptionId"] = subID
		(*data)["subscriptionName"] = subName
	}
	if scopeLevel == azureRMScopeResourceGroup {
		(*authParams)["scope"] = scope
	}
	if mlName != "" {
		(*data)["scopeLevel"] = azureRMScopeMLWorkspace
		(*data)["resourceGroupName"] = resourceGroup
		(*data)["mlWorkspaceName"] = mlName
		(*data)["mlWorkspaceLocation"] = mlLocation
	}
	if mgmtGrpID != "" {
		(*data)["scopeLevel"] = azureRMScopeManagementGroup
		(*data)["managementGroupId"] = mgmtGrpID
		(*data)["managementGroupName"] = mgmtGrpName
	}

	return &serviceendpoint.ServiceEndpoint{
		Name:        converter.String(name),
		Owner:       converter.String("library"),
		Description: converter.String(description),
		Type:        converter.String("azurerm"),
		Url:         converter.String(endpointURL),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Parameters: authParams,
			Scheme:     converter.String(string(scheme)),
		},
		Data: data,
		ServiceEndpointProjectReferences: &[]serviceendpoint.ServiceEndpointProjectReference{
			{
				ProjectReference: &serviceendpoint.ProjectReference{Id: &projectID},
				Name:             converter.String(name),
				Description:      converter.String(description),
			},
		},
	}, nil
}

func setIfNotEmpty(m map[string]string, key, value string) {
	if value != "" {
		m[key] = value
	}
}

// validateMLWorkspaceScope checks the Azure Machine Learning workspace scope: name and location
// travel together, and the scope needs a subscription and a resource group and excludes a
// management group.
func validateMLWorkspaceScope(name, location, subscriptionID, resourceGroup, managementGroupID string) error {
	if name == "" && location == "" {
		return nil
	}
	if name == "" || location == "" {
		return fmt.Errorf("azurerm_ml_workspace_name and azurerm_ml_workspace_location must both be provided")
	}
	if subscriptionID == "" || resourceGroup == "" {
		return fmt.Errorf("an Azure Machine Learning workspace scope requires azurerm_subscription_id and resource_group")
	}
	if managementGroupID != "" {
		return fmt.Errorf("an Azure Machine Learning workspace scope cannot be combined with azurerm_management_group_id")
	}
	return nil
}

// validateScopeLevel checks that at least one scope (subscription or managementGroup) is set,
// and that managementGroup values are either both set or both unset.
func validateScopeLevel(scopeMap map[string][]string) error {
	subValues := scopeMap["subscription"]
	mgmtValues := scopeMap["managementGroup"]

	subEmpty := strings.TrimSpace(strings.Join(subValues, "")) == ""
	mgmtEmpty := strings.TrimSpace(strings.Join(mgmtValues, "")) == ""

	if subEmpty && mgmtEmpty {
		return fmt.Errorf("one of either subscription scoped (azurerm_subscription_id, azurerm_subscription_name) or managementGroup scoped (azurerm_management_group_id, azurerm_management_group_name) details must be provided")
	}

	// Validate managementGroup: both ID and Name must be provided together.
	var mgmtEmptyCount int
	for _, ele := range mgmtValues {
		if ele == "" {
			mgmtEmptyCount++
		}
	}
	if mgmtEmptyCount == 1 {
		return fmt.Errorf("azurerm_management_group_id and azurerm_management_group_name must both be provided")
	}

	return nil
}
