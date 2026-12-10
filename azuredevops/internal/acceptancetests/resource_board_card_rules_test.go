//go:build (all || resource_board_card_rules) && !exclude_resource_board_card_rules

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccBoardCardRulesResource_rules sets fill and tag style rules on the
// Stories board of the fixture project's default team, reads them back from the
// service, changes them, and checks the board holds the rules it held before once
// destroyed (the resource adopts the rules on create and restores them). A
// team created by the test cannot be used: until a backlog iteration is chosen
// for it the service refuses every board read (TF400497). The rules of a board
// are one singleton, so the test runs serially.
func TestAccBoardCardRulesResource_rules(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	projectID := ResolveFixtureProjectID(t)
	tf := "betterado_board_card_rules.test"
	ruleName := testutils.GenerateResourceName()
	teamID := boardAdoptionAccDefaultTeamID(t, projectID)
	prior := boardCardRulesAccRecord(t, projectID, teamID, "Stories")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBoardCardRulesRestored(projectID, teamID, "Stories", prior),
		Steps: []resource.TestStep{
			{
				Config: hclBoardCardRulesFirst(projectID, ruleName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "board", "Stories"),
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttr(tf, "rules.#", "4"),
					resource.TestCheckResourceAttr(tf, "rules.0.kind", "fill"),
					resource.TestCheckResourceAttr(tf, "rules.0.name", ruleName+"-tags"),
					resource.TestCheckResourceAttr(tf, "rules.0.is_enabled", "true"),
					// The service rewrites the filter in lower case; the practitioner's spelling is kept.
					resource.TestCheckResourceAttr(tf, "rules.0.filter", "[System.Tags] Contains 'Urgent'"),
					resource.TestCheckResourceAttr(tf, "rules.0.settings.%", "2"),
					resource.TestCheckResourceAttr(tf, "rules.0.settings.background-color", "#ffcccc"),
					resource.TestCheckResourceAttr(tf, "rules.0.settings.title-color", "#990000"),
					resource.TestCheckResourceAttr(tf, "rules.0.clauses.#", "1"),
					resource.TestCheckResourceAttr(tf, "rules.0.clauses.0.field_name", "System.Tags"),
					resource.TestCheckResourceAttr(tf, "rules.0.clauses.0.index", "1"),
					resource.TestCheckResourceAttr(tf, "rules.0.clauses.0.logical_operator", ""),
					resource.TestCheckResourceAttr(tf, "rules.0.clauses.0.operator", "CONTAINS"),
					resource.TestCheckResourceAttr(tf, "rules.0.clauses.0.value", "Urgent"),
					resource.TestCheckResourceAttr(tf, "rules.1.kind", "fill"),
					resource.TestCheckResourceAttr(tf, "rules.1.name", ruleName+"-state"),
					resource.TestCheckResourceAttr(tf, "rules.1.is_enabled", "false"),
					resource.TestCheckResourceAttr(tf, "rules.1.filter", "[System.State] = 'Active' AND [System.Title] Contains 'release'"),
					resource.TestCheckResourceAttr(tf, "rules.1.clauses.#", "2"),
					resource.TestCheckResourceAttr(tf, "rules.1.clauses.0.field_name", "System.State"),
					resource.TestCheckResourceAttr(tf, "rules.1.clauses.0.index", "1"),
					resource.TestCheckResourceAttr(tf, "rules.1.clauses.0.operator", "="),
					resource.TestCheckResourceAttr(tf, "rules.1.clauses.0.value", "Active"),
					resource.TestCheckResourceAttr(tf, "rules.1.clauses.1.field_name", "System.Title"),
					resource.TestCheckResourceAttr(tf, "rules.1.clauses.1.index", "2"),
					resource.TestCheckResourceAttr(tf, "rules.1.clauses.1.logical_operator", "AND"),
					resource.TestCheckResourceAttr(tf, "rules.1.clauses.1.operator", "CONTAINS"),
					resource.TestCheckResourceAttr(tf, "rules.1.clauses.1.value", "release"),
					// A rule without a filter applies to every card.
					resource.TestCheckResourceAttr(tf, "rules.2.name", ruleName+"-all"),
					resource.TestCheckNoResourceAttr(tf, "rules.2.filter"),
					resource.TestCheckResourceAttr(tf, "rules.2.clauses.#", "0"),
					resource.TestCheckResourceAttr(tf, "rules.2.settings.title-font-weight", "bold"),
					resource.TestCheckResourceAttr(tf, "rules.3.kind", "tagStyle"),
					resource.TestCheckResourceAttr(tf, "rules.3.name", ruleName+"-tag"),
					resource.TestCheckResourceAttr(tf, "rules.3.settings.background-color", "#ccffcc"),
					checkBoardCardRulesMatchService(tf),
				),
			},
			{
				Config:             hclBoardCardRulesFirst(projectID, ruleName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclBoardCardRulesSecond(projectID, ruleName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "rules.#", "3"),
					resource.TestCheckResourceAttr(tf, "rules.0.kind", "fill"),
					resource.TestCheckResourceAttr(tf, "rules.0.name", ruleName+"-tags"),
					resource.TestCheckResourceAttr(tf, "rules.0.is_enabled", "false"),
					resource.TestCheckResourceAttr(tf, "rules.0.filter", "[System.Tags] contains 'blocked'"),
					resource.TestCheckResourceAttr(tf, "rules.0.clauses.#", "1"),
					resource.TestCheckResourceAttr(tf, "rules.0.clauses.0.value", "blocked"),
					resource.TestCheckResourceAttr(tf, "rules.0.settings.%", "1"),
					resource.TestCheckResourceAttr(tf, "rules.0.settings.background-color", "#ffeecc"),
					resource.TestCheckResourceAttr(tf, "rules.1.kind", "fill"),
					resource.TestCheckResourceAttr(tf, "rules.1.name", ruleName+"-all"),
					resource.TestCheckNoResourceAttr(tf, "rules.1.filter"),
					resource.TestCheckResourceAttr(tf, "rules.2.kind", "tagStyle"),
					resource.TestCheckResourceAttr(tf, "rules.2.name", ruleName+"-tag-renamed"),
					resource.TestCheckResourceAttr(tf, "rules.2.is_enabled", "false"),
					resource.TestCheckResourceAttr(tf, "rules.2.settings.background-color", "#ccccff"),
					checkBoardCardRulesMatchService(tf),
				),
			},
			{
				Config:             hclBoardCardRulesSecond(projectID, ruleName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// The kinds stay in the order the practitioner wrote them.
			{
				Config: hclBoardCardRulesTagFirst(projectID, ruleName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "rules.#", "2"),
					resource.TestCheckResourceAttr(tf, "rules.0.kind", "tagStyle"),
					resource.TestCheckResourceAttr(tf, "rules.1.kind", "fill"),
					checkBoardCardRulesMatchService(tf),
				),
			},
			{
				Config:             hclBoardCardRulesTagFirst(projectID, ruleName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclBoardCardRulesEmpty(projectID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "rules.#", "0"),
					checkBoardCardRulesMatchService(tf),
				),
			},
		},
	})
}

// TestAccBoardCardRulesResource_rejected checks the validators and the service's
// own refusals: an unknown kind, a rule without style, a tag colour rule with a
// filter, and rules of one kind split by another.
func TestAccBoardCardRulesResource_rejected(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	projectID := ResolveFixtureProjectID(t)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclBoardCardRulesRaw(projectID, `{ kind = "border", name = "x", settings = { "title-color" = "#000000" } }`),
				ExpectError: regexp.MustCompile(`(?s)kind.*value must be one of`),
			},
			{
				Config:      hclBoardCardRulesRaw(projectID, `{ kind = "fill", name = "x", settings = {} }`),
				ExpectError: regexp.MustCompile(`(?s)settings.*at least 1`),
			},
			{
				Config:      hclBoardCardRulesRaw(projectID, `{ kind = "tagStyle", name = "x", filter = "[System.Tags] = 'a'", settings = { "title-color" = "#000000" } }`),
				ExpectError: regexp.MustCompile(`(?s)A tag colour rule takes no filter`),
			},
			{
				Config: hclBoardCardRulesRaw(projectID, `
    { kind = "fill", name = "a", settings = { "title-color" = "#000000" } },
    { kind = "tagStyle", name = "b", settings = { "title-color" = "#000000" } },
    { kind = "fill", name = "c", settings = { "title-color" = "#000000" } },`),
				ExpectError: regexp.MustCompile(`(?s)Rules of one kind must be listed together`),
			},
		},
	})
}

func hclBoardCardRulesBase(projectID string) string {
	return fmt.Sprintf(`
data "betterado_team" "test" {
  project_id = %[1]q
  name       = %[2]q
}
`, projectID, SharedFixtureProjectName+" Team")
}

func hclBoardCardRulesFirst(projectID, name string) string {
	return hclBoardCardRulesRaw(projectID, fmt.Sprintf(`
    {
      kind   = "fill"
      name   = "%[1]s-tags"
      filter = "[System.Tags] Contains 'Urgent'"
      settings = {
        "background-color" = "#ffcccc"
        "title-color"      = "#990000"
      }
    },
    {
      kind       = "fill"
      name       = "%[1]s-state"
      is_enabled = false
      filter     = "[System.State] = 'Active' AND [System.Title] Contains 'release'"
      settings = {
        "background-color" = "#ffffcc"
      }
    },
    {
      kind = "fill"
      name = "%[1]s-all"
      settings = {
        "title-font-weight" = "bold"
      }
    },
    {
      kind = "tagStyle"
      name = "%[1]s-tag"
      settings = {
        "background-color" = "#ccffcc"
      }
    },`, name))
}

func hclBoardCardRulesSecond(projectID, name string) string {
	return hclBoardCardRulesRaw(projectID, fmt.Sprintf(`
    {
      kind       = "fill"
      name       = "%[1]s-tags"
      is_enabled = false
      filter     = "[System.Tags] contains 'blocked'"
      settings = {
        "background-color" = "#ffeecc"
      }
    },
    {
      kind = "fill"
      name = "%[1]s-all"
      settings = {
        "title-font-weight" = "bold"
      }
    },
    {
      kind       = "tagStyle"
      name       = "%[1]s-tag-renamed"
      is_enabled = false
      settings = {
        "background-color" = "#ccccff"
      }
    },`, name))
}

func hclBoardCardRulesTagFirst(projectID, name string) string {
	return hclBoardCardRulesRaw(projectID, fmt.Sprintf(`
    {
      kind = "tagStyle"
      name = "%[1]s-tag-renamed"
      settings = {
        "background-color" = "#ccccff"
      }
    },
    {
      kind = "fill"
      name = "%[1]s-all"
      settings = {
        "title-font-weight" = "bold"
      }
    },`, name))
}

// hclBoardCardRulesRaw is a rules resource on the Stories board of the fixture
// project's default team with the given elements of the rules list.
func hclBoardCardRulesRaw(projectID, rules string) string {
	return hclBoardCardRulesBase(projectID) + fmt.Sprintf(`
resource "betterado_board_card_rules" "test" {
  project_id = data.betterado_team.test.project_id
  team_id    = data.betterado_team.test.id
  board      = "Stories"

  rules = %s
}
`, "["+rules+"\n  ]")
}

func hclBoardCardRulesEmpty(projectID string) string {
	return hclBoardCardRulesBase(projectID) + `
resource "betterado_board_card_rules" "test" {
  project_id = data.betterado_team.test.project_id
  team_id    = data.betterado_team.test.id
  board      = "Stories"
  rules      = []
}
`
}

// checkBoardCardRulesMatchService compares the state with the rules the service
// holds for the board, rule by rule, and captures the response as live evidence.
// The service is eventually consistent after a write, so a mismatch is checked
// again for a while before it fails the step.
func checkBoardCardRulesMatchService(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		attrs := rs.Primary.Attributes
		captured := false
		return testutils.EventuallyGone(func() error {
			got, err := getBoardCardRulesLive(attrs["project_id"], attrs["team_id"], attrs["board"])
			if err != nil {
				return err
			}
			if !captured {
				captured = true
				url := fmt.Sprintf("%s/%s/%s/_apis/work/boards/%s/cardrulesettings?api-version=7.1-preview.2",
					os.Getenv("AZDO_ORG_SERVICE_URL"), attrs["project_id"], attrs["team_id"], attrs["board"])
				_ = testutils.CaptureLiveEvidence("acceptance-resource-board-card-rules", url, got)
			}
			return boardCardRulesDiffFromService(attrs, got)
		})
	}
}

// boardCardRulesDiffFromService returns the first difference between the state
// attributes of a rules resource or data source and the service's answer.
func boardCardRulesDiffFromService(attrs map[string]string, got *adowork.BoardCardRuleSettings) error {
	byKind := map[string][]adowork.Rule{}
	if got.Rules != nil {
		byKind = *got.Rules
	}
	total := 0
	for _, rules := range byKind {
		total += len(rules)
	}
	if attrs["rules.#"] != strconv.Itoa(total) {
		return fmt.Errorf("state holds %s rules, the service holds %d", attrs["rules.#"], total)
	}
	seen := map[string]int{}
	for i := 0; i < total; i++ {
		p := fmt.Sprintf("rules.%d.", i)
		kind := attrs[p+"kind"]
		idx := seen[kind]
		seen[kind]++
		if idx >= len(byKind[kind]) {
			return fmt.Errorf("state rule %d is the %dth of kind %q, the service holds %d", i, idx+1, kind, len(byKind[kind]))
		}
		rule := byKind[kind][idx]
		if converter.ToString(rule.Name, "") != attrs[p+"name"] {
			return fmt.Errorf("%sname is %q, the service says %q", p, attrs[p+"name"], converter.ToString(rule.Name, ""))
		}
		if !strings.EqualFold(converter.ToString(rule.IsEnabled, ""), attrs[p+"is_enabled"]) {
			return fmt.Errorf("%sis_enabled is %q, the service says %q", p, attrs[p+"is_enabled"], converter.ToString(rule.IsEnabled, ""))
		}
		if !strings.EqualFold(converter.ToString(rule.Filter, ""), attrs[p+"filter"]) {
			return fmt.Errorf("%sfilter is %q, the service says %q", p, attrs[p+"filter"], converter.ToString(rule.Filter, ""))
		}
		nClauses := 0
		if rule.Clauses != nil {
			nClauses = len(*rule.Clauses)
		}
		if attrs[p+"clauses.#"] != strconv.Itoa(nClauses) {
			return fmt.Errorf("%sclauses.# is %q, the service holds %d", p, attrs[p+"clauses.#"], nClauses)
		}
		for j := 0; j < nClauses; j++ {
			c := (*rule.Clauses)[j]
			cp := fmt.Sprintf("%sclauses.%d.", p, j)
			if converter.ToString(c.FieldName, "") != attrs[cp+"field_name"] ||
				converter.ToString(c.LogicalOperator, "") != attrs[cp+"logical_operator"] ||
				converter.ToString(c.Operator, "") != attrs[cp+"operator"] ||
				converter.ToString(c.Value, "") != attrs[cp+"value"] {
				return fmt.Errorf("%s differs from the service's clause %+v", cp, c)
			}
			if c.Index != nil && strconv.Itoa(*c.Index) != attrs[cp+"index"] {
				return fmt.Errorf("%sindex is %q, the service says %d", cp, attrs[cp+"index"], *c.Index)
			}
		}
		nSettings := 0
		if rule.Settings != nil {
			nSettings = len(*rule.Settings)
			for k, v := range *rule.Settings {
				if attrs[p+"settings."+k] != v {
					return fmt.Errorf("%ssettings.%s is %q, the service says %q", p, k, attrs[p+"settings."+k], v)
				}
			}
		}
		if attrs[p+"settings.%"] != strconv.Itoa(nSettings) {
			return fmt.Errorf("%ssettings.%% is %q, the service holds %d", p, attrs[p+"settings.%"], nSettings)
		}
	}
	return nil
}

func getBoardCardRulesLive(projectID, teamID, board string) (*adowork.BoardCardRuleSettings, error) {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return nil, fmt.Errorf("building the client: %w", err)
	}
	got, err := clients.WorkClient.GetBoardCardRuleSettings(context.Background(), adowork.GetBoardCardRuleSettingsArgs{
		Project: converter.String(projectID),
		Team:    converter.String(teamID),
		Board:   converter.String(board),
	})
	if err != nil {
		return nil, fmt.Errorf("reading card rules of board %q: %w", board, err)
	}
	if got == nil {
		return nil, fmt.Errorf("the service returned no card rules for board %q", board)
	}
	return got, nil
}

// boardCardRulesAccRecord reads the rules the board has before the test and puts
// them back when the test ends, whatever happened to Terraform: the resource
// adopts the rules a board has and restores them on destroy, and the test checks
// that with checkBoardCardRulesRestored.
func boardCardRulesAccRecord(t *testing.T, projectID, teamID, board string) map[string][]adowork.Rule {
	t.Helper()
	got, err := getBoardCardRulesLive(projectID, teamID, board)
	if err != nil {
		t.Fatalf("reading the card rules of board %q before the test: %v", board, err)
	}
	prior := map[string][]adowork.Rule{}
	if got.Rules != nil {
		for kind, rules := range *got.Rules {
			if len(rules) > 0 {
				prior[kind] = rules
			}
		}
	}
	t.Cleanup(func() {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			t.Errorf("building the client to restore the card rules of board %q: %v", board, err)
			return
		}
		body := map[string][]adowork.Rule{"fill": {}, "tagStyle": {}}
		for kind, rules := range prior {
			kept := make([]adowork.Rule, 0, len(rules))
			for _, rule := range rules {
				rule.Clauses = nil
				kept = append(kept, rule)
			}
			body[kind] = kept
		}
		if _, err := clients.WorkClient.UpdateBoardCardRuleSettings(context.Background(), adowork.UpdateBoardCardRuleSettingsArgs{
			Project: converter.String(projectID), Team: converter.String(teamID), Board: converter.String(board),
			BoardCardRuleSettings: &adowork.BoardCardRuleSettings{Rules: &body},
		}); err != nil {
			t.Errorf("restoring the card rules of board %q (they must be put back by hand): %v", board, err)
		}
	})
	return prior
}

// checkBoardCardRulesRestored asserts that, once the resource is destroyed, the
// board holds the rules it held before the test: the prior value read back through
// the API (rule 6 of AGENTS.md).
func checkBoardCardRulesRestored(projectID, teamID, board string, prior map[string][]adowork.Rule) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			got, err := getBoardCardRulesLive(projectID, teamID, board)
			if err != nil {
				return err
			}
			now := map[string][]adowork.Rule{}
			if got.Rules != nil {
				now = *got.Rules
			}
			for kind := range now {
				if len(now[kind]) != len(prior[kind]) {
					return fmt.Errorf("board %q holds %d %s rules after destroy, it held %d before", board, len(now[kind]), kind, len(prior[kind]))
				}
			}
			for kind, want := range prior {
				have := now[kind]
				if len(have) != len(want) {
					return fmt.Errorf("board %q holds %d %s rules after destroy, it held %d before", board, len(have), kind, len(want))
				}
				for i := range want {
					if converter.ToString(have[i].Name, "") != converter.ToString(want[i].Name, "") ||
						!strings.EqualFold(converter.ToString(have[i].IsEnabled, ""), converter.ToString(want[i].IsEnabled, "")) ||
						!strings.EqualFold(converter.ToString(have[i].Filter, ""), converter.ToString(want[i].Filter, "")) {
						return fmt.Errorf("%s rule %d is %+v after destroy, it was %+v before", kind, i, have[i], want[i])
					}
				}
			}
			return nil
		})
	}
}
