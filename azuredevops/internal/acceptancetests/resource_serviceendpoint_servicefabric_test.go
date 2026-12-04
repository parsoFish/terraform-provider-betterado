//go:build (all || resource_serviceendpoint_servicefabric) && !exclude_resource_serviceendpoint_servicefabric

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	svcEpServiceFabricType          = "betterado_serviceendpoint_servicefabric"
	svcEpServiceFabricEvidenceLabel = "acceptance-resource-serviceendpoint-servicefabric"
)

// svcEpServiceFabricNode is the address of the endpoint every config below declares.
const svcEpServiceFabricNode = svcEpServiceFabricType + ".test"

// hclSvcEpServiceFabric returns HCL for a Service Fabric endpoint in the shared fixture project.
// authBlock is the complete authentication block.
func hclSvcEpServiceFabric(name, description, clusterEndpoint, authBlock string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[5]q
}

resource "betterado_serviceendpoint_servicefabric" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = %[2]q
  cluster_endpoint      = %[3]q
%[4]s
}
`, name, description, clusterEndpoint, authBlock, SharedFixtureProjectName)
}

func hclSvcEpServiceFabricCertificate(lookup, thumbprint, commonName string) string {
	nameAttr := fmt.Sprintf("server_certificate_thumbprint = %q", thumbprint)
	if lookup == "CommonName" {
		nameAttr = fmt.Sprintf("server_certificate_common_name = %q", commonName)
	}
	return fmt.Sprintf(`
  certificate {
    server_certificate_lookup   = %[1]q
    %[2]s
    client_certificate          = "dGVzdA=="
    client_certificate_password = "not-a-real-password"
  }`, lookup, nameAttr)
}

func hclSvcEpServiceFabricAAD(lookup, thumbprint, commonName, username string) string {
	nameAttr := fmt.Sprintf("server_certificate_thumbprint = %q", thumbprint)
	if lookup == "CommonName" {
		nameAttr = fmt.Sprintf("server_certificate_common_name = %q", commonName)
	}
	return fmt.Sprintf(`
  azure_active_directory {
    server_certificate_lookup = %[1]q
    %[2]s
    username                  = %[3]q
    password                  = "not-a-real-password"
  }`, lookup, nameAttr, username)
}

func hclSvcEpServiceFabricNone(unsecured bool, spn string) string {
	return fmt.Sprintf(`
  none {
    unsecured   = %[1]t
    cluster_spn = %[2]q
  }`, unsecured, spn)
}

// svcEpServiceFabricImportSteps imports the endpoint by project ID and by project name. Secrets are
// write-only, so the ones the configuration carries are ignored when comparing the imported state.
func svcEpServiceFabricImportSteps(ignore ...string) []resource.TestStep {
	return []resource.TestStep{
		{
			ResourceName:            svcEpServiceFabricNode,
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateIdFunc:       svcEpImportID(svcEpServiceFabricNode),
			ImportStateVerifyIgnore: ignore,
		},
		{
			ResourceName:            svcEpServiceFabricNode,
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateIdFunc:       svcEpImportIDByProjectName(svcEpServiceFabricNode),
			ImportStateVerifyIgnore: ignore,
		},
	}
}

// TestAccServiceEndpointServiceFabric_CertificateCreateAndUpdate applies a certificate-authenticated
// endpoint with non-default values, re-plans it, updates every non-secret value, then imports it.
func TestAccServiceEndpointServiceFabric_CertificateCreateAndUpdate(t *testing.T) {
	nameFirst := testutils.GenerateResourceName()
	nameSecond := testutils.GenerateResourceName()

	first := hclSvcEpServiceFabric(nameFirst, "first description", "tcp://first.example.com:19000",
		hclSvcEpServiceFabricCertificate("Thumbprint", "0123456789ABCDEF", ""))
	second := hclSvcEpServiceFabric(nameSecond, "second description", "tcp://second.example.com:19000",
		hclSvcEpServiceFabricCertificate("CommonName", "", "cluster.example.com"))

	steps := []resource.TestStep{
		{
			Config: first,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttrSet(svcEpServiceFabricNode, "project_id"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "service_endpoint_name", nameFirst),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "description", "first description"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "cluster_endpoint", "tcp://first.example.com:19000"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "authorization.scheme", "Certificate"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "certificate.0.server_certificate_lookup", "Thumbprint"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "certificate.0.server_certificate_thumbprint", "0123456789ABCDEF"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "certificate.0.client_certificate", "dGVzdA=="),
				testutils.CheckServiceEndpointExistsWithName(svcEpServiceFabricNode, nameFirst),
				captureSvcEpEvidence(svcEpServiceFabricEvidenceLabel, svcEpServiceFabricNode),
			),
		},
		{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
		{
			Config: second,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "service_endpoint_name", nameSecond),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "description", "second description"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "cluster_endpoint", "tcp://second.example.com:19000"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "certificate.0.server_certificate_lookup", "CommonName"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "certificate.0.server_certificate_common_name", "cluster.example.com"),
				resource.TestCheckNoResourceAttr(svcEpServiceFabricNode, "certificate.0.server_certificate_thumbprint"),
				testutils.CheckServiceEndpointExistsWithName(svcEpServiceFabricNode, nameSecond),
			),
		},
		{Config: second, PlanOnly: true, ExpectNonEmptyPlan: false},
	}
	steps = append(steps, svcEpServiceFabricImportSteps("certificate.0.client_certificate", "certificate.0.client_certificate_password")...)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpServiceFabricType),
		Steps:                    steps,
	})
}

// TestAccServiceEndpointServiceFabric_UsernamePasswordCreateAndUpdate does the same for the Azure
// Active Directory (UsernamePassword) scheme.
func TestAccServiceEndpointServiceFabric_UsernamePasswordCreateAndUpdate(t *testing.T) {
	nameFirst := testutils.GenerateResourceName()
	nameSecond := testutils.GenerateResourceName()

	first := hclSvcEpServiceFabric(nameFirst, "first description", "tcp://first.example.com:19000",
		hclSvcEpServiceFabricAAD("Thumbprint", "0123456789ABCDEF", "", "first-user"))
	second := hclSvcEpServiceFabric(nameSecond, "second description", "tcp://second.example.com:19000",
		hclSvcEpServiceFabricAAD("CommonName", "", "cluster.example.com", "second-user"))

	steps := []resource.TestStep{
		{
			Config: first,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "service_endpoint_name", nameFirst),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "description", "first description"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "cluster_endpoint", "tcp://first.example.com:19000"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "authorization.scheme", "UsernamePassword"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "azure_active_directory.0.server_certificate_lookup", "Thumbprint"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "azure_active_directory.0.server_certificate_thumbprint", "0123456789ABCDEF"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "azure_active_directory.0.username", "first-user"),
				testutils.CheckServiceEndpointExistsWithName(svcEpServiceFabricNode, nameFirst),
			),
		},
		{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
		{
			Config: second,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "service_endpoint_name", nameSecond),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "description", "second description"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "azure_active_directory.0.server_certificate_lookup", "CommonName"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "azure_active_directory.0.server_certificate_common_name", "cluster.example.com"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "azure_active_directory.0.username", "second-user"),
				testutils.CheckServiceEndpointExistsWithName(svcEpServiceFabricNode, nameSecond),
			),
		},
		{Config: second, PlanOnly: true, ExpectNonEmptyPlan: false},
	}
	steps = append(steps, svcEpServiceFabricImportSteps("azure_active_directory.0.password")...)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpServiceFabricType),
		Steps:                    steps,
	})
}

// TestAccServiceEndpointServiceFabric_NoneCreateAndUpdate does the same for the None scheme.
func TestAccServiceEndpointServiceFabric_NoneCreateAndUpdate(t *testing.T) {
	nameFirst := testutils.GenerateResourceName()
	nameSecond := testutils.GenerateResourceName()

	first := hclSvcEpServiceFabric(nameFirst, "first description", "tcp://first.example.com:19000",
		hclSvcEpServiceFabricNone(false, "spn/first"))
	second := hclSvcEpServiceFabric(nameSecond, "second description", "tcp://second.example.com:19000",
		hclSvcEpServiceFabricNone(true, "spn/second"))

	steps := []resource.TestStep{
		{
			Config: first,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "service_endpoint_name", nameFirst),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "description", "first description"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "authorization.scheme", "None"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "none.0.unsecured", "false"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "none.0.cluster_spn", "spn/first"),
				testutils.CheckServiceEndpointExistsWithName(svcEpServiceFabricNode, nameFirst),
			),
		},
		{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
		{
			Config: second,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "service_endpoint_name", nameSecond),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "description", "second description"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "none.0.unsecured", "true"),
				resource.TestCheckResourceAttr(svcEpServiceFabricNode, "none.0.cluster_spn", "spn/second"),
				testutils.CheckServiceEndpointExistsWithName(svcEpServiceFabricNode, nameSecond),
			),
		},
		{Config: second, PlanOnly: true, ExpectNonEmptyPlan: false},
	}
	steps = append(steps, svcEpServiceFabricImportSteps()...)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpServiceFabricType),
		Steps:                    steps,
	})
}
