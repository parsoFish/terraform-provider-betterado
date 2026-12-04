//go:build (all || data_deployment_target) && !exclude_data_deployment_target

package acceptancetests

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDeploymentTargetDataSource_basic reads a registered deployment target
// by id and by name. It only reads: the target is left as it is.
func TestAccDeploymentTargetDataSource_basic(t *testing.T) {
	groupID, targetID := deploymentTargetAccIDs(t)
	byID, byName := "data.betterado_deployment_target.by_id", "data.betterado_deployment_target.by_name"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDeploymentTargetDataSource(groupID, targetID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(byID, "id", fmt.Sprint(targetID)),
					resource.TestCheckResourceAttr(byID, "target_id", fmt.Sprint(targetID)),
					resource.TestCheckResourceAttrSet(byID, "name"),
					resource.TestCheckResourceAttrSet(byID, "tags.#"),
					resource.TestCheckResourceAttrSet(byID, "agent.status"),
					resource.TestCheckResourceAttrSet(byID, "agent.version"),
					resource.TestCheckResourceAttrSet(byID, "properties.%"),
					resource.TestCheckResourceAttrPair(byName, "target_id", byID, "target_id"),
					resource.TestCheckResourceAttrPair(byName, "agent.id", byID, "agent.id"),
					captureDeploymentTargetDataEvidence(groupID, targetID),
				),
			},
			{
				Config:             hclDeploymentTargetDataSource(groupID, targetID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// captureDeploymentTargetDataEvidence records the API response the data source reads.
func captureDeploymentTargetDataEvidence(groupID, targetID int) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %v", err)
		}
		project := SharedFixtureProjectName
		machine, err := clients.TaskAgentClient.GetDeploymentTarget(clients.Ctx, taskagent.GetDeploymentTargetArgs{
			Project: &project, DeploymentGroupId: &groupID, TargetId: &targetID,
		})
		if err != nil {
			return fmt.Errorf("reading deployment target %d: %v", targetID, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-deployment-target",
			fmt.Sprintf("%s/%s/_apis/distributedtask/deploymentgroups/%d/targets/%d?api-version=7.1-preview.1",
				os.Getenv("AZDO_ORG_SERVICE_URL"), project, groupID, targetID), machine)
		return nil
	}
}

func hclDeploymentTargetDataSource(groupID, targetID int) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_deployment_target" "by_id" {
  project_id          = data.betterado_project.project.id
  deployment_group_id = %[2]d
  target_id           = %[3]d
}

data "betterado_deployment_target" "by_name" {
  project_id          = data.betterado_project.project.id
  deployment_group_id = %[2]d
  name                = data.betterado_deployment_target.by_id.name
}
`, SharedFixtureProjectName, groupID, targetID)
}
