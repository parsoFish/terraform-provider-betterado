//go:build (all || resource_serviceendpoint_argocd) && !exclude_resource_serviceendpoint_argocd

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccServiceEndpointArgoCD_basic(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpArgoCDExtensionEnv, "argocd")
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_argocd"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointArgoCDResourceBasic(serviceEndpointName, t.Name()),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "url"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
				),
			},
		},
	})
}

func TestAccServiceEndpointArgoCD_usernamePassword(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpArgoCDExtensionEnv, "argocd")
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_argocd"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointArgoCDResourceUsernamePassword(serviceEndpointName, t.Name()),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "authentication_basic.#", "1"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
				),
			},
		},
	})
}

func TestAccServiceEndpointArgoCD_token(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpArgoCDExtensionEnv, "argocd")
	serviceEndpointName := testutils.GenerateResourceName()
	description := t.Name()

	resourceType := "betterado_serviceendpoint_argocd"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointArgoCDResourceToken(serviceEndpointName, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "authentication_token.#", "1"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "url", "https://url.com/1"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
				),
			},
		},
	})
}

func TestAccServiceEndpointArgoCD_update(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpArgoCDExtensionEnv, "argocd")
	serviceEndpointNameFirst := testutils.GenerateResourceName()

	description := t.Name()
	serviceEndpointNameSecond := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_argocd"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointArgoCDResourceBasic(serviceEndpointNameFirst, t.Name()),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameFirst), resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
				),
			},
			{
				Config: hclSvcEndpointArgoCDResourceUpdate(serviceEndpointNameSecond, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameSecond),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "authentication_token.#", "1"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "url", "https://url.com/2"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
				),
			},
		},
	})
}

func TestAccServiceEndpointArgoCD_update_usernamepassword(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpArgoCDExtensionEnv, "argocd")
	serviceEndpointNameFirst := testutils.GenerateResourceName()

	description := t.Name()
	serviceEndpointNameSecond := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_argocd"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointArgoCDResourceUsernamePassword(serviceEndpointNameFirst, t.Name()),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameFirst), resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
				),
			},
			{
				Config: hclSvcEndpointArgoCDResourceUpdateUsernamePassword(serviceEndpointNameSecond, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameSecond),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "authentication_basic.#", "1"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "url", "https://url.com/2"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
				),
			},
		},
	})
}

func TestAccServiceEndpointArgoCD_requiresImportErrorStep(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpArgoCDExtensionEnv, "argocd")
	serviceEndpointName := testutils.GenerateResourceName()
	resourceType := "betterado_serviceendpoint_argocd"
	tfSvcEpNode := resourceType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointArgoCDResourceBasic(serviceEndpointName, t.Name()),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				Config:      hclSvcEndpointArgoCDResourceRequiresImport(serviceEndpointName, t.Name()),
				ExpectError: svcEpArgoCDDuplicateNameError(serviceEndpointName),
			},
		},
	})
}

func TestAccServiceEndpointArgoCD_requiresImportErrorStepUsernamePassword(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpArgoCDExtensionEnv, "argocd")
	serviceEndpointName := testutils.GenerateResourceName()
	resourceType := "betterado_serviceendpoint_argocd"
	tfSvcEpNode := resourceType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointArgoCDResourceUsernamePassword(serviceEndpointName, t.Name()),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				Config:      hclSvcEndpointArgoCDResourceRequiresImport(serviceEndpointName, t.Name()),
				ExpectError: svcEpArgoCDDuplicateNameError(serviceEndpointName),
			},
		},
	})
}

func hclSvcEndpointArgoCDResourceBasic(serviceEndpointName string, description string) string {
	serviceEndpointResource := fmt.Sprintf(`
resource "betterado_serviceendpoint_argocd" "test" {
  project_id            = data.betterado_project.project.id
  service_endpoint_name = "%s"
  authentication_token = [{
    token = "redacted"
  }]
  url         = "http://url.com/1"
  description = "%s"
}`, serviceEndpointName, description)

	return fmt.Sprintf("%s\n%s", hclSvcEndpointArgoCDProject(), serviceEndpointResource)
}

func hclSvcEndpointArgoCDResourceUsernamePassword(serviceEndpointName string, description string) string {
	serviceEndpointResource := fmt.Sprintf(`
resource "betterado_serviceendpoint_argocd" "test" {
  project_id            = data.betterado_project.project.id
  service_endpoint_name = "%s"
  authentication_basic = [{
    username = "u"
    password = "redacted"
  }]
  url         = "http://url.com/1"
  description = "%s"
}`, serviceEndpointName, description)

	return fmt.Sprintf("%s\n%s", hclSvcEndpointArgoCDProject(), serviceEndpointResource)
}

func hclSvcEndpointArgoCDResourceToken(serviceEndpointName string, description string) string {
	serviceEndpointResource := fmt.Sprintf(`
resource "betterado_serviceendpoint_argocd" "test" {
  project_id            = data.betterado_project.project.id
  service_endpoint_name = "%s"
  description           = "%s"
  authentication_token = [{
    token = "redacted"
  }]
  url = "https://url.com/1"
}`, serviceEndpointName, description)

	return fmt.Sprintf("%s\n%s", hclSvcEndpointArgoCDProject(), serviceEndpointResource)
}

func hclSvcEndpointArgoCDResourceUpdate(serviceEndpointName string, description string) string {
	serviceEndpointResource := fmt.Sprintf(`
resource "betterado_serviceendpoint_argocd" "test" {
  project_id            = data.betterado_project.project.id
  service_endpoint_name = "%s"
  description           = "%s"
  authentication_token = [{
    token = "redacted2"
  }]
  url = "https://url.com/2"
}`, serviceEndpointName, description)

	return fmt.Sprintf("%s\n%s", hclSvcEndpointArgoCDProject(), serviceEndpointResource)
}

func hclSvcEndpointArgoCDResourceUpdateUsernamePassword(serviceEndpointName string, description string) string {
	serviceEndpointResource := fmt.Sprintf(`
resource "betterado_serviceendpoint_argocd" "test" {
  project_id            = data.betterado_project.project.id
  service_endpoint_name = "%s"
  description           = "%s"
  authentication_basic = [{
    username = "u2"
    password = "redacted2"
  }]
  url = "https://url.com/2"
}`, serviceEndpointName, description)

	return fmt.Sprintf("%s\n%s", hclSvcEndpointArgoCDProject(), serviceEndpointResource)
}

func hclSvcEndpointArgoCDResourceRequiresImport(serviceEndpointName string, description string) string {
	template := hclSvcEndpointArgoCDResourceBasic(serviceEndpointName, description)
	return fmt.Sprintf(`
%s
resource "betterado_serviceendpoint_argocd" "import" {
  project_id            = betterado_serviceendpoint_argocd.test.project_id
  service_endpoint_name = betterado_serviceendpoint_argocd.test.service_endpoint_name
  description           = betterado_serviceendpoint_argocd.test.description
  url                   = betterado_serviceendpoint_argocd.test.url
  authentication_token = [{
    token = "redacted"
  }]
}
`, template)
}

// svcEpArgoCDExtensionEnv names the variable an operator sets when a
// marketplace extension contributing the "argocd" service endpoint type is
// installed in the organisation under test.
const svcEpArgoCDExtensionEnv = "AZDO_TEST_ARGOCD_EXTENSION"

// hclSvcEndpointArgoCDProject returns the HCL that looks up the shared fixture
// project the ArgoCD endpoints are created in.
func hclSvcEndpointArgoCDProject() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}`, SharedFixtureProjectName)
}

// TestAccServiceEndpointArgoCD_importAndDataSource covers import and the
// betterado_serviceendpoint_argocd data source in the shared fixture project:
// apply with a non-default URL, idempotency, update, the data source by ID and
// by name, then import by project ID and by project name (the token is
// write-only).
func TestAccServiceEndpointArgoCD_importAndDataSource(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpArgoCDExtensionEnv, "argocd")

	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_argocd"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointArgoCDShared(name, "first")
	updated := hclSvcEndpointArgoCDShared(updatedName, "second") + hclSvcEndpointArgoCDDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(node, name),
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "url", "https://first.argocd.example.com"),
					captureSvcEpEvidence("acceptance-resource-argocd", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttr(node, "url", "https://second.argocd.example.com"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "url", "https://second.argocd.example.com"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "Token"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "url", "https://second.argocd.example.com"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"authentication_token", "authentication_basic"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"authentication_token", "authentication_basic"},
			},
		},
	})
}

// hclSvcEndpointArgoCDShared returns HCL for an ArgoCD endpoint in the shared
// fixture project; prefix varies every value that can be updated.
func hclSvcEndpointArgoCDShared(serviceEndpointName, prefix string) string {
	return fmt.Sprintf(`
%[3]s

resource "betterado_serviceendpoint_argocd" "test" {
  project_id            = data.betterado_project.project.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  url                   = "https://%[2]s.argocd.example.com"
  authentication_token = [{
    token = "not-a-real-token"
  }]
}
`, serviceEndpointName, prefix, hclSvcEndpointArgoCDProject())
}

func hclSvcEndpointArgoCDDataSources() string {
	return `
data "betterado_serviceendpoint_argocd" "by_id" {
  project_id          = betterado_serviceendpoint_argocd.test.project_id
  service_endpoint_id = betterado_serviceendpoint_argocd.test.id
}

data "betterado_serviceendpoint_argocd" "by_name" {
  project_id            = data.betterado_project.project.name
  service_endpoint_name = betterado_serviceendpoint_argocd.test.service_endpoint_name
}
`
}

// svcEpArgoCDDuplicateNameError matches the service's refusal to create a second endpoint with
// the name of an existing one: an ArgoCD endpoint that is already managed must
// be imported, not created again.
func svcEpArgoCDDuplicateNameError(serviceEndpointName string) *regexp.Regexp {
	return regexp.MustCompile(fmt.Sprintf("Service connection with name %s already exists", regexp.QuoteMeta(serviceEndpointName)))
}
