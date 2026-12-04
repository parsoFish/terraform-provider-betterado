//go:build (all || resource_project_pipeline_settings) && !exclude_resource_project_pipeline_settings

package acceptancetests

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// projectPipelineSettingsForksAttr pairs a resource attribute with the key the service
// serves it under.
type projectPipelineSettingsForksAttr struct {
	attribute string
	apiKey    string
}

// projectPipelineSettingsGitHubScopeAttr is the one setting of this group the campaign
// organisation lets a private project change.
var projectPipelineSettingsGitHubScopeAttr = projectPipelineSettingsForksAttr{
	"enforce_referenced_github_repo_scoped_token", "enforceReferencedGitHubRepoScopedToken",
}

// projectPipelineSettingsForksAttrs are the fork, pull-request and failure-analysis
// settings of the resource. The service ignores a project's change to these unless fork
// protection is available to the project (a public project) or the organisation allows it.
var projectPipelineSettingsForksAttrs = []projectPipelineSettingsForksAttr{
	{"enforce_job_scope_for_forks", "enforceJobAuthScopeForForks"},
	{"enforce_no_access_to_secrets_from_forks", "enforceNoAccessToSecretsFromForks"},
	{"fork_protection_enabled", "forkProtectionEnabled"},
	{"is_comment_required_for_pull_request", "isCommentRequiredForPullRequest"},
	{"project_pipeline_failure_analysis_enabled", "projectPipelineFailureAnalysisEnabled"},
	{"require_comments_for_non_team_member_and_non_contributors", "requireCommentsForNonTeamMemberAndNonContributors"},
	{"require_comments_for_non_team_members_only", "requireCommentsForNonTeamMembersOnly"},
	{"restrict_eol_node_versions", "restrictEolNodeVersions"},
}

// projectPipelineSettingsForksProtectionEnv names the prerequisite of the gated fork test: a
// project (AZDO_TEST_EXISTING_PROJECT) where the fork protections can be changed.
const projectPipelineSettingsForksProtectionEnv = "AZDO_TEST_PIPELINE_SETTINGS_FORK_PROTECTION"

// projectPipelineSettingsForksServed reads a project's general settings as a JSON-keyed map.
func projectPipelineSettingsForksServed(projectID string) (map[string]any, error) {
	got, err := projectPipelineSettingsFixtureFromAPI(projectID)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		return nil, err
	}
	var asMap map[string]any
	return asMap, json.Unmarshal(encoded, &asMap)
}

// projectPipelineSettingsForksHCL is the resource without its settings; the project is
// the fixture project (AZDO_TEST_EXISTING_PROJECT overrides it), given by id.
const projectPipelineSettingsForksHCL = `
resource "betterado_project_pipeline_settings" "test" {
  project_id = %q
}
`

// hclProjectPipelineSettingsForks sets the given attributes on the fixture project.
func hclProjectPipelineSettingsForks(projectID string, attrs []projectPipelineSettingsForksAttr, values map[string]bool) string {
	var settings strings.Builder
	for _, attr := range attrs {
		if v, ok := values[attr.attribute]; ok {
			fmt.Fprintf(&settings, "  %s = %t\n", attr.attribute, v)
		}
	}
	return strings.TrimSuffix(fmt.Sprintf(projectPipelineSettingsForksHCL, projectID), "}\n") + settings.String() + "}\n"
}

// projectPipelineSettingsForksChecks asserts every value in state and as the service
// serves it (settings propagate after a write, hence EventuallyGone).
func projectPipelineSettingsForksChecks(attrs []projectPipelineSettingsForksAttr, tfNode, projectID string, values map[string]bool, evidence bool) resource.TestCheckFunc {
	funcs := make([]resource.TestCheckFunc, 0, len(values)+1)
	for _, attr := range attrs {
		if v, ok := values[attr.attribute]; ok {
			funcs = append(funcs, resource.TestCheckResourceAttr(tfNode, attr.attribute, fmt.Sprintf("%t", v)))
		}
	}
	funcs = append(funcs, func(_ *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			got, err := projectPipelineSettingsForksServed(projectID)
			if err != nil {
				return err
			}
			for _, attr := range attrs {
				want, ok := values[attr.attribute]
				if ok && got[attr.apiKey] != want {
					return fmt.Errorf("the service reports %s = %v, want %t", attr.apiKey, got[attr.apiKey], want)
				}
			}
			if evidence {
				apiURL := fmt.Sprintf("%s/%s/_apis/build/generalsettings?api-version=7.1", os.Getenv("AZDO_ORG_SERVICE_URL"), projectID)
				_ = testutils.CaptureLiveEvidence("acceptance-resource-project_pipeline_settings-forks", apiURL, got)
			}
			return nil
		})
	})
	return resource.ComposeTestCheckFunc(funcs...)
}

// projectPipelineSettingsForksRun runs on the shared fixture project: it records the
// project's settings, sets the opposite of every given setting, proves idempotency,
// changes every other one back, imports, and proves that destroying the resource puts
// every original value back. It skips unless gateEnv (when given) is set.
func projectPipelineSettingsForksRun(t *testing.T, attrs []projectPipelineSettingsForksAttr, gateEnv string) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	if gateEnv != "" && os.Getenv(gateEnv) == "" {
		t.Skipf("%s not set: needs a project where the fork protections can be changed (the campaign organisation's private projects ignore them)", gateEnv)
	}
	projectID := ResolveFixtureProjectID(t)
	tfNode := "betterado_project_pipeline_settings.test"

	before, err := projectPipelineSettingsForksServed(projectID)
	if err != nil {
		t.Fatalf("reading the fixture project's pipeline settings: %v", err)
	}
	original := map[string]bool{}
	first := map[string]bool{}
	second := map[string]bool{}
	for i, attr := range attrs {
		v, ok := before[attr.apiKey].(bool)
		if !ok {
			t.Fatalf("the service does not report %s for the fixture project", attr.apiKey)
		}
		original[attr.attribute] = v
		first[attr.attribute] = !v // a non-default value
		second[attr.attribute] = !v
		if i%2 == 0 { // the update step changes every other setting back
			second[attr.attribute] = v
		}
	}

	// Serial: the settings of the fixture project are one shared object, and the
	// fixture-project test of the resource (a ParallelTest, released only after every
	// serial test has finished) changes others of them.
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(_ *terraform.State) error {
			return testutils.EventuallyGone(func() error {
				got, err := projectPipelineSettingsForksServed(projectID)
				if err != nil {
					return err
				}
				for _, attr := range attrs {
					if got[attr.apiKey] != original[attr.attribute] {
						return fmt.Errorf("%s was not restored to %t after destroy: the service reports %v", attr.apiKey, original[attr.attribute], got[attr.apiKey])
					}
				}
				return nil
			})
		},
		Steps: []resource.TestStep{
			{
				Config: hclProjectPipelineSettingsForks(projectID, attrs, first),
				Check:  projectPipelineSettingsForksChecks(attrs, tfNode, projectID, first, true),
			},
			{
				Config:             hclProjectPipelineSettingsForks(projectID, attrs, first),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclProjectPipelineSettingsForks(projectID, attrs, second),
				Check:  projectPipelineSettingsForksChecks(attrs, tfNode, projectID, second, false),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccProjectPipelineSettings_githubRepoScopedToken sets
// enforce_referenced_github_repo_scoped_token (the service default is false) on the
// fixture project, then changes it back; destroying the resource restores the original.
func TestAccProjectPipelineSettings_githubRepoScopedToken(t *testing.T) {
	projectPipelineSettingsForksRun(t, []projectPipelineSettingsForksAttr{projectPipelineSettingsGitHubScopeAttr}, "")
}

// TestAccProjectPipelineSettings_forkSettings sets every fork, pull-request and failure
// analysis setting to the opposite of the project's value. Gated: the campaign
// organisation's private projects ignore these settings.
func TestAccProjectPipelineSettings_forkSettings(t *testing.T) {
	projectPipelineSettingsForksRun(t, projectPipelineSettingsForksAttrs, projectPipelineSettingsForksProtectionEnv)
}
