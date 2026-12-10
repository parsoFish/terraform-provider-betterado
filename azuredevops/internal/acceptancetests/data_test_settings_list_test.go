//go:build (all || data_test_settings_list) && !exclude_data_test_settings_list

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataTestSettingsList_basic reads the test settings of the shared fixture project
// and checks the default "Local Test Run" settings that every project holds against the
// API's own list.
func TestAccDataTestSettingsList_basic(t *testing.T) {
	node := "data.betterado_test_settings_list.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclTestSettingsListData(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrSet(node, "test_settings.#"),
					testSettingsListAccCheckDefaultSettings(node),
				),
			},
			{Config: hclTestSettingsListData(), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func hclTestSettingsListData() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_test_settings_list" "test" {
  project_id = data.betterado_project.project.id
}
`, SharedFixtureProjectName)
}

func testSettingsListAccCheckDefaultSettings(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := rs.Primary.Attributes
		projectID := attrs["id"]

		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		listed, err := clients.TestSettingsListClient.ListTestSettings(context.Background(), projectID)
		if err != nil {
			return fmt.Errorf("ListTestSettings: %w", err)
		}
		if len(listed) == 0 {
			return fmt.Errorf("the API lists no test settings for project %s", projectID)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/TCMServiceMigration/testsettings2?api-version=7.1-preview.1", orgURL, projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test-settings-list", url, listed)

		count, err := strconv.Atoi(attrs["test_settings.#"])
		if err != nil || count < len(listed) {
			return fmt.Errorf("test_settings.# = %q, the API lists %d", attrs["test_settings.#"], len(listed))
		}
		for i := 0; i < count; i++ {
			prefix := fmt.Sprintf("test_settings.%d.", i)
			if attrs[prefix+"name"] != "Local Test Run" {
				continue
			}
			if attrs[prefix+"id"] == "" {
				return fmt.Errorf("the default test settings carry no id")
			}
			if attrs[prefix+"is_public"] != "true" {
				return fmt.Errorf("the default test settings are public, is_public = %q", attrs[prefix+"is_public"])
			}
			if !strings.Contains(attrs[prefix+"content"], "TestSettings") {
				return fmt.Errorf("the default test settings content is empty: %q", attrs[prefix+"content"])
			}
			if !strings.Contains(attrs[prefix+"machine_roles"], "role") {
				return fmt.Errorf("the default test settings machine roles are empty: %q", attrs[prefix+"machine_roles"])
			}
			if attrs[prefix+"created_date"] == "" {
				return fmt.Errorf("the default test settings carry no created date")
			}
			return nil
		}
		return fmt.Errorf("the default %q test settings are not in the list (test_settings.#=%d)", "Local Test Run", count)
	}
}
