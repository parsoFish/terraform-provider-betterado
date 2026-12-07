//go:build (all || data_release_definition) && !exclude_data_release_definition

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// dataReleaseDefinitionReadbackConfig creates two definitions of one name in two folders: the first carries what the data
// source reads back (artifact, triggers, stages with approval and gates steps, variables, variable groups, tags, comment,
// properties) and is disabled, the second is minimal. extra holds the data sources of the step.
func dataReleaseDefinitionReadbackConfig(name, folderA, folderB string, fixture SharedFixtureResult, extra string) string {
	return fmt.Sprintf(`
resource "betterado_release_definition" "full" {
  name         = %[1]q
  project_id   = %[3]q
  path         = %[2]q
  comment      = "read back by the data source"
  is_disabled  = true
  tags         = ["blue", "green"]
  properties   = { cost_centre = "1234" }

  variables = {
    REGION = { value = "westeurope" }
  }
  variable_groups = [%[7]d]
%[5]s
%[6]s
%[8]s
}

resource "betterado_release_definition" "plain" {
  name         = %[1]q
  project_id   = %[3]q
  path         = %[4]q
  force_delete = true
%[9]s
}
%[10]s
`, name, folderA, fixture.ProjectID, folderB,
		releaseDefinitionExtArtifactHCL(fixture, "Build", ""),
		releaseDefinitionExtTriggersHCL(fixture, `["dev-a"]`, "release-pr-status", 15),
		fixture.VariableGroupID,
		releaseDefinitionStepsStageHCL(fixture, true),
		releaseDefinitionExtServerStage(),
		extra)
}

const dataReleaseDefinitionReadbackNode = "data.betterado_release_definition.full"

// dataReleaseDefinitionReadbackChecks asserts the data source holds what the resource holds, attribute by attribute.
func dataReleaseDefinitionReadbackChecks(dataNode string) resource.TestCheckFunc {
	const res = "betterado_release_definition.full"
	pair := func(attribute string) resource.TestCheckFunc {
		return resource.TestCheckResourceAttrPair(dataNode, attribute, res, attribute)
	}
	checks := []resource.TestCheckFunc{
		pair("id"), pair("name"), pair("path"), pair("comment"), pair("revision"), pair("source"),
		pair("created_on"), pair("created_by.id"), pair("created_by.display_name"), pair("modified_on"), pair("modified_by.id"),
		pair("tags.#"), pair("variables.%"), pair("variables.REGION.value"), pair("variable_groups.#"), pair("variable_groups.0"),
		pair("properties.cost_centre"), pair("artifact.#"), pair("artifact.0.alias"), pair("artifact.0.type"),
		pair("triggers.#"), pair("triggers.0.cd_artifact_trigger.0.alias"), pair("triggers.0.schedule_trigger.0.start_minutes"),
		pair("stages.#"), pair("stages.0.name"), pair("stages.0.id"), pair("stages.0.pre_deploy_approval.0.approver.0.id"),
		pair("stages.0.pre_deploy_approval.0.approver.0.is_notification_on"), pair("stages.0.pre_deploy_approval.0.approver.0.step_id"),
		pair("stages.0.pre_deploy_approval.0.approver.0.display_name"),
		pair("stages.0.pre_deployment_gates.0.id"), pair("stages.0.pre_deployment_gates.0.gate.0.is_generated"),
		pair("stages.0.post_deployment_gates.0.id"),
		resource.TestCheckResourceAttr(dataNode, "comment", "read back by the data source"),
		resource.TestCheckResourceAttr(dataNode, "is_disabled", "true"),
		resource.TestCheckResourceAttr(dataNode, "is_deleted", "false"),
		resource.TestCheckResourceAttr(dataNode, "tags.#", "2"),
		resource.TestCheckResourceAttr(dataNode, "variables.REGION.is_secret", "false"),
		resource.TestCheckResourceAttr(dataNode, "properties.cost_centre", "1234"),
		resource.TestCheckResourceAttr(dataNode, "stages.0.pre_deploy_approval.0.approver.0.is_notification_on", "true"),
		resource.TestCheckResourceAttrSet(dataNode, "stages.0.pre_deploy_approval.0.approver.0.step_id"),
		resource.TestCheckResourceAttrSet(dataNode, "stages.0.pre_deployment_gates.0.id"),
		resource.TestCheckResourceAttr(dataNode, "stages.0.pre_deployment_gates.0.gate.0.is_generated", "false"),
		resource.TestCheckResourceAttrSet(dataNode, "created_by.display_name"),
		resource.TestCheckResourceAttrSet(dataNode, "modified_by.display_name"),
		resource.TestCheckResourceAttrSet(dataNode, "revision"),
	}
	return resource.ComposeTestCheckFunc(checks...)
}

// TestAccDataReleaseDefinition_readBack reads a definition back through the data source by id, and by name within a
// folder: every attribute the resource holds is there, a disabled definition is found by its name, and a name that two
// folders share is an error until the folder is given.
func TestAccDataReleaseDefinition_readBack(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	folderA, folderB := `\`+name+"-a", `\`+name+"-b"
	config := func(extra string) string {
		return dataReleaseDefinitionReadbackConfig(name, folderA, folderB, fixture, extra)
	}

	byID := `
data "betterado_release_definition" "full" {
  project_id            = betterado_release_definition.full.project_id
  release_definition_id = tonumber(betterado_release_definition.full.id)
}
`
	byNameAndPath := fmt.Sprintf(`
data "betterado_release_definition" "full" {
  project_id = betterado_release_definition.full.project_id
  name       = betterado_release_definition.full.name
  path       = %q
}

data "betterado_release_definition" "plain" {
  project_id = betterado_release_definition.plain.project_id
  name       = betterado_release_definition.plain.name
  path       = %q
}
`, folderA, folderB)
	byNameOnly := `
data "betterado_release_definition" "ambiguous" {
  project_id = betterado_release_definition.full.project_id
  name       = betterado_release_definition.full.name
}
`
	wrongFolder := fmt.Sprintf(`
data "betterado_release_definition" "wrong" {
  project_id            = betterado_release_definition.full.project_id
  release_definition_id = tonumber(betterado_release_definition.full.id)
  path                  = %q
}
`, folderB)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseDefinitionExtCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config(byID),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseDefinitionExists(name),
					dataReleaseDefinitionReadbackChecks(dataReleaseDefinitionReadbackNode),
					func(s *terraform.State) error {
						res := s.RootModule().Resources["betterado_release_definition.full"]
						def, err := getReleaseDefinitionFromResource(res)
						if err != nil {
							return err
						}
						_ = testutils.CaptureLiveEvidence("acceptance-data-release_definition",
							fmt.Sprintf("https://vsrm.dev.azure.com/%s/_apis/release/definitions/%s", res.Primary.Attributes["project_id"], res.Primary.ID), def)
						return nil
					},
				),
			},
			{Config: config(byID), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: config(byNameAndPath),
				Check: resource.ComposeTestCheckFunc(
					dataReleaseDefinitionReadbackChecks(dataReleaseDefinitionReadbackNode),
					resource.TestCheckResourceAttrPair("data.betterado_release_definition.plain", "id", "betterado_release_definition.plain", "id"),
					resource.TestCheckResourceAttr("data.betterado_release_definition.plain", "path", folderB),
					resource.TestCheckResourceAttr("data.betterado_release_definition.plain", "is_disabled", "false"),
					resource.TestCheckNoResourceAttr("data.betterado_release_definition.plain", "comment"),
					resource.TestCheckResourceAttr("data.betterado_release_definition.plain", "tags.#", "0"),
				),
			},
			{Config: config(byNameAndPath), PlanOnly: true, ExpectNonEmptyPlan: false},
			{Config: config(byNameOnly), ExpectError: regexp.MustCompile(`(?s)multiple release definitions.*set\s+path\s+or\s+release_definition_id`)},
			{Config: config(wrongFolder), ExpectError: regexp.MustCompile(`(?s)is\s+in\s+folder`)},
		},
	})
}
