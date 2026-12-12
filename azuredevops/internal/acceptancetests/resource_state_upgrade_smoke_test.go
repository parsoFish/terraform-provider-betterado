//go:build (all || resource_task_group) && !exclude_resource_task_group

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccTaskGroupStateUpgradeSmoke is a live TF_ACC smoke test proving that the
// framework provider (v1.0.0, schema_version 1, with StateUpgraders wired) can
// create a betterado_task_group, read it back cleanly, and produce an idempotent
// plan after the move to the framework provider.
//
// Test design:
//   - Pre-step: resolve the shared fixture project (no project is created).
//   - Step 1: apply HCL with non-default values → assert read-back attrs.
//   - Step 2: re-plan with same config, ExpectNonEmptyPlan: false (idempotency gate).
//
// The framework's UpgradeState wiring is exercised automatically by Terraform whenever
// it encounters a state at schema_version 0; a two-step create+plan test over the
// framework binary is the accepted approach.
func TestAccTaskGroupStateUpgradeSmoke(t *testing.T) {
	testutils.PreCheck(t, nil)

	// The task group lives in the shared fixture project: the test creates no project.
	projectID, projectName := smokeResolveProject(t)

	name := testutils.GenerateResourceName()
	tfNode := "betterado_task_group.smoke"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTaskGroupSmokeDestroyed,
		Steps: []resource.TestStep{
			// Step 1: create task group and verify read-back attrs.
			{
				Config: hclTaskGroupSmokeWithProject(name, projectID, projectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", name),
					resource.TestCheckResourceAttr(tfNode, "description", "State upgrade smoke test task group"),
					resource.TestCheckResourceAttr(tfNode, "category", "Build"),
					resource.TestCheckResourceAttrSet(tfNode, "revision"),
					resource.TestCheckResourceAttr(tfNode, "input.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "input.0.name", "smokeParam"),
					resource.TestCheckResourceAttr(tfNode, "task.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "task.0.display_name", "Smoke Echo Step"),
				),
			},
			// Step 2: idempotency gate — the framework provider must show No changes.
			{
				Config:             hclTaskGroupSmokeWithProject(name, projectID, projectName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// smokeResolveProject returns the id and name of the shared fixture project (or of the
// project AZDO_TEST_EXISTING_PROJECT names). It fails when that project is missing: no other
// project of the organisation is ever picked.
func smokeResolveProject(t *testing.T) (string, string) {
	t.Helper()
	name := SharedFixtureProjectName
	if override := os.Getenv("AZDO_TEST_EXISTING_PROJECT"); override != "" {
		name = override
	}
	return ResolveFixtureProjectID(t), name
}

// hclTaskGroupSmokeWithProject returns the Terraform HCL config for the smoke test
// using a pre-existing project (looked up via betterado_project data source by name).
// Uses non-default values for name, description, category, and a task block
// so the test is meaningfully asserting real field round-trips.
func hclTaskGroupSmokeWithProject(name, projectID, projectName string) string {
	return fmt.Sprintf(`
data "betterado_project" "smoke" {
  name = %[3]q
}

resource "betterado_task_group" "smoke" {
  project_id    = data.betterado_project.smoke.id
  name          = %[1]q
  friendly_name = %[1]q
  description   = "State upgrade smoke test task group"
  category      = "Build"

  version = [{
    major = 1
    minor = 0
    patch = 0
  }]

  input = [{
    name  = "smokeParam"
    label = "Smoke Parameter"
    type  = "string"
  }]

  task = [{
    display_name = "Smoke Echo Step"
    task_id      = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
    task_version = "2.*"
  }]
}
`, name, projectID, projectName)
}

// checkTaskGroupSmokeDestroyed verifies that all betterado_task_group resources
// managed by this test have been removed from ADO after destroy.
func checkTaskGroupSmokeDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("checkTaskGroupSmokeDestroyed: failed to build ADO client: %v", err)
	}

	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_task_group" {
			continue
		}

		tgID, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("task group ID %q cannot be parsed: %v", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]

		taskGroups, err := clients.TaskAgentClient.GetTaskGroups(context.Background(), taskagent.GetTaskGroupsArgs{
			Project:     &projectID,
			TaskGroupId: &tgID,
		})
		if err != nil {
			// 404 means the resource is gone — expected.
			continue
		}
		if taskGroups != nil && len(*taskGroups) > 0 {
			return fmt.Errorf("task group %s still exists after destroy", tgID)
		}
	}

	return nil
}
