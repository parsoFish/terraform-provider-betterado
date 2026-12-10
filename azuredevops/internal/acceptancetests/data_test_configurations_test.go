//go:build (all || data_test_configurations) && !exclude_data_test_configurations

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataTestConfigurations_basic creates a test configuration and reads the project's
// configurations back: the new one (with its variable values) and the project's default one.
func TestAccDataTestConfigurations_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	ds := "data.betterado_test_configurations.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataTestConfigurations(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(ds, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrPair(ds, "project_id", "data.betterado_project.project", "id"),
					resource.TestCheckTypeSetElemNestedAttrs(ds, "configurations.*", map[string]string{
						"name":                 name,
						"description":          "created by an acceptance test",
						"is_default":           "false",
						"values.Browser":       "Firefox",
						"values.Screen Reader": "On",
					}),
					resource.TestCheckTypeSetElemAttrPair(ds, "configurations.*.id", "betterado_test_configuration.test", "id"),
					resource.TestCheckTypeSetElemNestedAttrs(ds, "configurations.*", map[string]string{"is_default": "true"}),
					dataTestConfigurationsCaptureEvidence("betterado_test_configuration.test"),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{Config: hclDataTestConfigurations(name), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func hclDataTestConfigurations(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[2]q
}

resource "betterado_test_configuration" "test" {
  project_id  = data.betterado_project.project.id
  name        = %[1]q
  description = "created by an acceptance test"
  values = {
    "Browser"       = "Firefox"
    "Screen Reader" = "On"
  }
}

data "betterado_test_configurations" "test" {
  project_id = data.betterado_project.project.id
  depends_on = [betterado_test_configuration.test]
}
`, name, SharedFixtureProjectName)
}

// dataTestConfigurationsCaptureEvidence records the live list GET once the resource exists.
func dataTestConfigurationsCaptureEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("resource %s not found in state", node)
		}
		projectID := rs.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building the direct client: %w", err)
		}
		configs, err := clients.TestPlanClient.GetTestConfigurations(context.Background(), testplan.GetTestConfigurationsArgs{Project: &projectID})
		if err != nil {
			return fmt.Errorf("listing test configurations: %w", err)
		}
		url := fmt.Sprintf("%s/%s/_apis/testplan/Configurations?api-version=7.1", dataTest08OrgURL(), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test-configurations", url, configs)
		return nil
	}
}
