//go:build (all || resource_build_settings) && !exclude_resource_build_settings

package acceptancetests

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// build04AccSettingsScopes are the two scopes the settings are read at: the fixture project and
// the organisation (no project). The test records both before it changes anything and puts both
// back when it ends, whatever happened to Terraform.
type build04AccSettingsPrior struct {
	project *build.BuildSettings
	org     *build.BuildSettings
}

func build04AccSettingsRecord(t *testing.T) build04AccSettingsPrior {
	t.Helper()
	clients := build04AccClient(t)
	read := func(project *string) *build.BuildSettings {
		got, err := clients.BuildClient.GetBuildSettings(clients.Ctx, build.GetBuildSettingsArgs{Project: project})
		if err != nil {
			t.Fatalf("reading the build settings: %v", err)
		}
		return got
	}
	prior := build04AccSettingsPrior{project: read(converter.String(SharedFixtureProjectName)), org: read(nil)}
	t.Cleanup(func() {
		for scope, pair := range map[string]struct {
			project  *string
			settings *build.BuildSettings
		}{
			"project":      {converter.String(SharedFixtureProjectName), prior.project},
			"organisation": {nil, prior.org},
		} {
			if _, err := clients.BuildClient.UpdateBuildSettings(clients.Ctx, build.UpdateBuildSettingsArgs{Project: pair.project, Settings: pair.settings}); err != nil {
				t.Errorf("restoring the %s build settings: %v", scope, err)
			}
		}
	})
	return prior
}

// build04AccPick returns the first candidate that differs from current.
func build04AccPick(current *int, candidates ...int) int {
	for _, c := range candidates {
		if current == nil || *current != c {
			return c
		}
	}
	return candidates[len(candidates)-1]
}

// build04AccSettingsValues are the values one step of the settings test sets.
type build04AccSettingsValues struct {
	deletedDays, defaultDays, defaultMinimum int
	branches                                 string
}

func build04AccSettingsStep(prior *build.BuildSettings, second bool) build04AccSettingsValues {
	if !second {
		return build04AccSettingsValues{
			deletedDays:    build04AccPick(prior.DaysToKeepDeletedBuildsBeforeDestroy, 21, 22),
			defaultDays:    build04AccPick(prior.DefaultRetentionPolicy.DaysToKeep, 7, 8),
			defaultMinimum: build04AccPick(prior.DefaultRetentionPolicy.MinimumToKeep, 2, 3),
			branches:       `["+refs/heads/*"]`,
		}
	}
	first := build04AccSettingsStep(prior, false)
	return build04AccSettingsValues{
		deletedDays:    build04AccPick(prior.DaysToKeepDeletedBuildsBeforeDestroy, 25, 26),
		defaultDays:    build04AccPick(&first.defaultDays, 9, 11),
		defaultMinimum: build04AccPick(&first.defaultMinimum, 4, 5),
		branches:       `["+refs/heads/*", "+refs/heads/release/*"]`,
	}
}

func hclBuildSettings(v build04AccSettingsValues) string {
	return build04AccProjectHCL() + fmt.Sprintf(`
resource "betterado_build_settings" "test" {
  project_id                                 = data.betterado_project.fixture.id
  days_to_keep_deleted_builds_before_destroy = %d
  default_retention_policy = {
    days_to_keep    = %d
    minimum_to_keep = %d
    branches        = %s
  }
}

data "betterado_build_settings" "test" {
  project_id = data.betterado_project.fixture.id

  depends_on = [betterado_build_settings.test]
}
`, v.deletedDays, v.defaultDays, v.defaultMinimum, v.branches)
}

func build04AccSettingsChecks(tf, ds string, v build04AccSettingsValues, prior *build.BuildSettings) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttrSet(tf, "id"),
		resource.TestCheckResourceAttr(tf, "days_to_keep_deleted_builds_before_destroy", fmt.Sprint(v.deletedDays)),
		resource.TestCheckResourceAttr(tf, "default_retention_policy.days_to_keep", fmt.Sprint(v.defaultDays)),
		resource.TestCheckResourceAttr(tf, "default_retention_policy.minimum_to_keep", fmt.Sprint(v.defaultMinimum)),
		resource.TestCheckResourceAttr(tf, "default_retention_policy.branches.#", fmt.Sprint(len(build04AccBranches(v.branches)))),
		// What was not set keeps the service's value.
		resource.TestCheckResourceAttr(tf, "maximum_retention_policy.days_to_keep", fmt.Sprint(*prior.MaximumRetentionPolicy.DaysToKeep)),
		resource.TestCheckResourceAttrSet(tf, "default_retention_policy.delete_build_record"),
		resource.TestCheckResourceAttrPair(ds, "days_to_keep_deleted_builds_before_destroy", tf, "days_to_keep_deleted_builds_before_destroy"),
		resource.TestCheckResourceAttrPair(ds, "default_retention_policy.days_to_keep", tf, "default_retention_policy.days_to_keep"),
		resource.TestCheckResourceAttrPair(ds, "maximum_retention_policy.minimum_to_keep", tf, "maximum_retention_policy.minimum_to_keep"),
		checkBuildSettingsLive(v),
	)
}

func build04AccBranches(list string) []string {
	if list == `["+refs/heads/*"]` {
		return []string{"+refs/heads/*"}
	}
	return []string{"+refs/heads/*", "+refs/heads/release/*"}
}

// TestAccBuildSettings_basic takes over the build settings of the fixture project with values
// that differ from the service's, asserts them by reading the API, changes them, imports them, and
// checks the data source against the resource. Destroy puts the previous values back; the test
// checks that, and restores them itself should Terraform fail before.
func TestAccBuildSettings_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set")
	}
	testutils.PreCheck(t, nil)
	prior := build04AccSettingsRecord(t)
	tf := "betterado_build_settings.test"
	ds := "data.betterado_build_settings.test"
	first, second := build04AccSettingsStep(prior.project, false), build04AccSettingsStep(prior.project, true)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildSettingsRestored(prior.project),
		Steps: []resource.TestStep{
			{
				Config: hclBuildSettings(first),
				Check:  build04AccSettingsChecks(tf, ds, first, prior.project),
			},
			{
				Config:             hclBuildSettings(first),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclBuildSettings(second),
				Check:  build04AccSettingsChecks(tf, ds, second, prior.project),
			},
			{
				Config:             hclBuildSettings(second),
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

// build04AccSettingsRead reads the fixture project's settings from the service.
func build04AccSettingsRead(clients *client.AggregatedClient) (*build.BuildSettings, error) {
	return clients.BuildClient.GetBuildSettings(clients.Ctx, build.GetBuildSettingsArgs{Project: converter.String(SharedFixtureProjectName)})
}

// checkBuildSettingsLive compares the service's settings with the values a step set.
func checkBuildSettingsLive(v build04AccSettingsValues) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		got, err := build04AccSettingsRead(clients)
		if err != nil {
			return fmt.Errorf("reading the build settings: %w", err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-build-settings",
			fmt.Sprintf("%s/%s/_apis/build/settings?api-version=7.1-preview.1", build04AccOrgURL(), SharedFixtureProjectName), got)
		if got.DaysToKeepDeletedBuildsBeforeDestroy == nil || *got.DaysToKeepDeletedBuildsBeforeDestroy != v.deletedDays {
			return fmt.Errorf("days to keep deleted builds is %v on the service, want %d", got.DaysToKeepDeletedBuildsBeforeDestroy, v.deletedDays)
		}
		def := got.DefaultRetentionPolicy
		if def == nil || def.DaysToKeep == nil || *def.DaysToKeep != v.defaultDays {
			return fmt.Errorf("the default retention policy is %+v on the service, want %d days", def, v.defaultDays)
		}
		if def.MinimumToKeep == nil || *def.MinimumToKeep != v.defaultMinimum {
			return fmt.Errorf("the default minimum to keep is %v on the service, want %d", def.MinimumToKeep, v.defaultMinimum)
		}
		if def.Branches == nil || len(*def.Branches) != len(build04AccBranches(v.branches)) {
			return fmt.Errorf("the default branch filters are %v on the service, want %v", def.Branches, build04AccBranches(v.branches))
		}
		return nil
	}
}

// checkBuildSettingsRestored asserts that destroy put the settings the project had back.
func checkBuildSettingsRestored(prior *build.BuildSettings) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		return testutils.EventuallyGone(func() error {
			got, getErr := build04AccSettingsRead(clients)
			if getErr != nil {
				return getErr
			}
			if *got.DaysToKeepDeletedBuildsBeforeDestroy != *prior.DaysToKeepDeletedBuildsBeforeDestroy {
				return fmt.Errorf("days to keep deleted builds is still %d after destroy, it was %d",
					*got.DaysToKeepDeletedBuildsBeforeDestroy, *prior.DaysToKeepDeletedBuildsBeforeDestroy)
			}
			if *got.DefaultRetentionPolicy.DaysToKeep != *prior.DefaultRetentionPolicy.DaysToKeep ||
				*got.DefaultRetentionPolicy.MinimumToKeep != *prior.DefaultRetentionPolicy.MinimumToKeep ||
				len(*got.DefaultRetentionPolicy.Branches) != len(*prior.DefaultRetentionPolicy.Branches) {
				return fmt.Errorf("the default retention policy is still %+v after destroy, it was %+v", got.DefaultRetentionPolicy, prior.DefaultRetentionPolicy)
			}
			return nil
		})
	}
}
