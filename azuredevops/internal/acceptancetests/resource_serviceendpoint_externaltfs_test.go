//go:build (all || resource_serviceendpoint_externaltfs) && !exclude_resource_serviceendpoint_externaltfs

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	svcEpExternalTFSType          = "betterado_serviceendpoint_externaltfs"
	svcEpExternalTFSNode          = svcEpExternalTFSType + ".serviceendpoint"
	svcEpExternalTFSEvidenceLabel = "acceptance-resource-externaltfs"
	svcEpExternalTFSURL           = "https://dev.azure.com/myorganization"
)

// svcEpExternalTFSAlreadyExistsError matches the error the service returns for a
// second endpoint with the same name. The framework resources report it as the
// error detail, so the pattern does not depend on where the summary ends.
func svcEpExternalTFSAlreadyExistsError(name string) *regexp.Regexp {
	return regexp.MustCompile(fmt.Sprintf(`(?s)Error creating service endpoint.*Service connection with name %s already exists`, regexp.QuoteMeta(name)))
}

func TestAccServiceEndpointExternalTFS_PersonalTokenBasic(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	config := hclSvcEndpointExternalTFSResourceBasic(serviceEndpointName)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpExternalTFSType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(svcEpExternalTFSNode, "project_id"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "auth_personal.#", "1"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "auth_basic.#", "0"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "connection_url", svcEpExternalTFSURL),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "authorization.scheme", "Token"),
					testutils.CheckServiceEndpointExistsWithName(svcEpExternalTFSNode, serviceEndpointName),
					captureSvcEpEvidence(svcEpExternalTFSEvidenceLabel, svcEpExternalTFSNode),
				),
			},
			{
				// idempotency: re-plan must produce no diff
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccServiceEndpointExternalTFS_PersonalTokenUpdate(t *testing.T) {
	serviceEndpointNameFirst := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()
	description := "Managed by Terraform"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpExternalTFSType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointExternalTFSResourceBasic(serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(svcEpExternalTFSNode, "project_id"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "auth_personal.#", "1"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "service_endpoint_name", serviceEndpointNameFirst),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "connection_url", svcEpExternalTFSURL),
					testutils.CheckServiceEndpointExistsWithName(svcEpExternalTFSNode, serviceEndpointNameFirst),
				),
			},
			{
				Config: hclSvcEndpointExternalTFSResourceUpdate(serviceEndpointNameSecond, description),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(svcEpExternalTFSNode, "project_id"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "auth_personal.#", "1"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "description", description),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "connection_url", svcEpExternalTFSURL),
					testutils.CheckServiceEndpointExistsWithName(svcEpExternalTFSNode, serviceEndpointNameSecond),
				),
			},
		},
	})
}

func TestAccServiceEndpointExternalTFS_CreateAndUpdate(t *testing.T) {
	serviceEndpointNameFirst := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpExternalTFSType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointExternalTFSResourceBasic(serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(svcEpExternalTFSNode, "project_id"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "auth_personal.#", "1"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "service_endpoint_name", serviceEndpointNameFirst),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "connection_url", svcEpExternalTFSURL),
					testutils.CheckServiceEndpointExistsWithName(svcEpExternalTFSNode, serviceEndpointNameFirst),
				),
			},
			{
				Config: hclSvcEndpointExternalTFSResourceBasic(serviceEndpointNameSecond),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(svcEpExternalTFSNode, "project_id"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "auth_personal.#", "1"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "connection_url", svcEpExternalTFSURL),
					testutils.CheckServiceEndpointExistsWithName(svcEpExternalTFSNode, serviceEndpointNameSecond),
				),
			},
			{
				// the token is write-only: the API never returns it
				ResourceName:            svcEpExternalTFSNode,
				ImportStateIdFunc:       svcEpImportID(svcEpExternalTFSNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"auth_personal"},
			},
		},
	})
}

func TestAccServiceEndpointExternalTFS_RequiresImportErrorStep(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpExternalTFSType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointExternalTFSResourceBasic(serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(svcEpExternalTFSNode, serviceEndpointName),
				),
			},
			{
				Config:      hclSvcEndpointExternalTFSResourceRequiresImport(serviceEndpointName),
				ExpectError: svcEpExternalTFSAlreadyExistsError(serviceEndpointName),
			},
		},
	})
}

// TestAccServiceEndpointExternalTFS_basicAuth covers the UsernamePassword
// scheme: apply with non-default values, idempotency, an update of every
// writable field, then import by project ID and by project name (the password
// is write-only, so it is ignored when comparing the imported state).
func TestAccServiceEndpointExternalTFS_basicAuth(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	first := hclSvcEndpointExternalTFSBasicAuth(name, "https://first.example.com/tfs", "first-user", "first-password", "first description")
	updated := hclSvcEndpointExternalTFSBasicAuth(updatedName, "https://second.example.com/tfs", "second-user", "second-password", "second description")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpExternalTFSType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "connection_url", "https://first.example.com/tfs"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "description", "first description"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "auth_basic.#", "1"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "auth_basic.0.username", "first-user"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "auth_personal.#", "0"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "authorization.scheme", "UsernamePassword"),
					testutils.CheckServiceEndpointExistsWithName(svcEpExternalTFSNode, name),
					captureSvcEpEvidence(svcEpExternalTFSEvidenceLabel, svcEpExternalTFSNode),
				),
			},
			{
				Config:             first,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "connection_url", "https://second.example.com/tfs"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "description", "second description"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "auth_basic.0.username", "second-user"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "authorization.scheme", "UsernamePassword"),
					testutils.CheckServiceEndpointExistsWithName(svcEpExternalTFSNode, updatedName),
				),
			},
			{
				Config:             updated,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            svcEpExternalTFSNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(svcEpExternalTFSNode),
				ImportStateVerifyIgnore: []string{"auth_basic.0.password"},
			},
			{
				ResourceName:            svcEpExternalTFSNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(svcEpExternalTFSNode),
				ImportStateVerifyIgnore: []string{"auth_basic.0.password"},
			},
		},
	})
}

// TestAccServiceEndpointExternalTFS_switchAuthScheme moves one endpoint from
// the personal access token to username and password and back: the scheme the
// service reports follows the block that is configured.
func TestAccServiceEndpointExternalTFS_switchAuthScheme(t *testing.T) {
	name := testutils.GenerateResourceName()
	token := hclSvcEndpointExternalTFSResourceBasic(name)
	basic := hclSvcEndpointExternalTFSBasicAuth(name, svcEpExternalTFSURL, "switch-user", "switch-password", "Managed by Terraform")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpExternalTFSType),
		Steps: []resource.TestStep{
			{
				Config: token,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "authorization.scheme", "Token"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "auth_personal.#", "1"),
				),
			},
			{
				Config: basic,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "auth_basic.0.username", "switch-user"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "auth_personal.#", "0"),
				),
			},
			{
				Config:             basic,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: token,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "authorization.scheme", "Token"),
					resource.TestCheckResourceAttr(svcEpExternalTFSNode, "auth_basic.#", "0"),
				),
			},
		},
	})
}

// TestAccServiceEndpointExternalTFS_authBlockValidation checks that exactly one
// authentication block is required.
func TestAccServiceEndpointExternalTFS_authBlockValidation(t *testing.T) {
	name := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclSvcEndpointExternalTFSNoAuth(name),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Exactly one of the auth_personal and auth_basic blocks`),
			},
			{
				Config:      hclSvcEndpointExternalTFSBothAuth(name),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Exactly one of the auth_personal and auth_basic blocks`),
			},
		},
	})
}

// hclSvcEndpointExternalTFSProject looks up the shared fixture project, so no
// project is created per test.
func hclSvcEndpointExternalTFSProject() string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %q
}
`, SharedFixtureProjectName)
}

func hclSvcEndpointExternalTFSResourceBasic(serviceEndpointName string) string {
	return hclSvcEndpointExternalTFSProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_externaltfs" "serviceendpoint" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  connection_url        = %[2]q
  auth_personal {
    personal_access_token = "test_token_basic"
  }
}
`, serviceEndpointName, svcEpExternalTFSURL)
}

func hclSvcEndpointExternalTFSResourceUpdate(serviceEndpointName string, description string) string {
	return hclSvcEndpointExternalTFSProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_externaltfs" "serviceendpoint" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  connection_url        = %[3]q
  auth_personal {
    personal_access_token = "test_token_update"
  }
  description = %[2]q
}
`, serviceEndpointName, description, svcEpExternalTFSURL)
}

func hclSvcEndpointExternalTFSBasicAuth(serviceEndpointName, connectionURL, username, password, description string) string {
	return hclSvcEndpointExternalTFSProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_externaltfs" "serviceendpoint" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  connection_url        = %[2]q
  description           = %[5]q
  auth_basic {
    username = %[3]q
    password = %[4]q
  }
}
`, serviceEndpointName, connectionURL, username, password, description)
}

func hclSvcEndpointExternalTFSNoAuth(serviceEndpointName string) string {
	return hclSvcEndpointExternalTFSProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_externaltfs" "serviceendpoint" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  connection_url        = %[2]q
}
`, serviceEndpointName, svcEpExternalTFSURL)
}

func hclSvcEndpointExternalTFSBothAuth(serviceEndpointName string) string {
	return hclSvcEndpointExternalTFSProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_externaltfs" "serviceendpoint" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  connection_url        = %[2]q
  auth_personal {
    personal_access_token = "a-token"
  }
  auth_basic {
    username = "a-user"
    password = "a-password"
  }
}
`, serviceEndpointName, svcEpExternalTFSURL)
}

func hclSvcEndpointExternalTFSResourceRequiresImport(serviceEndpointName string) string {
	template := hclSvcEndpointExternalTFSResourceBasic(serviceEndpointName)
	return fmt.Sprintf(`
%s
resource "betterado_serviceendpoint_externaltfs" "import" {
  project_id            = betterado_serviceendpoint_externaltfs.serviceendpoint.project_id
  service_endpoint_name = betterado_serviceendpoint_externaltfs.serviceendpoint.service_endpoint_name
  connection_url        = betterado_serviceendpoint_externaltfs.serviceendpoint.connection_url
  auth_personal {
    personal_access_token = "test_token_basic"
  }
}
`, template)
}
