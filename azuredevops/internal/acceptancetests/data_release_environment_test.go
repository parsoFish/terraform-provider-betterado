//go:build (all || data_release_environment) && !exclude_data_release_environment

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

// TestAccDataReleaseEnvironment_Basic reads a stage of a release through data.betterado_release_environment.
// Terraform cannot create a release or deploy it, so the test creates a definition with one agentless stage
// (automated approvals: no agent, no person) and a release through the SDK, starts the stage and waits for it
// to succeed. The definition, and with it the release, is removed when the test ends.
//
//  1. read: the stage and its one deployment attempt, compared with the API's.
//  2. idempotency: a re-plan produces no diff.
//  3. error: a stage that does not exist is reported.
//  4. destroy: the data source leaves the definition in place.
func TestAccDataReleaseEnvironment_Basic(t *testing.T) {
	fixture := releaseTrackingAccSetup(t, true)
	tfDataNode := "data.betterado_release_environment.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseTrackingAccCheckDefinitionKept(fixture),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseEnvironment(fixture, fixture.EnvironmentID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "id", fmt.Sprintf("release-environment-%s-%d-%d", fixture.ProjectID, fixture.ReleaseID, fixture.EnvironmentID)),
					resource.TestCheckResourceAttr(tfDataNode, "name", releaseTrackingAccStageName),
					resource.TestCheckResourceAttr(tfDataNode, "status", "succeeded"),
					resource.TestCheckResourceAttr(tfDataNode, "rank", "1"),
					resource.TestCheckResourceAttr(tfDataNode, "definition_environment_id", strconv.Itoa(fixture.DefinitionEnvironmentID)),
					resource.TestCheckResourceAttr(tfDataNode, "release_definition_id", strconv.Itoa(fixture.DefinitionID)),
					resource.TestCheckResourceAttrSet(tfDataNode, "release_name"),
					resource.TestCheckResourceAttrSet(tfDataNode, "release_definition_name"),
					resource.TestCheckResourceAttrSet(tfDataNode, "created_on"),
					resource.TestCheckResourceAttrSet(tfDataNode, "modified_on"),
					resource.TestCheckResourceAttrSet(tfDataNode, "owner"),
					resource.TestCheckResourceAttr(tfDataNode, "deploy_steps.#", "1"),
					resource.TestCheckResourceAttr(tfDataNode, "deploy_steps.0.deployment_id", strconv.Itoa(fixture.DeploymentID)),
					resource.TestCheckResourceAttr(tfDataNode, "deploy_steps.0.attempt", "1"),
					resource.TestCheckResourceAttr(tfDataNode, "deploy_steps.0.status", "succeeded"),
					resource.TestCheckResourceAttr(tfDataNode, "deploy_steps.0.reason", "manual"),
					resource.TestCheckResourceAttr(tfDataNode, "deploy_steps.0.has_started", "true"),
					checkDataReleaseEnvironmentMatchesAPI(tfDataNode, fixture),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseEnvironment(fixture, fixture.EnvironmentID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config:      hclDataReleaseEnvironment(fixture, fixture.EnvironmentID+1000000),
				ExpectError: releaseTrackingAccDoesNotExist,
			},
		},
	})
}

// checkDataReleaseEnvironmentMatchesAPI compares the data source with the API's answer, and captures the API
// response as live evidence.
func checkDataReleaseEnvironmentMatchesAPI(tfDataNode string, fixture releaseTrackingAccFixture) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		environment, err := clients.ReleaseClient.GetReleaseEnvironment(context.Background(), releaseapi.GetReleaseEnvironmentArgs{
			Project: &fixture.ProjectID, ReleaseId: &fixture.ReleaseID, EnvironmentId: &fixture.EnvironmentID,
		})
		if err != nil {
			return err
		}
		if environment == nil || environment.Status == nil || environment.DeploySteps == nil {
			return fmt.Errorf("the API returned an incomplete environment: %+v", environment)
		}
		if got := mustReleaseTrackingAttr(s, tfDataNode, "status"); got != string(*environment.Status) {
			return fmt.Errorf("status = %q, the API says %q", got, *environment.Status)
		}
		if got, want := mustReleaseTrackingAttr(s, tfDataNode, "deploy_steps.#"), strconv.Itoa(len(*environment.DeploySteps)); got != want {
			return fmt.Errorf("deploy_steps.# = %q, the API lists %s", got, want)
		}
		url := fmt.Sprintf("%s/%s/_apis/release/releases/%d/environments/%d?api-version=7.1", releaseTrackingAccVsrmURL(), fixture.ProjectID, fixture.ReleaseID, fixture.EnvironmentID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-environment", url, environment)
		return nil
	}
}

func hclDataReleaseEnvironment(fixture releaseTrackingAccFixture, environmentID int) string {
	return fmt.Sprintf(`
data "betterado_release_environment" "test" {
  project_id     = %[1]q
  release_id     = %[2]d
  environment_id = %[3]d
}
`, fixture.ProjectID, fixture.ReleaseID, environmentID)
}
