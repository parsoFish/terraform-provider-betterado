//go:build (all || data_serviceendpoint_azurecr) && !exclude_data_serviceendpoint_azurecr

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccServiceEndpointAzureCR_dataSource reads a manually created connection
// by ID and by name and compares every attribute with the resource. It needs no
// Azure subscription and no real principal: a manual WorkloadIdentityFederation
// connection carries no secret, so the service accepts a throwaway principal id.
// (A ServicePrincipal connection with a key is validated by the service when it
// is created, so that scheme is read back by the manualServicePrincipal test,
// which needs a real principal.)
func TestAccServiceEndpointAzureCR_dataSource(t *testing.T) {
	f := newAzureCRFixture()
	name := testutils.GenerateResourceName()

	node := "betterado_serviceendpoint_azurecr.test"
	dsByID := "data.betterado_serviceendpoint_azurecr.by_id"
	dsByName := "data.betterado_serviceendpoint_azurecr.by_name"

	credentials := f.federationCredentials()

	// The lookup by name is eventually consistent: the data sources are added in a step after the create.
	created := f.hcl(azureCRManualConfig{
		name: name, description: "data source description", resourceGroup: "rg-data", subscriptionName: "data-sub",
		scheme: "WorkloadIdentityFederation", credentials: credentials,
	})
	config := f.hcl(azureCRManualConfig{
		name: name, description: "data source description", resourceGroup: "rg-data", subscriptionName: "data-sub",
		scheme: "WorkloadIdentityFederation", credentials: credentials, extra: azureCRDataSources(),
	})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually("betterado_serviceendpoint_azurecr"),
		Steps: []resource.TestStep{
			{
				Config: created,
			},
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(dsByID, "description", "data source description"),
					resource.TestCheckResourceAttr(dsByID, "azurecr_spn_tenantid", f.tenantID),
					resource.TestCheckResourceAttr(dsByID, "azurecr_subscription_id", f.subscriptionID),
					resource.TestCheckResourceAttr(dsByID, "azurecr_subscription_name", "data-sub"),
					resource.TestCheckResourceAttr(dsByID, "resource_group", "rg-data"),
					resource.TestCheckResourceAttr(dsByID, "azurecr_name", f.registryName),
					resource.TestCheckResourceAttr(dsByID, "service_principal_id", f.principalID),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_authentication_scheme", "WorkloadIdentityFederation"),
					resource.TestCheckResourceAttrPair(dsByID, "workload_identity_federation_issuer", node, "workload_identity_federation_issuer"),
					resource.TestCheckResourceAttrPair(dsByID, "workload_identity_federation_subject", node, "workload_identity_federation_subject"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "description", "data source description"),
					resource.TestCheckResourceAttr(dsByName, "azurecr_name", f.registryName),
				),
			},
		},
	})
}
