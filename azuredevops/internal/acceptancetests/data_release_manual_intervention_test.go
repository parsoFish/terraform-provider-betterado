//go:build (all || data_release_manual_intervention) && !exclude_data_release_manual_intervention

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

// TestAccDataReleaseManualIntervention_Basic reads one manual intervention through
// data.betterado_release_manual_intervention. The test creates a release whose started stage raises a
// pending intervention (an agentless Manual Intervention task, no agent) and removes the release with
// its definition when the test ends.
//
//  1. read: the data source reports the intervention the API reports.
//  2. idempotency: a re-plan produces no diff.
//  3. destroy: the data source leaves the release in place.
func TestAccDataReleaseManualIntervention_Basic(t *testing.T) {
	fixture := releaseRuntimeAccSetup(t, releaseRuntimeAccOptions{StartStage: true})
	tfDataNode := "data.betterado_release_manual_intervention.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseRuntimeAccCheckReleaseKept(fixture),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseManualIntervention(fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "manual_intervention_id", strconv.Itoa(fixture.InterventionID)),
					resource.TestCheckResourceAttr(tfDataNode, "status", "pending"),
					resource.TestCheckResourceAttr(tfDataNode, "instructions", releaseRuntimeAccInstructions),
					resource.TestCheckResourceAttr(tfDataNode, "release_definition_id", strconv.Itoa(fixture.DefinitionID)),
					resource.TestCheckResourceAttr(tfDataNode, "release_environment_id", strconv.Itoa(fixture.EnvironmentID)),
					resource.TestCheckResourceAttr(tfDataNode, "release_environment_name", releaseRuntimeAccStageName),
					resource.TestCheckResourceAttrSet(tfDataNode, "name"),
					resource.TestCheckResourceAttrSet(tfDataNode, "created_on"),
					resource.TestCheckResourceAttrSet(tfDataNode, "task_instance_id"),
					checkDataReleaseManualInterventionMatchesAPI(tfDataNode, fixture),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseManualIntervention(fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkDataReleaseManualInterventionMatchesAPI compares the data source with the intervention as the
// API returns it and captures the API response as live evidence.
func checkDataReleaseManualInterventionMatchesAPI(tfDataNode string, fixture releaseRuntimeAccFixture) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[tfDataNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfDataNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		mi, err := clients.ReleaseClient.GetManualIntervention(context.Background(), releaseapi.GetManualInterventionArgs{
			Project: &fixture.ProjectID, ReleaseId: &fixture.ReleaseID, ManualInterventionId: &fixture.InterventionID,
		})
		if err != nil {
			return err
		}
		if mi == nil || mi.Name == nil || mi.TaskInstanceId == nil || mi.CreatedOn == nil {
			return fmt.Errorf("the API intervention lacks name, taskInstanceId or createdOn: %+v", mi)
		}
		for attr, want := range map[string]string{
			"name":             *mi.Name,
			"task_instance_id": mi.TaskInstanceId.String(),
			"created_on":       mi.CreatedOn.Time.Format("2006-01-02T15:04:05Z07:00"),
		} {
			if got := ds.Primary.Attributes[attr]; got != want {
				return fmt.Errorf("%s = %q, the API says %q", attr, got, want)
			}
		}
		url := fmt.Sprintf("%s/%s/_apis/release/releases/%d/manualInterventions/%d?api-version=7.1", releaseRuntimeAccVsrmURL(), fixture.ProjectID, fixture.ReleaseID, fixture.InterventionID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-manual-intervention", url, mi)
		return nil
	}
}

func hclDataReleaseManualIntervention(fixture releaseRuntimeAccFixture) string {
	return fmt.Sprintf(`
data "betterado_release_manual_intervention" "test" {
  project_id             = %[1]q
  release_id             = %[2]d
  manual_intervention_id = %[3]d
}
`, fixture.ProjectID, fixture.ReleaseID, fixture.InterventionID)
}
