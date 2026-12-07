//go:build (all || resource_serviceendpoint_azure_classic) && !exclude_resource_serviceendpoint_azure_classic

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	svcEpAzureClassicFirstSubscription  = "11111111-aaaa-bbbb-cccc-000000000001"
	svcEpAzureClassicSecondSubscription = "11111111-aaaa-bbbb-cccc-000000000002"
)

// TestAccServiceEndpointAzureClassic_usernamePassword covers the user name and
// password scheme and the data source in the shared fixture project: apply with
// the default environment, idempotency, update (rename, environment, which
// derives the URL, subscription, user name, password), the data source by ID
// and by name, then import by project ID and by project name (the password is
// write-only). The service does not validate classic credentials on create.
func TestAccServiceEndpointAzureClassic_usernamePassword(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_azure_classic"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointAzureClassicBasicShared(name, "first", svcEpAzureClassicFirstSubscription, "")
	updated := hclSvcEndpointAzureClassicBasicShared(updatedName, "second", svcEpAzureClassicSecondSubscription, "AzureUSGovernment") +
		hclSvcEndpointAzureClassicDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "environment", "AzureCloud"),
					resource.TestCheckResourceAttr(node, "url", "https://management.core.windows.net/"),
					resource.TestCheckResourceAttr(node, "subscription_id", svcEpAzureClassicFirstSubscription),
					resource.TestCheckResourceAttr(node, "subscription_name", "first-subscription"),
					resource.TestCheckResourceAttr(node, "username", "first-user@example.com"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "UsernamePassword"),
					captureSvcEpEvidence("acceptance-resource-serviceendpoint-azure-classic", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttr(node, "environment", "AzureUSGovernment"),
					resource.TestCheckResourceAttr(node, "url", "https://management.core.usgovcloudapi.net/"),
					resource.TestCheckResourceAttr(node, "subscription_id", svcEpAzureClassicSecondSubscription),
					resource.TestCheckResourceAttr(node, "subscription_name", "second-subscription"),
					resource.TestCheckResourceAttr(node, "username", "second-user@example.com"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "environment", "AzureUSGovernment"),
					resource.TestCheckResourceAttr(dsByID, "url", "https://management.core.usgovcloudapi.net/"),
					resource.TestCheckResourceAttr(dsByID, "subscription_id", svcEpAzureClassicSecondSubscription),
					resource.TestCheckResourceAttr(dsByID, "subscription_name", "second-subscription"),
					resource.TestCheckResourceAttr(dsByID, "username", "second-user@example.com"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "environment", "AzureUSGovernment"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"password"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"password"},
			},
		},
	})
}

// TestAccServiceEndpointAzureClassic_certificate covers the certificate scheme:
// apply, idempotency, update (the certificate and the environment), the data
// source, and import (the certificate is write-only). The certificate is a
// placeholder: the service does not validate classic credentials on create.
func TestAccServiceEndpointAzureClassic_certificate(t *testing.T) {
	name := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_azure_classic"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"

	first := hclSvcEndpointAzureClassicCertificateShared(name, "first", "AzureCloud")
	updated := hclSvcEndpointAzureClassicCertificateShared(name, "second", "AzureChinaCloud") + hclSvcEndpointAzureClassicDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "environment", "AzureCloud"),
					resource.TestCheckResourceAttr(node, "url", "https://management.core.windows.net/"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Certificate"),
					resource.TestCheckNoResourceAttr(node, "username"),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "environment", "AzureChinaCloud"),
					resource.TestCheckResourceAttr(node, "url", "https://management.core.chinacloudapi.cn/"),
					resource.TestCheckResourceAttr(node, "subscription_name", "second-subscription"),
					resource.TestCheckResourceAttr(dsByID, "environment", "AzureChinaCloud"),
					resource.TestCheckResourceAttr(dsByID, "username", ""),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "Certificate"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"certificate"},
			},
		},
	})
}

// hclSvcEndpointAzureClassicBasicShared returns HCL for a user name and
// password authenticated Azure Classic endpoint in the shared fixture project;
// an empty environment leaves the attribute unset.
func hclSvcEndpointAzureClassicBasicShared(serviceEndpointName, prefix, subscriptionID, environment string) string {
	if environment == "" {
		return hclSvcEp27SharedProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_azure_classic" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  subscription_id       = %[3]q
  subscription_name     = "%[2]s-subscription"
  username              = "%[2]s-user@example.com"
  password              = "%[2]s-not-a-real-password"
}
`, serviceEndpointName, prefix, subscriptionID)
	}
	return hclSvcEp27SharedProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_azure_classic" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  environment           = %[4]q
  subscription_id       = %[3]q
  subscription_name     = "%[2]s-subscription"
  username              = "%[2]s-user@example.com"
  password              = "%[2]s-not-a-real-password"
}
`, serviceEndpointName, prefix, subscriptionID, environment)
}

// hclSvcEndpointAzureClassicCertificateShared returns HCL for a certificate
// authenticated Azure Classic endpoint in the shared fixture project.
func hclSvcEndpointAzureClassicCertificateShared(serviceEndpointName, prefix, environment string) string {
	return hclSvcEp27SharedProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_azure_classic" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  environment           = %[3]q
  subscription_id       = %[4]q
  subscription_name     = "%[2]s-subscription"
  certificate           = "%[2]s-not-a-real-certificate"
}
`, serviceEndpointName, prefix, environment, svcEpAzureClassicFirstSubscription)
}

func hclSvcEndpointAzureClassicDataSources() string {
	return `
data "betterado_serviceendpoint_azure_classic" "by_id" {
  project_id          = betterado_serviceendpoint_azure_classic.test.project_id
  service_endpoint_id = betterado_serviceendpoint_azure_classic.test.id
}

data "betterado_serviceendpoint_azure_classic" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_azure_classic.test.service_endpoint_name
}
`
}
