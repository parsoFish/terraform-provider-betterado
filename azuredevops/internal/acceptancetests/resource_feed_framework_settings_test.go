//go:build (all || resource_feed) && !exclude_feed

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// feedFrameworkAPIFeed reads the feed behind a state resource straight from the API.
func feedFrameworkAPIFeed(s *terraform.State, tfNode string) (*feedapi.Feed, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, fmt.Errorf("resource %s not found in state", tfNode)
	}
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("getting direct client: %w", err)
	}
	id := res.Primary.ID
	return clients.FeedClient.GetFeed(context.Background(), feedapi.GetFeedArgs{
		FeedId:  &id,
		Project: nilIfEmptyStr(res.Primary.Attributes["project_id"]),
	})
}

// feedFrameworkCheckAPI runs `check` against the feed as the API returns it.
// The service is eventually consistent after a write (a GET straight after a
// rename can still return the old name), so the check is retried for a short
// while before it fails.
func feedFrameworkCheckAPI(tfNode string, check func(*feedapi.Feed) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			f, err := feedFrameworkAPIFeed(s, tfNode)
			if err != nil {
				return err
			}
			return check(f)
		})
	}
}

func feedFrameworkProjectImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", tfNode)
		}
		return res.Primary.Attributes["project_id"] + "/" + res.Primary.ID, nil
	}
}

// feedFrameworkRememberID stores the feed ID of a step so a later step can
// prove an update kept the same feed.
func feedFrameworkRememberID(tfNode string, dst *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		*dst = res.Primary.ID
		return nil
	}
}

func feedFrameworkIDUnchanged(tfNode string, want *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		if res.Primary.ID != *want {
			return fmt.Errorf("feed was replaced: id %s, want %s", res.Primary.ID, *want)
		}
		return nil
	}
}

// ── settings ──────────────────────────────────────────────────────────────────

// TestAccFeedFramework_settings covers the writable scalar fields and the
// computed read-only fields of betterado_feed: non-default values on create,
// idempotency, an in-place rename plus changes to every field, and import.
func TestAccFeedFramework_settings(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	renamed := feedName + "-r"
	tfNode := "betterado_feed.test"
	var feedID string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclFeedFrameworkSettings(feedName, "initial description", true, true, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", feedName),
					resource.TestCheckResourceAttr(tfNode, "description", "initial description"),
					resource.TestCheckResourceAttr(tfNode, "badges_enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "hide_deleted_package_versions", "true"),
					resource.TestCheckResourceAttr(tfNode, "upstream_enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "is_enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "is_read_only", "false"),
					resource.TestCheckResourceAttrSet(tfNode, "capabilities"),
					resource.TestCheckResourceAttrSet(tfNode, "fully_qualified_id"),
					resource.TestCheckResourceAttrSet(tfNode, "fully_qualified_name"),
					resource.TestCheckResourceAttrSet(tfNode, "project_name"),
					resource.TestCheckResourceAttrSet(tfNode, "project_visibility"),
					resource.TestCheckResourceAttrSet(tfNode, "default_view_id"),
					resource.TestCheckNoResourceAttr(tfNode, "deleted_date"),
					resource.TestCheckNoResourceAttr(tfNode, "permanent_deleted_date"),
					resource.TestCheckNoResourceAttr(tfNode, "scheduled_permanent_delete_date"),
					// Populated only when the feed is addressed through a view.
					resource.TestCheckNoResourceAttr(tfNode, "view_id"),
					resource.TestCheckNoResourceAttr(tfNode, "view_name"),
					resource.TestCheckNoResourceAttr(tfNode, "view.%"),
					resource.TestCheckResourceAttr(tfNode, "upstream_source.#", "0"),
					feedFrameworkRememberID(tfNode, &feedID),
					feedFrameworkCheckAPI(tfNode, func(f *feedapi.Feed) error {
						if f.Description == nil || *f.Description != "initial description" {
							return fmt.Errorf("API description = %v", f.Description)
						}
						if f.BadgesEnabled == nil || !*f.BadgesEnabled {
							return fmt.Errorf("API badgesEnabled = %v, want true", f.BadgesEnabled)
						}
						if f.HideDeletedPackageVersions == nil || !*f.HideDeletedPackageVersions {
							return fmt.Errorf("API hideDeletedPackageVersions = %v, want true", f.HideDeletedPackageVersions)
						}
						return nil
					}),
					captureFeedFrameworkEvidence(tfNode),
				),
			},
			// Idempotency — no perpetual diff.
			{
				Config:             hclFeedFrameworkSettings(feedName, "initial description", true, true, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: rename in place and change every writable field.
			{
				Config: hclFeedFrameworkSettings(renamed, "changed description", false, false, false),
				Check: resource.ComposeTestCheckFunc(
					feedFrameworkIDUnchanged(tfNode, &feedID),
					resource.TestCheckResourceAttr(tfNode, "name", renamed),
					resource.TestCheckResourceAttr(tfNode, "description", "changed description"),
					resource.TestCheckResourceAttr(tfNode, "badges_enabled", "false"),
					resource.TestCheckResourceAttr(tfNode, "hide_deleted_package_versions", "false"),
					resource.TestCheckResourceAttr(tfNode, "upstream_enabled", "false"),
					resource.TestCheckResourceAttrSet(tfNode, "upstream_enabled_changed_date"),
					feedFrameworkCheckAPI(tfNode, func(f *feedapi.Feed) error {
						if f.Name == nil || *f.Name != renamed {
							return fmt.Errorf("API name = %v, want %s", converter.ToString(f.Name, ""), renamed)
						}
						if f.Description == nil || *f.Description != "changed description" {
							return fmt.Errorf("API description = %v", f.Description)
						}
						if f.BadgesEnabled != nil && *f.BadgesEnabled {
							return fmt.Errorf("API badgesEnabled = true, want false")
						}
						if f.UpstreamEnabled != nil && *f.UpstreamEnabled {
							return fmt.Errorf("API upstreamEnabled = true, want false")
						}
						return nil
					}),
				),
			},
			{
				Config:             hclFeedFrameworkSettings(renamed, "changed description", false, false, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"features"},
				ImportStateIdFunc:       feedFrameworkProjectImportID(tfNode),
			},
		},
	})
}

func hclFeedFrameworkSettings(name, description string, badges, hideDeleted, upstream bool) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_feed" "test" {
  name                          = %[2]q
  project_id                    = data.betterado_project.test.id
  description                   = %[3]q
  badges_enabled                = %[4]t
  hide_deleted_package_versions = %[5]t
  is_enabled                    = true
  upstream_enabled              = %[6]t

  features {
    permanent_delete = true
  }
}
`, SharedFixtureProjectName, name, description, badges, hideDeleted, upstream)
}

// ── upstream sources ──────────────────────────────────────────────────────────

// TestAccFeedFramework_upstreamSources covers the upstream_source attribute:
// a custom list on create replaces the default sources, an update replaces the
// whole list, and `[]` removes every source.
func TestAccFeedFramework_upstreamSources(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	tfNode := "betterado_feed.test"

	oneSource := `[
    {
      name     = "npm-test"
      protocol = "npm"
      location = "https://registry.npmjs.org/"
    },
  ]`
	twoSources := `[
    {
      name     = "nuget-test"
      protocol = "nuget"
      location = "https://api.nuget.org/v3/index.json"
    },
    {
      name     = "pypi-test"
      protocol = "pypi"
      location = "https://pypi.org/"
    },
  ]`
	apiSourceCount := func(want int) resource.TestCheckFunc {
		return feedFrameworkCheckAPI(tfNode, func(f *feedapi.Feed) error {
			got := 0
			if f.UpstreamSources != nil {
				got = len(*f.UpstreamSources)
			}
			if got != want {
				return fmt.Errorf("API has %d upstream sources, want %d", got, want)
			}
			return nil
		})
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclFeedFrameworkUpstream(feedName, oneSource),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "upstream_source.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "upstream_source.0.name", "npm-test"),
					resource.TestCheckResourceAttr(tfNode, "upstream_source.0.protocol", "npm"),
					resource.TestCheckResourceAttr(tfNode, "upstream_source.0.location", "https://registry.npmjs.org/"),
					resource.TestCheckResourceAttr(tfNode, "upstream_source.0.upstream_source_type", "public"),
					resource.TestCheckNoResourceAttr(tfNode, "upstream_source.0.deleted_date"),
					resource.TestCheckResourceAttrSet(tfNode, "upstream_source.0.id"),
					resource.TestCheckResourceAttrSet(tfNode, "upstream_source.0.display_location"),
					resource.TestCheckNoResourceAttr(tfNode, "upstream_source.0.internal_upstream_feed_id"),
					resource.TestCheckNoResourceAttr(tfNode, "upstream_source.0.service_endpoint_id"),
					feedFrameworkUpstreamMatchesAPI(tfNode, 0),
					apiSourceCount(1),
				),
			},
			{
				Config:             hclFeedFrameworkUpstream(feedName, oneSource),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclFeedFrameworkUpstream(feedName, twoSources),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "upstream_source.#", "2"),
					resource.TestCheckResourceAttr(tfNode, "upstream_source.0.name", "nuget-test"),
					resource.TestCheckResourceAttr(tfNode, "upstream_source.1.name", "pypi-test"),
					resource.TestCheckResourceAttr(tfNode, "upstream_source.1.protocol", "pypi"),
					feedFrameworkUpstreamMatchesAPI(tfNode, 0),
					feedFrameworkUpstreamMatchesAPI(tfNode, 1),
					apiSourceCount(2),
				),
			},
			{
				Config:             hclFeedFrameworkUpstream(feedName, twoSources),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclFeedFrameworkUpstream(feedName, "[]"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "upstream_source.#", "0"),
					apiSourceCount(0),
				),
			},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"features"},
				ImportStateIdFunc:       feedFrameworkProjectImportID(tfNode),
			},
		},
	})
}

func hclFeedFrameworkUpstream(name, sources string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_feed" "test" {
  name            = %[2]q
  project_id      = data.betterado_project.test.id
  upstream_source = %[3]s

  features {
    permanent_delete = true
  }
}
`, SharedFixtureProjectName, name, sources)
}

// ── allow_upstream_name_conflict ──────────────────────────────────────────────

// TestAccFeedFramework_allowUpstreamNameConflict covers the write-only
// allow_upstream_name_conflict. The service answers
// "Packaging.Feed.Npm.AllowUpstreamNameConflict" unless that feature flag is
// on for the organisation, so the test runs only when
// AZDO_TEST_FEED_ALLOW_UPSTREAM_NAME_CONFLICT is set.
func TestAccFeedFramework_allowUpstreamNameConflict(t *testing.T) {
	if os.Getenv("AZDO_TEST_FEED_ALLOW_UPSTREAM_NAME_CONFLICT") == "" {
		t.Skip("allow_upstream_name_conflict needs the Packaging.Feed.Npm.AllowUpstreamNameConflict feature flag on the organisation: AZDO_TEST_FEED_ALLOW_UPSTREAM_NAME_CONFLICT not set")
	}
	feedName := testutils.GenerateResourceName()
	tfNode := "betterado_feed.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclFeedFrameworkAllowConflict(feedName, true),
				Check:  resource.TestCheckResourceAttr(tfNode, "allow_upstream_name_conflict", "true"),
			},
			{
				Config:             hclFeedFrameworkAllowConflict(feedName, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclFeedFrameworkAllowConflict(feedName, false),
				Check:  resource.TestCheckResourceAttr(tfNode, "allow_upstream_name_conflict", "false"),
			},
		},
	})
}

func hclFeedFrameworkAllowConflict(name string, allow bool) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_feed" "test" {
  name                         = %[2]q
  project_id                   = data.betterado_project.test.id
  allow_upstream_name_conflict = %[3]t

  features {
    permanent_delete = true
  }
}
`, SharedFixtureProjectName, name, allow)
}

// ── enable / disable ──────────────────────────────────────────────────────────

// TestAccFeedFramework_enabled covers is_enabled: a feed created disabled, an
// update that enables it together with another change, and one that disables
// it again (the service refuses a disable combined with other changes, so the
// provider sends it alone). The service answers "Packaging.Feed.AllowDisablingFeeds"
// unless that feature flag is on for the organisation, so the test runs only
// when AZDO_TEST_FEED_DISABLING is set.
func TestAccFeedFramework_enabled(t *testing.T) {
	if os.Getenv("AZDO_TEST_FEED_DISABLING") == "" {
		t.Skip("disabling a feed needs the Packaging.Feed.AllowDisablingFeeds feature flag on the organisation: AZDO_TEST_FEED_DISABLING not set")
	}
	feedName := testutils.GenerateResourceName()
	tfNode := "betterado_feed.test"
	apiEnabled := func(want bool) resource.TestCheckFunc {
		return feedFrameworkCheckAPI(tfNode, func(f *feedapi.Feed) error {
			got := f.IsEnabled != nil && *f.IsEnabled
			if got != want {
				return fmt.Errorf("API isEnabled = %v, want %v", f.IsEnabled, want)
			}
			return nil
		})
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclFeedFrameworkEnabled(feedName, "first", false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "is_enabled", "false"),
					resource.TestCheckResourceAttr(tfNode, "description", "first"),
					apiEnabled(false),
				),
			},
			{
				Config:             hclFeedFrameworkEnabled(feedName, "first", false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclFeedFrameworkEnabled(feedName, "second", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "is_enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "description", "second"),
					apiEnabled(true),
				),
			},
			{
				Config: hclFeedFrameworkEnabled(feedName, "third", false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "is_enabled", "false"),
					resource.TestCheckResourceAttr(tfNode, "description", "third"),
					apiEnabled(false),
				),
			},
			{
				Config:             hclFeedFrameworkEnabled(feedName, "third", false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"features"},
				ImportStateIdFunc:       feedFrameworkProjectImportID(tfNode),
			},
		},
	})
}

func hclFeedFrameworkEnabled(name, description string, enabled bool) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_feed" "test" {
  name        = %[2]q
  project_id  = data.betterado_project.test.id
  description = %[3]q
  is_enabled  = %[4]t

  features {
    permanent_delete = true
  }
}
`, SharedFixtureProjectName, name, description, enabled)
}

// ── default view ──────────────────────────────────────────────────────────────

// TestAccFeedFramework_defaultView covers default_view_id. A new feed starts
// with the implicit "Local" view as its default and also has the "Prerelease"
// and "Release" views; the test points default_view_id at "Prerelease" (found
// with a GET of the feed's views).
func TestAccFeedFramework_defaultView(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	tfNode := "betterado_feed.test"
	var feedID, initialView, viewID string

	steps := make([]resource.TestStep, 5)
	pickView := func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		feedID, initialView = res.Primary.ID, res.Primary.Attributes["default_view_id"]
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		views, err := clients.FeedClient.GetFeedViews(context.Background(), feedapi.GetFeedViewsArgs{
			FeedId:  &feedID,
			Project: nilIfEmptyStr(res.Primary.Attributes["project_id"]),
		})
		if err != nil {
			return fmt.Errorf("listing the views of the feed: %w", err)
		}
		if views != nil {
			for _, v := range *views {
				if v.Id != nil && v.Name != nil && *v.Name == "Prerelease" {
					viewID = v.Id.String()
				}
			}
		}
		if viewID == "" || viewID == initialView {
			return fmt.Errorf("no view other than the default %s to point default_view_id at", initialView)
		}
		// Steps are read when they start, so the next ones can carry the view ID.
		steps[2].Config = hclFeedFrameworkDefaultView(feedName, viewID)
		steps[3].Config = hclFeedFrameworkDefaultView(feedName, viewID)
		return nil
	}

	steps[0] = resource.TestStep{
		Config: hclFeedFrameworkDefaultViewUnset(feedName),
		Check:  resource.TestCheckResourceAttrSet(tfNode, "default_view_id"),
	}
	// A no-op apply whose check looks up the view to switch to.
	steps[1] = resource.TestStep{
		Config: hclFeedFrameworkDefaultViewUnset(feedName),
		Check:  pickView,
	}
	steps[2] = resource.TestStep{
		Config: hclFeedFrameworkDefaultView(feedName, uuid.Nil.String()), // replaced by pickView
		Check: resource.ComposeTestCheckFunc(
			func(s *terraform.State) error {
				if got := s.RootModule().Resources[tfNode].Primary.Attributes["default_view_id"]; got != viewID {
					return fmt.Errorf("default_view_id = %s, want the new view %s", got, viewID)
				}
				return nil
			},
			feedFrameworkIDUnchanged(tfNode, &feedID),
			feedFrameworkCheckAPI(tfNode, func(f *feedapi.Feed) error {
				if f.DefaultViewId == nil || f.DefaultViewId.String() != viewID {
					return fmt.Errorf("API defaultViewId = %v, want %s", f.DefaultViewId, viewID)
				}
				return nil
			}),
		),
	}
	steps[3] = resource.TestStep{
		Config:             hclFeedFrameworkDefaultView(feedName, uuid.Nil.String()), // replaced by pickView
		PlanOnly:           true,
		ExpectNonEmptyPlan: false,
	}
	steps[4] = resource.TestStep{
		ResourceName:            tfNode,
		ImportState:             true,
		ImportStateVerify:       true,
		ImportStateVerifyIgnore: []string{"features"},
		ImportStateIdFunc:       feedFrameworkProjectImportID(tfNode),
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedFrameworkDestroyed,
		Steps:                    steps,
	})
}

func hclFeedFrameworkDefaultViewUnset(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_feed" "test" {
  name       = %[2]q
  project_id = data.betterado_project.test.id

  features {
    permanent_delete = true
  }
}
`, SharedFixtureProjectName, name)
}

func hclFeedFrameworkDefaultView(name, viewID string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_feed" "test" {
  name            = %[2]q
  project_id      = data.betterado_project.test.id
  default_view_id = %[3]q

  features {
    permanent_delete = true
  }
}
`, SharedFixtureProjectName, name, viewID)
}
