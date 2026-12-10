//go:build (all || resource_build_retention_settings) && !exclude_resource_build_retention_settings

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

// build03AccRetentionPrior reads the fixture project's retention settings before the test changes
// them, and puts them back when the test ends whatever happened to Terraform.
func build03AccRetentionPrior(t *testing.T) *build.ProjectRetentionSetting {
	t.Helper()
	build03AccFixtureEnabled(t)
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building the ADO client: %v", err)
	}
	prior, err := clients.BuildClient.GetRetentionSettings(context.Background(), build.GetRetentionSettingsArgs{
		Project: converter.String(SharedFixtureProjectName),
	})
	if err != nil {
		t.Fatalf("reading the retention settings of %s: %v", SharedFixtureProjectName, err)
	}
	t.Cleanup(func() {
		_, restoreErr := clients.BuildClient.UpdateRetentionSettings(context.Background(), build.UpdateRetentionSettingsArgs{
			Project:     converter.String(SharedFixtureProjectName),
			UpdateModel: build03AccRetentionModel(prior),
		})
		if restoreErr != nil {
			t.Errorf("restoring the retention settings of %s: %v", SharedFixtureProjectName, restoreErr)
		}
	})
	return prior
}

func build03AccRetentionModel(s *build.ProjectRetentionSetting) *build.UpdateProjectRetentionSettingModel {
	return &build.UpdateProjectRetentionSettingModel{
		RunRetention:                 &build.UpdateRetentionSettingModel{Value: s.PurgeRuns.Value},
		ArtifactsRetention:           &build.UpdateRetentionSettingModel{Value: s.PurgeArtifacts.Value},
		PullRequestRunRetention:      &build.UpdateRetentionSettingModel{Value: s.PurgePullRequestRuns.Value},
		RetainRunsPerProtectedBranch: &build.UpdateRetentionSettingModel{Value: s.RetainRunsPerProtectedBranch.Value},
	}
}

// build03AccRetentionStep returns a value `step` away from the current one, inside the rule's bounds.
func build03AccRetentionStep(rule *build.RetentionSetting, step int) int {
	if *rule.Value+step <= *rule.Max {
		return *rule.Value + step
	}
	return *rule.Value - step
}

func hclBuildRetentionSettings(prior *build.ProjectRetentionSetting, step int) string {
	return build03AccProjectHCL() + fmt.Sprintf(`
resource "betterado_build_retention_settings" "test" {
  project_id                       = data.betterado_project.fixture.id
  purge_runs                       = %d
  purge_artifacts                  = %d
  purge_pull_request_runs          = %d
  retain_runs_per_protected_branch = %d
}

data "betterado_build_retention_settings" "test" {
  project_id = data.betterado_project.fixture.id

  depends_on = [betterado_build_retention_settings.test]
}
`,
		build03AccRetentionStep(prior.PurgeRuns, step),
		build03AccRetentionStep(prior.PurgeArtifacts, step),
		build03AccRetentionStep(prior.PurgePullRequestRuns, step),
		build03AccRetentionStep(prior.RetainRunsPerProtectedBranch, step))
}

// TestAccBuildRetentionSettings_basic takes over the fixture project's retention settings with
// values that differ from the project's own, changes them, imports them, and checks each state
// against the API. Destroy puts the project's own values back; the test checks that, and restores
// them itself should Terraform fail before.
func TestAccBuildRetentionSettings_basic(t *testing.T) {
	prior := build03AccRetentionPrior(t)
	tf := "betterado_build_retention_settings.test"
	ds := "data.betterado_build_retention_settings.test"

	stepChecks := func(step int) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(tf, "purge_runs", fmt.Sprint(build03AccRetentionStep(prior.PurgeRuns, step))),
			resource.TestCheckResourceAttr(tf, "purge_artifacts", fmt.Sprint(build03AccRetentionStep(prior.PurgeArtifacts, step))),
			resource.TestCheckResourceAttr(tf, "purge_pull_request_runs", fmt.Sprint(build03AccRetentionStep(prior.PurgePullRequestRuns, step))),
			resource.TestCheckResourceAttr(tf, "retain_runs_per_protected_branch", fmt.Sprint(build03AccRetentionStep(prior.RetainRunsPerProtectedBranch, step))),
			resource.TestCheckResourceAttr(tf, "purge_runs_min", fmt.Sprint(*prior.PurgeRuns.Min)),
			resource.TestCheckResourceAttr(tf, "purge_runs_max", fmt.Sprint(*prior.PurgeRuns.Max)),
			resource.TestCheckResourceAttr(tf, "purge_artifacts_max", fmt.Sprint(*prior.PurgeArtifacts.Max)),
			resource.TestCheckResourceAttrPair(ds, "purge_runs", tf, "purge_runs"),
			resource.TestCheckResourceAttrPair(ds, "purge_artifacts_max", tf, "purge_artifacts_max"),
			resource.TestCheckResourceAttrPair(ds, "retain_runs_per_protected_branch", tf, "retain_runs_per_protected_branch"),
			checkBuildRetentionSettingsLive(step, prior),
		)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildRetentionSettingsRestored(prior),
		Steps: []resource.TestStep{
			{
				Config: hclBuildRetentionSettings(prior, 1),
				Check:  stepChecks(1),
			},
			{
				Config:             hclBuildRetentionSettings(prior, 1),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclBuildRetentionSettings(prior, 2),
				Check:  stepChecks(2),
			},
			{
				Config:             hclBuildRetentionSettings(prior, 2),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// checkBuildRetentionSettingsLive compares the API's settings with the values expected at a step.
func checkBuildRetentionSettingsLive(step int, prior *build.ProjectRetentionSetting) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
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
		_ = testutils.CaptureLiveEvidence("acceptance-resource-build-retention-settings",
			fmt.Sprintf("%s/%s/_apis/build/retention?api-version=7.1-preview.1", build03AccOrgURL(), SharedFixtureProjectName), got)
		for name, pair := range map[string][2]*build.RetentionSetting{
			"purge_runs":                       {got.PurgeRuns, prior.PurgeRuns},
			"purge_artifacts":                  {got.PurgeArtifacts, prior.PurgeArtifacts},
			"purge_pull_request_runs":          {got.PurgePullRequestRuns, prior.PurgePullRequestRuns},
			"retain_runs_per_protected_branch": {got.RetainRunsPerProtectedBranch, prior.RetainRunsPerProtectedBranch},
		} {
			if want := build03AccRetentionStep(pair[1], step); *pair[0].Value != want {
				return fmt.Errorf("%s is %d on the service, want %d", name, *pair[0].Value, want)
			}
		}
		return nil
	}
}

// checkBuildRetentionSettingsRestored asserts that destroy put the project's own values back.
func checkBuildRetentionSettingsRestored(prior *build.ProjectRetentionSetting) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		return testutils.EventuallyGone(func() error {
			got, getErr := clients.BuildClient.GetRetentionSettings(context.Background(), build.GetRetentionSettingsArgs{
				Project: converter.String(SharedFixtureProjectName),
			})
			if getErr != nil {
				return getErr
			}
			for name, pair := range map[string][2]*build.RetentionSetting{
				"purge_runs":                       {got.PurgeRuns, prior.PurgeRuns},
				"purge_artifacts":                  {got.PurgeArtifacts, prior.PurgeArtifacts},
				"purge_pull_request_runs":          {got.PurgePullRequestRuns, prior.PurgePullRequestRuns},
				"retain_runs_per_protected_branch": {got.RetainRunsPerProtectedBranch, prior.RetainRunsPerProtectedBranch},
			} {
				if *pair[0].Value != *pair[1].Value {
					return fmt.Errorf("%s is still %d after destroy, the project had %d", name, *pair[0].Value, *pair[1].Value)
				}
			}
			return nil
		})
	}
}
