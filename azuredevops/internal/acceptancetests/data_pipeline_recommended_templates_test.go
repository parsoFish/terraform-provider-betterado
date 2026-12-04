//go:build (all || data_pipeline_recommended_templates) && !exclude_data_pipeline_recommended_templates

package acceptancetests

import (
	"errors"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelinestemplates"
)

const pipelineRecommendedTemplatesNode = "data.betterado_pipeline_recommended_templates.test"

// skipUnlessPipelineRecommendedTemplatesServed skips the test when the organisation does not serve the
// recommended templates route. Today dev.azure.com lists the route in its resource-location document yet
// answers every request for it with an HTML 404 page, so the shape of the response has never been seen
// live: the data source is implemented against the route's contract and this test runs when the
// organisation starts serving it. Any other failure of the probe fails the test.
func skipUnlessPipelineRecommendedTemplatesServed(t *testing.T) {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("building the direct client: %v", err)
	}
	project := SharedFixtureProjectName
	repo, err := clients.GitReposClient.GetRepository(clients.Ctx, git.GetRepositoryArgs{
		Project: &project, RepositoryId: &project,
	})
	if err != nil {
		t.Fatalf("reading the repository of the shared fixture project: %v", err)
	}
	if repo == nil || repo.Id == nil {
		t.Fatalf("the shared fixture project has no repository %q", project)
	}
	repositoryType, repositoryID := "TfsGit", repo.Id.String()
	_, err = clients.PipelinesTemplatesClient.GetRecommendedTemplates(clients.Ctx, pipelinestemplates.GetRecommendedTemplatesArgs{
		Project: &project, RepositoryType: &repositoryType, RepositoryID: &repositoryID,
	})
	if errors.Is(err, pipelinestemplates.ErrNotServed) {
		t.Skipf("the organisation does not serve _apis/pipelines/Templates/recommendedtemplates: %v", err)
	}
	if err != nil {
		t.Fatalf("probing the recommended templates route: %v", err)
	}
}

// TestAccDataPipelineRecommendedTemplates_basic reads the templates the service recommends for a repository
// that holds a Node.js package file, and compares them with what the service reports.
func TestAccDataPipelineRecommendedTemplates_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	config := pipelineRepoAnalysisRepoHCL(repoName) + fmt.Sprintf(`
data "betterado_pipeline_recommended_templates" "test" {
  project_id      = data.betterado_project.test.id
  repository_type = "TfsGit"
  repository_id   = betterado_git_repository.test.id
  branch          = %q
  depends_on      = [betterado_git_repository_file.package]
}
`, pipelineRepoAnalysisBranch)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			preCheckGitRepository(t)
			skipUnlessPipelineRecommendedTemplatesServed(t)
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(pipelineRecommendedTemplatesNode, "id"),
					resource.TestCheckResourceAttrSet(pipelineRecommendedTemplatesNode, "templates.#"),
					checkPipelineRecommendedTemplatesAgainstTheService,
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

// checkPipelineRecommendedTemplatesAgainstTheService reads the templates straight from the API and compares
// them with the data source, template by template.
func checkPipelineRecommendedTemplatesAgainstTheService(s *terraform.State) error {
	ds, ok := s.RootModule().Resources[pipelineRecommendedTemplatesNode]
	if !ok {
		return fmt.Errorf("%s is not in the state", pipelineRecommendedTemplatesNode)
	}
	attrs := ds.Primary.Attributes
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building the direct client: %w", err)
	}
	templates, err := clients.PipelinesTemplatesClient.GetRecommendedTemplates(clients.Ctx, pipelinestemplates.GetRecommendedTemplatesArgs{
		Project:        pipelineRepoAnalysisStringPtr(attrs["project_id"]),
		RepositoryType: pipelineRepoAnalysisStringPtr(attrs["repository_type"]),
		RepositoryID:   pipelineRepoAnalysisStringPtr(attrs["repository_id"]),
		Branch:         pipelineRepoAnalysisStringPtr(attrs["branch"]),
	})
	if err != nil {
		return fmt.Errorf("reading the recommended templates: %w", err)
	}
	if templates == nil || attrs["templates.#"] != strconv.Itoa(len(*templates)) {
		return fmt.Errorf("the data source has %s templates, the service %v", attrs["templates.#"], templates)
	}
	for i, template := range *templates {
		prefix := fmt.Sprintf("templates.%d.", i)
		if attrs[prefix+"id"] != pipelineRepoAnalysisDeref(template.ID) || attrs[prefix+"name"] != pipelineRepoAnalysisDeref(template.Name) {
			return fmt.Errorf("template %d differs: data source %q/%q, service %v/%v", i, attrs[prefix+"id"], attrs[prefix+"name"], template.ID, template.Name)
		}
	}
	_ = testutils.CaptureLiveEvidence("acceptance-data-pipeline_recommended_templates",
		pipelineRepoAnalysisEvidenceURL(attrs["project_id"], "Templates/recommendedtemplates", attrs["repository_id"]), templates)
	return nil
}
