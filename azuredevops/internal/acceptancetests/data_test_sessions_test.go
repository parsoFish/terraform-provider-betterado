//go:build (all || data_test_sessions) && !exclude_data_test_sessions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataTestSessions_basic lists the test sessions of the shared project,
// through the project route, the team route and with every filter set. The
// service has no delete for a test session, so the test creates none: it asserts
// the listing round-trips against whatever the project holds, and that the
// count in state equals the count the service returns.
func TestAccDataTestSessions_basic(t *testing.T) {
	ds := "data.betterado_test_sessions.test"
	team := SharedFixtureProjectName + " Team"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataTestSessions(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(ds, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrPair(ds, "project_id", "data.betterado_project.project", "id"),
					testSessionsCountMatchesAPI(ds),
					captureTestSessionsEvidence(ds),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{Config: hclDataTestSessions(""), PlanOnly: true, ExpectNonEmptyPlan: false},
			// The team route and every filter are accepted by the service.
			{
				Config: hclDataTestSessions(fmt.Sprintf(`
  team                            = %q
  period                          = 30
  all_sessions                    = true
  include_all_properties          = true
  include_only_completed_sessions = false
  source                          = "xtWeb"
`, team)),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "team", team),
					resource.TestCheckResourceAttr(ds, "source", "xtWeb"),
					resource.TestCheckResourceAttrSet(ds, "sessions.#"),
				),
			},
		},
	})
}

func hclDataTestSessions(extra string) string {
	return testListFixtureProjectConfig() + fmt.Sprintf(`
data "betterado_test_sessions" "test" {
  project_id = data.betterado_project.project.id
  %s
}
`, extra)
}

// testSessionsCountMatchesAPI asserts the number of sessions in state equals
// what the service lists for the project.
func testSessionsCountMatchesAPI(dsNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("testSessionsCountMatchesAPI: %s not found in state", dsNode)
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("testSessionsCountMatchesAPI: get direct client: %w", err)
		}
		sessions, err := clients.TestClient.GetTestSessions(context.Background(), test.GetTestSessionsArgs{Project: &projectID})
		if err != nil {
			return fmt.Errorf("testSessionsCountMatchesAPI: GetTestSessions: %w", err)
		}
		want := 0
		if sessions != nil {
			want = len(*sessions)
		}
		return resource.TestCheckResourceAttr(dsNode, "sessions.#", fmt.Sprintf("%d", want))(s)
	}
}

func captureTestSessionsEvidence(dsNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("captureTestSessionsEvidence: %s not found in state", dsNode)
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("captureTestSessionsEvidence: get direct client: %w", err)
		}
		sessions, err := clients.TestClient.GetTestSessions(context.Background(), test.GetTestSessionsArgs{Project: &projectID})
		if err != nil {
			return fmt.Errorf("captureTestSessionsEvidence: GetTestSessions: %w", err)
		}
		url := fmt.Sprintf("%s/%s/_apis/test/session?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-test-sessions", url, sessions)
		return nil
	}
}
