//go:build (all || data_release_deployments) && !exclude_data_release_deployments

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

// TestAccDataReleaseDeployments_Basic reads the deployment history of a release definition through
// data.betterado_release_deployments. Terraform cannot create a release or deploy it, so the test creates a
// definition with one agentless stage (automated approvals: no agent, no person) and a release through the
// SDK, starts the stage and waits for the deployment to succeed. The definition, and with it the release, is
// removed when the test ends.
//
//  1. read: the one deployment of the definition, compared field by field with the API's.
//  2. idempotency: a re-plan produces no diff.
//  3. filters, set to non-default values: succeeded deployments, newest attempts only, ascending, at most one.
//  4. a filter that matches nothing (failed deployments) lists nothing.
//  5. destroy: the data source leaves the definition in place.
func TestAccDataReleaseDeployments_Basic(t *testing.T) {
	fixture := releaseTrackingAccSetup(t, true)
	tfDataNode := "data.betterado_release_deployments.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseTrackingAccCheckDefinitionKept(fixture),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseDeployments(fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "id", "release-deployments-"+fixture.ProjectID),
					resource.TestCheckResourceAttr(tfDataNode, "deployments.#", "1"),
					resource.TestCheckResourceAttr(tfDataNode, "deployments.0.id", strconv.Itoa(fixture.DeploymentID)),
					resource.TestCheckResourceAttr(tfDataNode, "deployments.0.release_id", strconv.Itoa(fixture.ReleaseID)),
					resource.TestCheckResourceAttr(tfDataNode, "deployments.0.release_definition_id", strconv.Itoa(fixture.DefinitionID)),
					resource.TestCheckResourceAttr(tfDataNode, "deployments.0.release_environment_id", strconv.Itoa(fixture.EnvironmentID)),
					resource.TestCheckResourceAttr(tfDataNode, "deployments.0.release_environment_name", releaseTrackingAccStageName),
					resource.TestCheckResourceAttr(tfDataNode, "deployments.0.definition_environment_id", strconv.Itoa(fixture.DefinitionEnvironmentID)),
					resource.TestCheckResourceAttr(tfDataNode, "deployments.0.deployment_status", "succeeded"),
					resource.TestCheckResourceAttr(tfDataNode, "deployments.0.reason", "manual"),
					resource.TestCheckResourceAttr(tfDataNode, "deployments.0.attempt", "1"),
					resource.TestCheckResourceAttrSet(tfDataNode, "deployments.0.queued_on"),
					resource.TestCheckResourceAttrSet(tfDataNode, "deployments.0.completed_on"),
					resource.TestCheckResourceAttrSet(tfDataNode, "deployments.0.requested_by"),
					checkDataReleaseDeploymentsMatchAPI(tfDataNode, fixture),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseDeployments(fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclDataReleaseDeploymentsFiltered(fixture, "succeeded"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "deployments.#", "1"),
					resource.TestCheckResourceAttr(tfDataNode, "deployments.0.id", strconv.Itoa(fixture.DeploymentID)),
				),
			},
			{
				Config: hclDataReleaseDeploymentsFiltered(fixture, "failed"),
				Check:  resource.TestCheckResourceAttr(tfDataNode, "deployments.#", "0"),
			},
		},
	})
}

// checkDataReleaseDeploymentsMatchAPI compares the deployment with the API's, and captures the API response as
// live evidence.
func checkDataReleaseDeploymentsMatchAPI(tfDataNode string, fixture releaseTrackingAccFixture) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		listing, err := clients.ReleaseClient.GetDeployments(context.Background(), releaseapi.GetDeploymentsArgs{
			Project: &fixture.ProjectID, DefinitionId: &fixture.DefinitionID,
		})
		if err != nil {
			return err
		}
		if listing == nil || len(listing.Value) != 1 {
			return fmt.Errorf("the API lists %+v for the deployments of definition %d, want one", listing, fixture.DefinitionID)
		}
		deployment := listing.Value[0]
		if deployment.Id == nil || *deployment.Id != fixture.DeploymentID {
			return fmt.Errorf("the API's deployment is %v, the fixture's is %d", deployment.Id, fixture.DeploymentID)
		}
		if deployment.OperationStatus == nil {
			return fmt.Errorf("the API reports no operation status for deployment %d", fixture.DeploymentID)
		}
		if got := mustReleaseTrackingAttr(s, tfDataNode, "deployments.0.operation_status"); got != string(*deployment.OperationStatus) {
			return fmt.Errorf("deployments.0.operation_status = %q, the API says %q", got, *deployment.OperationStatus)
		}
		url := fmt.Sprintf("%s/%s/_apis/release/deployments?definitionId=%d&api-version=7.1", releaseTrackingAccVsrmURL(), fixture.ProjectID, fixture.DefinitionID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-deployments", url, listing.Value)
		return nil
	}
}

// hclDataReleaseDeployments lists the deployments of the fixture's definition.
func hclDataReleaseDeployments(fixture releaseTrackingAccFixture) string {
	return fmt.Sprintf(`
data "betterado_release_deployments" "test" {
  project_id            = %[1]q
  release_definition_id = %[2]d
}
`, fixture.ProjectID, fixture.DefinitionID)
}

// hclDataReleaseDeploymentsFiltered lists them again with every filter set to a non-default value.
func hclDataReleaseDeploymentsFiltered(fixture releaseTrackingAccFixture, status string) string {
	return fmt.Sprintf(`
data "betterado_release_deployments" "test" {
  project_id                = %[1]q
  release_definition_id     = %[2]d
  definition_environment_id = %[3]d
  deployment_status         = %[4]q
  latest_attempts_only      = true
  query_order               = "ascending"
  top                       = 1
}
`, fixture.ProjectID, fixture.DefinitionID, fixture.DefinitionEnvironmentID, status)
}
