//go:build (all || data_project_pipeline_settings) && !exclude_data_project_pipeline_settings

package acceptancetests

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// projectPipelineSettingsDataAttrs binds every attribute of the data source to the key
// the service serves it under.
var projectPipelineSettingsDataAttrs = append([]projectPipelineSettingsForksAttr{
	{"enforce_job_scope", "enforceJobAuthScope"},
	{"enforce_referenced_repo_scoped_token", "enforceReferencedRepoScopedToken"},
	{"enforce_settable_var", "enforceSettableVar"},
	{"publish_pipeline_metadata", "publishPipelineMetadata"},
	{"status_badges_are_private", "statusBadgesArePrivate"},
	{"enforce_job_scope_for_release", "enforceJobAuthScopeForReleases"},
	{"allow_projects_to_enable_pipeline_failure_analysis", "allowProjectsToEnablePipelineFailureAnalysis"},
	{"audit_enforce_settable_var", "auditEnforceSettableVar"},
	{"builds_enabled_for_forks", "buildsEnabledForForks"},
	{"disable_classic_build_pipeline_creation", "disableClassicBuildPipelineCreation"},
	{"disable_classic_pipeline_creation", "disableClassicPipelineCreation"},
	{"disable_classic_release_pipeline_creation", "disableClassicReleasePipelineCreation"},
	{"disable_implied_yaml_ci_trigger", "disableImpliedYAMLCiTrigger"},
	{"enable_shell_tasks_args_sanitizing", "enableShellTasksArgsSanitizing"},
	{"enable_shell_tasks_args_sanitizing_audit", "enableShellTasksArgsSanitizingAudit"},
	{"enforce_even_stricter_job_auth_scope_in_run_related_apis", "enforceEvenStricterJobAuthScopeInRunRelatedApis"},
	{projectPipelineSettingsGitHubScopeAttr.attribute, projectPipelineSettingsGitHubScopeAttr.apiKey},
}, projectPipelineSettingsForksAttrs...)

// TestAccProjectPipelineSettings_dataSource reads the pipeline settings of the shared
// fixture project and asserts every attribute against what the service serves.
func TestAccProjectPipelineSettings_dataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	tfNode := "data.betterado_project_pipeline_settings.test"

	config := fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}

data "betterado_project_pipeline_settings" "test" {
  project_id = data.betterado_project.project.id
}
`, SharedFixtureProjectName)

	// Serial: the settings of the fixture project change while the fixture-project test of
	// the resource runs (a ParallelTest, released only after every serial test has
	// finished), and this test compares them with the service's answer.
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		// A data source creates nothing: there is nothing to destroy.
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "project_id", projectID),
					resource.TestCheckResourceAttr(tfNode, "id", projectID),
					checkProjectPipelineSettingsDataAgainstAPI(tfNode, projectID),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkProjectPipelineSettingsDataAgainstAPI compares every attribute with the service's
// answer: a reported setting equals it, an unreported one is absent from the state.
func checkProjectPipelineSettingsDataAgainstAPI(tfNode, projectID string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s is not in the state", tfNode)
		}
		got, err := projectPipelineSettingsForksServed(projectID)
		if err != nil {
			return err
		}
		apiURL := fmt.Sprintf("%s/%s/_apis/build/generalsettings?api-version=7.1", os.Getenv("AZDO_ORG_SERVICE_URL"), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-project_pipeline_settings", apiURL, got)

		reported := 0
		for _, attr := range projectPipelineSettingsDataAttrs {
			served, isServed := got[attr.apiKey].(bool)
			stored, isStored := rs.Primary.Attributes[attr.attribute]
			switch {
			case isServed && !isStored:
				return fmt.Errorf("%s: the service reports %t but the data source has no value", attr.attribute, served)
			case isServed && stored != fmt.Sprintf("%t", served):
				return fmt.Errorf("%s: the data source holds %s, the service reports %t", attr.attribute, stored, served)
			case !isServed && isStored:
				return fmt.Errorf("%s: the service does not report it but the data source holds %s", attr.attribute, stored)
			}
			if isServed {
				reported++
			}
		}
		if reported == 0 {
			return fmt.Errorf("the service reported none of the settings")
		}
		return nil
	}
}
