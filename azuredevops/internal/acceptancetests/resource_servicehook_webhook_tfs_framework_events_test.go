//go:build (all || resource_servicehook_webhook_tfs) && !exclude_servicehooks

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// A subscription declared disabled, then enabled: status is writable, and the
// server-computed attributes are populated.
func TestAccServicehookWebhookTfsFramework_statusAndServerFields(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	tfNode := "betterado_servicehook_webhook_tfs.status"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookWebhookTfsFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclServicehookWebhookTfsStatus(fixture.ProjectID, fixture.RepoID, "disabledByUser"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "status", "disabledByUser"),
					resource.TestCheckResourceAttrSet(tfNode, "tfs_subscription_id"),
					resource.TestCheckResourceAttrSet(tfNode, "modified_date"),
					resource.TestCheckResourceAttrSet(tfNode, "subscriber.id"),
					tfsHookComputedChecks(tfNode),
				),
			},
			{
				Config:             hclServicehookWebhookTfsStatus(fixture.ProjectID, fixture.RepoID, "disabledByUser"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclServicehookWebhookTfsStatus(fixture.ProjectID, fixture.RepoID, "enabled"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "status", "enabled"),
					resource.TestCheckResourceAttrSet(tfNode, "tfs_subscription_id"),
					resource.TestCheckResourceAttrSet(tfNode, "modified_date"),
					resource.TestCheckResourceAttrSet(tfNode, "modified_by.id"),
					resource.TestCheckResourceAttrSet(tfNode, "modified_by.display_name"),
					resource.TestCheckResourceAttrSet(tfNode, "subscriber.id"),
					resource.TestCheckResourceAttrSet(tfNode, "subscriber.display_name"),
				),
			},
			{
				Config:             hclServicehookWebhookTfsStatus(fixture.ProjectID, fixture.RepoID, "enabled"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// back to disabled: the update path writes the status too
			{
				Config: hclServicehookWebhookTfsStatus(fixture.ProjectID, fixture.RepoID, "disabledByUser"),
				Check:  resource.TestCheckResourceAttr(tfNode, "status", "disabledByUser"),
			},
			tfsHookImportStep(tfNode),
		},
	})
}

func hclServicehookWebhookTfsStatus(projectID, repoID, status string) string {
	return fmt.Sprintf(`
resource "betterado_servicehook_webhook_tfs" "status" {
  project_id = %[1]q
  url        = "https://example.com/webhook-status"
  status     = %[3]q
  git_push {
    repository_id = %[2]q
  }
}
`, projectID, repoID, status)
}

// The publisher-level team and subscriber inputs.
func TestAccServicehookWebhookTfsFramework_teamAndSubscriber(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	tfNode := "betterado_servicehook_webhook_tfs.scoped"
	teamA := "betterado_team.a"
	teamB := "betterado_team.b"
	// The hook is filtered on a tag nothing carries: a work item deleted in the
	// shared project by another run would otherwise put it on probation.
	names := [3]string{testutils.GenerateResourceName(), testutils.GenerateResourceName(), testutils.GenerateResourceName()}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookWebhookTfsFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclServicehookWebhookTfsTeamScoped(fixture.ProjectID, names, "a"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "team_id", teamA, "id"),
					resource.TestCheckResourceAttrPair(tfNode, "subscriber_id", teamA, "id"),
					tfsHookComputedChecks(tfNode),
				),
			},
			{
				Config:             hclServicehookWebhookTfsTeamScoped(fixture.ProjectID, names, "a"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclServicehookWebhookTfsTeamScoped(fixture.ProjectID, names, "b"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "team_id", teamB, "id"),
					resource.TestCheckResourceAttrPair(tfNode, "subscriber_id", teamB, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "subscriber.id"),
					resource.TestMatchResourceAttr(tfNode, "subscriber.display_name", regexp.MustCompile(regexp.QuoteMeta(names[1])+"$")),
				),
			},
			{
				Config:             hclServicehookWebhookTfsTeamScoped(fixture.ProjectID, names, "b"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			tfsHookImportStep(tfNode),
		},
	})
}

// hclServicehookWebhookTfsTeamScoped: names are the two team names and the unused tag, which is "a" or "b", the team the hook is scoped to.
func hclServicehookWebhookTfsTeamScoped(projectID string, names [3]string, which string) string {
	return fmt.Sprintf(`
resource "betterado_team" "a" {
  project_id = %[1]q
  name       = %[2]q
}

resource "betterado_team" "b" {
  project_id = %[1]q
  name       = %[3]q
}

resource "betterado_servicehook_webhook_tfs" "scoped" {
  project_id    = %[1]q
  url           = "https://example.com/webhook-team"
  team_id       = betterado_team.%[4]s.id
  subscriber_id = betterado_team.%[4]s.id
  work_item_deleted {
    tag = %[5]q
  }
}
`, projectID, names[0], names[1], which, names[2])
}

// The repository events, each filtered on a repository; the update drops the
// filter on one of them.
func TestAccServicehookWebhookTfsFramework_repositoryEvents(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	deleted := "betterado_servicehook_webhook_tfs.deleted"
	forked := "betterado_servicehook_webhook_tfs.forked"
	renamed := "betterado_servicehook_webhook_tfs.renamed"
	changed := "betterado_servicehook_webhook_tfs.status_changed"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookWebhookTfsFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclServicehookWebhookTfsRepositoryEvents(fixture.ProjectID, fixture.RepoID, "https://example.com/webhook-repo", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(deleted, "repository_deleted.#", "1"),
					resource.TestCheckResourceAttr(deleted, "repository_deleted.0.repository_id", fixture.RepoID),
					resource.TestCheckResourceAttr(forked, "repository_forked.0.repository_id", fixture.RepoID),
					resource.TestCheckResourceAttr(renamed, "repository_renamed.0.repository_id", fixture.RepoID),
					resource.TestCheckResourceAttr(changed, "repository_status_changed.0.repository_id", fixture.RepoID),
					tfsHookComputedChecks(deleted),
					tfsHookComputedChecks(forked),
					tfsHookComputedChecks(renamed),
					tfsHookComputedChecks(changed),
				),
			},
			{
				Config:             hclServicehookWebhookTfsRepositoryEvents(fixture.ProjectID, fixture.RepoID, "https://example.com/webhook-repo", true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclServicehookWebhookTfsRepositoryEvents(fixture.ProjectID, fixture.RepoID, "https://example.com/webhook-repo-v2", false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(deleted, "url", "https://example.com/webhook-repo-v2"),
					resource.TestCheckResourceAttr(deleted, "repository_deleted.#", "1"),
					resource.TestCheckNoResourceAttr(deleted, "repository_deleted.0.repository_id"),
					resource.TestCheckResourceAttr(forked, "repository_forked.0.repository_id", fixture.RepoID),
				),
			},
			{
				Config:             hclServicehookWebhookTfsRepositoryEvents(fixture.ProjectID, fixture.RepoID, "https://example.com/webhook-repo-v2", false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			tfsHookImportStep(deleted),
			tfsHookImportStep(forked),
			tfsHookImportStep(renamed),
			tfsHookImportStep(changed),
		},
	})
}

// filterDeleted: when false repository_deleted has no repository filter.
func hclServicehookWebhookTfsRepositoryEvents(projectID, repoID, url string, filterDeleted bool) string {
	deletedFilter := ""
	if filterDeleted {
		deletedFilter = fmt.Sprintf("repository_id = %q", repoID)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_webhook_tfs" "deleted" {
  project_id = %[1]q
  url        = %[3]q
  repository_deleted {
    %[4]s
  }
}

resource "betterado_servicehook_webhook_tfs" "forked" {
  project_id = %[1]q
  url        = %[3]q
  repository_forked {
    repository_id = %[2]q
  }
}

resource "betterado_servicehook_webhook_tfs" "renamed" {
  project_id = %[1]q
  url        = %[3]q
  repository_renamed {
    repository_id = %[2]q
  }
}

resource "betterado_servicehook_webhook_tfs" "status_changed" {
  project_id = %[1]q
  url        = %[3]q
  repository_status_changed {
    repository_id = %[2]q
  }
}
`, projectID, repoID, url, deletedFilter)
}

// The work item events, every filter set to a non-default value; the update
// changes them.
func TestAccServicehookWebhookTfsFramework_workItemEvents(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	commented := "betterado_servicehook_webhook_tfs.commented"
	created := "betterado_servicehook_webhook_tfs.created"
	deleted := "betterado_servicehook_webhook_tfs.deleted"
	restored := "betterado_servicehook_webhook_tfs.restored"
	updated := "betterado_servicehook_webhook_tfs.updated"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookWebhookTfsFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclServicehookWebhookTfsWorkItemEvents(fixture.ProjectID, "Bug", "alpha"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(commented, "work_item_commented.0.work_item_type", "Bug"),
					resource.TestCheckResourceAttr(commented, "work_item_commented.0.tag", "alpha"),
					resource.TestCheckResourceAttr(commented, "work_item_commented.0.area_path", SharedFixtureProjectName),
					resource.TestCheckResourceAttr(commented, "work_item_commented.0.comment_pattern", "needs review"),
					resource.TestCheckResourceAttr(created, "work_item_created.0.work_item_type", "Bug"),
					resource.TestCheckResourceAttr(created, "work_item_created.0.tag", "alpha"),
					resource.TestCheckResourceAttr(created, "work_item_created.0.area_path", SharedFixtureProjectName),
					resource.TestCheckResourceAttr(deleted, "work_item_deleted.0.work_item_type", "Bug"),
					resource.TestCheckResourceAttr(deleted, "work_item_deleted.0.tag", "alpha"),
					resource.TestCheckResourceAttr(restored, "work_item_restored.0.work_item_type", "Bug"),
					resource.TestCheckResourceAttr(restored, "work_item_restored.0.tag", "alpha"),
					resource.TestCheckResourceAttr(updated, "work_item_updated.0.work_item_type", "Bug"),
					resource.TestCheckResourceAttr(updated, "work_item_updated.0.changed_fields", "System.State"),
					resource.TestCheckResourceAttr(updated, "work_item_updated.0.tag", "alpha"),
					tfsHookComputedChecks(commented),
					tfsHookComputedChecks(created),
					tfsHookComputedChecks(deleted),
					tfsHookComputedChecks(restored),
					tfsHookComputedChecks(updated),
				),
			},
			{
				Config:             hclServicehookWebhookTfsWorkItemEvents(fixture.ProjectID, "Bug", "alpha"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclServicehookWebhookTfsWorkItemEvents(fixture.ProjectID, "Task", "beta"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(commented, "work_item_commented.0.work_item_type", "Task"),
					resource.TestCheckResourceAttr(commented, "work_item_commented.0.tag", "beta"),
					resource.TestCheckResourceAttr(created, "work_item_created.0.tag", "beta"),
					resource.TestCheckResourceAttr(deleted, "work_item_deleted.0.work_item_type", "Task"),
					resource.TestCheckResourceAttr(restored, "work_item_restored.0.tag", "beta"),
					resource.TestCheckResourceAttr(updated, "work_item_updated.0.work_item_type", "Task"),
				),
			},
			{
				Config:             hclServicehookWebhookTfsWorkItemEvents(fixture.ProjectID, "Task", "beta"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			tfsHookImportStep(commented),
			tfsHookImportStep(created),
			tfsHookImportStep(deleted),
			tfsHookImportStep(restored),
			tfsHookImportStep(updated),
		},
	})
}

func hclServicehookWebhookTfsWorkItemEvents(projectID, workItemType, tag string) string {
	return fmt.Sprintf(`
resource "betterado_servicehook_webhook_tfs" "commented" {
  project_id = %[1]q
  url        = "https://example.com/webhook-wi"
  work_item_commented {
    area_path       = %[4]q
    comment_pattern = "needs review"
    work_item_type  = %[2]q
    tag             = %[3]q
  }
}

resource "betterado_servicehook_webhook_tfs" "created" {
  project_id = %[1]q
  url        = "https://example.com/webhook-wi"
  work_item_created {
    area_path      = %[4]q
    work_item_type = %[2]q
    tag            = %[3]q
  }
}

resource "betterado_servicehook_webhook_tfs" "deleted" {
  project_id = %[1]q
  url        = "https://example.com/webhook-wi"
  work_item_deleted {
    work_item_type = %[2]q
    tag            = %[3]q
  }
}

resource "betterado_servicehook_webhook_tfs" "restored" {
  project_id = %[1]q
  url        = "https://example.com/webhook-wi"
  work_item_restored {
    work_item_type = %[2]q
    tag            = %[3]q
  }
}

resource "betterado_servicehook_webhook_tfs" "updated" {
  project_id = %[1]q
  url        = "https://example.com/webhook-wi"
  work_item_updated {
    work_item_type = %[2]q
    changed_fields = "System.State"
    tag            = %[3]q
  }
}
`, projectID, workItemType, tag, SharedFixtureProjectName)
}

// A TFVC check-in filter on a path.
func TestAccServicehookWebhookTfsFramework_tfvcCheckin(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	tfNode := "betterado_servicehook_webhook_tfs.tfvc"
	// The service requires the path to belong to the project.
	tfvcRoot := "$/" + SharedFixtureProjectName

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookWebhookTfsFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclServicehookWebhookTfsTfvc(fixture.ProjectID, tfvcRoot+"/src/app"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "tfvc_checkin.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "tfvc_checkin.0.path", tfvcRoot+"/src/app"),
					tfsHookComputedChecks(tfNode),
				),
			},
			{
				Config:             hclServicehookWebhookTfsTfvc(fixture.ProjectID, tfvcRoot+"/src/app"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclServicehookWebhookTfsTfvc(fixture.ProjectID, tfvcRoot+"/docs"),
				Check:  resource.TestCheckResourceAttr(tfNode, "tfvc_checkin.0.path", tfvcRoot+"/docs"),
			},
			tfsHookImportStep(tfNode),
		},
	})
}

func hclServicehookWebhookTfsTfvc(projectID, path string) string {
	return fmt.Sprintf(`
resource "betterado_servicehook_webhook_tfs" "tfvc" {
  project_id = %[1]q
  url        = "https://example.com/webhook-tfvc"
  tfvc_checkin {
    path = %[2]q
  }
}
`, projectID, path)
}

// The plan-time rejections of the status, team and subscriber inputs and of the
// event filters: nothing is created.
func TestAccServicehookWebhookTfsFramework_planValidationEventInputs(t *testing.T) {
	cases := []struct {
		name, body, expect string
	}{
		{"status not writable", `  status = "disabledBySystem"
  git_push {}
`, `(?s)status`},
		{"status unknown value", `  status = "paused"
  git_push {}
`, `(?s)status`},
		{"team_id not a guid", `  team_id = "my-team"
  git_push {}
`, `(?s)team_id`},
		{"subscriber_id not a guid", `  subscriber_id = "my-group"
  git_push {}
`, `(?s)subscriber_id`},
		{"repository_deleted repository_id", `  repository_deleted {
    repository_id = "not-a-guid"
  }
`, `(?s)repository_id`},
		{"repository_forked repository_id", `  repository_forked {
    repository_id = "not-a-guid"
  }
`, `(?s)repository_id`},
		{"repository_renamed repository_id", `  repository_renamed {
    repository_id = "not-a-guid"
  }
`, `(?s)repository_id`},
		{"repository_status_changed repository_id", `  repository_status_changed {
    repository_id = "not-a-guid"
  }
`, `(?s)repository_id`},
		{"tfvc path without the root", `  tfvc_checkin {
    path = "src/app"
  }
`, `(?s)path\s+must\s+start`},
		{"tfvc path with a forbidden character", `  tfvc_checkin {
    path = "$/src&app"
  }
`, `(?s)path\s+must\s+start`},
		{"comment_pattern only whitespace", `  work_item_commented {
    comment_pattern = "   "
  }
`, `(?s)comment_pattern`},
		{"comment_pattern forbidden character", `  work_item_commented {
    comment_pattern = "a<b"
  }
`, `(?s)comment_pattern`},
	}

	steps := make([]resource.TestStep, 0, len(cases))
	for _, c := range cases {
		steps = append(steps, resource.TestStep{
			Config:      hclServicehookWebhookTfsBad(c.body),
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

// hclServicehookWebhookTfsBad wraps the lines of a configuration that must be
// rejected at plan time.
func hclServicehookWebhookTfsBad(body string) string {
	return fmt.Sprintf(`
resource "betterado_servicehook_webhook_tfs" "bad" {
  project_id = "00000000-0000-0000-0000-000000000001"
  url        = "https://example.com/hook"
%s
}
`, body)
}
