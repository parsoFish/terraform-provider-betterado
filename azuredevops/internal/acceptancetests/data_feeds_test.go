//go:build (all || data_feeds) && !exclude_data_feeds

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccFeedsDataSource_lists lists the feeds of the shared fixture project and
// of the organisation, with and without a role filter, and finds the feeds this
// test created in the lists they belong to.
func TestAccFeedsDataSource_lists(t *testing.T) {
	projectFeed := testutils.GenerateResourceName()
	orgFeed := testutils.GenerateResourceName()
	const feedRes = "betterado_feed.test"

	base := feedListSupportFeedHCL(projectFeed) + fmt.Sprintf(`
resource "betterado_feed" "org" {
  name = %q

  features {
    permanent_delete = true
  }
}
`, orgFeed)
	cfg := base + `
data "betterado_feeds" "project" {
  project_id = data.betterado_project.test.id
  depends_on = [betterado_feed.test, betterado_feed.org]
}

data "betterado_feeds" "admin" {
  project_id = data.betterado_project.test.id
  feed_role  = "administrator"
  depends_on = [betterado_feed.test, betterado_feed.org]
}

data "betterado_feeds" "org" {
  depends_on = [betterado_feed.test, betterado_feed.org]
}
`
	const byProject, byAdmin, byOrg = "data.betterado_feeds.project", "data.betterado_feeds.admin", "data.betterado_feeds.org"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             feedListSupportFeedDestroyed,
		Steps: []resource.TestStep{
			// The feed lists follow a create by a few seconds: let the service list both feeds first.
			{
				Config: base,
				Check: func(s *terraform.State) error {
					return feedsDataSourceWaitListed(s, "betterado_feed.test", "betterado_feed.org")
				},
			},
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(byProject, "id", "data.betterado_project.test", "id"),
					resource.TestCheckResourceAttr(byOrg, "id", "organization"),
					func(s *terraform.State) error {
						i, err := feedListSupportIndexOf(s, byProject, "feeds", "name", projectFeed)
						if err != nil {
							return err
						}
						wantID := s.RootModule().Resources[feedRes].Primary.ID
						wantProject := s.RootModule().Resources[feedRes].Primary.Attributes["project_id"]
						p := fmt.Sprintf("feeds.%d.", i)
						for key, want := range map[string]string{"id": wantID, "project_id": wantProject, "fully_qualified_name": projectFeed} {
							got, _ := feedListSupportAttr(s, byProject, p+key)
							if got != want {
								return fmt.Errorf("%s%s is %q, want %q", p, key, got, want)
							}
						}
						for _, key := range []string{"default_view_id", "capabilities"} {
							if got, _ := feedListSupportAttr(s, byProject, p+key); got == "" {
								return fmt.Errorf("%s%s is empty", p, key)
							}
						}
						// The feed was created by this test's administrator, so the role filter keeps it.
						if _, err := feedListSupportIndexOf(s, byAdmin, "feeds", "name", projectFeed); err != nil {
							return fmt.Errorf("administrator filter: %w", err)
						}
						// Without a project the list is the organisation's: its own feeds and those of its projects.
						k, err := feedListSupportIndexOf(s, byOrg, "feeds", "name", projectFeed)
						if err != nil {
							return fmt.Errorf("the organisation list: %w", err)
						}
						if got, _ := feedListSupportAttr(s, byOrg, fmt.Sprintf("feeds.%d.project_id", k)); got != wantProject {
							return fmt.Errorf("the project feed has project_id %q in the organisation list, want %q", got, wantProject)
						}
						// A project's list holds the project's feeds only.
						if _, err := feedListSupportIndexOf(s, byProject, "feeds", "name", orgFeed); err == nil {
							return fmt.Errorf("the project list holds the organisation feed %q", orgFeed)
						}
						j, err := feedListSupportIndexOf(s, byOrg, "feeds", "name", orgFeed)
						if err != nil {
							return err
						}
						if got, _ := feedListSupportAttr(s, byOrg, fmt.Sprintf("feeds.%d.project_id", j)); got != "" {
							return fmt.Errorf("an organisation feed has project_id %q", got)
						}
						return nil
					},
					feedsDataSourceEvidence(feedRes),
				),
			},
			{Config: cfg, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccFeedsDataSource_rejectsUnknownRole checks that a role the service has
// no such level for is rejected at plan time.
func TestAccFeedsDataSource_rejectsUnknownRole(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_feeds" "test" {
  feed_role = "owner"
}
`,
				ExpectError: regexp.MustCompile(`(?s)feed_role.*must be one of`),
			},
		},
	})
}

// feedsDataSourceEvidence records the service's own answer for the project's
// feed list, beside the one the data source gave.
func feedsDataSourceEvidence(feedNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[feedNode]
		if !ok {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return nil // best-effort
		}
		feeds, err := clients.FeedClient.GetFeeds(context.Background(), feedapi.GetFeedsArgs{Project: &projectID})
		if err != nil || feeds == nil {
			return nil
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-feeds", feedListSupportFeedsURL(projectID)+"?api-version=7.1", feeds)
		return nil
	}
}

// feedsDataSourceWaitListed waits until the service lists the project feed in
// its project's list and both feeds in the organisation's.
func feedsDataSourceWaitListed(s *terraform.State, projectFeedNode, orgFeedNode string) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("getting direct client: %v", err)
	}
	projectFeed := s.RootModule().Resources[projectFeedNode]
	orgFeed := s.RootModule().Resources[orgFeedNode]
	projectID := projectFeed.Primary.Attributes["project_id"]
	listed := func(project *string, ids ...string) (bool, error) {
		feeds, err := clients.FeedClient.GetFeeds(context.Background(), feedapi.GetFeedsArgs{Project: project})
		if err != nil || feeds == nil {
			return false, err
		}
		seen := map[string]bool{}
		for _, f := range *feeds {
			if f.Id != nil {
				seen[f.Id.String()] = true
			}
		}
		for _, id := range ids {
			if !seen[id] {
				return false, nil
			}
		}
		return true, nil
	}
	deadline := time.Now().Add(feedsDataSourceListTimeout)
	for {
		inProject, errProject := listed(&projectID, projectFeed.Primary.ID)
		inOrg, errOrg := listed(nil, projectFeed.Primary.ID, orgFeed.Primary.ID)
		if errProject == nil && errOrg == nil && inProject && inOrg {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the feeds were not listed within %s (project list: %v %v, organisation list: %v %v)",
				feedsDataSourceListTimeout, inProject, errProject, inOrg, errOrg)
		}
		time.Sleep(3 * time.Second)
	}
}

const feedsDataSourceListTimeout = 90 * time.Second
