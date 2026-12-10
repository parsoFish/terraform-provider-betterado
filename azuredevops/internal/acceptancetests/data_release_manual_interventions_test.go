//go:build (all || data_release_manual_interventions) && !exclude_data_release_manual_interventions

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataReleaseManualInterventions_Basic lists the manual interventions of a release through
// data.betterado_release_manual_interventions. The test creates a release whose started stage raises
// a pending intervention (an agentless Manual Intervention task, no agent) and removes the release
// with its definition when the test ends.
//
//  1. read: the data source reports the one intervention the API reports.
//  2. idempotency: a re-plan produces no diff.
//  3. destroy: the data source leaves the release in place.
func TestAccDataReleaseManualInterventions_Basic(t *testing.T) {
	fixture := releaseRuntimeAccSetup(t, releaseRuntimeAccOptions{StartStage: true})
	tfDataNode := "data.betterado_release_manual_interventions.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseRuntimeAccCheckReleaseKept(fixture),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseManualInterventions(fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "manual_interventions.#", "1"),
					resource.TestCheckResourceAttr(tfDataNode, "manual_interventions.0.id", strconv.Itoa(fixture.InterventionID)),
					resource.TestCheckResourceAttr(tfDataNode, "manual_interventions.0.status", "pending"),
					resource.TestCheckResourceAttr(tfDataNode, "manual_interventions.0.instructions", releaseRuntimeAccInstructions),
					resource.TestCheckResourceAttr(tfDataNode, "manual_interventions.0.release_definition_id", strconv.Itoa(fixture.DefinitionID)),
					resource.TestCheckResourceAttr(tfDataNode, "manual_interventions.0.release_environment_id", strconv.Itoa(fixture.EnvironmentID)),
					resource.TestCheckResourceAttr(tfDataNode, "manual_interventions.0.release_environment_name", releaseRuntimeAccStageName),
					resource.TestCheckResourceAttrSet(tfDataNode, "manual_interventions.0.name"),
					resource.TestCheckResourceAttrSet(tfDataNode, "manual_interventions.0.created_on"),
					checkDataReleaseManualInterventionsMatchAPI(tfDataNode, fixture),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseManualInterventions(fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkDataReleaseManualInterventionsMatchAPI compares the data source with the interventions as the
// API returns them and captures the API response as live evidence.
func checkDataReleaseManualInterventionsMatchAPI(tfDataNode string, fixture releaseRuntimeAccFixture) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[tfDataNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfDataNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		list, err := clients.ReleaseClient.GetManualInterventions(context.Background(), releaseapi.GetManualInterventionsArgs{Project: &fixture.ProjectID, ReleaseId: &fixture.ReleaseID})
		if err != nil {
			return err
		}
		if list == nil || len(*list) != 1 || (*list)[0].Name == nil || (*list)[0].TaskInstanceId == nil {
			return fmt.Errorf("the API reports %+v, want one intervention with a name and a task instance", list)
		}
		mi := (*list)[0]
		for attr, want := range map[string]string{
			"manual_interventions.0.name":             *mi.Name,
			"manual_interventions.0.task_instance_id": mi.TaskInstanceId.String(),
		} {
			if got := ds.Primary.Attributes[attr]; got != want {
				return fmt.Errorf("%s = %q, the API says %q", attr, got, want)
			}
		}
		url := fmt.Sprintf("%s/%s/_apis/release/releases/%d/manualInterventions?api-version=7.1", releaseRuntimeAccVsrmURL(), fixture.ProjectID, fixture.ReleaseID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-manual-interventions", url, list)
		return nil
	}
}

func hclDataReleaseManualInterventions(fixture releaseRuntimeAccFixture) string {
	return fmt.Sprintf(`
data "betterado_release_manual_interventions" "test" {
  project_id = %[1]q
  release_id = %[2]d
}
`, fixture.ProjectID, fixture.ReleaseID)
}
