//go:build (all || data_project_features) && !exclude_data_project_features

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/core"
)

// TestAccDataProjectFeatures_basic reads the feature states of the standing-demo
// fixture project after a resource has disabled two of them, and checks every
// state the data source reports against the live API.
func TestAccDataProjectFeatures_basic(t *testing.T) {
	testutils.PreCheck(t, nil)
	projectID := resolveStandingDemoProjectID(t)
	projectFeaturesAccRequireRestorable(t, projectID)

	dataNode := "data.betterado_project_features.test"

	// Serial, not parallel: the resource test toggles the same project's features.
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             projectFeaturesAccCheckRestored(projectID),
		Steps: []resource.TestStep{
			{
				Config: hclProjectFeaturesData(projectID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dataNode, "id", projectID),
					resource.TestCheckResourceAttr(dataNode, "project_id", projectID),
					resource.TestCheckResourceAttr(dataNode, "features.artifacts", "disabled"),
					resource.TestCheckResourceAttr(dataNode, "features.boards", "disabled"),
					resource.TestCheckResourceAttrSet(dataNode, "features.repositories"),
					resource.TestCheckResourceAttrSet(dataNode, "features.pipelines"),
					resource.TestCheckResourceAttrSet(dataNode, "features.testplans"),
					projectFeaturesAccCheckDataMatchesAPI(dataNode),
				),
			},
			{
				Config:             hclProjectFeaturesData(projectID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// projectFeaturesAccCheckDataMatchesAPI compares every feature the data source
// reports with the live API and records the API response as live evidence.
func projectFeaturesAccCheckDataMatchesAPI(dataNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[dataNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", dataNode)
		}
		projectID := rs.Primary.ID
		clients, err := projectFeaturesAccClientsE()
		if err != nil {
			return err
		}
		states, err := core.GetProjectFeatureStatesForEvidence(context.Background(), clients, projectID)
		if err != nil {
			return err
		}
		if len(states) == 0 {
			return fmt.Errorf("the API reported no feature states for project %s", projectID)
		}
		for name, state := range states {
			key := "features." + string(name)
			if got := rs.Primary.Attributes[key]; got != string(state) {
				return fmt.Errorf("%s is %q in state, the API reports %q", key, got, state)
			}
		}
		apiURL := fmt.Sprintf("%s/_apis/FeatureManagement/FeatureStatesQuery/host/project/%s?api-version=7.1",
			os.Getenv("AZDO_ORG_SERVICE_URL"), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-project_features", apiURL, states)
		return nil
	}
}

func hclProjectFeaturesData(projectID string) string {
	return fmt.Sprintf(`
resource "betterado_project_features" "test" {
  project_id = %[1]q
  features = {
    "artifacts" = "disabled"
    "boards"    = "disabled"
  }
}

data "betterado_project_features" "test" {
  project_id = %[1]q
  depends_on = [betterado_project_features.test]
}
`, projectID)
}
