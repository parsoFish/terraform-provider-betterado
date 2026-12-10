//go:build (all || data_release_issues) && !exclude_data_release_issues

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseruntimereads"
)

// TestAccDataReleaseIssues_Basic reads the release issues of a build in the shared fixture project
// through data.betterado_release_issues. The service records an issue only when a release trigger of
// a build fails, which a test cannot provoke, so the live test proves the route and the arguments and
// that a build without issues gives an empty list; a populated list is covered by unit tests.
//
//  1. read: the data source reports what the API reports for the build.
//  2. idempotency: a re-plan produces no diff.
func TestAccDataReleaseIssues_Basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live test")
	}
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("build client: %v", err)
	}
	projectID := resolveOrCreateFixtureProject(t, clients).Id.String()
	builds, err := clients.BuildClient.GetBuilds(context.Background(), build.GetBuildsArgs{Project: &projectID, Top: converter.Int(1)})
	if err != nil {
		t.Fatalf("listing the builds of the fixture project: %v", err)
	}
	if builds == nil || len(builds.Value) == 0 || builds.Value[0].Id == nil {
		t.Skip("the fixture project has no build to read release issues for")
	}
	buildID := *builds.Value[0].Id
	tfDataNode := "data.betterado_release_issues.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseIssues(projectID, buildID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDataNode, "project_id", projectID),
					resource.TestCheckResourceAttr(tfDataNode, "build_id", strconv.Itoa(buildID)),
					checkDataReleaseIssuesMatchAPI(tfDataNode, projectID, buildID),
				),
			},
			// Idempotency.
			{
				Config:             hclDataReleaseIssues(projectID, buildID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkDataReleaseIssuesMatchAPI compares the data source with the issues as the API returns them and
// captures the API response as live evidence.
func checkDataReleaseIssuesMatchAPI(tfDataNode, projectID string, buildID int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[tfDataNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfDataNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		issues, err := clients.ReleaseRuntimeReadsClient.GetBuildIssues(context.Background(), releaseruntimereads.GetBuildIssuesArgs{Project: &projectID, BuildId: &buildID})
		if err != nil {
			return err
		}
		if issues == nil {
			return fmt.Errorf("the API returned no issue list for build %d", buildID)
		}
		if got, want := ds.Primary.Attributes["issues.#"], strconv.Itoa(len(*issues)); got != want {
			return fmt.Errorf("issues.# = %s, the API reports %s", got, want)
		}
		url := fmt.Sprintf("%s/%s/_apis/release/issues/%d?api-version=7.1", releaseRuntimeAccVsrmURL(), projectID, buildID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-issues", url, issues)
		return nil
	}
}

func hclDataReleaseIssues(projectID string, buildID int) string {
	return fmt.Sprintf(`
data "betterado_release_issues" "test" {
  project_id = %[1]q
  build_id   = %[2]d
}
`, projectID, buildID)
}
