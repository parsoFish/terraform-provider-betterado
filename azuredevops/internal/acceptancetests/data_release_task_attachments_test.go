//go:build (all || data_release_task_attachments) && !exclude_data_release_task_attachments

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// releaseRuntimeAccAttachmentType is the attachment type the test asks for; no task of the fixture
// adds one (an attachment needs a task running on an agent), so the list is empty.
const releaseRuntimeAccAttachmentType = "acceptance-summary"

// TestAccDataReleaseTaskAttachments_Basic lists the task attachments of a deployment attempt through
// data.betterado_release_task_attachments. The test creates a release whose started stage runs an
// agentless plan, reads the plan and attempt from the release, and removes the release with its
// definition when the test ends. An attachment can only be added by a task on an agent, so the live
// test proves the route, the arguments and the empty list; a populated list is covered by unit tests.
//
//  1. read: the data source accepts the plan and attempt of the live deployment and reports what the API reports.
//  2. idempotency: a re-plan produces no diff.
//  3. destroy: the data source leaves the release in place.
func TestAccDataReleaseTaskAttachments_Basic(t *testing.T) {
	fixture := releaseRuntimeAccSetup(t, releaseRuntimeAccOptions{StartStage: true})
	tfDataNode := "data.betterado_release_task_attachments.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseRuntimeAccCheckReleaseKept(fixture),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseTaskAttachments(fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "release_id", strconv.Itoa(fixture.ReleaseID)),
					resource.TestCheckResourceAttr(tfDataNode, "environment_id", strconv.Itoa(fixture.EnvironmentID)),
					resource.TestCheckResourceAttr(tfDataNode, "attempt_id", strconv.Itoa(fixture.AttemptID)),
					resource.TestCheckResourceAttr(tfDataNode, "plan_id", fixture.PlanID),
					resource.TestCheckResourceAttr(tfDataNode, "attachments.#", "0"),
					checkDataReleaseTaskAttachmentsMatchAPI(fixture),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseTaskAttachments(fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkDataReleaseTaskAttachmentsMatchAPI asks the API for the same attachments and captures the
// response as live evidence.
func checkDataReleaseTaskAttachmentsMatchAPI(fixture releaseRuntimeAccFixture) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		planID, err := uuid.Parse(fixture.PlanID)
		if err != nil {
			return err
		}
		attachmentType := releaseRuntimeAccAttachmentType
		attachments, err := clients.ReleaseClient.GetReleaseTaskAttachments(context.Background(), releaseapi.GetReleaseTaskAttachmentsArgs{
			Project: &fixture.ProjectID, ReleaseId: &fixture.ReleaseID, EnvironmentId: &fixture.EnvironmentID,
			AttemptId: &fixture.AttemptID, PlanId: &planID, Type: &attachmentType,
		})
		if err != nil {
			return err
		}
		if attachments == nil || len(*attachments) != 0 {
			return fmt.Errorf("the API reports %+v, the data source reported none", attachments)
		}
		url := fmt.Sprintf("%s/%s/_apis/release/releases/%d/environments/%d/attempts/%d/plan/%s/attachments/%s?api-version=7.1",
			releaseRuntimeAccVsrmURL(), fixture.ProjectID, fixture.ReleaseID, fixture.EnvironmentID, fixture.AttemptID, fixture.PlanID, attachmentType)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-task-attachments", url, attachments)
		return nil
	}
}

func hclDataReleaseTaskAttachments(fixture releaseRuntimeAccFixture) string {
	return fmt.Sprintf(`
data "betterado_release_task_attachments" "test" {
  project_id     = %[1]q
  release_id     = %[2]d
  environment_id = %[3]d
  attempt_id     = %[4]d
  plan_id        = %[5]q
  type           = %[6]q
}
`, fixture.ProjectID, fixture.ReleaseID, fixture.EnvironmentID, fixture.AttemptID, fixture.PlanID, releaseRuntimeAccAttachmentType)
}
