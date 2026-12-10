//go:build (all || data_source_feed) && !exclude_feed

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// feedDataSourceFieldsStr returns the string a flatmap attribute holds for an
// API string: "" when the API omits it, which is how a null attribute reads.
func feedDataSourceFieldsStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func feedDataSourceFieldsTime(p *azuredevops.Time) string {
	if p == nil {
		return ""
	}
	return p.Time.UTC().Format(time.RFC3339Nano)
}

func feedDataSourceFieldsUUIDPtr(p *uuid.UUID) string {
	if p == nil {
		return ""
	}
	return p.String()
}

// feedDataSourceFieldsMatchAPI asserts that the project, upstream and view
// fields of the data source equal what the API returns for the same feed,
// every upstream source field included: an attribute the API omits must read
// as null.
func feedDataSourceFieldsMatchAPI(dsNode, feedNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", dsNode)
		}
		feedRes, ok := s.RootModule().Resources[feedNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", feedNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("getting direct client: %w", err)
		}
		// The data source may address the feed through a view, so ask the API
		// for the same identifier the configuration used.
		identifier := ds.Primary.Attributes["feed_id"]
		if name := ds.Primary.Attributes["name"]; strings.Contains(name, "@") {
			identifier = name
		}
		projectID := feedRes.Primary.Attributes["project_id"]
		var lastFeed *feedapi.Feed
		err = testutils.EventuallyGone(func() error {
			f, err := clients.FeedClient.GetFeed(context.Background(), feedapi.GetFeedArgs{
				FeedId:  &identifier,
				Project: nilIfEmptyStr(projectID),
			})
			if err != nil {
				return err
			}
			lastFeed = f

			attrs := ds.Primary.Attributes
			want := map[string]string{
				"upstream_enabled":                strconv.FormatBool(f.UpstreamEnabled != nil && *f.UpstreamEnabled),
				"upstream_enabled_changed_date":   feedDataSourceFieldsTime(f.UpstreamEnabledChangedDate),
				"scheduled_permanent_delete_date": feedDataSourceFieldsTime(f.ScheduledPermanentDeleteDate),
				"view_id":                         "",
				"view_name":                       feedDataSourceFieldsStr(f.ViewName),
			}
			want["view_id"] = feedDataSourceFieldsUUIDPtr(f.ViewId)
			if f.Project != nil {
				want["project_name"] = feedDataSourceFieldsStr(f.Project.Name)
				want["project_visibility"] = feedDataSourceFieldsStr(f.Project.Visibility)
			}
			if f.View != nil {
				want["view.id"] = feedDataSourceFieldsUUIDPtr(f.View.Id)
				want["view.name"] = feedDataSourceFieldsStr(f.View.Name)
				if f.View.Type != nil {
					want["view.type"] = string(*f.View.Type)
				}
				if f.View.Visibility != nil {
					want["view.visibility"] = string(*f.View.Visibility)
				}
			}
			for k, v := range want {
				if attrs[k] != v {
					return fmt.Errorf("%s is %q in state, %q in the API", k, attrs[k], v)
				}
			}

			sources := []feedapi.UpstreamSource{}
			if f.UpstreamSources != nil {
				sources = *f.UpstreamSources
			}
			if got := attrs["upstream_source.#"]; got != strconv.Itoa(len(sources)) {
				return fmt.Errorf("upstream_source.# is %q in state, %d in the API", got, len(sources))
			}
			for i, u := range sources {
				p := fmt.Sprintf("upstream_source.%d.", i)
				details := 0
				if u.StatusDetails != nil {
					details = len(*u.StatusDetails)
				}
				wantSrc := map[string]string{
					"id":                              feedDataSourceFieldsUUIDPtr(u.Id),
					"name":                            feedDataSourceFieldsStr(u.Name),
					"protocol":                        feedDataSourceFieldsStr(u.Protocol),
					"location":                        feedDataSourceFieldsStr(u.Location),
					"display_location":                feedDataSourceFieldsStr(u.DisplayLocation),
					"internal_upstream_collection_id": feedDataSourceFieldsUUIDPtr(u.InternalUpstreamCollectionId),
					"internal_upstream_feed_id":       feedDataSourceFieldsUUIDPtr(u.InternalUpstreamFeedId),
					"internal_upstream_project_id":    feedDataSourceFieldsUUIDPtr(u.InternalUpstreamProjectId),
					"internal_upstream_view_id":       feedDataSourceFieldsUUIDPtr(u.InternalUpstreamViewId),
					"service_endpoint_id":             feedDataSourceFieldsUUIDPtr(u.ServiceEndpointId),
					"service_endpoint_project_id":     feedDataSourceFieldsUUIDPtr(u.ServiceEndpointProjectId),
					"deleted_date":                    feedDataSourceFieldsTime(u.DeletedDate),
					"status_details.#":                strconv.Itoa(details),
				}
				if u.UpstreamSourceType != nil {
					wantSrc["upstream_source_type"] = string(*u.UpstreamSourceType)
				}
				if u.Status != nil {
					wantSrc["status"] = string(*u.Status)
				}
				if u.StatusDetails != nil {
					for j, d := range *u.StatusDetails {
						wantSrc[fmt.Sprintf("status_details.%d.reason", j)] = feedDataSourceFieldsStr(d.Reason)
					}
				}
				if wantSrc["id"] == "" {
					return fmt.Errorf("the API returned no id for upstream source %d", i)
				}
				for k, v := range wantSrc {
					if attrs[p+k] != v {
						return fmt.Errorf("%s%s is %q in state, %q in the API", p, k, attrs[p+k], v)
					}
				}
			}
			return nil
		})
		// Evidence once per check, from the read that matched, not per retry.
		if err == nil && dsNode == "data.betterado_feed.test" {
			_ = testutils.CaptureLiveEvidence("acceptance-resource-feed-data-source",
				fmt.Sprintf("%s/%s/_apis/packaging/feeds/%s", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, identifier), lastFeed)
		}
		return err
	}
}

// TestAccFeedDataSourceFramework_projectUpstreamsAndView reads a project feed
// with a custom upstream list through the data source, once by feed ID and
// once through its Local view, and compares every project, upstream, date and
// view field with the API. The update step changes what the data source
// reports (upstream_enabled, its changed date and the upstream list).
func TestAccFeedDataSourceFramework_projectUpstreamsAndView(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	dsNode := "data.betterado_feed.test"
	viewNode := "data.betterado_feed.local"
	feedNode := "betterado_feed.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclFeedDataSourceFields(feedName, true, feedDataSourceFieldsTwoSources, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsNode, "project_name", "data.betterado_project.test", "name"),
					resource.TestCheckResourceAttrSet(dsNode, "project_visibility"),
					resource.TestCheckResourceAttr(dsNode, "upstream_enabled", "true"),
					resource.TestCheckResourceAttr(dsNode, "upstream_source.#", "2"),
					resource.TestCheckResourceAttr(dsNode, "upstream_source.0.name", "nuget-ds"),
					resource.TestCheckResourceAttr(dsNode, "upstream_source.0.protocol", "nuget"),
					resource.TestCheckResourceAttr(dsNode, "upstream_source.0.location", "https://api.nuget.org/v3/index.json"),
					resource.TestCheckResourceAttr(dsNode, "upstream_source.0.upstream_source_type", "public"),
					resource.TestCheckResourceAttrSet(dsNode, "upstream_source.0.id"),
					resource.TestCheckResourceAttrSet(dsNode, "upstream_source.0.display_location"),
					resource.TestCheckResourceAttrSet(dsNode, "upstream_source.0.status"),
					resource.TestCheckResourceAttr(dsNode, "upstream_source.1.name", "pypi-ds"),
					resource.TestCheckResourceAttrPair(dsNode, "upstream_source.0.id", feedNode, "upstream_source.0.id"),
					resource.TestCheckResourceAttrPair(dsNode, "upstream_source.1.id", feedNode, "upstream_source.1.id"),
					resource.TestCheckNoResourceAttr(dsNode, "scheduled_permanent_delete_date"),
					// Read by feed ID: no view.
					resource.TestCheckNoResourceAttr(dsNode, "view_id"),
					resource.TestCheckNoResourceAttr(dsNode, "view_name"),
					resource.TestCheckNoResourceAttr(dsNode, "view.%"),
					feedDataSourceFieldsMatchAPI(dsNode, feedNode),
					// Read through the Local view.
					resource.TestCheckResourceAttrPair(viewNode, "feed_id", feedNode, "id"),
					resource.TestCheckResourceAttrPair(viewNode, "view_id", feedNode, "default_view_id"),
					resource.TestCheckResourceAttr(viewNode, "view_name", "Local"),
					resource.TestCheckResourceAttrPair(viewNode, "view.id", feedNode, "default_view_id"),
					resource.TestCheckResourceAttr(viewNode, "view.name", "Local"),
					resource.TestCheckResourceAttr(viewNode, "view.type", "implicit"),
					resource.TestCheckResourceAttr(viewNode, "view.visibility", "private"),
					resource.TestCheckResourceAttr(viewNode, "is_read_only", "true"),
					resource.TestCheckResourceAttr(viewNode, "fully_qualified_name", feedName+"@Local"),
					resource.TestCheckResourceAttr(viewNode, "name", feedName+"@Local"),
					feedDataSourceFieldsMatchAPI(viewNode, feedNode),
				),
			},
			// Idempotency: no perpetual diff.
			{
				Config:             hclFeedDataSourceFields(feedName, true, feedDataSourceFieldsTwoSources, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update, resource only: upstreams disabled and the list replaced.
			// The data sources are not in this step's config: the service is
			// eventually consistent after a write and a data source read in
			// the same apply pass can return the stale feed.
			{
				Config: hclFeedDataSourceFields(feedName, false, feedDataSourceFieldsOneSource, false),
				Check:  feedDataSourceFieldsUpdateVisible(feedNode),
			},
			// The data sources read the updated feed.
			{
				Config: hclFeedDataSourceFields(feedName, false, feedDataSourceFieldsOneSource, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dsNode, "upstream_enabled", "false"),
					resource.TestCheckResourceAttrSet(dsNode, "upstream_enabled_changed_date"),
					resource.TestCheckResourceAttr(dsNode, "upstream_source.#", "1"),
					resource.TestCheckResourceAttr(dsNode, "upstream_source.0.name", "npm-ds"),
					resource.TestCheckResourceAttr(dsNode, "upstream_source.0.protocol", "npm"),
					feedDataSourceFieldsMatchAPI(dsNode, feedNode),
					feedDataSourceFieldsMatchAPI(viewNode, feedNode),
				),
			},
			{
				Config:             hclFeedDataSourceFields(feedName, false, feedDataSourceFieldsOneSource, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

const feedDataSourceFieldsTwoSources = `[
    {
      name     = "nuget-ds"
      protocol = "nuget"
      location = "https://api.nuget.org/v3/index.json"
    },
    {
      name     = "pypi-ds"
      protocol = "pypi"
      location = "https://pypi.org/"
    },
  ]`

const feedDataSourceFieldsOneSource = `[
    {
      name     = "npm-ds"
      protocol = "npm"
      location = "https://registry.npmjs.org/"
    },
  ]`

func hclFeedDataSourceFields(feedName string, upstreamEnabled bool, sources string, withDataSources bool) string {
	config := fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_feed" "test" {
  name             = %[2]q
  project_id       = data.betterado_project.test.id
  upstream_enabled = %[3]t
  upstream_source  = %[4]s

  features {
    permanent_delete = true
  }
}
`, SharedFixtureProjectName, feedName, upstreamEnabled, sources)
	if !withDataSources {
		return config
	}
	return config + fmt.Sprintf(`
data "betterado_feed" "test" {
  feed_id    = betterado_feed.test.id
  project_id = betterado_feed.test.project_id
}

data "betterado_feed" "local" {
  name       = "${betterado_feed.test.name}@Local"
  project_id = betterado_feed.test.project_id
}
`)
}

// feedDataSourceFieldsUpdateVisible polls the API until the update of the
// data source test (upstreams disabled, one npm upstream) is visible, so the
// next step's data source reads see it.
func feedDataSourceFieldsUpdateVisible(feedNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		feedRes, ok := s.RootModule().Resources[feedNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", feedNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("getting direct client: %w", err)
		}
		id := feedRes.Primary.ID
		projectID := feedRes.Primary.Attributes["project_id"]
		return testutils.EventuallyGone(func() error {
			f, err := clients.FeedClient.GetFeed(context.Background(), feedapi.GetFeedArgs{
				FeedId:  &id,
				Project: nilIfEmptyStr(projectID),
			})
			if err != nil {
				return err
			}
			if f.UpstreamEnabled != nil && *f.UpstreamEnabled {
				return fmt.Errorf("feed %s still reports upstream_enabled true", id)
			}
			if f.UpstreamSources == nil || len(*f.UpstreamSources) != 1 {
				return fmt.Errorf("feed %s does not yet report exactly one upstream source", id)
			}
			return nil
		})
	}
}
