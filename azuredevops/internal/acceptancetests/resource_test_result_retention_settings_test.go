//go:build (all || resource_test_result_retention_settings) && !exclude_resource_test_result_retention_settings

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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// testResultRetentionAccOriginal is the retention the shared fixture project held
// before the test took it over, read once in PreCheck.
type testResultRetentionAccOriginal struct {
	automated int
	manual    int
}

func testResultRetentionAccRead(projectID string) (*test.ResultRetentionSettings, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, err
	}
	return clients.TestClient.GetResultRetentionSettings(context.Background(), test.GetResultRetentionSettingsArgs{Project: converter.String(projectID)})
}

// testResultRetentionAccRecord reads the settings the fixture project holds now.
func testResultRetentionAccRecord(t *testing.T, original *testResultRetentionAccOriginal) {
	t.Helper()
	got, err := testResultRetentionAccRead(SharedFixtureProjectName)
	if err != nil {
		t.Fatalf("reading the original retention settings: %v", err)
	}
	if got.AutomatedResultsRetentionDuration == nil || got.ManualResultsRetentionDuration == nil {
		t.Fatalf("the project reports no retention durations: %+v", got)
	}
	original.automated, original.manual = *got.AutomatedResultsRetentionDuration, *got.ManualResultsRetentionDuration
}

// TestAccTestResultRetentionSettings_basic takes over the retention settings of the
// shared fixture project with non-default values, updates them, imports them, and
// checks that destroying the resource puts the original values back. It is serial:
// two tests changing one project's singleton must never overlap.
func TestAccTestResultRetentionSettings_basic(t *testing.T) {
	tfNode := "betterado_test_result_retention_settings.test"
	dsNode := "data.betterado_test_result_retention_settings.test"
	var original testResultRetentionAccOriginal

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, nil)
			testResultRetentionAccRecord(t, &original)
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testResultRetentionAccCheckRestored(&original),
		Steps: []resource.TestStep{
			{
				Config: hclTestResultRetentionSettings(21, 101),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "automated_results_retention_duration", "21"),
					resource.TestCheckResourceAttr(tfNode, "manual_results_retention_duration", "101"),
					resource.TestCheckResourceAttrSet(tfNode, "last_updated_by"),
					resource.TestCheckResourceAttrSet(tfNode, "last_updated_date"),
					resource.TestCheckResourceAttrPair(tfNode, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrPair(dsNode, "automated_results_retention_duration", tfNode, "automated_results_retention_duration"),
					resource.TestCheckResourceAttrPair(dsNode, "manual_results_retention_duration", tfNode, "manual_results_retention_duration"),
					testResultRetentionAccCheckLive(tfNode, 21, 101),
				),
			},
			{Config: hclTestResultRetentionSettings(21, 101), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: hclTestResultRetentionSettings(26, 121),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "automated_results_retention_duration", "26"),
					resource.TestCheckResourceAttr(tfNode, "manual_results_retention_duration", "121"),
					testResultRetentionAccCheckLive(tfNode, 26, 121),
				),
			},
			{Config: hclTestResultRetentionSettings(26, 121), PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: tfNode, ImportState: true, ImportStateVerify: true},
		},
	})
}

// testResultRetentionAccCheckLive reads the settings straight from the API.
func testResultRetentionAccCheckLive(tfNode string, automated, manual int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		projectID := res.Primary.Attributes["project_id"]
		got, err := testResultRetentionAccRead(projectID)
		if err != nil {
			return fmt.Errorf("reading the retention settings: %w", err)
		}
		if got.AutomatedResultsRetentionDuration == nil || *got.AutomatedResultsRetentionDuration != automated {
			return fmt.Errorf("the service holds automated retention %v, want %d", got.AutomatedResultsRetentionDuration, automated)
		}
		if got.ManualResultsRetentionDuration == nil || *got.ManualResultsRetentionDuration != manual {
			return fmt.Errorf("the service holds manual retention %v, want %d", got.ManualResultsRetentionDuration, manual)
		}
		url := fmt.Sprintf("%s/%s/_apis/test/ResultRetentionSettings?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-test-result-retention-settings", url, got)
		return nil
	}
}

// testResultRetentionAccCheckRestored asserts destroying the resource put back the
// values the project had before.
func testResultRetentionAccCheckRestored(original *testResultRetentionAccOriginal) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, res := range s.RootModule().Resources {
			if res.Type != "betterado_test_result_retention_settings" {
				continue
			}
			return testutils.EventuallyGone(func() error {
				got, err := testResultRetentionAccRead(res.Primary.Attributes["project_id"])
				if err != nil {
					return fmt.Errorf("reading the retention settings after destroy: %w", err)
				}
				if got.AutomatedResultsRetentionDuration == nil || *got.AutomatedResultsRetentionDuration != original.automated ||
					got.ManualResultsRetentionDuration == nil || *got.ManualResultsRetentionDuration != original.manual {
					return fmt.Errorf("the settings were not restored: want %d/%d, the service holds %s", original.automated, original.manual, testResultRetentionAccDescribe(got))
				}
				return nil
			})
		}
		return nil
	}
}

func testResultRetentionAccDescribe(got *test.ResultRetentionSettings) string {
	value := func(v *int) string {
		if v == nil {
			return "unset"
		}
		return strconv.Itoa(*v)
	}
	return value(got.AutomatedResultsRetentionDuration) + "/" + value(got.ManualResultsRetentionDuration)
}

func hclTestResultRetentionSettings(automated, manual int) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[3]q
}

resource "betterado_test_result_retention_settings" "test" {
  project_id                           = data.betterado_project.project.id
  automated_results_retention_duration = %[1]d
  manual_results_retention_duration    = %[2]d
}

data "betterado_test_result_retention_settings" "test" {
  project_id = betterado_test_result_retention_settings.test.project_id
  depends_on = [betterado_test_result_retention_settings.test]
}
`, automated, manual, SharedFixtureProjectName)
}
