//go:build (all || resource_variable_group_project_share) && !exclude_resource_variable_group_project_share

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// variableGroupProjectShareOptInEnv names the opt-in for the share test: the live organisation used
// for the campaign answers "Sharing of variable group is not allowed" to a share request, so the
// scenario can only run against an organisation where sharing variable groups is permitted.
const variableGroupProjectShareOptInEnv = "AZDO_TEST_VARIABLE_GROUP_SHARING"

// TestAccVariableGroupProjectShare_basic shares a variable group of the shared fixture project with a
// project of its own, checks the share from the other project, and imports it.
func TestAccVariableGroupProjectShare_basic(t *testing.T) {
	if os.Getenv(variableGroupProjectShareOptInEnv) == "" {
		t.Skipf("variable group sharing is not allowed in every organisation: %s not set", variableGroupProjectShareOptInEnv)
	}
	groupName := testutils.GenerateResourceName()
	projectName := testutils.GenerateResourceName()
	tfNode := "betterado_variable_group_project_share.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: resource.ComposeTestCheckFunc(
			variableGroupProjectShareDestroyed(tfNode),
			checkVariableGroupDestroyedMux,
		),
		Steps: []resource.TestStep{
			{
				Config: hclVariableGroupProjectShare(groupName, projectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "variable_group_id", "betterado_variable_group.test", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "source_project_id", "data.betterado_project.source", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "project_id", "betterado_project.target", "id"),
					resource.TestCheckResourceAttr(tfNode, "name", groupName),
					resource.TestCheckResourceAttr(tfNode, "description", "variable group project share"),
					variableGroupProjectShareVisible(tfNode),
				),
			},
			{
				Config:             hclVariableGroupProjectShare(groupName, projectName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					res, ok := s.RootModule().Resources[tfNode]
					if !ok {
						return "", fmt.Errorf("resource %s not found in state", tfNode)
					}
					return fmt.Sprintf("%s/%s/%s", res.Primary.Attributes["source_project_id"], res.Primary.Attributes["variable_group_id"], res.Primary.Attributes["project_id"]), nil
				},
			},
		},
	})
}

func hclVariableGroupProjectShare(groupName, projectName string) string {
	return fmt.Sprintf(`
data "betterado_project" "source" {
  name = %[3]q
}

resource "betterado_project" "target" {
  name = %[2]q
}

resource "betterado_variable_group" "test" {
  project_id   = data.betterado_project.source.id
  name         = %[1]q
  description  = "variable group project share"
  allow_access = false
  variable {
    name  = "key1"
    value = "value1"
  }
}

resource "betterado_variable_group_project_share" "test" {
  variable_group_id = betterado_variable_group.test.id
  source_project_id = data.betterado_project.source.id
  project_id        = betterado_project.target.id
}
`, groupName, projectName, SharedFixtureProjectName)
}

// variableGroupProjectShareVisible reads the group from the project it is shared with, with the SDK
// client alone, and records the response as live evidence.
func variableGroupProjectShareVisible(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", tfNode)
		}
		groupID, err := strconv.Atoi(res.Primary.Attributes["variable_group_id"])
		if err != nil {
			return err
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		group, err := clients.TaskAgentClient.GetVariableGroup(context.Background(), taskagent.GetVariableGroupArgs{GroupId: &groupID, Project: &projectID})
		if err != nil {
			return fmt.Errorf("reading variable group %d from project %s: %v", groupID, projectID, err)
		}
		if group == nil || group.Id == nil {
			return fmt.Errorf("variable group %d is not visible from project %s", groupID, projectID)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-variable-group-project-share",
			fmt.Sprintf("%s/%s/_apis/distributedtask/variablegroups/%d?api-version=7.1-preview.2", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, groupID), group)
		return nil
	}
}

// variableGroupProjectShareDestroyed checks the variable group is no longer reachable from the project
// it was shared with.
func variableGroupProjectShareDestroyed(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		groupID, err := strconv.Atoi(res.Primary.Attributes["variable_group_id"])
		if err != nil {
			return err
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		return testutils.EventuallyGone(func() error {
			group, err := clients.TaskAgentClient.GetVariableGroup(context.Background(), taskagent.GetVariableGroupArgs{GroupId: &groupID, Project: &projectID})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("reading variable group %d from project %s: %v", groupID, projectID, err)
			}
			if group != nil && group.Id != nil {
				return fmt.Errorf("variable group %d is still visible from project %s", groupID, projectID)
			}
			return nil
		})
	}
}
