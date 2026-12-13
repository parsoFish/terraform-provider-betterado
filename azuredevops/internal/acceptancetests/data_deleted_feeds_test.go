//go:build (all || data_deleted_feeds) && !exclude_data_deleted_feeds

package acceptancetests

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// deletedFeedsListed reports whether the data source lists a feed of that name,
// returning the position in the list.
func deletedFeedsListed(s *terraform.State, node, name string) (int, error) {
	rs, ok := s.RootModule().Resources[node]
	if !ok {
		return 0, fmt.Errorf("data source %s not found in state", node)
	}
	n, err := strconv.Atoi(rs.Primary.Attributes["feeds.#"])
	if err != nil {
		return 0, fmt.Errorf("feeds.# is not a number: %w", err)
	}
	for i := 0; i < n; i++ {
		if rs.Primary.Attributes[fmt.Sprintf("feeds.%d.name", i)] == name {
			return i, nil
		}
	}
	return 0, fmt.Errorf("none of the %d feeds in the recycle bin is named %q", n, name)
}

// TestAccDeletedFeedsDataSource_lists destroys a feed of the shared fixture
// project and finds it in the project's recycle bin and in the organisation's,
// with its deletion dates.
func TestAccDeletedFeedsDataSource_lists(t *testing.T) {
	testutils.LockSharedObjects(t)
	feedName := testutils.GenerateResourceName()
	projectOnly := fmt.Sprintf(`
data "betterado_project" "test" {
  name = %q
}
`, SharedFixtureProjectName)
	withFeed := projectOnly + fmt.Sprintf(`
resource "betterado_feed" "test" {
  name       = %q
  project_id = data.betterado_project.test.id
}
`, feedName)
	lists := projectOnly + `
data "betterado_deleted_feeds" "project" {
  project_id = data.betterado_project.test.id
}

data "betterado_deleted_feeds" "org" {}
`

	const byProject, byOrg = "data.betterado_deleted_feeds.project", "data.betterado_deleted_feeds.org"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{Config: withFeed},
			// The feed leaves the configuration: destroy soft-deletes it.
			{Config: projectOnly},
			{
				Config: lists,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(byProject, "id"),
					func(s *terraform.State) error {
						i, err := deletedFeedsListed(s, byProject, feedName)
						if err != nil {
							return err
						}
						attrs := s.RootModule().Resources[byProject].Primary.Attributes
						p := fmt.Sprintf("feeds.%d.", i)
						for _, k := range []string{"id", "project_id", "deleted_date", "scheduled_permanent_delete_date"} {
							if attrs[p+k] == "" {
								return fmt.Errorf("feeds.%d.%s is empty", i, k)
							}
						}
						return nil
					},
					func(s *terraform.State) error {
						_, err := deletedFeedsListed(s, byOrg, feedName)
						return err
					},
				),
			},
		},
	})
}
