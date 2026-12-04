//go:build (all || data_workitem_template) && !exclude_data_workitem_template

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccWorkItemTemplateDataSource_basic reads a template by id.
func TestAccWorkItemTemplateDataSource_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	config := workItemTemplateAccHCL(name, "read me", "Triage", "triage") + `
data "betterado_workitem_template" "test" {
  project_id = betterado_workitem_template.test.project_id
  team_id    = betterado_workitem_template.test.team_id
  id         = betterado_workitem_template.test.id
}
`
	tf := "data.betterado_workitem_template.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             workItemTemplateAccDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tf, "id", "betterado_workitem_template.test", "id"),
					resource.TestCheckResourceAttr(tf, "name", name),
					resource.TestCheckResourceAttr(tf, "description", "read me"),
					resource.TestCheckResourceAttr(tf, "work_item_type_name", "Task"),
					resource.TestCheckResourceAttr(tf, "fields.%", "2"),
					resource.TestCheckResourceAttr(tf, "fields.System.Title", "Triage"),
					resource.TestCheckResourceAttr(tf, "fields.System.Tags", "triage"),
				),
			},
		},
	})
}

// TestAccWorkItemTemplateDataSource_unknownTemplate: a template that does not exist is an error.
func TestAccWorkItemTemplateDataSource_unknownTemplate(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: workItemTemplateAccTeamHCL() + fmt.Sprintf(`
data "betterado_workitem_template" "missing" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.default.id
  id         = "%s"
}
`, "9d8a1c3e-1111-4222-8333-444455556666"),
				ExpectError: regexp.MustCompile(`Error reading work item template`),
			},
		},
	})
}
