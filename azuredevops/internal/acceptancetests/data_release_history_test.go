//go:build (all || data_release_history) && !exclude_data_release_history

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseruntimereads"
)

// TestAccDataReleaseHistory_Basic reads the change history of a release through
// data.betterado_release_history. Terraform cannot create a release, so the test creates one through
// the SDK and removes it with its definition when the test ends.
//
//  1. read: the data source reports the revisions the API reports.
//  2. idempotency: a re-plan produces no diff.
//  3. destroy: the data source leaves the release in place.
func TestAccDataReleaseHistory_Basic(t *testing.T) {
	fixture := releaseRuntimeAccSetup(t, releaseRuntimeAccOptions{})
	tfDataNode := "data.betterado_release_history.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseRuntimeAccCheckReleaseKept(fixture),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseHistory(fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "project_id", fixture.ProjectID),
					resource.TestCheckResourceAttr(tfDataNode, "release_id", strconv.Itoa(fixture.ReleaseID)),
					checkDataReleaseHistoryMatchesAPI(tfDataNode, fixture),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseHistory(fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkDataReleaseHistoryMatchesAPI compares the data source with the history as the API returns it
// and captures the API response as live evidence.
func checkDataReleaseHistoryMatchesAPI(tfDataNode string, fixture releaseRuntimeAccFixture) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[tfDataNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfDataNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		history, err := clients.ReleaseRuntimeReadsClient.GetReleaseHistory(context.Background(), releaseruntimereads.GetReleaseHistoryArgs{Project: &fixture.ProjectID, ReleaseId: &fixture.ReleaseID})
		if err != nil {
			return err
		}
		if history == nil || len(*history) == 0 {
			return fmt.Errorf("the API reports no history for the release %d it just created", fixture.ReleaseID)
		}
		if got, want := ds.Primary.Attributes["revisions.#"], strconv.Itoa(len(*history)); got != want {
			return fmt.Errorf("revisions.# = %s, the API reports %s", got, want)
		}
		first := (*history)[0]
		if first.ChangeType == nil || first.ChangedDate == nil {
			return fmt.Errorf("the first API revision lacks changeType or changedDate: %+v", first)
		}
		for attr, want := range map[string]string{
			"revisions.0.change_type":  *first.ChangeType,
			"revisions.0.changed_date": first.ChangedDate.Time.Format("2006-01-02T15:04:05Z07:00"),
		} {
			if got := ds.Primary.Attributes[attr]; got != want {
				return fmt.Errorf("%s = %q, the API says %q", attr, got, want)
			}
		}
		url := fmt.Sprintf("%s/%s/_apis/release/releases/%d/history?api-version=7.1", releaseRuntimeAccVsrmURL(), fixture.ProjectID, fixture.ReleaseID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-history", url, history)
		return nil
	}
}

func hclDataReleaseHistory(fixture releaseRuntimeAccFixture) string {
	return fmt.Sprintf(`
data "betterado_release_history" "test" {
  project_id = %[1]q
  release_id = %[2]d
}
`, fixture.ProjectID, fixture.ReleaseID)
}
