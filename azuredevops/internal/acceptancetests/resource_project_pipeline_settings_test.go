//go:build (all || resource_project_pipeline_settings) && !exclude_resource_project_pipeline_settings

package acceptancetests

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccProjectPipelineSettings_Enabled operates on the betterado-standing-demo
// fixture project so that the captured evidence honestly references the standing-demo
// project GUID in its URL.
//
// Note: The betterado-standing-demo org enforces organization-level policies that
// pin enforce_job_scope, enforce_referenced_repo_scoped_token, enforce_settable_var,
// status_badges_are_private, and enforce_job_scope_for_release to true. These
// cannot be overridden at the project level. The test therefore operates only on
// publish_pipeline_metadata (which is not org-policy-locked) to demonstrate that
// the resource can read and write pipeline settings on the fixture project.
func TestAccProjectPipelineSettings_Enabled(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)

	tfNode := "betterado_project_pipeline_settings.test"

	// The value of publish_pipeline_metadata before Terraform manages the project:
	// the test sets the opposite, and destroying the resource must put it back.
	before, err := projectPipelineSettingsFixtureFromAPI(projectID)
	if err != nil {
		t.Fatalf("reading the fixture project's pipeline settings: %v", err)
	}
	if before.PublishPipelineMetadata == nil {
		t.Fatalf("the service does not report publishPipelineMetadata for the fixture project")
	}
	originalPublish := before.PublishPipelineMetadata
	publish := !*originalPublish

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkProjectPipelineSettingsPublishRestored(projectID, originalPublish),
		Steps: []resource.TestStep{
			{
				// Step 1: flip publish_pipeline_metadata (org-policy-locked settings
				// are left at their enforced true values).
				Config: hclProjectPipelineSettingsFixture(projectID, true, true, true, publish, true, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "enforce_job_scope", "true"),
					resource.TestCheckResourceAttr(tfNode, "enforce_referenced_repo_scoped_token", "true"),
					resource.TestCheckResourceAttr(tfNode, "enforce_settable_var", "true"),
					resource.TestCheckResourceAttr(tfNode, "publish_pipeline_metadata", fmt.Sprintf("%t", publish)),
					resource.TestCheckResourceAttr(tfNode, "status_badges_are_private", "true"),
					resource.TestCheckResourceAttr(tfNode, "enforce_job_scope_for_release", "true"),
					// The settings the resource reports but this configuration leaves open are
					// resolved after apply, never left unknown.
					resource.TestCheckResourceAttrSet(tfNode, "allow_projects_to_enable_pipeline_failure_analysis"),
					resource.TestCheckResourceAttrSet(tfNode, "builds_enabled_for_forks"),
					resource.TestCheckResourceAttrSet(tfNode, "disable_classic_build_pipeline_creation"),
					resource.TestCheckResourceAttrSet(tfNode, "disable_classic_pipeline_creation"),
					resource.TestCheckResourceAttrSet(tfNode, "disable_classic_release_pipeline_creation"),
					resource.TestCheckResourceAttrSet(tfNode, "disable_implied_yaml_ci_trigger"),
					resource.TestCheckResourceAttrSet(tfNode, "enable_shell_tasks_args_sanitizing"),
					resource.TestCheckResourceAttrSet(tfNode, "enable_shell_tasks_args_sanitizing_audit"),
					resource.TestCheckResourceAttrSet(tfNode, "enforce_even_stricter_job_auth_scope_in_run_related_apis"),
					resource.TestCheckResourceAttrSet(tfNode, "enforce_job_scope_for_forks"),
					resource.TestCheckResourceAttrSet(tfNode, "enforce_no_access_to_secrets_from_forks"),
					resource.TestCheckResourceAttrSet(tfNode, "enforce_referenced_github_repo_scoped_token"),
					resource.TestCheckResourceAttrSet(tfNode, "fork_protection_enabled"),
					resource.TestCheckResourceAttrSet(tfNode, "is_comment_required_for_pull_request"),
					resource.TestCheckResourceAttrSet(tfNode, "project_pipeline_failure_analysis_enabled"),
					resource.TestCheckResourceAttrSet(tfNode, "require_comments_for_non_team_member_and_non_contributors"),
					resource.TestCheckResourceAttrSet(tfNode, "require_comments_for_non_team_members_only"),
					resource.TestCheckResourceAttrSet(tfNode, "restrict_eol_node_versions"),
					captureProjectPipelineSettingsEvidence(tfNode),
				),
			},
			// Idempotency: the same configuration plans no change.
			{
				Config:             hclProjectPipelineSettingsFixture(projectID, true, true, true, publish, true, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by project id reproduces the state.
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccProjectPipelineSettings_allSettings runs on a throwaway project, so the
// settings it changes are its own. It sets values the service accepts at project
// scope, changes them, imports, and proves that destroying the resource puts the
// project's original settings back.
//
// disable_classic_build_pipeline_creation and
// enforce_even_stricter_job_auth_scope_in_run_related_apis are pinned to true by the
// organization (a project cannot turn them off), and
// allow_projects_to_enable_pipeline_failure_analysis is read-only: the test asserts
// the pinned values, not a change.
func TestAccProjectPipelineSettings_allSettings(t *testing.T) {
	if os.Getenv("AZDO_TEST_OWN_PROJECT") == "" {
		t.Skip("org project cap: this test creates a project; AZDO_TEST_OWN_PROJECT not set")
	}
	projectName := testutils.GenerateResourceName()
	tfNode := "betterado_project_pipeline_settings.test"

	var fresh map[string]any
	var evidence bool

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkProjectPipelineSettingsProjectGone,
		Steps: []resource.TestStep{
			{
				// The project alone: record the settings it starts with.
				Config: testutils.HclProjectResource(projectName),
				Check: func(s *terraform.State) error {
					got, err := projectPipelineSettingsFromAPI(s, &evidence)
					fresh = got
					return err
				},
			},
			{
				Config: hclProjectPipelineSettingsThrowaway(projectName, true, true, false, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "disable_classic_release_pipeline_creation", "true"),
					resource.TestCheckResourceAttr(tfNode, "disable_implied_yaml_ci_trigger", "true"),
					resource.TestCheckResourceAttr(tfNode, "enable_shell_tasks_args_sanitizing", "false"),
					resource.TestCheckResourceAttr(tfNode, "enable_shell_tasks_args_sanitizing_audit", "true"),
					resource.TestCheckResourceAttr(tfNode, "disable_classic_build_pipeline_creation", "true"),
					resource.TestCheckResourceAttr(tfNode, "enforce_even_stricter_job_auth_scope_in_run_related_apis", "true"),
					resource.TestCheckResourceAttr(tfNode, "allow_projects_to_enable_pipeline_failure_analysis", "false"),
					resource.TestCheckResourceAttrSet(tfNode, "builds_enabled_for_forks"),
					resource.TestCheckResourceAttrSet(tfNode, "disable_classic_pipeline_creation"),
					checkProjectPipelineSettingsServed(&evidence, map[string]any{
						"disableClassicReleasePipelineCreation":           true,
						"disableImpliedYAMLCiTrigger":                     true,
						"enableShellTasksArgsSanitizing":                  false,
						"enableShellTasksArgsSanitizingAudit":             true,
						"disableClassicBuildPipelineCreation":             true,
						"enforceEvenStricterJobAuthScopeInRunRelatedApis": true,
						"allowProjectsToEnablePipelineFailureAnalysis":    false,
					}),
				),
			},
			{
				Config:             hclProjectPipelineSettingsThrowaway(projectName, true, true, false, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// Update: two settings change, two stay.
				Config: hclProjectPipelineSettingsThrowaway(projectName, true, false, false, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "disable_classic_release_pipeline_creation", "true"),
					resource.TestCheckResourceAttr(tfNode, "disable_implied_yaml_ci_trigger", "false"),
					resource.TestCheckResourceAttr(tfNode, "enable_shell_tasks_args_sanitizing", "false"),
					resource.TestCheckResourceAttr(tfNode, "enable_shell_tasks_args_sanitizing_audit", "false"),
					checkProjectPipelineSettingsServed(&evidence, map[string]any{
						"disableClassicReleasePipelineCreation": true,
						"disableImpliedYAMLCiTrigger":           false,
						"enableShellTasksArgsSanitizing":        false,
						"enableShellTasksArgsSanitizingAudit":   false,
					}),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Removing the resource restores what the project had before Terraform
				// managed it.
				Config: testutils.HclProjectResource(projectName),
				Check: func(s *terraform.State) error {
					want := map[string]any{}
					for _, key := range []string{
						"disableClassicReleasePipelineCreation", "disableImpliedYAMLCiTrigger",
						"enableShellTasksArgsSanitizing", "enableShellTasksArgsSanitizingAudit",
					} {
						want[key] = fresh[key]
					}
					return checkProjectPipelineSettingsServed(&evidence, want)(s)
				},
			},
		},
	})
}

// projectPipelineSettingsDirectClient builds a client for the checks: the framework
// provider's Meta is not reachable from a ProtoV6 test.
func projectPipelineSettingsDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// projectPipelineSettingsFixtureFromAPI reads a project's general settings from the service.
func projectPipelineSettingsFixtureFromAPI(projectID string) (*build.PipelineGeneralSettings, error) {
	c, err := projectPipelineSettingsDirectClient()
	if err != nil {
		return nil, err
	}
	return c.BuildClient.GetBuildGeneralSettings(context.Background(), build.GetBuildGeneralSettingsArgs{Project: converter.String(projectID)})
}

// checkProjectPipelineSettingsPublishRestored is the CheckDestroy of the fixture-project
// test: the resource is gone, so the service must report publishPipelineMetadata at the
// value recorded before the test (the service settles asynchronously, hence EventuallyGone).
func checkProjectPipelineSettingsPublishRestored(projectID string, original *bool) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		want := *original
		return testutils.EventuallyGone(func() error {
			settings, err := projectPipelineSettingsFixtureFromAPI(projectID)
			if err != nil {
				return err
			}
			if settings.PublishPipelineMetadata == nil {
				return fmt.Errorf("the service does not report publishPipelineMetadata after destroy")
			}
			if *settings.PublishPipelineMetadata != want {
				return fmt.Errorf("publishPipelineMetadata was not restored to %t after destroy: the service reports %t", want, *settings.PublishPipelineMetadata)
			}
			return nil
		})
	}
}

// projectPipelineSettingsFromAPI reads the throwaway project's general settings from the
// service as a JSON-keyed map and, once per run, captures them as live evidence.
func projectPipelineSettingsFromAPI(s *terraform.State, evidence *bool) (map[string]any, error) {
	rs, ok := s.RootModule().Resources["betterado_project.project"]
	if !ok {
		return nil, fmt.Errorf("betterado_project.project is not in the state")
	}
	c, err := projectPipelineSettingsDirectClient()
	if err != nil {
		return nil, err
	}
	got, err := c.BuildClient.GetBuildGeneralSettings(context.Background(), build.GetBuildGeneralSettingsArgs{Project: converter.String(rs.Primary.ID)})
	if err != nil {
		return nil, err
	}
	if !*evidence {
		*evidence = true
		apiURL := fmt.Sprintf("%s/%s/_apis/build/generalsettings?api-version=7.1", os.Getenv("AZDO_ORG_SERVICE_URL"), rs.Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-project_pipeline_settings", apiURL, got)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		return nil, err
	}
	var asMap map[string]any
	return asMap, json.Unmarshal(encoded, &asMap)
}

// checkProjectPipelineSettingsServed waits (settings propagate asynchronously) until the
// service reports every wanted value.
func checkProjectPipelineSettingsServed(evidence *bool, want map[string]any) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			got, err := projectPipelineSettingsFromAPI(s, evidence)
			if err != nil {
				return err
			}
			for key, value := range want {
				if !reflect.DeepEqual(got[key], value) {
					return fmt.Errorf("the service reports %s = %v, want %v", key, got[key], value)
				}
			}
			return nil
		})
	}
}

// checkProjectPipelineSettingsProjectGone asks the service for the settings of every
// project the test created: once the project is deleted they are no longer served. With
// the project pool on, destroying a project releases it to the standing range and it keeps
// serving its settings, so a project that exists under a standing name counts as gone.
func checkProjectPipelineSettingsProjectGone(s *terraform.State) error {
	c, err := projectPipelineSettingsDirectClient()
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_project" {
			continue
		}
		id := rs.Primary.ID
		// Releasing a project is a rename back to a standing name, and a read straight after it can be
		// answered by a replica that still has the planned name: the project then looks live and serves its
		// settings. So each attempt asks again whether it was released before it asks about the settings.
		if err := testutils.EventuallyGone(func() error {
			if testutils.ProjectReleasedToPool(id) {
				return nil
			}
			if _, err := c.BuildClient.GetBuildGeneralSettings(context.Background(), build.GetBuildGeneralSettingsArgs{Project: converter.String(id)}); err == nil {
				return fmt.Errorf("the service still serves the pipeline settings of deleted project %s", id)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// hclProjectPipelineSettingsThrowaway sets the writable settings on a throwaway project.
func hclProjectPipelineSettingsThrowaway(projectName string, disableClassicRelease, disableImpliedYAML, sanitizing, sanitizingAudit bool) string {
	return testutils.HclProjectResource(projectName) + fmt.Sprintf(`
resource "betterado_project_pipeline_settings" "test" {
  project_id                                               = betterado_project.project.id
  disable_classic_build_pipeline_creation                  = true
  enforce_even_stricter_job_auth_scope_in_run_related_apis = true
  disable_classic_release_pipeline_creation                = %t
  disable_implied_yaml_ci_trigger                          = %t
  enable_shell_tasks_args_sanitizing                       = %t
  enable_shell_tasks_args_sanitizing_audit                 = %t
}
`, disableClassicRelease, disableImpliedYAML, sanitizing, sanitizingAudit)
}

// captureProjectPipelineSettingsEvidence captures live evidence of project_pipeline_settings
// for the forge demo pipeline. Best-effort: never fails the test check.
func captureProjectPipelineSettingsEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		if orgURL == "" {
			return nil
		}
		projectID := rs.Primary.Attributes["project_id"]
		apiURL := fmt.Sprintf("%s/%s/_apis/build/generalsettings?api-version=7.1", orgURL, projectID)
		attrs := map[string]string{
			"project_id":                           projectID,
			"enforce_job_scope":                    rs.Primary.Attributes["enforce_job_scope"],
			"enforce_referenced_repo_scoped_token": rs.Primary.Attributes["enforce_referenced_repo_scoped_token"],
			"enforce_settable_var":                 rs.Primary.Attributes["enforce_settable_var"],
			"publish_pipeline_metadata":            rs.Primary.Attributes["publish_pipeline_metadata"],
			"status_badges_are_private":            rs.Primary.Attributes["status_badges_are_private"],
			"enforce_job_scope_for_release":        rs.Primary.Attributes["enforce_job_scope_for_release"],
		}
		_ = testutils.CaptureLiveEvidence("project-pipeline-settings", apiURL, attrs)
		return nil
	}
}

// hclProjectPipelineSettingsFixture sets pipeline settings on the betterado-standing-demo
// fixture project (no project creation — uses the fixture project ID directly).
func hclProjectPipelineSettingsFixture(projectID string, enforceJobAuthScope, enforceReferencedRepoScopedToken, enforceSettableVar, publishPipelineMetadata, statusBadgesArePrivate, enforceJobAuthScopeForReleases bool) string {
	return fmt.Sprintf(`
resource "betterado_project_pipeline_settings" "test" {
  project_id                           = %q
  enforce_job_scope                    = %t
  enforce_referenced_repo_scoped_token = %t
  enforce_settable_var                 = %t
  publish_pipeline_metadata            = %t
  status_badges_are_private            = %t
  enforce_job_scope_for_release        = %t
}
`, projectID, enforceJobAuthScope, enforceReferencedRepoScopedToken, enforceSettableVar, publishPipelineMetadata, statusBadgesArePrivate, enforceJobAuthScopeForReleases)
}
