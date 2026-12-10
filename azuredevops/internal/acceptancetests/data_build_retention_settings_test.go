//go:build (all || data_build_retention_settings) && !exclude_data_build_retention_settings

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccBuildRetentionSettingsDataSource_basic reads the fixture project's retention settings and
// compares every value and bound with the API. It runs serially (resource.Test): the resource test
// changes the same project's settings, and a serial test finishes before any parallel test starts.
func TestAccBuildRetentionSettingsDataSource_basic(t *testing.T) {
	build03AccFixtureEnabled(t)
	tf := "data.betterado_build_retention_settings.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: build03AccProjectHCL() + `
data "betterado_build_retention_settings" "test" {
  project_id = data.betterado_project.fixture.id
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					checkBuildRetentionSettingsDataSourceMatchesAPI(tf),
				),
			},
		},
	})
}

func checkBuildRetentionSettingsDataSourceMatchesAPI(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		got, err := clients.BuildClient.GetRetentionSettings(context.Background(), build.GetRetentionSettingsArgs{
			Project: converter.String(SharedFixtureProjectName),
		})
		if err != nil {
			return fmt.Errorf("reading the retention settings: %w", err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-retention-settings",
			fmt.Sprintf("%s/%s/_apis/build/retention?api-version=7.1-preview.1", build03AccOrgURL(), SharedFixtureProjectName), got)
		for name, rule := range map[string]*build.RetentionSetting{
			"purge_runs":                       got.PurgeRuns,
			"purge_artifacts":                  got.PurgeArtifacts,
			"purge_pull_request_runs":          got.PurgePullRequestRuns,
			"retain_runs_per_protected_branch": got.RetainRunsPerProtectedBranch,
		} {
			for suffix, want := range map[string]int{"": *rule.Value, "_min": *rule.Min, "_max": *rule.Max} {
				have, err := build03AccAttr(s, tfNode, name+suffix)
				if err != nil {
					return err
				}
				if have != fmt.Sprint(want) {
					return fmt.Errorf("%s%s is %s, the API reports %d", name, suffix, have, want)
				}
			}
		}
		return nil
	}
}
