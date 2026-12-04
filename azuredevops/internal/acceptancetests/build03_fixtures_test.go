//go:build all || data_build_artifacts || data_build_changes || data_build_definition_template || data_build_retention_lease || data_build_retention_settings || resource_build_definition_template || resource_build_retention_lease || resource_build_retention_settings

package acceptancetests

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// build03AccFixtureEnabled skips the test unless the acceptance tests are enabled, and checks the
// live credentials. Call it before any API access made outside resource.Test.
func build03AccFixtureEnabled(t *testing.T) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set")
	}
	testutils.PreCheck(t, nil)
}

// build03AccRun is a completed run of the shared fixture project that tests read or protect.
type build03AccRun struct {
	BuildID       int
	DefinitionID  int
	ChangeCommits int
}

// build03AccFixtureRun finds the oldest completed run of the shared fixture project that has at
// least one change. It is the run the project keeps for good: runs of the other tests' pipelines
// are deleted with their pipelines, so a lease or a read must not depend on one of those.
// The test is skipped when the acceptance tests are not enabled or no such run exists.
func build03AccFixtureRun(t *testing.T) build03AccRun {
	t.Helper()
	build03AccFixtureEnabled(t)
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building the ADO client: %v", err)
	}
	status := build.BuildStatusValues.Completed
	got, err := clients.BuildClient.GetBuilds(clients.Ctx, build.GetBuildsArgs{
		Project:      converter.String(SharedFixtureProjectName),
		StatusFilter: &status,
		Top:          converter.Int(100),
	})
	if err != nil {
		t.Fatalf("listing the completed runs of %s: %v", SharedFixtureProjectName, err)
	}
	// The service lists newest first and returns nothing for an ascending order: sort here.
	runs := append([]build.Build(nil), got.Value...)
	sort.Slice(runs, func(i, j int) bool {
		return runs[i].Id != nil && runs[j].Id != nil && *runs[i].Id < *runs[j].Id
	})
	for _, b := range runs {
		if b.Id == nil || b.Definition == nil || b.Definition.Id == nil {
			continue
		}
		changes, err := clients.BuildClient.GetBuildChanges(clients.Ctx, build.GetBuildChangesArgs{
			Project: converter.String(SharedFixtureProjectName),
			BuildId: b.Id,
		})
		if err != nil || len(changes.Value) == 0 {
			continue
		}
		return build03AccRun{BuildID: *b.Id, DefinitionID: *b.Definition.Id, ChangeCommits: len(changes.Value)}
	}
	t.Skipf("%s has no completed run with a change", SharedFixtureProjectName)
	return build03AccRun{}
}

// build03AccProjectHCL declares the shared fixture project as a data source named `fixture`.
func build03AccProjectHCL() string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %q
}
`, SharedFixtureProjectName)
}

// build03AccAttr reads one attribute of a resource or data source node in state.
func build03AccAttr(s *terraform.State, node, attr string) (string, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return "", fmt.Errorf("resource %s not found in state", node)
	}
	return res.Primary.Attributes[attr], nil
}

// build03AccOrgURL is the organisation URL without a trailing slash, for evidence URLs.
func build03AccOrgURL() string {
	return strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
}
