//go:build all || resource_build_settings || data_build_settings || data_build_timeline || data_build_work_items || data_build_attachments || data_build || data_build_definition_revisions

package acceptancetests

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// build04AccFixtureRunsRead is how many of the shared project's completed runs the run tests look at.
const build04AccFixtureRunsRead = 200

// build04AccProjectHCL declares the shared fixture project every build04 test works in.
func build04AccProjectHCL() string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %q
}
`, SharedFixtureProjectName)
}

func build04AccOrgURL() string {
	return strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
}

// build04AccClient builds the direct API client, failing the test when it cannot.
func build04AccClient(t *testing.T) *client.AggregatedClient {
	t.Helper()
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building the ADO client: %v", err)
	}
	return clients
}

// build04AccCompletedRuns returns the completed runs of the shared fixture project, oldest first,
// and skips the test when the project has none. The service returns nothing for an ascending
// query order, so the order is applied here.
func build04AccCompletedRuns(t *testing.T) []build.Build {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set")
	}
	testutils.PreCheck(t, nil)
	clients := build04AccClient(t)
	got, err := clients.BuildClient.GetBuilds(clients.Ctx, build.GetBuildsArgs{
		Project:      converter.String(SharedFixtureProjectName),
		StatusFilter: &build.BuildStatusValues.Completed,
		Top:          converter.Int(build04AccFixtureRunsRead),
	})
	if err != nil {
		t.Fatalf("listing the completed runs of %s: %v", SharedFixtureProjectName, err)
	}
	runs := []build.Build{}
	for _, run := range got.Value {
		if run.Id != nil {
			runs = append(runs, run)
		}
	}
	if len(runs) == 0 {
		t.Skipf("%s has no completed run to read", SharedFixtureProjectName)
	}
	sort.Slice(runs, func(i, j int) bool { return *runs[i].Id < *runs[j].Id })
	return runs
}

// build04AccStageRun returns the oldest completed run whose timeline has a stage, and the
// reference name of that stage. It skips the test when no run has one.
func build04AccStageRun(t *testing.T, runs []build.Build) (build.Build, string) {
	t.Helper()
	clients := build04AccClient(t)
	for _, run := range runs {
		timeline, err := clients.BuildClient.GetBuildTimeline(clients.Ctx, build.GetBuildTimelineArgs{
			Project: converter.String(SharedFixtureProjectName), BuildId: run.Id,
		})
		if err != nil || timeline == nil || timeline.Records == nil {
			continue
		}
		for _, record := range *timeline.Records {
			if record.Type != nil && *record.Type == "Stage" && record.RefName != nil && *record.RefName != "" {
				return run, *record.RefName
			}
		}
	}
	t.Skipf("none of the completed runs of %s has a stage in its timeline", SharedFixtureProjectName)
	return build.Build{}, ""
}
