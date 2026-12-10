//go:build (all || data_pipeline_detected_build_frameworks) && !exclude_data_pipeline_detected_build_frameworks

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/cix"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const pipelineDetectedBuildFrameworksNode = "data.betterado_pipeline_detected_build_frameworks.test"

// TestAccDataPipelineDetectedBuildFrameworks_basic reads the build frameworks the service detects in a
// repository that holds a Node.js package file, and compares them with what the service reports.
func TestAccDataPipelineDetectedBuildFrameworks_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	config := pipelineRepoAnalysisRepoHCL(repoName) + fmt.Sprintf(`
data "betterado_pipeline_detected_build_frameworks" "test" {
  project_id      = data.betterado_project.test.id
  repository_type = "TfsGit"
  repository_id   = betterado_git_repository.test.id
  branch          = %q
  detection_type  = "full"
  depends_on      = [betterado_git_repository_file.package]
}
`, pipelineRepoAnalysisBranch)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(pipelineDetectedBuildFrameworksNode, "id"),
					resource.TestCheckResourceAttr(pipelineDetectedBuildFrameworksNode, "detection_type", "full"),
					resource.TestCheckResourceAttr(pipelineDetectedBuildFrameworksNode, "frameworks.0.id", "nodejs"),
					checkPipelineDetectedBuildFrameworksAgainstTheService,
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

// checkPipelineDetectedBuildFrameworksAgainstTheService reads the frameworks straight from the API and
// compares them with the data source, framework by framework.
func checkPipelineDetectedBuildFrameworksAgainstTheService(s *terraform.State) error {
	ds, ok := s.RootModule().Resources[pipelineDetectedBuildFrameworksNode]
	if !ok {
		return fmt.Errorf("%s is not in the state", pipelineDetectedBuildFrameworksNode)
	}
	attrs := ds.Primary.Attributes
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building the direct client: %w", err)
	}
	repositoryType, branch := attrs["repository_type"], attrs["branch"]
	detection := cix.BuildFrameworkDetectionTypeValues.Full
	frameworks, err := clients.CixClient.GetDetectedBuildFrameworks(context.Background(), cix.GetDetectedBuildFrameworksArgs{
		Project: pipelineRepoAnalysisStringPtr(attrs["project_id"]), RepositoryType: &repositoryType, RepositoryId: pipelineRepoAnalysisStringPtr(attrs["repository_id"]),
		Branch: &branch, DetectionType: &detection,
	})
	if err != nil {
		return fmt.Errorf("reading the detected build frameworks: %w", err)
	}
	if frameworks == nil || attrs["frameworks.#"] != strconv.Itoa(len(*frameworks)) {
		return fmt.Errorf("the data source has %s frameworks, the service %v", attrs["frameworks.#"], frameworks)
	}
	for i, framework := range *frameworks {
		prefix := fmt.Sprintf("frameworks.%d.", i)
		if framework.Id == nil || attrs[prefix+"id"] != *framework.Id {
			return fmt.Errorf("framework %d: the data source has id %q, the service %v", i, attrs[prefix+"id"], framework.Id)
		}
		targets := 0
		if framework.BuildTargets != nil {
			targets = len(*framework.BuildTargets)
		}
		if attrs[prefix+"build_targets.#"] != strconv.Itoa(targets) {
			return fmt.Errorf("framework %d: the data source has %s build targets, the service %d", i, attrs[prefix+"build_targets.#"], targets)
		}
	}
	_ = testutils.CaptureLiveEvidence("acceptance-data-pipeline_detected_build_frameworks",
		pipelineRepoAnalysisEvidenceURL(attrs["project_id"], "RepositoryAnalysis/detectedbuildframeworks", attrs["repository_id"]), frameworks)
	return nil
}
