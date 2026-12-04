//go:build all || data_pipeline_repository_configurations || data_pipeline_detected_build_frameworks || data_pipeline_recommended_templates

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
)

const (
	// pipelineRepoAnalysisYAML is the pipeline configuration the fixture repository holds.
	pipelineRepoAnalysisYAML = "trigger:\n  - master\npool:\n  vmImage: ubuntu-latest\nsteps:\n  - script: echo analysed\n"
	// pipelineRepoAnalysisPackageJSON makes the fixture repository a Node.js project.
	pipelineRepoAnalysisPackageJSON = `{"name":"betterado-fixture","version":"1.0.0","scripts":{"build":"echo build"}}`
	// pipelineRepoAnalysisBranch is the default branch of a repository initialised Clean.
	pipelineRepoAnalysisBranch = "master"
)

// pipelineRepoAnalysisRepoHCL is a repository in the shared fixture project that holds a pipeline YAML and a
// Node.js package file on its default branch.
func pipelineRepoAnalysisRepoHCL(repoName string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository_file" "yaml" {
  repository_id = betterado_git_repository.test.id
  branch        = "refs/heads/%[5]s"
  file          = "azure-pipelines.yml"
  content       = %[3]q
}

resource "betterado_git_repository_file" "package" {
  repository_id = betterado_git_repository.test.id
  branch        = "refs/heads/%[5]s"
  file          = "package.json"
  content       = %[4]q
  depends_on    = [betterado_git_repository_file.yaml]
}
`, SharedFixtureProjectName, repoName, pipelineRepoAnalysisYAML, pipelineRepoAnalysisPackageJSON, pipelineRepoAnalysisBranch)
}

// pipelineRepoAnalysisEvidenceURL is the URL of an analysis route of the fixture's project, for the evidence file.
func pipelineRepoAnalysisEvidenceURL(projectID, route, repositoryID string) string {
	orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
	return fmt.Sprintf("%s/%s/_apis/pipelines/%s?repositoryType=TfsGit&repositoryId=%s&branch=%s&api-version=7.1-preview.1",
		orgURL, projectID, route, repositoryID, pipelineRepoAnalysisBranch)
}

func pipelineRepoAnalysisStringPtr(s string) *string { return &s }

func pipelineRepoAnalysisDeref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
