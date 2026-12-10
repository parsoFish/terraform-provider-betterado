//go:build (all || resource_deployment_target) && !exclude_resource_deployment_target

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Environment variables naming a deployment target registered in the shared
// fixture project. The service has no call that registers a target (the agent
// software does), and creating a deployment group is blocked by the
// organisation's classic-pipelines policy, so the test cannot build its own.
// The target must be disposable: destroying the resource removes its
// registration.
const (
	deploymentTargetAccGroupEnv  = "AZDO_TEST_DEPLOYMENT_GROUP_ID"
	deploymentTargetAccTargetEnv = "AZDO_TEST_DEPLOYMENT_TARGET_ID"
)

// deploymentTargetAccIDs returns the group and target ids of the fixture target,
// skipping the test when either is not supplied.
func deploymentTargetAccIDs(t *testing.T) (int, int) {
	t.Helper()
	groupRaw, targetRaw := os.Getenv(deploymentTargetAccGroupEnv), os.Getenv(deploymentTargetAccTargetEnv)
	if groupRaw == "" || targetRaw == "" {
		t.Skipf("%s / %s not set: a registered, disposable deployment target is required", deploymentTargetAccGroupEnv, deploymentTargetAccTargetEnv)
	}
	groupID, groupErr := strconv.Atoi(groupRaw)
	targetID, targetErr := strconv.Atoi(targetRaw)
	if groupErr != nil || targetErr != nil {
		t.Fatalf("%s and %s must be integers", deploymentTargetAccGroupEnv, deploymentTargetAccTargetEnv)
	}
	return groupID, targetID
}

// TestAccDeploymentTarget_basic adopts a registered deployment target, sets its
// tags, changes them and imports it.
func TestAccDeploymentTarget_basic(t *testing.T) {
	groupID, targetID := deploymentTargetAccIDs(t)
	tagPrefix := testutils.GenerateResourceName()
	first := []string{tagPrefix + "-a", tagPrefix + "-b"}
	second := []string{tagPrefix + "-c"}
	tfNode := "betterado_deployment_target.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDeploymentTargetDestroyed(groupID, targetID),
		Steps: []resource.TestStep{
			{
				Config: hclDeploymentTarget(groupID, targetID, first),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "id", strconv.Itoa(targetID)),
					resource.TestCheckResourceAttr(tfNode, "target_id", strconv.Itoa(targetID)),
					resource.TestCheckResourceAttr(tfNode, "tags.#", "2"),
					resource.TestCheckTypeSetElemAttr(tfNode, "tags.*", first[0]),
					resource.TestCheckTypeSetElemAttr(tfNode, "tags.*", first[1]),
					resource.TestCheckResourceAttrSet(tfNode, "name"),
					resource.TestCheckResourceAttrSet(tfNode, "agent.name"),
					resource.TestCheckResourceAttrSet(tfNode, "agent.status"),
					resource.TestCheckResourceAttrSet(tfNode, "agent.version"),
					resource.TestCheckResourceAttrSet(tfNode, "agent.enabled"),
					resource.TestCheckResourceAttrSet(tfNode, "properties.%"),
					checkDeploymentTargetTagsLive(groupID, targetID, first),
				),
			},
			{
				Config:             hclDeploymentTarget(groupID, targetID, first),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclDeploymentTarget(groupID, targetID, second),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "tags.#", "1"),
					resource.TestCheckTypeSetElemAttr(tfNode, "tags.*", second[0]),
					checkDeploymentTargetTagsLive(groupID, targetID, second),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources[tfNode]
					if !ok {
						return "", fmt.Errorf("resource %s not found in state", tfNode)
					}
					return fmt.Sprintf("%s/%d/%d", rs.Primary.Attributes["project_id"], groupID, targetID), nil
				},
			},
		},
	})
}

// checkDeploymentTargetTagsLive asserts the tags the service holds and captures
// the API response as live evidence.
func checkDeploymentTargetTagsLive(groupID, targetID int, want []string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %v", err)
		}
		project := SharedFixtureProjectName
		machine, err := clients.TaskAgentClient.GetDeploymentTarget(context.Background(), taskagent.GetDeploymentTargetArgs{
			Project: &project, DeploymentGroupId: &groupID, TargetId: &targetID,
		})
		if err != nil {
			return fmt.Errorf("reading deployment target %d: %v", targetID, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-deployment-target",
			fmt.Sprintf("%s/%s/_apis/distributedtask/deploymentgroups/%d/targets/%d?api-version=7.1-preview.1",
				os.Getenv("AZDO_ORG_SERVICE_URL"), project, groupID, targetID), machine)
		var got []string
		if machine.Tags != nil {
			got = *machine.Tags
		}
		if len(got) != len(want) {
			return fmt.Errorf("the service holds tags %v, want %v", got, want)
		}
		held := map[string]bool{}
		for _, tag := range got {
			held[tag] = true
		}
		for _, tag := range want {
			if !held[tag] {
				return fmt.Errorf("the service holds tags %v, want %v", got, want)
			}
		}
		return nil
	}
}

// checkDeploymentTargetDestroyed asserts the registration is gone after destroy.
func checkDeploymentTargetDestroyed(groupID, targetID int) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %v", err)
		}
		return testutils.EventuallyGone(func() error {
			project := SharedFixtureProjectName
			_, err := clients.TaskAgentClient.GetDeploymentTarget(context.Background(), taskagent.GetDeploymentTargetArgs{
				Project: &project, DeploymentGroupId: &groupID, TargetId: &targetID,
			})
			if err == nil {
				return fmt.Errorf("deployment target %d should have been removed", targetID)
			}
			if utils.ResponseWasNotFound(err) {
				return nil
			}
			return fmt.Errorf("reading deployment target %d: %v", targetID, err)
		})
	}
}

func hclDeploymentTarget(groupID, targetID int, tags []string) string {
	quoted := ""
	for i, tag := range tags {
		if i > 0 {
			quoted += ", "
		}
		quoted += strconv.Quote(tag)
	}
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_deployment_target" "test" {
  project_id          = data.betterado_project.project.id
  deployment_group_id = %[2]d
  target_id           = %[3]d
  tags                = [%[4]s]
}
`, SharedFixtureProjectName, groupID, targetID, quoted)
}
