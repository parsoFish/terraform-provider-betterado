//go:build (all || data_release_agent_artifacts) && !exclude_data_release_agent_artifacts

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseinstancereads"
)

// TestAccDataReleaseAgentArtifacts_Basic reads the agent artifact definitions of a release through
// data.betterado_release_agent_artifacts. Terraform cannot create a release, so the test creates one
// through the SDK and removes it with its definition when the test ends. The release has no artifact
// (the shared project holds no build to take a version from), so the list is empty; the mapping of
// artifact fields is covered by the unit tests.
//
//  1. read: the data source lists what the API lists (nothing) and reports its ID.
//  2. idempotency: a re-plan produces no diff.
//  3. destroy: the data source leaves the release in place.
func TestAccDataReleaseAgentArtifacts_Basic(t *testing.T) {
	fixture := releaseInstanceAccSetup(t, false)
	tfDataNode := "data.betterado_release_agent_artifacts.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseInstanceAccCheckReleaseKept(fixture),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseAgentArtifacts(fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "release_id", strconv.Itoa(fixture.ReleaseID)),
					resource.TestCheckResourceAttr(tfDataNode, "id", fmt.Sprintf("release-agent-artifacts-%s-%d", fixture.ProjectID, fixture.ReleaseID)),
					resource.TestCheckResourceAttrSet(tfDataNode, "artifacts.#"),
					checkDataReleaseAgentArtifactsMatchAPI(tfDataNode, fixture),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseAgentArtifacts(fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkDataReleaseAgentArtifactsMatchAPI compares the listing with the API's, and captures the API
// response as live evidence.
func checkDataReleaseAgentArtifactsMatchAPI(tfDataNode string, fixture releaseInstanceAccFixture) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[tfDataNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfDataNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		artifacts, err := clients.ReleaseInstanceReadsClient.GetAgentArtifactDefinitions(context.Background(), releaseinstancereads.GetAgentArtifactDefinitionsArgs{
			Project: &fixture.ProjectID, ReleaseId: &fixture.ReleaseID,
		})
		if err != nil {
			return err
		}
		if artifacts == nil {
			return fmt.Errorf("the API returned no list for the agent artifacts of release %d", fixture.ReleaseID)
		}
		if got, want := ds.Primary.Attributes["artifacts.#"], strconv.Itoa(len(*artifacts)); got != want {
			return fmt.Errorf("artifacts.# = %q, the API lists %s", got, want)
		}
		for i, artifact := range *artifacts {
			if artifact.Alias != nil {
				if got := ds.Primary.Attributes[fmt.Sprintf("artifacts.%d.alias", i)]; got != *artifact.Alias {
					return fmt.Errorf("artifacts.%d.alias = %q, the API says %q", i, got, *artifact.Alias)
				}
			}
		}
		url := fmt.Sprintf("%s/%s/_apis/release/releases/%d/agentartifacts?api-version=7.1", releaseInstanceAccVsrmURL(), fixture.ProjectID, fixture.ReleaseID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-agent-artifacts", url, artifacts)
		return nil
	}
}

func hclDataReleaseAgentArtifacts(fixture releaseInstanceAccFixture) string {
	return fmt.Sprintf(`
data "betterado_release_agent_artifacts" "test" {
  project_id = %[1]q
  release_id = %[2]d
}
`, fixture.ProjectID, fixture.ReleaseID)
}
