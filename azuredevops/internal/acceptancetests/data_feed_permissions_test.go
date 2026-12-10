//go:build (all || data_feed_permissions) && !exclude_data_feed_permissions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccFeedPermissionsDataSource_listsAndFilters grants a group of the shared
// fixture project the contributor role on a feed the test creates, then lists
// the feed's permissions: the group is there with its role and without an
// inherited flag, the identity filter narrows the list to it, and
// include_ids adds its identity id.
func TestAccFeedPermissionsDataSource_listsAndFilters(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()
	const all = "data.betterado_feed_permissions.all"
	const one = "data.betterado_feed_permissions.one"
	const direct = "data.betterado_feed_permissions.direct"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             feedBinCheckFeedsGone,
		Steps: []resource.TestStep{
			{
				Config: hclFeedPermissionsDataSource(feedName, groupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(all, "id"),
					feedPermissionsHasEntry(all, "betterado_feed_permission.test", "contributor"),
					resource.TestCheckResourceAttr(one, "permissions.#", "1"),
					resource.TestCheckResourceAttrPair(one, "permissions.0.identity_id", "betterado_feed_permission.test", "identity_id"),
					resource.TestCheckResourceAttrSet(one, "permissions.0.identity_descriptor"),
					resource.TestCheckResourceAttr(one, "permissions.0.role", "contributor"),
					resource.TestCheckResourceAttr(one, "permissions.0.is_inherited_role", "false"),
					resource.TestCheckResourceAttrSet(one, "permissions.0.display_name"),
					feedPermissionsAllDirect(direct),
					captureFeedPermissionsEvidence("betterado_feed.test"),
				),
			},
			// Idempotency: no perpetual diff.
			{
				Config:             hclFeedPermissionsDataSource(feedName, groupName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// feedPermissionsHasEntry checks that the permissions list of dataNode holds an
// entry for the identity of permissionNode with the given role. The feed lists
// identities by their identity descriptor, which is not the subject descriptor
// of the group, so the entry is matched by identity id.
func feedPermissionsHasEntry(dataNode, permissionNode, role string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[dataNode]
		if !ok {
			return fmt.Errorf("%s not found in state", dataNode)
		}
		permission, ok := s.RootModule().Resources[permissionNode]
		if !ok {
			return fmt.Errorf("%s not found in state", permissionNode)
		}
		identityID := permission.Primary.Attributes["identity_id"]
		for key, value := range ds.Primary.Attributes {
			if strings.HasSuffix(key, ".identity_id") && value == identityID {
				prefix := strings.TrimSuffix(key, ".identity_id")
				if got := ds.Primary.Attributes[prefix+".role"]; got != role {
					return fmt.Errorf("identity %s has role %q, want %q", identityID, got, role)
				}
				return nil
			}
		}
		return fmt.Errorf("%s lists no permission for identity %s", dataNode, identityID)
	}
}

// feedPermissionsAllDirect checks that exclude_inherited_permissions left no
// inherited entry and at least one entry in the list.
func feedPermissionsAllDirect(dataNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[dataNode]
		if !ok {
			return fmt.Errorf("%s not found in state", dataNode)
		}
		if ds.Primary.Attributes["permissions.#"] == "0" {
			return fmt.Errorf("%s lists no permission", dataNode)
		}
		for key, value := range ds.Primary.Attributes {
			if strings.HasSuffix(key, ".is_inherited_role") && value == "true" {
				return fmt.Errorf("%s: %s is true although inherited permissions were excluded", dataNode, key)
			}
		}
		return nil
	}
}

// captureFeedPermissionsEvidence does a real GET of the feed permissions and
// persists the response as live evidence. Best-effort: it never fails the test.
func captureFeedPermissionsEvidence(feedNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[feedNode]
		if !ok {
			return nil
		}
		feedID, projectID := rs.Primary.ID, rs.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		perms, err := clients.FeedClient.GetFeedPermissions(context.Background(), feedapi.GetFeedPermissionsArgs{
			FeedId: &feedID, Project: feedBinNilIfEmpty(projectID),
		})
		if err != nil {
			return nil
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-feed-permissions",
			fmt.Sprintf("%s/%s/_apis/packaging/feeds/%s/permissions?api-version=7.1-preview.1",
				strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, feedID), perms)
		return nil
	}
}

func hclFeedPermissionsDataSource(feedName, groupName string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_feed" "test" {
  name       = %[1]q
  project_id = data.betterado_project.test.id
}

resource "betterado_group" "test" {
  scope        = data.betterado_project.test.id
  display_name = %[2]q
}

resource "betterado_feed_permission" "test" {
  feed_id             = betterado_feed.test.id
  project_id          = betterado_feed.test.project_id
  identity_descriptor = betterado_group.test.descriptor
  role                = "contributor"
}

data "betterado_feed_permissions" "all" {
  feed_id     = betterado_feed.test.id
  project_id  = betterado_feed.test.project_id
  include_ids = true
  depends_on  = [betterado_feed_permission.test]
}

# The feed lists an identity by its identity descriptor: find the group's in
# the full list, then filter by it.
data "betterado_feed_permissions" "one" {
  feed_id             = betterado_feed.test.id
  project_id          = betterado_feed.test.project_id
  identity_descriptor = [for p in data.betterado_feed_permissions.all.permissions : p.identity_descriptor if p.identity_id == betterado_feed_permission.test.identity_id][0]
  include_ids         = true
}

data "betterado_feed_permissions" "direct" {
  feed_id                       = betterado_feed.test.id
  project_id                    = betterado_feed.test.project_id
  exclude_inherited_permissions = true
  depends_on                    = [betterado_feed_permission.test]
}
`, feedName, groupName, SharedFixtureProjectName)
}
