//go:build (all || resource_serviceendpoint_generic_git) && !exclude_resource_serviceendpoint_generic_git

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	svcEpGenericGitType          = "betterado_serviceendpoint_generic_git"
	svcEpGenericGitEvidenceLabel = "acceptance-resource-generic-git"
	svcEpGenericGitRepoURL       = "https://dev.azure.com/org/project/_git/repository"
)

// svcEpGenericGitRequiresImportError matches the service's duplicate-name
// rejection as the framework resource reports it.
func svcEpGenericGitRequiresImportError(name string) *regexp.Regexp {
	return regexp.MustCompile(fmt.Sprintf("Service connection with name %s already exists", regexp.QuoteMeta(name)))
}

// TestAccServiceEndpointGenericGit_basic applies a minimal endpoint in the
// shared fixture project, reads it back, and re-plans for idempotency.
func TestAccServiceEndpointGenericGit_basic(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpGenericGitType + ".test"
	config := hclSvcEndpointGenericGitResourceBasic(serviceEndpointName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpGenericGitType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "repository_url", svcEpGenericGitRepoURL),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "enable_pipelines_access", "true"),
					captureSvcEpEvidence(svcEpGenericGitEvidenceLabel, tfSvcEpNode),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccServiceEndpointGenericGit_complete(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpGenericGitType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpGenericGitType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointGenericGitResourceComplete(serviceEndpointName, description, "username", "password", true),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "repository_url", svcEpGenericGitRepoURL),
					resource.TestCheckResourceAttr(tfSvcEpNode, "username", "username"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "password", "password"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
					resource.TestCheckResourceAttr(tfSvcEpNode, "enable_pipelines_access", "true"),
				),
			},
		},
	})
}

func TestAccServiceEndpointGenericGit_update(t *testing.T) {
	serviceEndpointNameFirst := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpGenericGitType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpGenericGitType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointGenericGitResourceBasic(serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameFirst),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
					resource.TestCheckResourceAttr(tfSvcEpNode, "repository_url", svcEpGenericGitRepoURL),
					resource.TestCheckResourceAttr(tfSvcEpNode, "enable_pipelines_access", "true"),
				),
			},
			{
				Config: hclSvcEndpointGenericGitResourceComplete(serviceEndpointNameSecond, description, "username", "password", false),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameSecond),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "repository_url", svcEpGenericGitRepoURL),
					resource.TestCheckResourceAttr(tfSvcEpNode, "username", "username"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "password", "password"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
					resource.TestCheckResourceAttr(tfSvcEpNode, "enable_pipelines_access", "false"),
				),
			},
		},
	})
}

func TestAccServiceEndpointGenericGit_RequiresImportErrorStep(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpGenericGitType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpGenericGitType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointGenericGitResourceBasic(serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				Config:      hclSvcEndpointGenericGitResourceRequiresImport(serviceEndpointName),
				ExpectError: svcEpGenericGitRequiresImportError(serviceEndpointName),
			},
		},
	})
}

// TestAccServiceEndpointGenericGit_importAndDataSource covers import and the
// betterado_serviceendpoint_generic_git data source: apply with non-default
// values, idempotency, an update, the data source by ID and by name, then
// import by project ID and by project name (the password is write-only, so it
// is ignored when comparing the imported state).
func TestAccServiceEndpointGenericGit_importAndDataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"
	node := svcEpGenericGitType + ".test"
	dsByID := "data." + svcEpGenericGitType + ".by_id"
	dsByName := "data." + svcEpGenericGitType + ".by_name"

	first := hclSvcEndpointGenericGitResourceComplete(name, "first description", "first-user", "first-password", false)
	updated := hclSvcEndpointGenericGitResourceComplete(updatedName, "second description", "second-user", "second-password", true) +
		hclSvcEndpointGenericGitDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpGenericGitType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "repository_url", svcEpGenericGitRepoURL),
					resource.TestCheckResourceAttr(node, "username", "first-user"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "enable_pipelines_access", "false"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "UsernamePassword"),
					captureSvcEpEvidence(svcEpGenericGitEvidenceLabel, node),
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
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "username", "second-user"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttr(node, "enable_pipelines_access", "true"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "repository_url", svcEpGenericGitRepoURL),
					resource.TestCheckResourceAttr(dsByID, "username", "second-user"),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "enable_pipelines_access", "true"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "repository_url", svcEpGenericGitRepoURL),
					resource.TestCheckResourceAttr(dsByName, "username", "second-user"),
				),
			},
			{
				Config:             updated,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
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

// hclSvcEndpointGenericGitProject looks the shared fixture project up by name.
func hclSvcEndpointGenericGitProject() string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %q
}
`, SharedFixtureProjectName)
}

func hclSvcEndpointGenericGitResourceBasic(serviceEndpointName string) string {
	return hclSvcEndpointGenericGitProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_generic_git" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %q
  repository_url        = %q
}
`, serviceEndpointName, svcEpGenericGitRepoURL)
}

func hclSvcEndpointGenericGitResourceComplete(serviceEndpointName, description, username, password string, pipelinesAccess bool) string {
	return hclSvcEndpointGenericGitProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_generic_git" "test" {
  project_id              = data.betterado_project.test.id
  service_endpoint_name   = %q
  description             = %q
  repository_url          = %q
  username                = %q
  password                = %q
  enable_pipelines_access = %t
}
`, serviceEndpointName, description, svcEpGenericGitRepoURL, username, password, pipelinesAccess)
}

func hclSvcEndpointGenericGitResourceRequiresImport(serviceEndpointName string) string {
	return hclSvcEndpointGenericGitResourceBasic(serviceEndpointName) + `
resource "betterado_serviceendpoint_generic_git" "import" {
  project_id            = betterado_serviceendpoint_generic_git.test.project_id
  service_endpoint_name = betterado_serviceendpoint_generic_git.test.service_endpoint_name
  description           = betterado_serviceendpoint_generic_git.test.description
  repository_url        = betterado_serviceendpoint_generic_git.test.repository_url
  username              = betterado_serviceendpoint_generic_git.test.username
  password              = "password"
}
`
}

// hclSvcEndpointGenericGitDataSources returns data sources reading the "test"
// endpoint by ID and by name.
func hclSvcEndpointGenericGitDataSources() string {
	return `
data "betterado_serviceendpoint_generic_git" "by_id" {
  project_id          = betterado_serviceendpoint_generic_git.test.project_id
  service_endpoint_id = betterado_serviceendpoint_generic_git.test.id
}

data "betterado_serviceendpoint_generic_git" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_generic_git.test.service_endpoint_name
}
`
}
