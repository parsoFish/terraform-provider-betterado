//go:build (all || resource_feed) && !exclude_feed

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccFeedFramework_restoreAndPermanentDelete covers the soft-delete
// lifecycle: destroying a feed soft-deletes it, features.restore brings the
// soft-deleted feed of the same name back (same ID, planned settings applied),
// and features.permanent_delete purges it on the final destroy.
func TestAccFeedFramework_restoreAndPermanentDelete(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	tfNode := "betterado_feed.test"
	var firstID, firstProject string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedFrameworkPurged,
		Steps: []resource.TestStep{
			// 1. Create, with only soft delete on destroy.
			{
				Config: hclFeedFrameworkLifecycle(feedName, "initial", false, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", feedName),
					feedFrameworkRememberID(tfNode, &firstID),
					resource.TestCheckResourceAttrWith(tfNode, "project_id", func(v string) error {
						firstProject = v
						return nil
					}),
				),
			},
			// 2. Destroy: the feed is soft-deleted, not purged (checked before step 3).
			{
				Config:  hclFeedFrameworkLifecycle(feedName, "initial", false, false),
				Destroy: true,
			},
			// 3. Create again with restore = true: the soft-deleted feed comes
			//    back with its ID, and the planned description is applied.
			{
				PreConfig: func() {
					if err := feedFrameworkCheckSoftDeleted(firstID, feedName, firstProject); err != nil {
						t.Fatal(err)
					}
				},
				Config: hclFeedFrameworkLifecycle(feedName, "restored", true, true),
				Check: resource.ComposeTestCheckFunc(
					feedFrameworkIDUnchanged(tfNode, &firstID),
					resource.TestCheckResourceAttr(tfNode, "description", "restored"),
					resource.TestCheckNoResourceAttr(tfNode, "deleted_date"),
					resource.TestCheckResourceAttr(tfNode, "features.0.restore", "true"),
					resource.TestCheckResourceAttr(tfNode, "features.0.permanent_delete", "true"),
				),
			},
			{
				Config:             hclFeedFrameworkLifecycle(feedName, "restored", true, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// feedFrameworkCheckSoftDeleted asserts the feed is in the recycle bin: the
// change log reports a delete for its name, or it still reads by ID with a
// deletion date.
func feedFrameworkCheckSoftDeleted(feedID, name, projectID string) error {
	return testutils.EventuallyGone(func() error {
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		change, err := clients.FeedClient.GetFeedChange(context.Background(), feedapi.GetFeedChangeArgs{FeedId: &name, Project: nilIfEmptyStr(projectID)})
		if err == nil && change != nil && change.ChangeType != nil && *change.ChangeType == feedapi.ChangeTypeValues.Delete {
			return nil
		}
		f, err := clients.FeedClient.GetFeed(context.Background(), feedapi.GetFeedArgs{FeedId: &feedID, Project: nilIfEmptyStr(projectID)})
		if err == nil && f != nil && f.DeletedDate != nil {
			return nil
		}
		return fmt.Errorf("feed %s (%s) is not soft-deleted after destroy", feedID, name)
	})
}

// checkFeedFrameworkPurged asserts that a feed destroyed with
// permanent_delete = true is gone: the API answers 404, or reports a
// permanent deletion date.
func checkFeedFrameworkPurged(s *terraform.State) error {
	return testutils.EventuallyGone(func() error {
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		for _, res := range s.RootModule().Resources {
			if res.Type != "betterado_feed" {
				continue
			}
			id := res.Primary.ID
			f, err := clients.FeedClient.GetFeed(context.Background(), feedapi.GetFeedArgs{
				FeedId:  &id,
				Project: nilIfEmptyStr(res.Primary.Attributes["project_id"]),
			})
			if err != nil {
				continue // 404: purged
			}
			if f != nil && f.PermanentDeletedDate != nil {
				continue
			}
			return fmt.Errorf("feed %s should be permanently deleted after destroy", id)
		}
		return nil
	})
}

func hclFeedFrameworkLifecycle(name, description string, restore, permanentDelete bool) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_feed" "test" {
  name        = %[2]q
  project_id  = data.betterado_project.test.id
  description = %[3]q

  features {
    restore          = %[4]t
    permanent_delete = %[5]t
  }
}
`, SharedFixtureProjectName, name, description, restore, permanentDelete)
}
