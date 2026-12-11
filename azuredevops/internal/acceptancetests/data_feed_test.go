//go:build (all || data_source_feed) && !exclude_feed

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// ── Feed data source tests ────────────────────────────────────────────────────

func TestAccFeedDataSource_byName(t *testing.T) {
	name := testutils.GenerateResourceName()

	tfNode := "data.betterado_feed.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclFeedDataSourceByName(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "name"),
					resource.TestCheckResourceAttrSet(tfNode, "feed_id"),
				),
			},
		},
	})
}

func TestAccFeedDataSource_byId(t *testing.T) {
	name := testutils.GenerateResourceName()

	tfNode := "data.betterado_feed.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclFeedDataSourceByID(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "name"),
					resource.TestCheckResourceAttrSet(tfNode, "feed_id"),
				),
			},
		},
	})
}

// ── Framework data source acceptance tests ────────────────────────────────────

// TestAccFeedDataSourceFramework_byName verifies data.betterado_feed (framework
// path) when configured with a feed name pointing to an existing org-scoped feed.
// AC1: name, feed_id, and id are set; idempotency re-plan produces no diff.
func TestAccFeedDataSourceFramework_byName(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	dsNode := "data.betterado_feed.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclFeedDataSourceFrameworkByName(feedName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(dsNode, "name"),
					resource.TestCheckResourceAttrSet(dsNode, "feed_id"),
					resource.TestCheckResourceAttrSet(dsNode, "id"),
				),
			},
			// AC1: idempotency — no perpetual diff.
			{
				Config:             hclFeedDataSourceFrameworkByName(feedName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccFeedDataSourceFramework_byId verifies data.betterado_feed (framework
// path) when configured with a feed_id (UUID) pointing to an existing
// project-scoped feed.
// AC2: name, feed_id, project_id, and id are set; idempotency re-plan produces no diff.
func TestAccFeedDataSourceFramework_byId(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	dsNode := "data.betterado_feed.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclFeedDataSourceFrameworkByID(feedName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(dsNode, "name"),
					resource.TestCheckResourceAttrSet(dsNode, "feed_id"),
					resource.TestCheckResourceAttrSet(dsNode, "id"),
					resource.TestCheckResourceAttrSet(dsNode, "project_id"),
					resource.TestCheckResourceAttr(dsNode, "description", "feed data source description"),
					resource.TestCheckResourceAttr(dsNode, "badges_enabled", "true"),
					resource.TestCheckResourceAttr(dsNode, "hide_deleted_package_versions", "true"),
					resource.TestCheckResourceAttr(dsNode, "is_enabled", "true"),
					resource.TestCheckResourceAttr(dsNode, "is_read_only", "false"),
					resource.TestCheckResourceAttr(dsNode, "capabilities", "defaultCapabilities"),
					resource.TestCheckResourceAttrSet(dsNode, "default_view_id"),
					resource.TestCheckResourceAttrSet(dsNode, "fully_qualified_id"),
					resource.TestCheckResourceAttrSet(dsNode, "fully_qualified_name"),
					resource.TestCheckNoResourceAttr(dsNode, "deleted_date"),
					resource.TestCheckNoResourceAttr(dsNode, "permanent_deleted_date"),
					resource.TestCheckResourceAttrPair(dsNode, "default_view_id", "betterado_feed.test", "default_view_id"),
					resource.TestCheckResourceAttrPair(dsNode, "fully_qualified_id", "betterado_feed.test", "fully_qualified_id"),
					resource.TestCheckResourceAttrPair(dsNode, "fully_qualified_name", "betterado_feed.test", "fully_qualified_name"),
					resource.TestCheckResourceAttrPair(dsNode, "capabilities", "betterado_feed.test", "capabilities"),
					feedDataSourceMatchesAPI(dsNode),
				),
			},
			// AC2: idempotency — no perpetual diff.
			{
				Config:             hclFeedDataSourceFrameworkByID(feedName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccFeedDataSourceFramework_notFound verifies that a feed that does not
// exist fails the read instead of yielding a data source with a null id.
func TestAccFeedDataSourceFramework_notFound(t *testing.T) {
	missing := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclFeedDataSourceNotFound(missing),
				ExpectError: regexp.MustCompile(`(?s)Feed not found.*` + regexp.QuoteMeta(missing)),
			},
		},
	})
}

// feedDataSourceMatchesAPI asserts that the exposed fields equal what the API
// returns for the feed (the read-back of the data source).
func feedDataSourceMatchesAPI(dsNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", dsNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("getting direct client: %w", err)
		}
		id := res.Primary.Attributes["feed_id"]
		return testutils.EventuallyGone(func() error {
			f, err := clients.FeedClient.GetFeed(context.Background(), feedapi.GetFeedArgs{
				FeedId:  &id,
				Project: nilIfEmptyStr(res.Primary.Attributes["project_id"]),
			})
			if err != nil {
				return err
			}
			attrs := res.Primary.Attributes
			boolStr := func(p *bool) string { return strconv.FormatBool(p != nil && *p) }
			want := map[string]string{
				"description":                   *f.Description,
				"badges_enabled":                boolStr(f.BadgesEnabled),
				"hide_deleted_package_versions": boolStr(f.HideDeletedPackageVersions),
				"is_enabled":                    boolStr(f.IsEnabled),
				"is_read_only":                  boolStr(f.IsReadOnly),
				"default_view_id":               f.DefaultViewId.String(),
				"fully_qualified_id":            *f.FullyQualifiedId,
				"fully_qualified_name":          *f.FullyQualifiedName,
				"capabilities":                  string(*f.Capabilities),
			}
			for k, v := range want {
				if attrs[k] != v {
					return fmt.Errorf("%s is %q in state, %q in the API", k, attrs[k], v)
				}
			}
			return nil
		})
	}
}

// ── HCL helpers ───────────────────────────────────────────────────────────────

func hclFeedDataSourceByName(name string) string {
	return fmt.Sprintf(`
resource "betterado_feed" "test" {
  name = "%s"
}

data "betterado_feed" "test" {
  name = betterado_feed.test.name
}`, name)
}

func hclFeedDataSourceByID(feedID string) string {
	return fmt.Sprintf(`
resource "betterado_feed" "test" {
  name = "%s"
}

data "betterado_feed" "test" {
  feed_id = betterado_feed.test.id
}`, feedID)
}

// hclFeedDataSourceNotFound reads a feed that does not exist.
func hclFeedDataSourceNotFound(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %q
}

data "betterado_feed" "test" {
  name       = %q
  project_id = data.betterado_project.test.id
}
`, SharedFixtureProjectName, name)
}

// hclFeedDataSourceFrameworkByName creates an org-scoped feed then reads it
// back via the framework data source using name.
func hclFeedDataSourceFrameworkByName(name string) string {
	return fmt.Sprintf(`
resource "betterado_feed" "test" {
  name = %q
}

data "betterado_feed" "test" {
  name = betterado_feed.test.name
}
`, name)
}

// hclFeedDataSourceFrameworkByID creates a project-scoped feed then reads it
// back via the framework data source using feed_id (UUID).
func hclFeedDataSourceFrameworkByID(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %q
}

resource "betterado_feed" "test" {
  name                          = %q
  project_id                    = data.betterado_project.test.id
  description                   = "feed data source description"
  badges_enabled                = true
  hide_deleted_package_versions = true

  features {
    permanent_delete = true
  }
}

data "betterado_feed" "test" {
  feed_id    = betterado_feed.test.id
  project_id = betterado_feed.test.project_id
}
`, SharedFixtureProjectName, name)
}
