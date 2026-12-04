//go:build (all || data_build_definitions) && !exclude_data_build_definitions

package acceptancetests

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// hclBuildDefinitionsList creates two YAML pipelines in the shared fixture project (on its
// repository), the first carrying tag, and reads them back through five filtered lists.
func hclBuildDefinitionsList(prefix, tag string) string {
	return build05AccProjectHCL + fmt.Sprintf(`
data "betterado_git_repository" "fixture" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
}

resource "betterado_build_definition" "alpha" {
  project_id = data.betterado_project.fixture.id
  name       = "%[2]s-alpha"
  tags       = [%[3]q]

  repository {
    repo_type   = "TfsGit"
    repo_id     = data.betterado_git_repository.fixture.id
    branch_name = "refs/heads/main"
    yml_path    = "azure-pipelines.yml"
  }
}

resource "betterado_build_definition" "beta" {
  project_id = data.betterado_project.fixture.id
  name       = "%[2]s-beta"

  repository {
    repo_type   = "TfsGit"
    repo_id     = data.betterado_git_repository.fixture.id
    branch_name = "refs/heads/main"
    yml_path    = "azure-pipelines.yml"
  }
}

data "betterado_build_definitions" "all" {
  project_id  = data.betterado_project.fixture.id
  name        = "%[2]s*"
  query_order = "definitionNameAscending"
  depends_on  = [betterado_build_definition.alpha, betterado_build_definition.beta]
}

data "betterado_build_definitions" "tagged" {
  project_id = data.betterado_project.fixture.id
  name       = "%[2]s*"
  tags       = [%[3]q]
  depends_on = [betterado_build_definition.alpha, betterado_build_definition.beta]
}

data "betterado_build_definitions" "top" {
  project_id  = data.betterado_project.fixture.id
  name        = "%[2]s*"
  query_order = "definitionNameDescending"
  top         = 1
  depends_on  = [betterado_build_definition.alpha, betterado_build_definition.beta]
}

data "betterado_build_definitions" "yaml" {
  project_id            = data.betterado_project.fixture.id
  name                  = "%[2]s*"
  process_type          = 2
  yaml_filename         = "azure-pipelines.yml"
  include_latest_builds = true
  depends_on            = [betterado_build_definition.alpha, betterado_build_definition.beta]
}

data "betterado_build_definitions" "repo" {
  project_id      = data.betterado_project.fixture.id
  name            = "%[2]s*"
  repository_id   = data.betterado_git_repository.fixture.id
  repository_type = "TfsGit"
  path            = "\\"
  depends_on      = [betterado_build_definition.alpha, betterado_build_definition.beta]
}
`, SharedFixtureProjectName, prefix, tag)
}

// TestAccBuildDefinitionsDataSource_basic creates two pipelines and lists them through filters:
// the name pattern and order, a tag, top, the process type with the latest builds, and the
// repository. Every row of the unfiltered-by-tag list is compared with the API's own list, and an
// update step moves the tag to the other pipeline.
func TestAccBuildDefinitionsDataSource_basic(t *testing.T) {
	build05AccEnabled(t)
	prefix := testutils.GenerateResourceName()
	tag := "b05-" + testutils.GenerateResourceName()
	all, tagged, top, yaml, repo := "data.betterado_build_definitions.all", "data.betterado_build_definitions.tagged",
		"data.betterado_build_definitions.top", "data.betterado_build_definitions.yaml", "data.betterado_build_definitions.repo"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsListDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclBuildDefinitionsList(prefix, tag),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(all, "id"),
					resource.TestCheckResourceAttr(all, "definitions.#", "2"),
					resource.TestCheckResourceAttr(all, "definitions.0.name", prefix+"-alpha"),
					resource.TestCheckResourceAttr(all, "definitions.1.name", prefix+"-beta"),
					resource.TestCheckResourceAttrPair(all, "definitions.0.id", "betterado_build_definition.alpha", "id"),
					resource.TestCheckResourceAttrPair(all, "definitions.1.id", "betterado_build_definition.beta", "id"),
					resource.TestCheckResourceAttr(all, "definitions.0.path", `\`),
					resource.TestCheckResourceAttr(all, "definitions.0.type", "build"),
					resource.TestCheckResourceAttr(all, "definitions.0.queue_status", "enabled"),
					resource.TestCheckResourceAttrSet(all, "definitions.0.created_date"),
					resource.TestCheckResourceAttrSet(all, "definitions.0.revision"),
					checkBuildDefinitionsMatchAPI(all, prefix+"*"),
					resource.TestCheckResourceAttr(tagged, "definitions.#", "1"),
					resource.TestCheckResourceAttr(tagged, "definitions.0.name", prefix+"-alpha"),
					resource.TestCheckResourceAttr(top, "definitions.#", "1"),
					resource.TestCheckResourceAttr(top, "definitions.0.name", prefix+"-beta"),
					resource.TestCheckResourceAttr(yaml, "definitions.#", "2"),
					resource.TestCheckNoResourceAttr(yaml, "definitions.0.latest_build_id"),
					resource.TestCheckResourceAttr(repo, "definitions.#", "2"),
				),
			},
			{
				Config:             hclBuildDefinitionsList(prefix, tag),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// The tag filter follows an update: no pipeline carries the old tag any more.
				Config: hclBuildDefinitionsList(prefix, tag+"-moved"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tagged, "definitions.#", "1"),
					resource.TestCheckResourceAttr(all, "definitions.#", "2"),
				),
			},
		},
	})
}

// checkBuildDefinitionsMatchAPI compares the rows of the data source with GetDefinitions for the
// same name pattern, in the same (name ascending) order.
func checkBuildDefinitionsMatchAPI(tfNode, namePattern string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		order := build.DefinitionQueryOrderValues.DefinitionNameAscending
		got, err := clients.BuildClient.GetDefinitions(clients.Ctx, build.GetDefinitionsArgs{
			Project:    converter.String(SharedFixtureProjectName),
			Name:       converter.String(namePattern),
			QueryOrder: &order,
		})
		if err != nil {
			return fmt.Errorf("listing the definitions %s: %w", namePattern, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-definitions",
			build05AccOrgURL()+"/"+SharedFixtureProjectName+"/_apis/build/definitions?name="+namePattern+"&api-version=7.1", got.Value)
		if len(got.Value) == 0 {
			return fmt.Errorf("the API lists no definition for %s", namePattern)
		}
		if err := build05AccCheckAttr(s, tfNode, "definitions.#", strconv.Itoa(len(got.Value))); err != nil {
			return err
		}
		for i, d := range got.Value {
			pairs := map[string]string{}
			if d.Id != nil {
				pairs["id"] = strconv.Itoa(*d.Id)
			}
			if d.Name != nil {
				pairs["name"] = *d.Name
			}
			if d.Path != nil {
				pairs["path"] = *d.Path
			}
			if d.Revision != nil {
				pairs["revision"] = strconv.Itoa(*d.Revision)
			}
			if d.Uri != nil {
				pairs["uri"] = *d.Uri
			}
			if d.Type != nil {
				pairs["type"] = string(*d.Type)
			}
			if d.QueueStatus != nil {
				pairs["queue_status"] = string(*d.QueueStatus)
			}
			if d.Quality != nil {
				pairs["quality"] = string(*d.Quality)
			}
			if d.AuthoredBy != nil && d.AuthoredBy.DisplayName != nil {
				pairs["authored_by_display_name"] = *d.AuthoredBy.DisplayName
			}
			if d.Queue != nil && d.Queue.Id != nil {
				pairs["queue_id"] = strconv.Itoa(*d.Queue.Id)
			}
			for key, v := range pairs {
				if err := build05AccCheckAttr(s, tfNode, fmt.Sprintf("definitions.%d.%s", i, key), v); err != nil {
					return err
				}
			}
		}
		return nil
	}
}

// checkBuildDefinitionsListDestroyed asserts through the API that no definition the test created is
// still served; the service can return a deleted definition for a few seconds.
func checkBuildDefinitionsListDestroyed(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_build_definition" {
			continue
		}
		id, err := strconv.Atoi(rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("definition id %q is not a number", rs.Primary.ID)
		}
		project := rs.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			_, getErr := clients.BuildClient.GetDefinition(clients.Ctx, build.GetDefinitionArgs{
				Project:      converter.String(project),
				DefinitionId: converter.Int(id),
			})
			if getErr == nil {
				return fmt.Errorf("build definition %d still exists after destroy", id)
			}
			if utils.ResponseWasNotFound(getErr) {
				return nil
			}
			return fmt.Errorf("looking up build definition %d: %w", id, getErr)
		}); err != nil {
			return err
		}
	}
	return nil
}
