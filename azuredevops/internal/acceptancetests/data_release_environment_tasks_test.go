//go:build (all || data_release_environment_tasks) && !exclude_data_release_environment_tasks

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasetracking"
)

// TestAccDataReleaseEnvironmentTasks_Basic lists the tasks of a stage of a release through
// data.betterado_release_environment_tasks. Terraform cannot create a release or deploy it, so the test
// creates a definition with one agentless stage (automated approvals: no agent, no person; one Delay task)
// and a release through the SDK, starts the stage and waits for it to succeed. The definition, and with it the
// release, is removed when the test ends.
//
//  1. read: the Delay task, compared with the API's listing.
//  2. idempotency: a re-plan produces no diff.
//  3. attempt: the tasks of attempt 1 are the same listing.
//  4. deploy phase: the listing of the stage's deploy phase is the API's (the service lists no task for an
//     agentless phase, so it is empty).
//  5. error: a release that does not exist is reported.
//  6. destroy: the data source leaves the definition in place.
func TestAccDataReleaseEnvironmentTasks_Basic(t *testing.T) {
	fixture := releaseTrackingAccSetup(t, true)
	tfDataNode := "data.betterado_release_environment_tasks.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseTrackingAccCheckDefinitionKept(fixture),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseEnvironmentTasks(fixture, fixture.ReleaseID, "null", "null"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "id", fmt.Sprintf("release-environment-tasks-%s-%d-%d", fixture.ProjectID, fixture.ReleaseID, fixture.EnvironmentID)),
					resource.TestCheckResourceAttrSet(tfDataNode, "tasks.#"),
					checkDataReleaseEnvironmentTasksHoldDelay(tfDataNode),
					checkDataReleaseEnvironmentTasksMatchAPI(tfDataNode, fixture, nil),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseEnvironmentTasks(fixture, fixture.ReleaseID, "null", "null"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclDataReleaseEnvironmentTasks(fixture, fixture.ReleaseID, "null", "1"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "attempt_id", "1"),
					checkDataReleaseEnvironmentTasksHoldDelay(tfDataNode),
				),
			},
			{
				Config: hclDataReleaseEnvironmentTasks(fixture, fixture.ReleaseID, "1", "null"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "deploy_phase_id", "1"),
					checkDataReleaseEnvironmentTasksMatchAPI(tfDataNode, fixture, releaseTrackingInt(1)),
				),
			},
			{
				Config:      hclDataReleaseEnvironmentTasks(fixture, fixture.ReleaseID+1000000, "null", "null"),
				ExpectError: releaseTrackingAccDoesNotExist,
			},
		},
	})
}

// checkDataReleaseEnvironmentTasksHoldDelay asserts one of the tasks is the succeeded Delay task of the fixture.
func checkDataReleaseEnvironmentTasksHoldDelay(tfDataNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		count, err := strconv.Atoi(mustReleaseTrackingAttr(s, tfDataNode, "tasks.#"))
		if err != nil {
			return fmt.Errorf("tasks.# is not a number: %w", err)
		}
		for i := 0; i < count; i++ {
			prefix := fmt.Sprintf("tasks.%d.", i)
			if mustReleaseTrackingAttr(s, tfDataNode, prefix+"task_name") == "Delay" {
				if status := mustReleaseTrackingAttr(s, tfDataNode, prefix+"status"); status != "succeeded" {
					return fmt.Errorf("the Delay task has status %q, want succeeded", status)
				}
				if mustReleaseTrackingAttr(s, tfDataNode, prefix+"task_id") != "28782b92-5e8e-4458-9751-a71cd1492bae" {
					return fmt.Errorf("the Delay task's task_id is %q", mustReleaseTrackingAttr(s, tfDataNode, prefix+"task_id"))
				}
				if mustReleaseTrackingAttr(s, tfDataNode, prefix+"start_time") == "" || mustReleaseTrackingAttr(s, tfDataNode, prefix+"finish_time") == "" {
					return fmt.Errorf("the Delay task has no start or finish time")
				}
				return nil
			}
		}
		return fmt.Errorf("none of the %d tasks is the Delay task", count)
	}
}

// checkDataReleaseEnvironmentTasksMatchAPI compares the listing with the API's, and captures the API response as
// live evidence.
func checkDataReleaseEnvironmentTasksMatchAPI(tfDataNode string, fixture releaseTrackingAccFixture, deployPhaseID *int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		tasks, err := clients.ReleaseTrackingClient.GetEnvironmentTasks(context.Background(), releasetracking.GetEnvironmentTasksArgs{
			Project: &fixture.ProjectID, ReleaseID: &fixture.ReleaseID, EnvironmentID: &fixture.EnvironmentID, DeployPhaseID: deployPhaseID,
		})
		if err != nil {
			return err
		}
		if got, want := mustReleaseTrackingAttr(s, tfDataNode, "tasks.#"), strconv.Itoa(len(tasks)); got != want {
			return fmt.Errorf("tasks.# = %q, the API lists %s", got, want)
		}
		url := fmt.Sprintf("%s/%s/_apis/release/releases/%d/environments/%d/tasks?api-version=7.1", releaseTrackingAccVsrmURL(), fixture.ProjectID, fixture.ReleaseID, fixture.EnvironmentID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-environment-tasks", url, tasks)
		return nil
	}
}

func releaseTrackingInt(v int) *int { return &v }

// hclDataReleaseEnvironmentTasks lists the tasks of the fixture's stage; deployPhase and attempt are HCL
// values ("null" leaves the selector unset).
func hclDataReleaseEnvironmentTasks(fixture releaseTrackingAccFixture, releaseID int, deployPhase, attempt string) string {
	return fmt.Sprintf(`
data "betterado_release_environment_tasks" "test" {
  project_id      = %[1]q
  release_id      = %[2]d
  environment_id  = %[3]d
  deploy_phase_id = %[4]s
  attempt_id      = %[5]s
}
`, fixture.ProjectID, releaseID, fixture.EnvironmentID, deployPhase, attempt)
}
