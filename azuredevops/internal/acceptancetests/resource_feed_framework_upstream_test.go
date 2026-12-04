//go:build (all || resource_feed) && !exclude_feed

package acceptancetests

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// feedFrameworkUpstreamMatchesAPI asserts that the read-only fields of
// upstream_source.<index> in state equal what the API returns for the same
// position: the service-assigned id, the friendly locator, the status and the
// status reasons.
func feedFrameworkUpstreamMatchesAPI(tfNode string, index int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		return testutils.EventuallyGone(func() error {
			f, err := feedFrameworkAPIFeed(s, tfNode)
			if err != nil {
				return err
			}
			if f.UpstreamSources == nil || len(*f.UpstreamSources) <= index {
				return fmt.Errorf("API has no upstream source at index %d", index)
			}
			u := (*f.UpstreamSources)[index]
			prefix := fmt.Sprintf("upstream_source.%d.", index)
			attrs := res.Primary.Attributes
			want := map[string]string{}
			if u.Id != nil {
				want["id"] = u.Id.String()
			}
			if u.DisplayLocation != nil {
				want["display_location"] = *u.DisplayLocation
			}
			if u.Status != nil {
				want["status"] = string(*u.Status)
			}
			for k, v := range want {
				if attrs[prefix+k] != v {
					return fmt.Errorf("%s%s is %q in state, %q in the API", prefix, k, attrs[prefix+k], v)
				}
			}
			if want["id"] == "" {
				return fmt.Errorf("the API returned no id for upstream source %d", index)
			}
			details := 0
			if u.StatusDetails != nil {
				details = len(*u.StatusDetails)
			}
			if got := attrs[prefix+"status_details.#"]; got != strconv.Itoa(details) {
				return fmt.Errorf("%sstatus_details.# is %q in state, %d in the API", prefix, got, details)
			}
			return nil
		})
	}
}

// TestAccFeedFramework_upstreamInternal covers an upstream source that points
// at another feed of the organisation: the internal_upstream_* references.
// The Artifacts service of the test organisation refuses to configure an
// internal upstream from a feed created by the same token ("does not exist or
// you do not have permissions to it"), so the test runs only when
// AZDO_TEST_FEED_INTERNAL_UPSTREAM is set on an organisation that accepts it.
// AZDO_TEST_FEED_INTERNAL_UPSTREAM_COLLECTION_ID must hold that organisation's ID.
func TestAccFeedFramework_upstreamInternal(t *testing.T) {
	if os.Getenv("AZDO_TEST_FEED_INTERNAL_UPSTREAM") == "" {
		t.Skip("internal upstream sources need an organisation that accepts them: AZDO_TEST_FEED_INTERNAL_UPSTREAM not set")
	}
	collectionID := os.Getenv("AZDO_TEST_FEED_INTERNAL_UPSTREAM_COLLECTION_ID")
	if collectionID == "" {
		t.Skip("AZDO_TEST_FEED_INTERNAL_UPSTREAM_COLLECTION_ID not set")
	}
	orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
	orgName := orgURL[strings.LastIndex(orgURL, "/")+1:]
	targetName := testutils.GenerateResourceName()
	consumerName := testutils.GenerateResourceName()
	tfNode := "betterado_feed.consumer"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclFeedFrameworkUpstreamInternal(targetName, consumerName, orgName, collectionID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "upstream_source.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "upstream_source.0.upstream_source_type", "internal"),
					resource.TestCheckResourceAttr(tfNode, "upstream_source.0.internal_upstream_collection_id", collectionID),
					resource.TestCheckResourceAttrPair(tfNode, "upstream_source.0.internal_upstream_feed_id", "betterado_feed.target", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "upstream_source.0.internal_upstream_project_id", "betterado_feed.target", "project_id"),
					resource.TestCheckResourceAttrPair(tfNode, "upstream_source.0.internal_upstream_view_id", "betterado_feed.target", "default_view_id"),
					feedFrameworkUpstreamMatchesAPI(tfNode, 0),
				),
			},
			{
				Config:             hclFeedFrameworkUpstreamInternal(targetName, consumerName, orgName, collectionID),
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

func hclFeedFrameworkUpstreamInternal(target, consumer, orgName, collectionID string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_feed" "target" {
  name       = %[2]q
  project_id = data.betterado_project.test.id

  features {
    permanent_delete = true
  }
}

resource "betterado_feed" "consumer" {
  name       = %[3]q
  project_id = data.betterado_project.test.id

  upstream_source = [
    {
      name                            = "internal-feed"
      protocol                        = "npm"
      location                        = "azure-feed://%[4]s/%[1]s/${betterado_feed.target.name}@Local"
      upstream_source_type            = "internal"
      internal_upstream_collection_id = %[5]q
      internal_upstream_feed_id       = betterado_feed.target.id
      internal_upstream_project_id    = data.betterado_project.test.id
      internal_upstream_view_id       = betterado_feed.target.default_view_id
    },
  ]

  features {
    permanent_delete = true
  }
}
`, SharedFixtureProjectName, target, consumer, orgName, collectionID)
}

// TestAccFeedFramework_upstreamServiceEndpoint covers an upstream source that
// authenticates with a service endpoint (service_endpoint_id and
// service_endpoint_project_id). The Artifacts service answers "Setting service
// endpoints on upstreams is not supported for this feed" for the feeds of the
// test organisation, so the test runs only when
// AZDO_TEST_FEED_UPSTREAM_SERVICE_ENDPOINT is set on an organisation that
// supports it.
func TestAccFeedFramework_upstreamServiceEndpoint(t *testing.T) {
	if os.Getenv("AZDO_TEST_FEED_UPSTREAM_SERVICE_ENDPOINT") == "" {
		t.Skip("service endpoints on upstream sources are not supported by this organisation's feeds: AZDO_TEST_FEED_UPSTREAM_SERVICE_ENDPOINT not set")
	}
	feedName := testutils.GenerateResourceName()
	endpointName := testutils.GenerateResourceName()
	tfNode := "betterado_feed.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclFeedFrameworkUpstreamServiceEndpoint(feedName, endpointName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "upstream_source.#", "1"),
					resource.TestCheckResourceAttrPair(tfNode, "upstream_source.0.service_endpoint_id", "betterado_serviceendpoint_generic.test", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "upstream_source.0.service_endpoint_project_id", "betterado_serviceendpoint_generic.test", "project_id"),
					feedFrameworkUpstreamMatchesAPI(tfNode, 0),
				),
			},
			{
				Config:             hclFeedFrameworkUpstreamServiceEndpoint(feedName, endpointName),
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

func hclFeedFrameworkUpstreamServiceEndpoint(feed, endpoint string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_serviceendpoint_generic" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[3]q
  server_url            = "https://registry.npmjs.org/"
  username              = "someone"
  password              = "not-a-real-password"
}

resource "betterado_feed" "test" {
  name       = %[2]q
  project_id = data.betterado_project.test.id

  upstream_source = [
    {
      name                        = "private-npm"
      protocol                    = "npm"
      location                    = "https://registry.npmjs.org/"
      service_endpoint_id         = betterado_serviceendpoint_generic.test.id
      service_endpoint_project_id = data.betterado_project.test.id
    },
  ]

  features {
    permanent_delete = true
  }
}
`, SharedFixtureProjectName, feed, endpoint)
}
