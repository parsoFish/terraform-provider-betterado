//go:build all || data_build_definitions || data_build_folders || data_build_information_nodes || data_build_logs || data_build_option_definitions || data_build_pipeline_analysis

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// build05AccProjectHCL declares the shared fixture project every build05 data source test reads.
func build05AccProjectHCL() string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %q
}
`, SharedFixtureProjectName)
}

// build05AccEnabled skips the test unless the acceptance tests are enabled, and checks the live
// credentials. Call it before any API access made outside resource.Test.
func build05AccEnabled(t *testing.T) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set")
	}
	testutils.PreCheck(t, nil)
}

// build05AccOrgURL is the organisation URL without a trailing slash.
func build05AccOrgURL() string {
	return strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
}

// build05AccAttr returns an attribute of a node of the Terraform state, or an error naming it.
func build05AccAttr(s *terraform.State, node, key string) (string, error) {
	rs, ok := s.RootModule().Resources[node]
	if !ok {
		return "", fmt.Errorf("%s not found in the state", node)
	}
	v, ok := rs.Primary.Attributes[key]
	if !ok {
		return "", fmt.Errorf("%s has no attribute %s", node, key)
	}
	return v, nil
}

// build05AccCheckAttr compares an attribute of a node of the state with the API's value.
func build05AccCheckAttr(s *terraform.State, node, key, want string) error {
	got, err := build05AccAttr(s, node, key)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("%s %s is %q, the API says %q", node, key, got, want)
	}
	return nil
}

// build05AccCompletedRun returns the ID of a completed build in the shared fixture project that has
// logs, or skips the test when the project has none. It reads the project's oldest completed
// builds, so a run another test is about to delete is unlikely to be chosen. Terraform cannot
// queue a run, and a test may only write through Terraform, so an existing run is the fixture.
func build05AccCompletedRun(t *testing.T) int {
	t.Helper()
	build05AccEnabled(t)
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("build05AccCompletedRun: client: %v", err)
	}
	status := build.BuildStatusValues.Completed
	order := build.BuildQueryOrderValues.QueueTimeAscending
	got, err := clients.BuildClient.GetBuilds(context.Background(), build.GetBuildsArgs{
		Project:      converter.String(SharedFixtureProjectName),
		StatusFilter: &status,
		QueryOrder:   &order,
		Top:          converter.Int(10),
	})
	if err != nil {
		t.Fatalf("build05AccCompletedRun: listing the completed builds of %s: %v", SharedFixtureProjectName, err)
	}
	for _, b := range got.Value {
		if b.Id == nil {
			continue
		}
		logs, logsErr := clients.BuildClient.GetBuildLogs(context.Background(), build.GetBuildLogsArgs{
			Project: converter.String(SharedFixtureProjectName),
			BuildId: b.Id,
		})
		if logsErr == nil && logs != nil && len(*logs) > 0 {
			return *b.Id
		}
	}
	t.Skipf("%s has no completed build with logs to read", SharedFixtureProjectName)
	return 0
}
