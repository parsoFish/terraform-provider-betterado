//go:build (all || data_variable_groups) && !exclude_data_variable_groups

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccVariableGroupsDataSource_basic lists the variable groups of the shared fixture project by
// name, by id and by action filter, and checks the entry against the group the test created.
func TestAccVariableGroupsDataSource_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfRes := "betterado_variable_group.test"
	byName := "data.betterado_variable_groups.by_name"
	byIDs := "data.betterado_variable_groups.by_ids"
	managed := "data.betterado_variable_groups.managed"
	missing := "data.betterado_variable_groups.missing"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkVariableGroupDestroyedMux,
		Steps: []resource.TestStep{
			{
				Config: hclVariableGroupsDataSource(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(byName, "id", tfRes, "project_id"),
					resource.TestCheckResourceAttr(byName, "variable_groups.#", "1"),
					resource.TestCheckResourceAttrPair(byName, "variable_groups.0.id", tfRes, "id"),
					resource.TestCheckResourceAttr(byName, "variable_groups.0.name", name),
					resource.TestCheckResourceAttr(byName, "variable_groups.0.description", "variable groups data source"),
					resource.TestCheckResourceAttr(byName, "variable_groups.0.type", "Vsts"),
					resource.TestCheckResourceAttr(byName, "variable_groups.0.is_shared", "false"),
					resource.TestCheckResourceAttr(byName, "variable_groups.0.variable_names.#", "2"),
					resource.TestCheckResourceAttr(byName, "variable_groups.0.variable_names.0", "alpha"),
					resource.TestCheckResourceAttr(byName, "variable_groups.0.variable_names.1", "zulu"),
					resource.TestCheckResourceAttrSet(byName, "variable_groups.0.created_by"),
					resource.TestCheckResourceAttrSet(byName, "variable_groups.0.created_on"),
					resource.TestCheckResourceAttrSet(byName, "variable_groups.0.modified_by"),
					resource.TestCheckResourceAttrSet(byName, "variable_groups.0.modified_on"),

					resource.TestCheckResourceAttr(byIDs, "variable_groups.#", "1"),
					resource.TestCheckResourceAttr(byIDs, "variable_groups.0.name", name),

					variableGroupsListContains(managed, name),
					resource.TestCheckResourceAttr(missing, "variable_groups.#", "0"),
					captureVariableGroupsEvidence(tfRes),
				),
			},
			{
				Config:             hclVariableGroupsDataSource(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclVariableGroupsDataSource(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

resource "betterado_variable_group" "test" {
  project_id   = data.betterado_project.fixture.id
  name         = %[1]q
  description  = "variable groups data source"
  allow_access = false
  variable {
    name  = "zulu"
    value = "1"
  }
  variable {
    name  = "alpha"
    value = "2"
  }
}

data "betterado_variable_groups" "by_name" {
  project_id = betterado_variable_group.test.project_id
  name       = betterado_variable_group.test.name
}

data "betterado_variable_groups" "by_ids" {
  project_id = betterado_variable_group.test.project_id
  ids        = [tonumber(betterado_variable_group.test.id)]
}

data "betterado_variable_groups" "managed" {
  project_id    = betterado_variable_group.test.project_id
  action_filter = "manage"
  query_order   = "idAscending"
}

data "betterado_variable_groups" "missing" {
  project_id = betterado_variable_group.test.project_id
  name       = "${betterado_variable_group.test.name}-no-such-group"
}
`, name, SharedFixtureProjectName)
}

// variableGroupsListContains checks that one of the groups of the data source has the name.
func variableGroupsListContains(node, name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in the state", node)
		}
		for key, value := range res.Primary.Attributes {
			if strings.HasPrefix(key, "variable_groups.") && strings.HasSuffix(key, ".name") && value == name {
				return nil
			}
		}
		return fmt.Errorf("%s lists no variable group named %s", node, name)
	}
}

// captureVariableGroupsEvidence reads the project's variable groups straight from the API, checks
// that the group is among them, and records the response as live evidence.
func captureVariableGroupsEvidence(tfRes string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfRes]
		if !ok {
			return fmt.Errorf("%s not found in the state", tfRes)
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		groups, err := clients.TaskAgentClient.GetVariableGroups(context.Background(), taskagent.GetVariableGroupsArgs{Project: &projectID})
		if err != nil {
			return fmt.Errorf("reading the variable groups of project %s: %v", projectID, err)
		}
		found := false
		if groups != nil {
			for _, g := range *groups {
				if g.Name != nil && *g.Name == res.Primary.Attributes["name"] {
					found = true
					_ = testutils.CaptureLiveEvidence("acceptance-data-variable-groups",
						fmt.Sprintf("%s/%s/_apis/distributedtask/variablegroups?api-version=7.1-preview.2", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID), g)
				}
			}
		}
		if !found {
			return fmt.Errorf("the API lists no variable group named %s in project %s", res.Primary.Attributes["name"], projectID)
		}
		return nil
	}
}
