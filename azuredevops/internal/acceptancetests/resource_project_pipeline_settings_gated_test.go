//go:build (all || resource_project_pipeline_settings) && !exclude_resource_project_pipeline_settings

package acceptancetests

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The tests below set settings the live organisation of the standing campaign either
// pins (it holds them at a value no project can change), ignores, or does not serve.
// Each runs only when the variable naming its prerequisite is set; otherwise it skips.
// They run on a throwaway project, so the settings they change are the project's own,
// and the resource restores the originals when the test destroys it.
const (
	// An organisation that does not pin disable_classic_build_pipeline_creation or
	// enforce_even_stricter_job_auth_scope_in_run_related_apis.
	projectPipelineSettingsUnpinnedEnv = "AZDO_TEST_PIPELINE_SETTINGS_UNPINNED_ORG"
	// A project where pull-request builds from forks are available.
	projectPipelineSettingsForksEnv = "AZDO_TEST_PIPELINE_SETTINGS_FORK_BUILDS"
	// An organisation where the combined disable_classic_pipeline_creation flag is writable.
	projectPipelineSettingsCombinedEnv = "AZDO_TEST_PIPELINE_SETTINGS_COMBINED_CLASSIC"
	// An organisation whose general-settings API serves auditEnforceSettableVar.
	projectPipelineSettingsAuditEnv = "AZDO_TEST_PIPELINE_SETTINGS_AUDIT_SETTABLE_VAR"
)

// projectPipelineSettingsGatedAttr pairs a resource attribute with the key the service
// serves it under.
type projectPipelineSettingsGatedAttr struct {
	attribute string
	apiKey    string
}

// projectPipelineSettingsGatedRun skips unless the prerequisite variable is set, then
// sets every attribute to first, asserts it by read-back from state and from the
// service, proves idempotency, updates every attribute to second and asserts that,
// imports, and finally checks the project is gone.
func projectPipelineSettingsGatedRun(t *testing.T, envVar string, attrs []projectPipelineSettingsGatedAttr, hcl func(projectName string, value bool) string, first, second bool) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	if os.Getenv(envVar) == "" {
		t.Skipf("%s not set: needs a setting the organisation of the standing campaign does not let a project change", envVar)
	}

	projectName := testutils.GenerateResourceName()
	tfNode := "betterado_project_pipeline_settings.test"
	var evidence bool

	checks := func(value bool) resource.TestCheckFunc {
		want := map[string]any{}
		funcs := make([]resource.TestCheckFunc, 0, len(attrs)+1)
		for _, attr := range attrs {
			funcs = append(funcs, resource.TestCheckResourceAttr(tfNode, attr.attribute, fmt.Sprintf("%t", value)))
			want[attr.apiKey] = value
		}
		funcs = append(funcs, checkProjectPipelineSettingsServed(&evidence, want))
		return resource.ComposeTestCheckFunc(funcs...)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkProjectPipelineSettingsProjectGone,
		Steps: []resource.TestStep{
			{Config: hcl(projectName, first), Check: checks(first)},
			{Config: hcl(projectName, first), PlanOnly: true, ExpectNonEmptyPlan: false},
			{Config: hcl(projectName, second), Check: checks(second)},
			{ResourceName: tfNode, ImportState: true, ImportStateVerify: true},
		},
	})
}

// TestAccProjectPipelineSettings_unpinnedOrganizationSettings sets the two settings the
// campaign organisation pins to true to false, then back to true.
func TestAccProjectPipelineSettings_unpinnedOrganizationSettings(t *testing.T) {
	projectPipelineSettingsGatedRun(t, projectPipelineSettingsUnpinnedEnv,
		[]projectPipelineSettingsGatedAttr{
			{"disable_classic_build_pipeline_creation", "disableClassicBuildPipelineCreation"},
			{"enforce_even_stricter_job_auth_scope_in_run_related_apis", "enforceEvenStricterJobAuthScopeInRunRelatedApis"},
		},
		func(projectName string, value bool) string {
			return testutils.HclProjectResource(projectName) + fmt.Sprintf(`
resource "betterado_project_pipeline_settings" "test" {
  project_id                                               = betterado_project.project.id
  disable_classic_build_pipeline_creation                  = %t
  enforce_even_stricter_job_auth_scope_in_run_related_apis = %t
}
`, value, value)
		}, false, true)
}

// TestAccProjectPipelineSettings_buildsEnabledForForks sets builds_enabled_for_forks to
// true (the service default is false), then back to false.
func TestAccProjectPipelineSettings_buildsEnabledForForks(t *testing.T) {
	projectPipelineSettingsGatedRun(t, projectPipelineSettingsForksEnv,
		[]projectPipelineSettingsGatedAttr{{"builds_enabled_for_forks", "buildsEnabledForForks"}},
		func(projectName string, value bool) string {
			return testutils.HclProjectResource(projectName) + fmt.Sprintf(`
resource "betterado_project_pipeline_settings" "test" {
  project_id               = betterado_project.project.id
  builds_enabled_for_forks = %t
}
`, value)
		}, true, false)
}

// TestAccProjectPipelineSettings_disableClassicPipelineCreation sets the combined flag
// together with the build and release flags it summarises to true, then to false.
func TestAccProjectPipelineSettings_disableClassicPipelineCreation(t *testing.T) {
	projectPipelineSettingsGatedRun(t, projectPipelineSettingsCombinedEnv,
		[]projectPipelineSettingsGatedAttr{
			{"disable_classic_pipeline_creation", "disableClassicPipelineCreation"},
			{"disable_classic_build_pipeline_creation", "disableClassicBuildPipelineCreation"},
			{"disable_classic_release_pipeline_creation", "disableClassicReleasePipelineCreation"},
		},
		func(projectName string, value bool) string {
			return testutils.HclProjectResource(projectName) + fmt.Sprintf(`
resource "betterado_project_pipeline_settings" "test" {
  project_id                                = betterado_project.project.id
  disable_classic_pipeline_creation         = %t
  disable_classic_build_pipeline_creation   = %t
  disable_classic_release_pipeline_creation = %t
}
`, value, value, value)
		}, true, false)
}

// TestAccProjectPipelineSettings_auditEnforceSettableVar sets audit_enforce_settable_var
// to true, then to false.
func TestAccProjectPipelineSettings_auditEnforceSettableVar(t *testing.T) {
	projectPipelineSettingsGatedRun(t, projectPipelineSettingsAuditEnv,
		[]projectPipelineSettingsGatedAttr{{"audit_enforce_settable_var", "auditEnforceSettableVar"}},
		func(projectName string, value bool) string {
			return testutils.HclProjectResource(projectName) + fmt.Sprintf(`
resource "betterado_project_pipeline_settings" "test" {
  project_id                 = betterado_project.project.id
  audit_enforce_settable_var = %t
}
`, value)
		}, true, false)
}
