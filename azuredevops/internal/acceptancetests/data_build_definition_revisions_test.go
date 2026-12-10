//go:build (all || data_build_definition_revisions) && !exclude_data_build_definition_revisions

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func hclBuildDefinitionRevisions(name string) string {
	return build04AccProjectHCL() + fmt.Sprintf(`
data "betterado_git_repository" "fixture" {
  project_id = data.betterado_project.fixture.id
  name       = data.betterado_project.fixture.name
}

resource "betterado_build_definition" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %q

  repository {
    repo_type   = "TfsGit"
    repo_id     = data.betterado_git_repository.fixture.id
    branch_name = "refs/heads/main"
    yml_path    = "azure-pipelines.yml"
  }
}

data "betterado_build_definition_revisions" "test" {
  project_id    = data.betterado_project.fixture.id
  definition_id = betterado_build_definition.test.id
}
`, name)
}

// TestAccBuildDefinitionRevisionsDataSource_basic creates a build definition, renames it, and
// reads its revision history after each change, checking the history against the service's own
// answer. Renaming adds a revision.
func TestAccBuildDefinitionRevisionsDataSource_basic(t *testing.T) {
	name, renamed := testutils.GenerateResourceName(), testutils.GenerateResourceName()
	ds := "data.betterado_build_definition_revisions.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuild04AccDefinitionsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclBuildDefinitionRevisions(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(ds, "id"),
					resource.TestCheckResourceAttrPair(ds, "definition_id", "betterado_build_definition.test", "id"),
				),
			},
			// The history is read when the next plan refreshes the data source, after the write has settled.
			{
				Config: hclBuildDefinitionRevisions(name),
				Check:  checkBuildDefinitionRevisionsMatchAPI(ds, 1, name),
			},
			{
				Config:             hclBuildDefinitionRevisions(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclBuildDefinitionRevisions(renamed),
			},
			{
				Config: hclBuildDefinitionRevisions(renamed),
				Check:  checkBuildDefinitionRevisionsMatchAPI(ds, 2, renamed),
			},
			{
				Config:             hclBuildDefinitionRevisions(renamed),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkBuildDefinitionRevisionsMatchAPI compares the revisions the data source returns with the
// service's, asserts the history has at least minRevisions entries and that the newest (the last,
// the service lists the oldest first) carries the name the definition has now.
func checkBuildDefinitionRevisionsMatchAPI(tfNode string, minRevisions int, currentName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		node, ok := s.RootModule().Resources["betterado_build_definition.test"]
		if !ok {
			return fmt.Errorf("betterado_build_definition.test not found in state")
		}
		defID, err := strconv.Atoi(node.Primary.ID)
		if err != nil {
			return fmt.Errorf("definition id %q is not a number", node.Primary.ID)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		list, err := clients.BuildClient.GetDefinitionRevisions(context.Background(), build.GetDefinitionRevisionsArgs{
			Project: converter.String(SharedFixtureProjectName), DefinitionId: &defID,
		})
		if err != nil {
			return fmt.Errorf("reading the revisions of definition %d: %w", defID, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-definition-revisions",
			fmt.Sprintf("%s/%s/_apis/build/definitions/%d/revisions?api-version=7.1", build04AccOrgURL(), SharedFixtureProjectName, defID), list)
		if len(*list) < minRevisions {
			return fmt.Errorf("the service lists %d revisions of definition %d, want at least %d", len(*list), defID, minRevisions)
		}
		checks := []resource.TestCheckFunc{resource.TestCheckResourceAttr(tfNode, "revisions.#", fmt.Sprint(len(*list)))}
		for i, rev := range *list {
			checks = append(checks,
				resource.TestCheckResourceAttr(tfNode, fmt.Sprintf("revisions.%d.revision", i), fmt.Sprint(*rev.Revision)),
				resource.TestCheckResourceAttr(tfNode, fmt.Sprintf("revisions.%d.change_type", i), string(*rev.ChangeType)),
				resource.TestCheckResourceAttr(tfNode, fmt.Sprintf("revisions.%d.name", i), *rev.Name),
				resource.TestCheckResourceAttrSet(tfNode, fmt.Sprintf("revisions.%d.changed_date", i)),
				resource.TestCheckResourceAttrSet(tfNode, fmt.Sprintf("revisions.%d.changed_by_display_name", i)))
		}
		checks = append(checks, resource.TestCheckResourceAttr(tfNode, fmt.Sprintf("revisions.%d.name", len(*list)-1), currentName))
		return resource.ComposeTestCheckFunc(checks...)(s)
	}
}

// checkBuild04AccDefinitionsDestroyed asserts the build definitions the test created are gone.
func checkBuild04AccDefinitionsDestroyed(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return err
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_build_definition" {
			continue
		}
		defID, convErr := strconv.Atoi(res.Primary.ID)
		if convErr != nil {
			return fmt.Errorf("definition id %q is not a number", res.Primary.ID)
		}
		project := res.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			_, getErr := clients.BuildClient.GetDefinition(context.Background(), build.GetDefinitionArgs{Project: &project, DefinitionId: &defID})
			return build04AccGone(getErr, fmt.Sprintf("build definition %d", defID))
		}); err != nil {
			return err
		}
	}
	return nil
}
