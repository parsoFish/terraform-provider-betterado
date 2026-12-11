//go:build (all || data_deployment_target) && !exclude_data_deployment_target

package acceptancetests

import (
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// Environment variables naming a registered deployment target the data source
// test may read. They are deliberately separate from the pair the resource test
// uses: that test's destroy removes its target's registration, so the two tests
// (both parallel) must never share one. The target here is only ever read.
const (
	deploymentTargetDataAccGroupEnv  = "AZDO_TEST_DEPLOYMENT_READ_GROUP_ID"
	deploymentTargetDataAccTargetEnv = "AZDO_TEST_DEPLOYMENT_READ_TARGET_ID"
)

// deploymentTargetDataAccIDs returns the group and target ids of the read-only
// fixture target, skipping the test when either is not supplied.
func deploymentTargetDataAccIDs(t *testing.T) (int, int) {
	t.Helper()
	groupRaw, targetRaw := os.Getenv(deploymentTargetDataAccGroupEnv), os.Getenv(deploymentTargetDataAccTargetEnv)
	if groupRaw == "" || targetRaw == "" {
		t.Skipf("%s / %s not set: a registered deployment target, distinct from the resource test's, is required", deploymentTargetDataAccGroupEnv, deploymentTargetDataAccTargetEnv)
	}
	groupID, groupErr := strconv.Atoi(groupRaw)
	targetID, targetErr := strconv.Atoi(targetRaw)
	if groupErr != nil || targetErr != nil {
		t.Fatalf("%s and %s must be integers", deploymentTargetDataAccGroupEnv, deploymentTargetDataAccTargetEnv)
	}
	return groupID, targetID
}

// TestAccDeploymentTargetDataSource_basic reads a registered deployment target
// by id and by name. It only reads: the target is left as it is, and it is a
// different target from the one TestAccDeploymentTarget_basic destroys.
func TestAccDeploymentTargetDataSource_basic(t *testing.T) {
	groupID, targetID := deploymentTargetDataAccIDs(t)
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
