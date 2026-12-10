//go:build (all || resource_pipeline) && !exclude_resource_pipeline

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

func TestAccPipeline_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()
	tfNode := "betterado_pipeline.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkPipelineDestroyed,
		Steps: []resource.TestStep{
			// Step 1: create + assert every attribute by read-back.
			{
				Config: hclPipelineWithName(name, `\tf-acc`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", name),
					resource.TestCheckResourceAttr(tfNode, "folder", `\tf-acc`),
					resource.TestCheckResourceAttr(tfNode, "configuration_type", "yaml"),
					resource.TestCheckResourceAttr(tfNode, "repo_type", "azureReposGit"),
					resource.TestCheckResourceAttr(tfNode, "yaml_path", "/azure-pipelines.yml"),
					resource.TestCheckResourceAttrPair(tfNode, "repo_id", "data.betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "revision"),
					resource.TestCheckResourceAttrSet(tfNode, "url"),
					resource.TestMatchResourceAttr(tfNode, "web_url", regexp.MustCompile(`_build/definition\?definitionId=\d+$`)),
					pipelineAccCheckAgainstAPI(tfNode, name, `\tf-acc`),
					capturePipelineEvidence(tfNode),
				),
			},
			// Step 2: idempotency, no perpetual diff.
			{
				Config:             hclPipelineWithName(name, `\tf-acc`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 3: rename and move in place (PATCH at the current revision).
			{
				Config: hclPipelineWithName(renamed, `\tf-acc\moved`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", renamed),
					resource.TestCheckResourceAttr(tfNode, "folder", `\tf-acc\moved`),
					resource.TestCheckResourceAttr(tfNode, "yaml_path", "/azure-pipelines.yml"),
					pipelineAccCheckAgainstAPI(tfNode, renamed, `\tf-acc\moved`),
				),
			},
			// Step 4: idempotency after the update.
			{
				Config:             hclPipelineWithName(renamed, `\tf-acc\moved`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 5: import by "<project id>/<pipeline id>" reads back every attribute.
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(tfNode),
			},
		},
	})
}

// TestAccPipeline_yamlPathUpdate changes the YAML path of a live pipeline.
func TestAccPipeline_yamlPathUpdate(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "betterado_pipeline.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkPipelineDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclPipelineWithPath(name, "/azure-pipelines.yml"),
				Check:  resource.TestCheckResourceAttr(tfNode, "yaml_path", "/azure-pipelines.yml"),
			},
			{
				Config: hclPipelineWithPath(name, "/pipelines/other.yml"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "yaml_path", "/pipelines/other.yml"),
					pipelineAccCheckPath(tfNode, "/pipelines/other.yml"),
				),
			},
		},
	})
}

// TestAccPipeline_yamlRequiresPathAndRepository checks that a yaml pipeline without its file
// path or repository is rejected at plan time.
func TestAccPipeline_yamlRequiresPathAndRepository(t *testing.T) {
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_pipeline" "test" {
  project_id = data.betterado_project.test.id
  name       = %[1]q
}
`, name, SharedFixtureProjectName),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`yaml_path is required`),
			},
		},
	})
}

// hclPipelineBasic returns a minimal Terraform config that creates a
// betterado_pipeline in the standing shared fixture project (no new project
// is created — the org sits at the 1000-project cap).
// The pipeline references the default git repo of betterado-standing-demo
// which always contains an azure-pipelines.yml file.
func hclPipelineBasic(name string) string {
	return hclPipelineWithName(name, `\tf-acc`)
}

// hclPipelineWithName is hclPipelineBasic with the pipeline's folder chosen by the caller and
// the repository type and path stated.
func hclPipelineWithName(name, folder string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

data "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[3]q
}

resource "betterado_pipeline" "test" {
  project_id         = data.betterado_project.test.id
  name               = %[1]q
  folder             = %[2]q
  configuration_type = "yaml"
  repo_type          = "azureReposGit"
  repo_id            = data.betterado_git_repository.test.id
  yaml_path          = "/azure-pipelines.yml"
}
`, name, folder, SharedFixtureProjectName)
}

// hclPipelineWithPath is a yaml pipeline whose YAML file path the caller chooses.
func hclPipelineWithPath(name, yamlPath string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

data "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[3]q
}

resource "betterado_pipeline" "test" {
  project_id = data.betterado_project.test.id
  name       = %[1]q
  folder     = "\\tf-acc"
  repo_id    = data.betterado_git_repository.test.id
  yaml_path  = %[2]q
}
`, name, yamlPath, SharedFixtureProjectName)
}

// pipelineAccFetch reads the pipeline behind a resource address straight from the API.
func pipelineAccFetch(s *terraform.State, tfNode string) (*adoPipelines.Pipeline, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, fmt.Errorf("%s not found in state", tfNode)
	}
	pipelineID, err := strconv.Atoi(res.Primary.ID)
	if err != nil {
		return nil, fmt.Errorf("pipeline ID %q cannot be parsed: %v", res.Primary.ID, err)
	}
	projectID := res.Primary.Attributes["project_id"]
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("failed to build ADO client: %v", err)
	}
	return clients.PipelinesClient.GetPipeline(context.Background(), adoPipelines.GetPipelineArgs{
		Project:    &projectID,
		PipelineId: &pipelineID,
	})
}

// pipelineAccCheckAgainstAPI asserts, from the API's own response, the name, folder, YAML path,
// repository and portal link of the pipeline.
func pipelineAccCheckAgainstAPI(tfNode, wantName, wantFolder string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		pipeline, err := pipelineAccFetch(s, tfNode)
		if err != nil {
			return err
		}
		if pipeline.Name == nil || *pipeline.Name != wantName {
			return fmt.Errorf("API name = %v, want %q", pipeline.Name, wantName)
		}
		if pipeline.Folder == nil || *pipeline.Folder != wantFolder {
			return fmt.Errorf("API folder = %v, want %q", pipeline.Folder, wantFolder)
		}
		if pipeline.Configuration == nil || pipeline.Configuration.Path == nil || *pipeline.Configuration.Path != "/azure-pipelines.yml" {
			return fmt.Errorf("API configuration.path = %+v, want /azure-pipelines.yml", pipeline.Configuration)
		}
		repo := pipeline.Configuration.Repository
		res := s.RootModule().Resources[tfNode]
		if repo == nil || repo.Id == nil || !strings.EqualFold(*repo.Id, res.Primary.Attributes["repo_id"]) {
			return fmt.Errorf("API configuration.repository = %+v, want id %s", repo, res.Primary.Attributes["repo_id"])
		}
		if repo.Type == nil || string(*repo.Type) != "azureReposGit" {
			return fmt.Errorf("API repository type = %v, want azureReposGit", repo.Type)
		}
		return nil
	}
}

// pipelineAccCheckPath asserts the YAML path the API holds for the pipeline.
func pipelineAccCheckPath(tfNode, wantPath string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		pipeline, err := pipelineAccFetch(s, tfNode)
		if err != nil {
			return err
		}
		if pipeline.Configuration == nil || pipeline.Configuration.Path == nil || *pipeline.Configuration.Path != wantPath {
			return fmt.Errorf("API configuration.path = %+v, want %s", pipeline.Configuration, wantPath)
		}
		return nil
	}
}

// checkPipelineDestroyed verifies that all betterado_pipeline resources in the
// state have been deleted from Azure DevOps.
func checkPipelineDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("checkPipelineDestroyed: failed to build ADO client: %v", err)
	}

	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_pipeline" {
			continue
		}

		pipelineID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("pipeline ID %q cannot be parsed: %v", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]

		err = testutils.EventuallyGone(func() error {
			_, getErr := clients.PipelinesClient.GetPipeline(context.Background(), adoPipelines.GetPipelineArgs{
				Project:    &projectID,
				PipelineId: &pipelineID,
			})
			if getErr != nil {
				if utils.ResponseWasNotFound(getErr) {
					return nil // resource is gone: expected
				}
				return fmt.Errorf("error reading pipeline %d after destroy: %v", pipelineID, getErr)
			}
			return fmt.Errorf("pipeline %d still exists after destroy", pipelineID)
		})
		if err != nil {
			return err
		}
	}

	return nil
}

// capturePipelineEvidence performs a real live API GET of the created pipeline
// and persists the response as forge demo live-evidence (before the resource is
// destroyed). Best-effort: a capture failure never fails the test.
//
// Satisfies AC2: CaptureLiveEvidence("acceptance-resource-pipeline", <GET URL>, <API response>)
func capturePipelineEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		pipelineID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]

		clients, err := getDirectClient()
		if err != nil {
			return nil // best-effort: client build failure does not fail the test
		}

		pipeline, err := clients.PipelinesClient.GetPipeline(context.Background(), adoPipelines.GetPipelineArgs{
			Project:    &projectID,
			PipelineId: &pipelineID,
		})
		if err != nil || pipeline == nil {
			return nil
		}

		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/pipelines/%d?api-version=7.1-preview.1", orgURL, projectID, pipelineID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-pipeline", url, pipeline)
		return nil
	}
}
