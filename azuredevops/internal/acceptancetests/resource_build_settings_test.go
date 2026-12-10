//go:build (all || resource_build_settings) && !exclude_resource_build_settings

package acceptancetests

import (
	"context"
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

// build04AccSettingsRecord reads the fixture project's build settings before the test changes
// them, and puts them back when the test ends, whatever happened to Terraform.
func build04AccSettingsRecord(t *testing.T) *build.BuildSettings {
	t.Helper()
	clients := build04AccClient(t)
	prior, err := build04AccSettingsRead(clients)
	if err != nil {
		t.Fatalf("reading the build settings of %s: %v", SharedFixtureProjectName, err)
	}
	t.Cleanup(func() {
		if _, err := clients.BuildClient.UpdateBuildSettings(context.Background(), build.UpdateBuildSettingsArgs{
			Project: converter.String(SharedFixtureProjectName), Settings: prior,
		}); err != nil {
			t.Errorf("restoring the build settings of %s: %v", SharedFixtureProjectName, err)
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
	deletedDays, defaultDays, defaultMinimum, maximumDays, maximumMinimum int
}

func build04AccSettingsStep(prior *build.BuildSettings, second bool) build04AccSettingsValues {
	first := build04AccSettingsValues{
		deletedDays:    build04AccPick(prior.DaysToKeepDeletedBuildsBeforeDestroy, 21, 22),
		defaultDays:    build04AccPick(prior.DefaultRetentionPolicy.DaysToKeep, 7, 8),
		defaultMinimum: build04AccPick(prior.DefaultRetentionPolicy.MinimumToKeep, 2, 3),
		maximumDays:    build04AccPick(prior.MaximumRetentionPolicy.DaysToKeep, 35, 36),
		maximumMinimum: build04AccPick(prior.MaximumRetentionPolicy.MinimumToKeep, 12, 13),
	}
	if !second {
		return first
	}
	return build04AccSettingsValues{
		deletedDays:    build04AccPick(&first.deletedDays, 25, 26),
		defaultDays:    build04AccPick(&first.defaultDays, 9, 11),
		defaultMinimum: build04AccPick(&first.defaultMinimum, 4, 5),
		maximumDays:    build04AccPick(&first.maximumDays, 40, 41),
		maximumMinimum: build04AccPick(&first.maximumMinimum, 14, 15),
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
  }
  maximum_retention_policy = {
    days_to_keep    = %d
    minimum_to_keep = %d
  }
}

data "betterado_build_settings" "test" {
  project_id = data.betterado_project.fixture.id

  depends_on = [betterado_build_settings.test]
}
`, v.deletedDays, v.defaultDays, v.defaultMinimum, v.maximumDays, v.maximumMinimum)
}

func build04AccSettingsChecks(tf, ds string, v build04AccSettingsValues) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttrSet(tf, "id"),
		resource.TestCheckResourceAttr(tf, "days_to_keep_deleted_builds_before_destroy", fmt.Sprint(v.deletedDays)),
		resource.TestCheckResourceAttr(tf, "default_retention_policy.days_to_keep", fmt.Sprint(v.defaultDays)),
		resource.TestCheckResourceAttr(tf, "default_retention_policy.minimum_to_keep", fmt.Sprint(v.defaultMinimum)),
		resource.TestCheckResourceAttr(tf, "maximum_retention_policy.days_to_keep", fmt.Sprint(v.maximumDays)),
		resource.TestCheckResourceAttr(tf, "maximum_retention_policy.minimum_to_keep", fmt.Sprint(v.maximumMinimum)),
		// What cannot be set is read from the service.
		resource.TestCheckResourceAttrSet(tf, "default_retention_policy.delete_build_record"),
		resource.TestCheckResourceAttrSet(tf, "default_retention_policy.branches.#"),
		resource.TestCheckResourceAttrSet(tf, "maximum_retention_policy.artifact_types_to_delete.#"),
		resource.TestCheckResourceAttrPair(ds, "days_to_keep_deleted_builds_before_destroy", tf, "days_to_keep_deleted_builds_before_destroy"),
		resource.TestCheckResourceAttrPair(ds, "default_retention_policy.days_to_keep", tf, "default_retention_policy.days_to_keep"),
		resource.TestCheckResourceAttrPair(ds, "maximum_retention_policy.minimum_to_keep", tf, "maximum_retention_policy.minimum_to_keep"),
		checkBuildSettingsLive(v),
	)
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
	first, second := build04AccSettingsStep(prior, false), build04AccSettingsStep(prior, true)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildSettingsRestored(prior),
		Steps: []resource.TestStep{
			{
				Config: hclBuildSettings(first),
				Check:  build04AccSettingsChecks(tf, ds, first),
			},
			{
				Config:             hclBuildSettings(first),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclBuildSettings(second),
				Check:  build04AccSettingsChecks(tf, ds, second),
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
	return clients.BuildClient.GetBuildSettings(context.Background(), build.GetBuildSettingsArgs{Project: converter.String(SharedFixtureProjectName)})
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
		for name, pair := range map[string]struct {
			policy        *build.RetentionPolicy
			days, minimum int
		}{
			"default": {got.DefaultRetentionPolicy, v.defaultDays, v.defaultMinimum},
			"maximum": {got.MaximumRetentionPolicy, v.maximumDays, v.maximumMinimum},
		} {
			if pair.policy == nil || pair.policy.DaysToKeep == nil || *pair.policy.DaysToKeep != pair.days {
				return fmt.Errorf("the %s retention policy is %+v on the service, want %d days", name, pair.policy, pair.days)
			}
			if pair.policy.MinimumToKeep == nil || *pair.policy.MinimumToKeep != pair.minimum {
				return fmt.Errorf("the %s minimum to keep is %v on the service, want %d", name, pair.policy.MinimumToKeep, pair.minimum)
			}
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
			for name, pair := range map[string][2]*build.RetentionPolicy{
				"default": {got.DefaultRetentionPolicy, prior.DefaultRetentionPolicy},
				"maximum": {got.MaximumRetentionPolicy, prior.MaximumRetentionPolicy},
			} {
				if *pair[0].DaysToKeep != *pair[1].DaysToKeep || *pair[0].MinimumToKeep != *pair[1].MinimumToKeep {
					return fmt.Errorf("the %s retention policy is still %+v after destroy, it was %+v", name, pair[0], pair[1])
				}
			}
			return nil
		})
	}
}
