//go:build (all || resource_taskboard_card_rules) && !exclude_resource_taskboard_card_rules

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const taskboardCardRulesTF = "betterado_taskboard_card_rules.test"

func taskboardCardRulesHCL(teamName, rules string) string {
	return taskboardCardTeamHCL(teamName) + fmt.Sprintf(`
resource "betterado_taskboard_card_rules" "test" {
  project_id = data.betterado_project.project.id
  team_id    = betterado_team.test.id
  rules = [
%[1]s
  ]
}
`, rules)
}

// TestAccTaskboardCardRules_basic sets the card styling and tag colour rules of
// the taskboard of a team created for the test, changes them, and destroys the
// team. The service accepts the rules with a PATCH and offers no GET (it answers
// 405), so the test asserts what Terraform records and that the service accepted
// each write; it cannot read the rules back, and the resource cannot be imported.
func TestAccTaskboardCardRules_basic(t *testing.T) {
	testutils.LockSharedObjects(t)
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	teamName := testutils.GenerateResourceName()

	first := `
    {
      kind     = "fill"
      name     = "Urgent"
      filter   = "[System.Tags] contains 'urgent'"
      settings = { "background-color" = "#ffcccc", "title-color" = "#990000" }
    },
    {
      kind       = "fill"
      name       = "Active bugs"
      is_enabled = false
      filter     = "[System.WorkItemType] = 'Bug' and [System.State] = 'Active'"
      settings   = { "background-color" = "#ffffcc" }
    },
    {
      kind     = "tagStyle"
      name     = "blocked"
      settings = { "background-color" = "#ccffcc" }
    },`
	second := `
    {
      kind     = "fill"
      name     = "Urgent"
      filter   = "[System.Tags] contains 'urgent'"
      settings = { "background-color" = "#ccccff" }
    },
    {
      kind     = "tagStyle"
      name     = "blocked"
      settings = { "background-color" = "#ffcccc" }
    },`

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             taskboardCardCheckTeamDestroyed,
		Steps: []resource.TestStep{
			{
				Config: taskboardCardRulesHCL(teamName, first),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(taskboardCardRulesTF, "id", regexp.MustCompile(`^[0-9a-f-]{36}/[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttrPair(taskboardCardRulesTF, "team_id", "betterado_team.test", "id"),
					resource.TestCheckResourceAttr(taskboardCardRulesTF, "rules.#", "3"),
					resource.TestCheckResourceAttr(taskboardCardRulesTF, "rules.0.kind", "fill"),
					resource.TestCheckResourceAttr(taskboardCardRulesTF, "rules.0.name", "Urgent"),
					resource.TestCheckResourceAttr(taskboardCardRulesTF, "rules.0.is_enabled", "true"),
					resource.TestCheckResourceAttr(taskboardCardRulesTF, "rules.0.settings.background-color", "#ffcccc"),
					resource.TestCheckResourceAttr(taskboardCardRulesTF, "rules.0.settings.title-color", "#990000"),
					resource.TestCheckResourceAttr(taskboardCardRulesTF, "rules.1.is_enabled", "false"),
					resource.TestCheckResourceAttr(taskboardCardRulesTF, "rules.2.kind", "tagStyle"),
					resource.TestCheckResourceAttr(taskboardCardRulesTF, "rules.2.name", "blocked"),
				),
			},
			{
				// Idempotency: with no read the plan is the state.
				Config:             taskboardCardRulesHCL(teamName, first),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: taskboardCardRulesHCL(teamName, second),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(taskboardCardRulesTF, "rules.#", "2"),
					resource.TestCheckResourceAttr(taskboardCardRulesTF, "rules.0.settings.background-color", "#ccccff"),
					resource.TestCheckResourceAttr(taskboardCardRulesTF, "rules.1.settings.background-color", "#ffcccc"),
				),
			},
		},
	})
}

// TestAccTaskboardCardRules_rejectsAFilterOnATagColourRule expects the plan-time
// refusal of a tag colour rule that carries a filter.
func TestAccTaskboardCardRules_rejectsAFilterOnATagColourRule(t *testing.T) {
	testutils.LockSharedObjects(t)
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: taskboardCardRulesHCL(testutils.GenerateResourceName(), `
    {
      kind     = "tagStyle"
      name     = "blocked"
      filter   = "[System.Tags] contains 'blocked'"
      settings = { "background-color" = "#ccffcc" }
    },`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)takes no filter`),
			},
		},
	})
}
