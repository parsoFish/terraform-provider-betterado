//go:build (all || data_release_definition_environment_templates) && !exclude_data_release_definition_environment_templates

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasereads"
)

// TestAccDataReleaseDefinitionEnvironmentTemplates_Basic lists the stage templates of the shared
// fixture project: the built-in "Empty job" template reads back with its category and cannot be
// deleted. The include_deleted listing still returns the built-in templates.
func TestAccDataReleaseDefinitionEnvironmentTemplates_Basic(t *testing.T) {
	node := "data.betterado_release_definition_environment_templates.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseEnvironmentTemplates(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrSet(node, "templates.#"),
					releaseReadsAccCheckListItem(node, "templates", "name", "Empty job", map[string]string{
						"id":          "00000000-0000-0000-0000-000000000000",
						"category":    "Empty",
						"can_delete":  "false",
						"is_deleted":  "false",
						"description": "Start with an empty job and add your own steps.",
					}),
					releaseReadsAccCheckListItem(node, "templates", "name", "Azure Service Fabric deployment", map[string]string{
						"category":   "Deployment",
						"can_delete": "false",
					}),
					captureReleaseEnvironmentTemplatesEvidence(node),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseEnvironmentTemplates(""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: include_deleted reaches the service and the built-in templates stay in the answer.
			{
				Config: hclDataReleaseEnvironmentTemplates("include_deleted = true"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "include_deleted", "true"),
					releaseReadsAccCheckListItem(node, "templates", "name", "Empty job", map[string]string{
						"category":   "Empty",
						"can_delete": "false",
					}),
				),
			},
			{
				Config:             hclDataReleaseEnvironmentTemplates("include_deleted = true"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclDataReleaseEnvironmentTemplates(extra string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_release_definition_environment_templates" "test" {
  project_id = data.betterado_project.project.id
  %[2]s
}
`, SharedFixtureProjectName, extra)
}

// captureReleaseEnvironmentTemplatesEvidence records the live API response the data source was read from.
func captureReleaseEnvironmentTemplatesEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return nil // best-effort evidence
		}
		got, err := clients.ReleaseReadsClient.ListEnvironmentTemplates(context.Background(), releasereads.ListEnvironmentTemplatesArgs{Project: &projectID})
		if err != nil || got == nil {
			return nil
		}
		url := fmt.Sprintf("%s/%s/_apis/release/definitions/environmenttemplates?api-version=7.1", releaseReadsAccReleaseHostURL(), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-definition-environment-templates", url, *got)
		return nil
	}
}
