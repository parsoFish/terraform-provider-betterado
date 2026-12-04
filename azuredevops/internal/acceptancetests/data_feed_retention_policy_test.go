//go:build (all || data_feed_retention_policy) && !exclude_data_feed_retention_policy

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccFeedRetentionPolicyDataSource_basic reads the retention policy of an
// org-scoped feed through data.betterado_feed_retention_policy and compares it
// with the resource that set it.
func TestAccFeedRetentionPolicyDataSource_basic(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	dsNode := "data.betterado_feed_retention_policy.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedRetentionPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclFeedRetentionPolicyDataSource(feedName, 40, 70),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsNode, "id", "betterado_feed.test", "id"),
					resource.TestCheckResourceAttrPair(dsNode, "feed_id", "betterado_feed.test", "id"),
					resource.TestCheckResourceAttr(dsNode, "count_limit", "40"),
					resource.TestCheckResourceAttr(dsNode, "days_to_keep_recently_downloaded_packages", "70"),
					resource.TestCheckNoResourceAttr(dsNode, "project_id"),
				),
			},
			{
				Config:             hclFeedRetentionPolicyDataSource(feedName, 40, 70),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccFeedRetentionPolicyDataSource_noPolicy reads a feed that has no
// retention policy: the values are null and the read does not fail.
func TestAccFeedRetentionPolicyDataSource_noPolicy(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	dsNode := "data.betterado_feed_retention_policy.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "betterado_feed" "test" {
  name = %[1]q

  features {
    permanent_delete = true
  }
}

data "betterado_feed_retention_policy" "test" {
  feed_id = betterado_feed.test.id
}
`, feedName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsNode, "id", "betterado_feed.test", "id"),
					resource.TestCheckNoResourceAttr(dsNode, "count_limit"),
					resource.TestCheckNoResourceAttr(dsNode, "days_to_keep_recently_downloaded_packages"),
				),
			},
		},
	})
}

func hclFeedRetentionPolicyDataSource(feedName string, count, days int) string {
	return fmt.Sprintf(`
resource "betterado_feed" "test" {
  name = %[1]q

  features {
    permanent_delete = true
  }
}

resource "betterado_feed_retention_policy" "test" {
  feed_id                                   = betterado_feed.test.id
  count_limit                               = %[2]d
  days_to_keep_recently_downloaded_packages = %[3]d
}

data "betterado_feed_retention_policy" "test" {
  feed_id = betterado_feed_retention_policy.test.feed_id
}
`, feedName, count, days)
}
