//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/upgradetest"
	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
)

// serviceEndpointAzureRMUpgradeCase is the rehearsal's Azure Resource Manager connection: the
// state 2.0.2 wrote and the configuration that made it. None of the envelope attributes or of
// the attributes the typed resource gained since (delete_service_principal,
// azurerm_ml_workspace_*, scope_level, ...) existed. The service answers with what it holds for
// the connection (secrets are never returned).
func serviceEndpointAzureRMUpgradeCase(t *testing.T) upgradetest.Case {
	t.Helper()
	se := azdosdkmocks.NewMockServiceendpointClient(gomock.NewController(t))
	ep := azureRMCreatedEndpoint("upgraded-azurerm")
	ep.Authorization.Parameters = &map[string]string{"tenantid": "tenant-1", "serviceprincipalid": "spn-1", "authenticationType": "spnKey"}
	ep.IsShared = converter.Bool(false)
	ep.ReadersGroup = &webapi.IdentityRef{Id: converter.String("readers-1"), DisplayName: converter.String("Readers")}
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil).AnyTimes()

	config := map[string]any{
		"project_id":                             importTestProjectID.String(),
		"service_endpoint_name":                  "upgraded-azurerm",
		"azurerm_spn_tenantid":                   "tenant-1",
		"azurerm_subscription_id":                "sub-1",
		"azurerm_subscription_name":              "Sub One",
		"service_endpoint_authentication_scheme": "ServicePrincipal",
		"credentials": []any{map[string]any{
			"serviceprincipalid": "spn-1", "serviceprincipalkey": "made-up-key",
		}},
	}
	state := map[string]any{
		"id":                                     importTestEndpointID.String(),
		"project_id":                             importTestProjectID.String(),
		"service_endpoint_name":                  "upgraded-azurerm",
		"authorization":                          map[string]any{"scheme": "ServicePrincipal"},
		"azurerm_management_group_id":            "",
		"azurerm_management_group_name":          "",
		"azurerm_spn_tenantid":                   "tenant-1",
		"azurerm_subscription_id":                "sub-1",
		"azurerm_subscription_name":              "Sub One",
		"description":                            "Managed by Terraform",
		"environment":                            "AzureCloud",
		"resource_group":                         "",
		"server_url":                             "https://management.azure.com/",
		"service_endpoint_authentication_scheme": "ServicePrincipal",
		"service_principal_id":                   "spn-1",
		"workload_identity_federation_issuer":    "",
		"workload_identity_federation_subject":   "",
		"credentials": []any{map[string]any{
			"serviceprincipalid": "spn-1", "serviceprincipalkey": "made-up-key", "serviceprincipalcertificate": "",
		}},
		"features": []any{},
	}
	return upgradetest.Case{
		NewResource: func() resource.Resource {
			return WithEnvelopeResources("betterado", []func() resource.Resource{NewServiceEndpointAzureRMResource})[0]()
		},
		Client: &client.AggregatedClient{ServiceEndpointClient: se, Ctx: context.Background()},
		State:  state,
		Config: config,
	}
}

// The connection plans nothing after the upgrade: before, the new flags planned an update (a
// write to the service, which re-validates the stored credentials) and every computed
// attribute showed "known after apply".
func TestServiceEndpointAzureRMUpgrade_firstPlanIsEmpty(t *testing.T) {
	r := upgradetest.AssertEmptyPlan(t, serviceEndpointAzureRMUpgradeCase(t))
	deleteSP, set := r.RefreshedBool(t, "delete_service_principal")
	assert.True(t, set)
	assert.False(t, deleteSP)
	mlName, set := r.RefreshedString(t, "azurerm_ml_workspace_name")
	assert.True(t, set)
	assert.Equal(t, "", mlName)
}

// An update the person asks for does not blank what an update never changes: the readers group
// and the sharing flag keep their values instead of showing "known after apply".
func TestServiceEndpointAzureRMUpgrade_anUpdateKeepsWhatItNeverChanges(t *testing.T) {
	c := serviceEndpointAzureRMUpgradeCase(t)
	c.Config["description"] = "a new description"
	r := upgradetest.Run(t, c)
	assert.Contains(t, r.Diffs, "description")
	assert.Empty(t, r.RequiresReplace)
	for _, kept := range []string{"readers_group", "is_shared", "created_by", "creation_date", "delete_service_principal", "azurerm_ml_workspace_name"} {
		assert.NotContains(t, r.Diffs, kept, "%s must not show as unknown on an update:\n%s", kept, r)
	}
}

// An imported connection has no prior state. What the service holds is read as it is: no
// description is not "Managed by Terraform", and a missing environment is not AzureCloud, or a
// difference between the configuration and the service would be hidden. Only the flags of the
// provider (which the service cannot report) take the value a new connection has.
func TestServiceEndpointAzureRMUpgrade_importedConnectionGetsNoDefaultTheServiceDidNotReport(t *testing.T) {
	c := serviceEndpointAzureRMUpgradeCase(t)
	se := azdosdkmocks.NewMockServiceendpointClient(gomock.NewController(t))
	ep := azureRMCreatedEndpoint("upgraded-azurerm")
	ep.Description = nil
	delete(*ep.Data, "environment")
	ep.IsShared = converter.Bool(false)
	ep.ReadersGroup = &webapi.IdentityRef{Id: converter.String("readers-1"), DisplayName: converter.String("Readers")}
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(ep, nil).AnyTimes()
	c.Client = &client.AggregatedClient{ServiceEndpointClient: se, Ctx: context.Background()}
	c.State = map[string]any{"id": importTestEndpointID.String(), "project_id": importTestProjectID.String()}

	r := upgradetest.Run(t, c)
	assert.Empty(t, r.Errors)
	description, set := r.RefreshedString(t, "description")
	assert.False(t, set && description == "Managed by Terraform", "the service holds no description")
	environment, set := r.RefreshedString(t, "environment")
	assert.False(t, set && environment == "AzureCloud", "the service names no environment")
	_, set = r.RefreshedBool(t, "delete_service_principal")
	assert.True(t, set, "a flag only the provider holds takes the value a new connection has")
}
