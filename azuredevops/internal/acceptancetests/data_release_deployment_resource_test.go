//go:build (all || data_release_deployment_resource) && !exclude_data_release_deployment_resource

package acceptancetests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasetracking"
)

// releaseDeploymentResourceAccEnvVar names the deployment resource a person supplies for the happy-path
// test. A deployment tracking record exists only for a deployment-group target registered with a release
// pipeline; the organisation has none and Terraform cannot create one.
const releaseDeploymentResourceAccEnvVar = "AZDO_TEST_RELEASE_DEPLOYMENT_RESOURCE_ID"

// TestAccDataReleaseDeploymentResource_Basic reads a deployment tracking record through
// data.betterado_release_deployment_resource. It skips unless AZDO_TEST_RELEASE_DEPLOYMENT_RESOURCE_ID names
// the ID of an existing deployment resource of the shared fixture project.
//
//  1. read: the record, compared with the API's.
//  2. idempotency: a re-plan produces no diff.
func TestAccDataReleaseDeploymentResource_Basic(t *testing.T) {
	raw := os.Getenv(releaseDeploymentResourceAccEnvVar)
	if raw == "" {
		t.Skipf("%s not set: the organisation has no deployment resource and Terraform cannot create one", releaseDeploymentResourceAccEnvVar)
	}
	resourceID, err := strconv.Atoi(raw)
	if err != nil {
		t.Fatalf("%s must be a number: %v", releaseDeploymentResourceAccEnvVar, err)
	}
	tfDataNode := "data.betterado_release_deployment_resource.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseDeploymentResource(resourceID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "resource_id", raw),
					resource.TestCheckResourceAttrSet(tfDataNode, "json_content"),
					checkDataReleaseDeploymentResourceMatchesAPI(tfDataNode, resourceID),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseDeploymentResource(resourceID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDataReleaseDeploymentResource_NotFound reads a deployment resource that does not exist: the service
// answers 404 and the data source reports it as an error (a data source has no "gone"), so the route, its API
// version and its error mapping are exercised against the live service.
func TestAccDataReleaseDeploymentResource_NotFound(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclDataReleaseDeploymentResource(2000000000),
				ExpectError: releaseTrackingAccDoesNotExist,
			},
		},
	})
}

func checkDataReleaseDeploymentResourceMatchesAPI(tfDataNode string, resourceID int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfDataNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfDataNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		projectID := rs.Primary.Attributes["project_id"]
		body, err := clients.ReleaseTrackingClient.GetDeploymentResource(context.Background(), releasetracking.GetDeploymentResourceArgs{
			Project: &projectID, ResourceID: &resourceID,
		})
		if err != nil {
			return err
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, body); err != nil {
			return fmt.Errorf("the API's deployment resource is not JSON: %w", err)
		}
		if got := rs.Primary.Attributes["json_content"]; got != compact.String() {
			return fmt.Errorf("json_content = %q, the API says %q", got, compact.String())
		}
		url := fmt.Sprintf("%s/%s/_apis/DeploymentTracking/deploymentresources/%d?api-version=7.1-preview.1", releaseTrackingAccVsrmURL(), projectID, resourceID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-deployment-resource", url, string(body))
		return nil
	}
}

func hclDataReleaseDeploymentResource(resourceID int) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_release_deployment_resource" "test" {
  project_id  = data.betterado_project.project.id
  resource_id = %[2]d
}
`, SharedFixtureProjectName, resourceID)
}
