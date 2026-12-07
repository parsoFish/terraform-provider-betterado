//go:build (all || resource_pipeline_authorization) && !exclude_resource_pipeline_authorization

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// pipelineAuthorizationSecureFileEnv names an existing secure file of the shared fixture project.
// The provider has no secure file resource and a secure file cannot be uploaded outside Terraform
// by a test, so the securefile scenario runs only when the operator supplies one.
const pipelineAuthorizationSecureFileEnv = "AZDO_TEST_SECURE_FILE_ID"

// TestAccPipelineAuthorization_allPipeline_agentpool authorizes every pipeline to use an
// organisation agent pool (type agentpool), which needs no self-hosted agent.
func TestAccPipelineAuthorization_allPipeline_agentpool(t *testing.T) {
	pipelineAuthorizationRunScenario(t, "betterado_pipeline_authorization.test", "agentpool", false,
		pipelineAuthorizationAgentPoolConfig(testutils.GenerateResourceName(), false))
}

// TestAccPipelineAuthorization_pipeline_agentpool authorizes one pipeline to use an agent pool.
func TestAccPipelineAuthorization_pipeline_agentpool(t *testing.T) {
	pipelineAuthorizationRunScenario(t, "betterado_pipeline_authorization.test", "agentpool", true,
		pipelineAuthorizationAgentPoolConfig(testutils.GenerateResourceName(), true))
}

// TestAccPipelineAuthorization_allPipeline_securefile authorizes every pipeline to use a secure
// file. It skips unless AZDO_TEST_SECURE_FILE_ID names an existing secure file of the shared
// fixture project.
func TestAccPipelineAuthorization_allPipeline_securefile(t *testing.T) {
	secureFileID := os.Getenv(pipelineAuthorizationSecureFileEnv)
	if secureFileID == "" {
		t.Skipf("secure file prerequisite: %s not set", pipelineAuthorizationSecureFileEnv)
	}
	pipelineAuthorizationRunScenario(t, "betterado_pipeline_authorization.test", "securefile", false,
		pipelineAuthorizationSecureFileConfig(testutils.GenerateResourceName(), secureFileID, false))
}

// TestAccPipelineAuthorization_pipeline_securefile authorizes one pipeline to use a secure file;
// it skips on the same prerequisite.
func TestAccPipelineAuthorization_pipeline_securefile(t *testing.T) {
	secureFileID := os.Getenv(pipelineAuthorizationSecureFileEnv)
	if secureFileID == "" {
		t.Skipf("secure file prerequisite: %s not set", pipelineAuthorizationSecureFileEnv)
	}
	pipelineAuthorizationRunScenario(t, "betterado_pipeline_authorization.test", "securefile", true,
		pipelineAuthorizationSecureFileConfig(testutils.GenerateResourceName(), secureFileID, true))
}

// TestAccPipelineAuthorization_invalidType proves the schema validator rejects a type the
// service rejects, before any request.
func TestAccPipelineAuthorization_invalidType(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      pipelineAuthorizationTypeConfig("pool"),
				ExpectError: regexp.MustCompile(`type must be one of`),
			},
		},
	})
}

// pipelineAuthorizationBuildDefinitionHCL declares the shared project, the repository of the
// same name and a build definition ("test") whose id a per-pipeline authorization uses.
func pipelineAuthorizationBuildDefinitionHCL(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

data "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
}

resource "betterado_build_definition" "test" {
  project_id = data.betterado_project.test.id
  name       = %[1]q

  repository {
    repo_type = "TfsGit"
    repo_id   = data.betterado_git_repository.test.id
    yml_path  = "azure-pipelines.yml"
  }
}
`, name, SharedFixtureProjectName)
}

// pipelineAuthorizationPipelineParts returns the pipeline_id line of an authorization and the HCL
// that precedes it: the build definition when one pipeline is authorized, otherwise only the project.
func pipelineAuthorizationPipelineParts(name string, withPipeline bool) (attribute, prefix string) {
	if withPipeline {
		return "pipeline_id = betterado_build_definition.test.id", pipelineAuthorizationBuildDefinitionHCL(name)
	}
	return "", fmt.Sprintf(`
data "betterado_project" "test" {
  name = %q
}
`, SharedFixtureProjectName)
}

// pipelineAuthorizationAgentPoolConfig authorizes an agent pool: every pipeline, or one.
func pipelineAuthorizationAgentPoolConfig(name string, withPipeline bool) string {
	pipelineAttr, prefix := pipelineAuthorizationPipelineParts(name, withPipeline)
	return prefix + fmt.Sprintf(`
resource "betterado_agent_pool" "test" {
  name           = %[1]q
  auto_provision = false
  auto_update    = false
}

resource "betterado_pipeline_authorization" "test" {
  project_id  = data.betterado_project.test.id
  resource_id = betterado_agent_pool.test.id
  type        = "agentpool"
  %[2]s
}
`, name, pipelineAttr)
}

// pipelineAuthorizationSecureFileConfig authorizes an existing secure file: every pipeline, or one.
func pipelineAuthorizationSecureFileConfig(name, secureFileID string, withPipeline bool) string {
	pipelineAttr, prefix := pipelineAuthorizationPipelineParts(name, withPipeline)
	return prefix + fmt.Sprintf(`
resource "betterado_pipeline_authorization" "test" {
  project_id  = data.betterado_project.test.id
  resource_id = %[1]q
  type        = "securefile"
  %[2]s
}
`, secureFileID, pipelineAttr)
}

func pipelineAuthorizationTypeConfig(typ string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_pipeline_authorization" "test" {
  project_id  = data.betterado_project.test.id
  resource_id = "1"
  type        = %[1]q
}
`, typ, SharedFixtureProjectName)
}
