//go:build (all || resource_test_flaky_settings) && !exclude_resource_test_flaky_settings

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/testflakysettings"
)

// testFlakySettingsAccPipelineName is a build definition of the shared fixture project,
// the pipeline flaky detection is limited to.
const testFlakySettingsAccPipelineName = "standing-demo-ci"

func testFlakySettingsAccRead(projectID string) (*testflakysettings.FlakySettings, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, err
	}
	return clients.TestFlakySettingsClient.GetFlakySettings(context.Background(), projectID)
}

// testFlakySettingsAccRecord reads the settings the shared fixture project holds now.
func testFlakySettingsAccRecord(t *testing.T) *testflakysettings.FlakySettings {
	t.Helper()
	got, err := testFlakySettingsAccRead(SharedFixtureProjectName)
	if err != nil {
		t.Fatalf("reading the original flaky settings: %v", err)
	}
	return got
}

// TestAccTestFlakySettings_basic takes over the flaky test settings of the shared
// fixture project with non-default values, updates them, imports them, and checks that
// destroying the resource puts the original settings back. It is serial: two tests
// changing one project's singleton must never overlap.
func TestAccTestFlakySettings_basic(t *testing.T) {
	tfNode := "betterado_test_flaky_settings.test"
	dsNode := "data.betterado_test_flaky_settings.test"
	var original *testflakysettings.FlakySettings

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, nil)
			original = testFlakySettingsAccRecord(t)
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testFlakySettingsAccCheckRestored(&original),
		Steps: []resource.TestStep{
			{
				Config: hclTestFlakySettings(`flaky_in_summary_report = false
  manual_mark_unmark_flaky = true
  is_flaky_bug_created     = true
  all_pipelines_allowed    = false
  allowed_pipeline_ids     = [data.betterado_build_definition.standing.id]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "flaky_in_summary_report", "false"),
					resource.TestCheckResourceAttr(tfNode, "manual_mark_unmark_flaky", "true"),
					resource.TestCheckResourceAttrSet(tfNode, "flaky_detection_type"),
					resource.TestCheckResourceAttr(tfNode, "all_pipelines_allowed", "false"),
					resource.TestCheckResourceAttr(tfNode, "is_flaky_bug_created", "true"),
					resource.TestCheckResourceAttr(tfNode, "allowed_pipeline_ids.#", "1"),
					resource.TestCheckResourceAttrSet(tfNode, "advanced_system_detection_mode"),
					resource.TestCheckResourceAttrPair(tfNode, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrPair(dsNode, "flaky_in_summary_report", tfNode, "flaky_in_summary_report"),
					resource.TestCheckResourceAttrPair(dsNode, "manual_mark_unmark_flaky", tfNode, "manual_mark_unmark_flaky"),
					resource.TestCheckResourceAttrPair(dsNode, "flaky_detection_type", tfNode, "flaky_detection_type"),
					testFlakySettingsAccCheckLive(tfNode, false, true),
				),
			},
			{
				Config: hclTestFlakySettings(`flaky_in_summary_report = false
  manual_mark_unmark_flaky = true
  is_flaky_bug_created     = true
  all_pipelines_allowed    = false
  allowed_pipeline_ids     = [data.betterado_build_definition.standing.id]`),
				PlanOnly: true, ExpectNonEmptyPlan: false,
			},
			{
				Config: hclTestFlakySettings(`flaky_in_summary_report = true
  manual_mark_unmark_flaky = false
  is_flaky_bug_created     = false
  flaky_detection_type     = "custom"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "flaky_in_summary_report", "true"),
					resource.TestCheckResourceAttr(tfNode, "manual_mark_unmark_flaky", "false"),
					testFlakySettingsAccCheckLive(tfNode, true, false),
				),
			},
			{
				Config: hclTestFlakySettings(`flaky_in_summary_report = true
  manual_mark_unmark_flaky = false
  is_flaky_bug_created     = false
  flaky_detection_type     = "custom"`),
				PlanOnly: true, ExpectNonEmptyPlan: false,
			},
			{ResourceName: tfNode, ImportState: true, ImportStateVerify: true},
		},
	})
}

// testFlakySettingsAccCheckLive reads the settings straight from the API.
func testFlakySettingsAccCheckLive(tfNode string, summary, manual bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		projectID := res.Primary.Attributes["project_id"]
		got, err := testFlakySettingsAccRead(projectID)
		if err != nil {
			return fmt.Errorf("reading the flaky settings: %w", err)
		}
		if got.FlakyInSummaryReport == nil || *got.FlakyInSummaryReport != summary {
			return fmt.Errorf("the service holds flaky_in_summary_report %v, want %v", got.FlakyInSummaryReport, summary)
		}
		if got.ManualMarkUnmarkFlaky == nil || *got.ManualMarkUnmarkFlaky != manual {
			return fmt.Errorf("the service holds manual_mark_unmark_flaky %v, want %v", got.ManualMarkUnmarkFlaky, manual)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/testresults/settings?api-version=7.1-preview.3", strings.Replace(orgURL, "://dev.azure.com", "://vstmr.dev.azure.com", 1), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-test-flaky-settings", url, got)
		return nil
	}
}

// testFlakySettingsAccCheckRestored asserts destroying the resource put back the
// settings the project had before.
func testFlakySettingsAccCheckRestored(original **testflakysettings.FlakySettings) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, res := range s.RootModule().Resources {
			if res.Type != "betterado_test_flaky_settings" {
				continue
			}
			return testutils.EventuallyGone(func() error {
				got, err := testFlakySettingsAccRead(res.Primary.Attributes["project_id"])
				if err != nil {
					return fmt.Errorf("reading the flaky settings after destroy: %w", err)
				}
				if want := *original; want == nil || *got.FlakyInSummaryReport != *want.FlakyInSummaryReport ||
					*got.ManualMarkUnmarkFlaky != *want.ManualMarkUnmarkFlaky ||
					*got.FlakyDetection.FlakyDetectionType != *want.FlakyDetection.FlakyDetectionType ||
					testFlakySettingsAccBugFlag(got) != testFlakySettingsAccBugFlag(want) {
					return fmt.Errorf("the settings were not restored: want %+v, the service holds %+v", want, got)
				}
				return nil
			})
		}
		return nil
	}
}

// testFlakySettingsAccBugFlag is the bug setting as a destroy restores it: the service
// cannot unset it, so a project that never set it is restored to false.
func testFlakySettingsAccBugFlag(s *testflakysettings.FlakySettings) bool {
	return s.IsFlakyBugCreated != nil && *s.IsFlakyBugCreated
}

func hclTestFlakySettings(settings string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[2]q
}

data "betterado_build_definition" "standing" {
  project_id = data.betterado_project.project.id
  name       = %[3]q
}

resource "betterado_test_flaky_settings" "test" {
  project_id = data.betterado_project.project.id
  %[1]s
}

data "betterado_test_flaky_settings" "test" {
  project_id = betterado_test_flaky_settings.test.project_id
  depends_on = [betterado_test_flaky_settings.test]
}
`, settings, SharedFixtureProjectName, testFlakySettingsAccPipelineName)
}
