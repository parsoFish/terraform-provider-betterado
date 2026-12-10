//go:build (all || resource_servicehook_webhook_tfs) && !exclude_servicehooks

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// tfsHookImportIgnore: the service never returns the basic auth password.
var tfsHookImportIgnore = []string{"basic_auth_password"}

func tfsHookImportStep(tfNode string) resource.TestStep {
	return resource.TestStep{
		ResourceName:            tfNode,
		ImportState:             true,
		ImportStateVerify:       true,
		ImportStateVerifyIgnore: tfsHookImportIgnore,
	}
}

// tfsHookComputedChecks asserts the server-computed attributes are populated.
func tfsHookComputedChecks(tfNode string) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttrSet(tfNode, "id"),
		resource.TestCheckResourceAttrSet(tfNode, "action_description"),
		resource.TestCheckResourceAttrSet(tfNode, "event_description"),
		resource.TestCheckResourceAttrSet(tfNode, "created_date"),
		resource.TestCheckResourceAttrSet(tfNode, "created_by.id"),
		resource.TestCheckResourceAttrSet(tfNode, "created_by.display_name"),
	)
}

func TestAccServicehookWebhookTfsFramework_basic(t *testing.T) {
	fixture := SharedReleaseFixture(t) // reuses betterado-standing-demo — no new project
	url := "https://example.com/webhook-fw"
	tfNode := "betterado_servicehook_webhook_tfs.fw_test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookWebhookTfsFrameworkDestroyed,
		Steps: []resource.TestStep{
			// Step 1: create + read-back of every attribute + capture evidence
			{
				Config: hclServicehookWebhookTfsFramework(fixture.ProjectID, fixture.RepoID, url, "first justification", "one", false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "url", url),
					resource.TestCheckResourceAttr(tfNode, "project_id", fixture.ProjectID),
					resource.TestCheckResourceAttr(tfNode, "git_push.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "git_push.0.repository_id", fixture.RepoID),
					resource.TestCheckResourceAttr(tfNode, "git_push.0.branch", "refs/heads/main"),
					resource.TestCheckResourceAttr(tfNode, "accept_untrusted_certs", "false"),
					resource.TestCheckResourceAttr(tfNode, "basic_auth_username", "hook-user"),
					resource.TestCheckResourceAttr(tfNode, "basic_auth_password", "hook-pass"),
					resource.TestCheckResourceAttr(tfNode, "http_headers.%", "2"),
					resource.TestCheckResourceAttr(tfNode, "http_headers.X-Env", "one"),
					resource.TestCheckResourceAttr(tfNode, "http_headers.X-Padded", " padded "),
					resource.TestCheckResourceAttr(tfNode, "business_justification", "first justification"),
					resource.TestCheckResourceAttr(tfNode, "resource_details_to_send", "all"),
					tfsHookComputedChecks(tfNode),
					captureServicehookWebhookTfsEvidence(tfNode),
				),
			},
			// Step 2: idempotency
			{
				Config:             hclServicehookWebhookTfsFramework(fixture.ProjectID, fixture.RepoID, url, "first justification", "one", false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 3: update every updatable attribute
			{
				Config: hclServicehookWebhookTfsFramework(fixture.ProjectID, fixture.RepoID, url+"-v2", "second justification", "two", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "url", url+"-v2"),
					resource.TestCheckResourceAttr(tfNode, "accept_untrusted_certs", "true"),
					resource.TestCheckResourceAttr(tfNode, "http_headers.X-Env", "two"),
					resource.TestCheckResourceAttr(tfNode, "business_justification", "second justification"),
					resource.TestCheckResourceAttr(tfNode, "resource_details_to_send", "minimal"),
					resource.TestCheckResourceAttr(tfNode, "messages_to_send", "text"),
					resource.TestCheckResourceAttr(tfNode, "action_description", "To host example.com"),
					tfsHookComputedChecks(tfNode),
				),
			},
			{
				Config:             hclServicehookWebhookTfsFramework(fixture.ProjectID, fixture.RepoID, url+"-v2", "second justification", "two", true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 4: import
			tfsHookImportStep(tfNode),
		},
	})
}

// hclServicehookWebhookTfsFramework: when updated is true the url, flags,
// justification, headers and the detail levels differ from the first config.
func hclServicehookWebhookTfsFramework(projectID, repoID, url, justification, envHeader string, updated bool) string {
	details, messages := "all", "all"
	if updated {
		details, messages = "minimal", "text"
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_webhook_tfs" "fw_test" {
  project_id               = %[1]q
  url                      = %[2]q
  accept_untrusted_certs   = %[3]t
  basic_auth_username      = "hook-user"
  basic_auth_password      = "hook-pass"
  business_justification   = %[4]q
  resource_details_to_send = %[5]q
  messages_to_send         = %[6]q
  http_headers = {
    "X-Env"    = %[7]q
    "X-Padded" = " padded "
  }
  git_push {
    repository_id = %[8]q
    branch        = "refs/heads/main"
  }
}
`, projectID, url, updated, justification, details, messages, envHeader, repoID)
}

func TestAccServicehookWebhookTfsFramework_buildCompleted(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	tfNode := "betterado_servicehook_webhook_tfs.build"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookWebhookTfsFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclServicehookWebhookTfsBuildCompleted(fixture.ProjectID, "Failed"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "build_completed.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "build_completed.0.build_status", "Failed"),
					resource.TestCheckResourceAttr(tfNode, "build_completed.0.definition_name", "nightly"),
					tfsHookComputedChecks(tfNode),
				),
			},
			{
				Config:             hclServicehookWebhookTfsBuildCompleted(fixture.ProjectID, "Failed"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclServicehookWebhookTfsBuildCompleted(fixture.ProjectID, "PartiallySucceeded"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "build_completed.0.build_status", "PartiallySucceeded"),
				),
			},
			tfsHookImportStep(tfNode),
		},
	})
}

func hclServicehookWebhookTfsBuildCompleted(projectID, status string) string {
	return fmt.Sprintf(`
resource "betterado_servicehook_webhook_tfs" "build" {
  project_id = %[1]q
  url        = "https://example.com/webhook-build"
  build_completed {
    definition_name = "nightly"
    build_status    = %[2]q
  }
}
`, projectID, status)
}

func TestAccServicehookWebhookTfsFramework_gitPullRequestCommented(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	tfNode := "betterado_servicehook_webhook_tfs.pr"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookWebhookTfsFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclServicehookWebhookTfsPRCommented(fixture.ProjectID, fixture.RepoID, "refs/heads/main"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "git_pull_request_commented.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "git_pull_request_commented.0.repository_id", fixture.RepoID),
					resource.TestCheckResourceAttr(tfNode, "git_pull_request_commented.0.branch", "refs/heads/main"),
					tfsHookComputedChecks(tfNode),
				),
			},
			{
				Config:             hclServicehookWebhookTfsPRCommented(fixture.ProjectID, fixture.RepoID, "refs/heads/main"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclServicehookWebhookTfsPRCommented(fixture.ProjectID, fixture.RepoID, "refs/heads/release"),
				Check:  resource.TestCheckResourceAttr(tfNode, "git_pull_request_commented.0.branch", "refs/heads/release"),
			},
			tfsHookImportStep(tfNode),
		},
	})
}

func TestAccServicehookWebhookTfsFramework_gitPullRequestCreated(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	tfNode := "betterado_servicehook_webhook_tfs.pr"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookWebhookTfsFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclServicehookWebhookTfsPRCreated(fixture.ProjectID, fixture.RepoID, "refs/heads/main"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "git_pull_request_created.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "git_pull_request_created.0.repository_id", fixture.RepoID),
					resource.TestCheckResourceAttr(tfNode, "git_pull_request_created.0.branch", "refs/heads/main"),
					tfsHookComputedChecks(tfNode),
				),
			},
			{
				Config:             hclServicehookWebhookTfsPRCreated(fixture.ProjectID, fixture.RepoID, "refs/heads/main"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// Drop the repository filter: every repository in the project.
				Config: hclServicehookWebhookTfsPRCreatedAnyRepo(fixture.ProjectID, "refs/heads/release"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "git_pull_request_created.0.branch", "refs/heads/release"),
					resource.TestCheckNoResourceAttr(tfNode, "git_pull_request_created.0.repository_id"),
				),
			},
			tfsHookImportStep(tfNode),
		},
	})
}

func TestAccServicehookWebhookTfsFramework_gitPullRequestMergeAttempted(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	tfNode := "betterado_servicehook_webhook_tfs.pr"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookWebhookTfsFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclServicehookWebhookTfsPRMergeAttempted(fixture.ProjectID, fixture.RepoID, "Conflicts"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "git_pull_request_merge_attempted.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "git_pull_request_merge_attempted.0.repository_id", fixture.RepoID),
					resource.TestCheckResourceAttr(tfNode, "git_pull_request_merge_attempted.0.merge_result", "Conflicts"),
					tfsHookComputedChecks(tfNode),
				),
			},
			{
				Config:             hclServicehookWebhookTfsPRMergeAttempted(fixture.ProjectID, fixture.RepoID, "Conflicts"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclServicehookWebhookTfsPRMergeAttempted(fixture.ProjectID, fixture.RepoID, "RejectedByPolicy"),
				Check:  resource.TestCheckResourceAttr(tfNode, "git_pull_request_merge_attempted.0.merge_result", "RejectedByPolicy"),
			},
			tfsHookImportStep(tfNode),
		},
	})
}

func TestAccServicehookWebhookTfsFramework_gitPullRequestUpdated(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	tfNode := "betterado_servicehook_webhook_tfs.pr"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookWebhookTfsFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclServicehookWebhookTfsPRUpdated(fixture.ProjectID, fixture.RepoID, "PushNotification"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "git_pull_request_updated.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "git_pull_request_updated.0.repository_id", fixture.RepoID),
					resource.TestCheckResourceAttr(tfNode, "git_pull_request_updated.0.notification_type", "PushNotification"),
					tfsHookComputedChecks(tfNode),
				),
			},
			{
				Config:             hclServicehookWebhookTfsPRUpdated(fixture.ProjectID, fixture.RepoID, "PushNotification"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclServicehookWebhookTfsPRUpdated(fixture.ProjectID, fixture.RepoID, "ReviewerVoteNotification"),
				Check:  resource.TestCheckResourceAttr(tfNode, "git_pull_request_updated.0.notification_type", "ReviewerVoteNotification"),
			},
			tfsHookImportStep(tfNode),
		},
	})
}

func hclServicehookWebhookTfsPRCommented(projectID, repoID, branch string) string {
	return fmt.Sprintf(`
resource "betterado_servicehook_webhook_tfs" "pr" {
  project_id = %[1]q
  url        = "https://example.com/webhook-pr"
  git_pull_request_commented {
    repository_id = %[2]q
    branch        = %[3]q
  }
}
`, projectID, repoID, branch)
}

func hclServicehookWebhookTfsPRCreated(projectID, repoID, branch string) string {
	return fmt.Sprintf(`
resource "betterado_servicehook_webhook_tfs" "pr" {
  project_id = %[1]q
  url        = "https://example.com/webhook-pr"
  git_pull_request_created {
    repository_id = %[2]q
    branch        = %[3]q
  }
}
`, projectID, repoID, branch)
}

// hclServicehookWebhookTfsPRCreatedAnyRepo has no repository filter: every
// repository in the project.
func hclServicehookWebhookTfsPRCreatedAnyRepo(projectID, branch string) string {
	return fmt.Sprintf(`
resource "betterado_servicehook_webhook_tfs" "pr" {
  project_id = %[1]q
  url        = "https://example.com/webhook-pr"
  git_pull_request_created {
    branch = %[2]q
  }
}
`, projectID, branch)
}

func hclServicehookWebhookTfsPRMergeAttempted(projectID, repoID, result string) string {
	return fmt.Sprintf(`
resource "betterado_servicehook_webhook_tfs" "pr" {
  project_id = %[1]q
  url        = "https://example.com/webhook-pr"
  git_pull_request_merge_attempted {
    repository_id = %[2]q
    merge_result  = %[3]q
  }
}
`, projectID, repoID, result)
}

func hclServicehookWebhookTfsPRUpdated(projectID, repoID, notification string) string {
	return fmt.Sprintf(`
resource "betterado_servicehook_webhook_tfs" "pr" {
  project_id = %[1]q
  url        = "https://example.com/webhook-pr"
  git_pull_request_updated {
    repository_id     = %[2]q
    notification_type = %[3]q
  }
}
`, projectID, repoID, notification)
}

func TestAccServicehookWebhookTfsFramework_workItemLinksChanged(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	created := "betterado_servicehook_webhook_tfs.created"
	updated := "betterado_servicehook_webhook_tfs.updated"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookWebhookTfsFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclServicehookWebhookTfsLinksChanged(fixture.ProjectID, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(created, "work_item_created.0.links_changed", "true"),
					resource.TestCheckResourceAttr(created, "work_item_created.0.tag", "linked"),
					resource.TestCheckResourceAttr(updated, "work_item_updated.0.links_changed", "true"),
					resource.TestCheckResourceAttr(updated, "work_item_updated.0.changed_fields", "System.Title"),
					tfsHookComputedChecks(created),
					tfsHookComputedChecks(updated),
				),
			},
			{
				Config:             hclServicehookWebhookTfsLinksChanged(fixture.ProjectID, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclServicehookWebhookTfsLinksChanged(fixture.ProjectID, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(created, "work_item_created.0.links_changed", "false"),
					resource.TestCheckResourceAttr(updated, "work_item_updated.0.links_changed", "false"),
				),
			},
			{
				Config:             hclServicehookWebhookTfsLinksChanged(fixture.ProjectID, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			tfsHookImportStep(created),
			tfsHookImportStep(updated),
		},
	})
}

func hclServicehookWebhookTfsLinksChanged(projectID string, links bool) string {
	return fmt.Sprintf(`
resource "betterado_servicehook_webhook_tfs" "created" {
  project_id = %[1]q
  url        = "https://example.com/webhook-wi-created"
  work_item_created {
    links_changed = %[2]t
    tag           = "linked"
  }
}

resource "betterado_servicehook_webhook_tfs" "updated" {
  project_id = %[1]q
  url        = "https://example.com/webhook-wi-updated"
  work_item_updated {
    links_changed  = %[2]t
    changed_fields = "System.Title"
  }
}
`, projectID, links)
}

// The events that declare no inputs: the nested project_id mirrors the
// top-level one, whether it is left empty or set.
func TestAccServicehookWebhookTfsFramework_projectScopedEvents(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	repo := "betterado_servicehook_webhook_tfs.repo_created"
	created := "betterado_servicehook_webhook_tfs.endpoint_created"
	updated := "betterado_servicehook_webhook_tfs.endpoint_updated"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookWebhookTfsFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclServicehookWebhookTfsProjectScoped(fixture.ProjectID, "https://example.com/webhook-scoped"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(repo, "repository_created.#", "1"),
					resource.TestCheckResourceAttr(repo, "repository_created.0.project_id", fixture.ProjectID),
					resource.TestCheckResourceAttr(created, "service_connection_created.0.project_id", fixture.ProjectID),
					resource.TestCheckResourceAttr(updated, "service_connection_updated.0.project_id", fixture.ProjectID),
					tfsHookComputedChecks(repo),
					tfsHookComputedChecks(created),
					tfsHookComputedChecks(updated),
				),
			},
			{
				Config:             hclServicehookWebhookTfsProjectScoped(fixture.ProjectID, "https://example.com/webhook-scoped"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclServicehookWebhookTfsProjectScoped(fixture.ProjectID, "https://example.com/webhook-scoped-v2"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(repo, "url", "https://example.com/webhook-scoped-v2"),
					resource.TestCheckResourceAttr(repo, "repository_created.0.project_id", fixture.ProjectID),
					resource.TestCheckResourceAttr(updated, "service_connection_updated.0.project_id", fixture.ProjectID),
				),
			},
			tfsHookImportStep(repo),
			tfsHookImportStep(created),
			tfsHookImportStep(updated),
		},
	})
}

func hclServicehookWebhookTfsProjectScoped(projectID, url string) string {
	return fmt.Sprintf(`
resource "betterado_servicehook_webhook_tfs" "repo_created" {
  project_id = %[1]q
  url        = %[2]q
  repository_created {}
}

resource "betterado_servicehook_webhook_tfs" "endpoint_created" {
  project_id = %[1]q
  url        = %[2]q
  service_connection_created {}
}

resource "betterado_servicehook_webhook_tfs" "endpoint_updated" {
  project_id = %[1]q
  url        = %[2]q
  service_connection_updated {
    project_id = %[1]q
  }
}
`, projectID, url)
}

// TestAccServicehookWebhookTfsFramework_planValidation holds the plan-time
// rejections: nothing is created.
func TestAccServicehookWebhookTfsFramework_planValidation(t *testing.T) {
	cases := []struct {
		config, expect string
	}{
		{
			// no event block
			config: `
resource "betterado_servicehook_webhook_tfs" "bad" {
  project_id = "00000000-0000-0000-0000-000000000001"
  url        = "https://example.com/hook"

}
`,
			expect: `(?is)exactly\s+one`,
		},
		{
			// two event blocks
			config: `
resource "betterado_servicehook_webhook_tfs" "bad" {
  project_id = "00000000-0000-0000-0000-000000000001"
  url        = "https://example.com/hook"
  git_push {}
  build_completed {}
}
`,
			expect: `(?is)(Invalid Attribute Combination|exactly\s+one)`,
		},
		{
			// repository_id not a guid
			config: `
resource "betterado_servicehook_webhook_tfs" "bad" {
  project_id = "00000000-0000-0000-0000-000000000001"
  url        = "https://example.com/hook"
  git_push {
    repository_id = "not-a-guid"
  }
}
`,
			expect: `(?s)repository_id`,
		},
		{
			// build_status
			config: `
resource "betterado_servicehook_webhook_tfs" "bad" {
  project_id = "00000000-0000-0000-0000-000000000001"
  url        = "https://example.com/hook"
  build_completed {
    build_status = "Done"
  }
}
`,
			expect: `(?s)build_status`,
		},
		{
			// merge_result
			config: `
resource "betterado_servicehook_webhook_tfs" "bad" {
  project_id = "00000000-0000-0000-0000-000000000001"
  url        = "https://example.com/hook"
  git_pull_request_merge_attempted {
    merge_result = "Merged"
  }
}
`,
			expect: `(?s)merge_result`,
		},
		{
			// notification_type
			config: `
resource "betterado_servicehook_webhook_tfs" "bad" {
  project_id = "00000000-0000-0000-0000-000000000001"
  url        = "https://example.com/hook"
  git_pull_request_updated {
    notification_type = "Anything"
  }
}
`,
			expect: `(?s)notification_type`,
		},
		{
			// basic_auth_username
			config: `
resource "betterado_servicehook_webhook_tfs" "bad" {
  project_id = "00000000-0000-0000-0000-000000000001"
  url        = "https://example.com/hook"
  git_push {}
  basic_auth_username = "has space"
}
`,
			expect: `(?s)whitespace`,
		},
		{
			// basic_auth_password
			config: `
resource "betterado_servicehook_webhook_tfs" "bad" {
  project_id = "00000000-0000-0000-0000-000000000001"
  url        = "https://example.com/hook"
  git_push {}
  basic_auth_password = "has space"
}
`,
			expect: `(?s)whitespace`,
		},
		{
			// header name
			config: `
resource "betterado_servicehook_webhook_tfs" "bad" {
  project_id = "00000000-0000-0000-0000-000000000001"
  url        = "https://example.com/hook"
  git_push {}
  http_headers = {
    "X:Bad" = "v"
  }
}
`,
			expect: `(?s)HTTP\s+header\s+name`,
		},
		{
			// header value
			config: `
resource "betterado_servicehook_webhook_tfs" "bad" {
  project_id = "00000000-0000-0000-0000-000000000001"
  url        = "https://example.com/hook"
  git_push {}
  http_headers = {
    "X-Bad" = "a\nb"
  }
}
`,
			expect: `(?s)HTTP\s+header\s+value`,
		},
		{
			// repository_created project
			config: `
resource "betterado_servicehook_webhook_tfs" "bad" {
  project_id = "00000000-0000-0000-0000-000000000001"
  url        = "https://example.com/hook"
  repository_created {
    project_id = "00000000-0000-0000-0000-000000000002"
  }
}
`,
			expect: `(?s)top-level`,
		},
		{
			// service_connection_updated project
			config: `
resource "betterado_servicehook_webhook_tfs" "bad" {
  project_id = "00000000-0000-0000-0000-000000000001"
  url        = "https://example.com/hook"
  service_connection_updated {
    project_id = "00000000-0000-0000-0000-000000000002"
  }
}
`,
			expect: `(?s)top-level`,
		},
	}

	steps := make([]resource.TestStep, 0, len(cases))
	for _, c := range cases {
		steps = append(steps, resource.TestStep{
			Config:      c.config,
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(c.expect),
		})
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps:                    steps,
	})
}

// checkServicehookWebhookTfsFrameworkDestroyed verifies the subscription is
// gone after destroy, waiting out the service's eventual consistency. Only a
// 404 counts as gone; any other error is returned.
func checkServicehookWebhookTfsFrameworkDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("checkServicehookWebhookTfsFrameworkDestroyed: build client: %w", err)
	}

	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_servicehook_webhook_tfs" {
			continue
		}
		subID, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("invalid subscription ID %q: %w", res.Primary.ID, err)
		}
		if err := testutils.EventuallyGone(func() error {
			_, err := clients.ServiceHooksClient.GetSubscription(context.Background(), servicehooks.GetSubscriptionArgs{
				SubscriptionId: &subID,
			})
			if err == nil {
				return fmt.Errorf("servicehook subscription %s still exists after destroy", res.Primary.ID)
			}
			if utils.ResponseWasNotFound(err) {
				return nil
			}
			return fmt.Errorf("looking up servicehook subscription %s: %w", res.Primary.ID, err)
		}); err != nil {
			return err
		}
	}
	return nil
}

// captureServicehookWebhookTfsEvidence performs a live ADO REST GET of the
// created subscription and persists it as forge demo live-evidence (before destroy).
// Best-effort: a capture failure never fails the acceptance test.
func captureServicehookWebhookTfsEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		subID, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return nil
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil // best-effort; do not fail the test
		}
		subscription, err := clients.ServiceHooksClient.GetSubscription(context.Background(), servicehooks.GetSubscriptionArgs{
			SubscriptionId: &subID,
		})
		if err != nil || subscription == nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		apiURL := fmt.Sprintf("%s/_apis/hooks/subscriptions/%s?api-version=7.1", orgURL, subID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-webhook-tfs", apiURL, subscription)
		return nil
	}
}
