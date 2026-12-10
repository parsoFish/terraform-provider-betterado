//go:build (all || data_release_definition_revision) && !exclude_data_release_definition_revision

package acceptancetests

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataReleaseDefinitionRevision_typed creates a release definition and reads its revision back
// through the typed attributes (stages, variables, artifacts, triggers and the metadata). An update
// step changes the description: the new revision reads back the new description while revision 1 of
// the same definition still reads the old one. A secret variable has no value in a revision.
func TestAccDataReleaseDefinitionRevision_typed(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := "data.betterado_release_definition_revision.test"
	first := "data.betterado_release_definition_revision.first"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseReadsAccCheckDefinitionsGone,
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseDefinitionRevisionTyped(name, "typed revision one", 1),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "json_content"),
					resource.TestCheckResourceAttr(node, "name", name),
					resource.TestCheckResourceAttr(node, "description", "typed revision one"),
					resource.TestCheckResourceAttr(node, "release_name_format", "Rel-$(rev:r)"),
					resource.TestCheckResourceAttr(node, "source", "restApi"),
					resource.TestCheckResourceAttrSet(node, "created_on"),
					resource.TestCheckResourceAttrSet(node, "created_by_name"),
					resource.TestCheckResourceAttrSet(node, "modified_on"),
					resource.TestCheckResourceAttr(node, "stages.#", "1"),
					resource.TestCheckResourceAttr(node, "stages.0.name", "Production"),
					resource.TestCheckResourceAttr(node, "stages.0.rank", "1"),
					resource.TestCheckResourceAttrSet(node, "stages.0.id"),
					resource.TestCheckResourceAttr(node, "variables.#", "2"),
					resource.TestCheckResourceAttr(node, "variables.0.name", "REV_PLAIN"),
					resource.TestCheckResourceAttr(node, "variables.0.value", "plain-value"),
					resource.TestCheckResourceAttr(node, "variables.0.is_secret", "false"),
					resource.TestCheckResourceAttr(node, "variables.1.name", "REV_SECRET"),
					resource.TestCheckResourceAttr(node, "variables.1.is_secret", "true"),
					resource.TestCheckNoResourceAttr(node, "variables.1.value"),
					resource.TestCheckResourceAttr(node, "artifacts.#", "0"),
					resource.TestCheckResourceAttr(node, "triggers.#", "0"),
					captureReleaseDefinitionRevisionEvidence(node),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseDefinitionRevisionTyped(name, "typed revision one", 1),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: a new revision with a new description; revision 1 keeps the old one.
			{
				Config: hclDataReleaseDefinitionRevisionTyped(name, "typed revision two", 2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "revision", "2"),
					resource.TestCheckResourceAttr(node, "description", "typed revision two"),
					resource.TestCheckResourceAttr(first, "revision", "1"),
					resource.TestCheckResourceAttr(first, "description", "typed revision one"),
					resource.TestCheckResourceAttr(first, "stages.#", "1"),
				),
			},
			{
				Config:             hclDataReleaseDefinitionRevisionTyped(name, "typed revision two", 2),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// hclDataReleaseDefinitionRevisionTyped reads revision `revision` of the definition as "test" and
// revision 1 as "first". The revision is a literal and the reads wait for the definition (depends_on):
// the definition's own revision attribute keeps its planned value across an update, so it cannot name
// the new revision.
func hclDataReleaseDefinitionRevisionTyped(name, description string, revision int) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[3]q
}

resource "betterado_release_definition" "test" {
  name                = %[1]q
  project_id          = data.betterado_project.project.id
  description         = %[2]q
  release_name_format = "Rel-$(rev:r)"

  variables = {
    REV_PLAIN = {
      value = "plain-value"
    }
    REV_SECRET = {
      value     = "revision-secret"
      is_secret = true
    }
  }

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"
    }]

    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
    }]

    pre_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]
  }]
}

data "betterado_release_definition_revision" "test" {
  project_id            = data.betterado_project.project.id
  release_definition_id = tonumber(betterado_release_definition.test.id)
  revision              = %[4]d

  depends_on = [betterado_release_definition.test]
}

data "betterado_release_definition_revision" "first" {
  project_id            = data.betterado_project.project.id
  release_definition_id = tonumber(betterado_release_definition.test.id)
  revision              = 1

  depends_on = [betterado_release_definition.test]
}
`, name, description, SharedFixtureProjectName, revision)
}

// captureReleaseDefinitionRevisionEvidence records the live API response the data source was read from.
func captureReleaseDefinitionRevisionEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		attrs := res.Primary.Attributes
		projectID := attrs["project_id"]
		defID, err := strconv.Atoi(attrs["release_definition_id"])
		if err != nil {
			return nil
		}
		rev, err := strconv.Atoi(attrs["revision"])
		if err != nil {
			return nil
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil // best-effort evidence
		}
		got, err := clients.ReleaseClient.GetDefinitionRevision(context.Background(), releaseapi.GetDefinitionRevisionArgs{Project: &projectID, DefinitionId: &defID, Revision: &rev})
		if err != nil {
			return nil
		}
		defer got.Close()
		body, err := io.ReadAll(got)
		if err != nil {
			return nil
		}
		url := fmt.Sprintf("%s/%s/_apis/release/definitions/%d/revisions/%d?api-version=7.1", releaseReadsAccReleaseHostURL(), projectID, defID, rev)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-definition-revision", url, string(body))
		return nil
	}
}
