//go:build all || data_feeds || data_feed_views || data_feed_recycle_bin_packages || data_feed_universal_package_metadata || data_feed_universal_package_version

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// feedListSupportFeedHCL is the shared fixture project and one feed in it, which
// is deleted for good when the test destroys it.
func feedListSupportFeedHCL(feedName string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_feed" "test" {
  name       = %[1]q
  project_id = data.betterado_project.test.id

  features {
    permanent_delete = true
  }
}
`, feedName, SharedFixtureProjectName)
}

// feedListSupportIndexOf returns the position of the element of the list
// attribute (for example "feeds") whose key (for example "name") has the value.
func feedListSupportIndexOf(s *terraform.State, node, list, key, value string) (int, error) {
	rs, ok := s.RootModule().Resources[node]
	if !ok {
		return 0, fmt.Errorf("data source %s not found in state", node)
	}
	n, err := strconv.Atoi(rs.Primary.Attributes[list+".#"])
	if err != nil {
		return 0, fmt.Errorf("%s.# of %s is not a number: %w", list, node, err)
	}
	for i := 0; i < n; i++ {
		if rs.Primary.Attributes[fmt.Sprintf("%s.%d.%s", list, i, key)] == value {
			return i, nil
		}
	}
	return 0, fmt.Errorf("none of the %d elements of %s.%s has %s %q", n, node, list, key, value)
}

// feedListSupportAttr returns attribute path of a data source.
func feedListSupportAttr(s *terraform.State, node, path string) (string, error) {
	rs, ok := s.RootModule().Resources[node]
	if !ok {
		return "", fmt.Errorf("%s not found in state", node)
	}
	return rs.Primary.Attributes[path], nil
}

// feedListSupportOrgURL is the organisation URL without a trailing slash.
func feedListSupportOrgURL() string {
	return strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
}

// feedListSupportFeedsURL is the REST url of the packaging root of a project, or
// of the organisation when projectID is empty.
func feedListSupportFeedsURL(projectID string) string {
	if projectID == "" {
		return feedListSupportOrgURL() + "/_apis/packaging/feeds"
	}
	return feedListSupportOrgURL() + "/" + projectID + "/_apis/packaging/feeds"
}

// feedListSupportFeedDestroyed is the CheckDestroy of the tests that create a
// betterado_feed: the service stops serving the feed (or marks it deleted).
func feedListSupportFeedDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("getting direct client: %v", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_feed" {
			continue
		}
		id, projectID := res.Primary.ID, res.Primary.Attributes["project_id"]
		err := testutils.EventuallyGone(func() error {
			got, getErr := clients.FeedClient.GetFeed(context.Background(), feedapi.GetFeedArgs{
				FeedId: &id, Project: feedListSupportNilIfEmpty(projectID),
			})
			if getErr != nil {
				return nil // a 404 or a "has been deleted" error: gone
			}
			if got != nil && got.DeletedDate != nil {
				return nil
			}
			return fmt.Errorf("feed %s still exists after destroy", id)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// feedListSupportRequireEnv skips the test unless every variable is set, and
// returns their values in order.
func feedListSupportRequireEnv(t *testing.T, names ...string) []string {
	t.Helper()
	values := make([]string, 0, len(names))
	for _, name := range names {
		v := os.Getenv(name)
		if v == "" {
			t.Skipf("%s not set", name)
		}
		values = append(values, v)
	}
	return values
}

// feedUniversalSupportConfig is the config of a Universal Package data source
// of the given type for a package that already exists, in the project of
// AZDO_TEST_UPACK_PROJECT_ID or, without it, in an organisation feed.
func feedUniversalSupportConfig(dataSource, feedID, name, version string) string {
	attrs := []string{
		fmt.Sprintf("  feed_id         = %q", feedID),
		fmt.Sprintf("  package_name    = %q", name),
		fmt.Sprintf("  package_version = %q", version),
	}
	if id := os.Getenv("AZDO_TEST_UPACK_PROJECT_ID"); id != "" {
		attrs = append(attrs, fmt.Sprintf("  project_id      = %q", id))
	}
	return "\ndata \"" + dataSource + "\" \"test\" {\n" + strings.Join(attrs, "\n") + "\n}\n"
}

// feedListSupportNilIfEmpty is nil for "", so an organisation feed is asked for
// without a project.
func feedListSupportNilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
