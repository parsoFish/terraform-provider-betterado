//go:build (all || resource_feed_permission) && !exclude_resource_feed_permission

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const feedPermissionAccNode = "betterado_feed_permission.test"

// TestAccFeedPermission_projectFeed grants a project group a role on a
// project-scoped feed: create -> read-back of every attribute against the API
// -> idempotent re-plan -> role update -> import by project/feed/descriptor.
func TestAccFeedPermission_projectFeed(t *testing.T) {
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             feedPermissionAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclFeedPermissionProjectFeed(name, "reader"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(feedPermissionAccNode, "role", "reader"),
					resource.TestCheckResourceAttrSet(feedPermissionAccNode, "id"),
					resource.TestCheckResourceAttrPair(feedPermissionAccNode, "feed_id", "betterado_feed.test", "id"),
					resource.TestCheckResourceAttrPair(feedPermissionAccNode, "project_id", "data.betterado_project.test", "id"),
					resource.TestCheckResourceAttrPair(feedPermissionAccNode, "identity_descriptor", "betterado_group.test", "descriptor"),
					resource.TestCheckResourceAttrSet(feedPermissionAccNode, "identity_id"),
					// The service returns no display name for a group, so the value is "".
					resource.TestCheckResourceAttr(feedPermissionAccNode, "display_name", ""),
					resource.TestCheckResourceAttr(feedPermissionAccNode, "is_inherited_role", "false"),
					feedPermissionAccCheckID(feedPermissionAccNode),
					feedPermissionAccCheckRole(feedPermissionAccNode, feedapi.FeedRoleValues.Reader),
				),
			},
			// Idempotency: no perpetual diff.
			{
				Config:             hclFeedPermissionProjectFeed(name, "reader"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: the role changes in place and the API reflects it.
			{
				Config: hclFeedPermissionProjectFeed(name, "contributor"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(feedPermissionAccNode, "role", "contributor"),
					resource.TestCheckResourceAttr(feedPermissionAccNode, "is_inherited_role", "false"),
					feedPermissionAccCheckRole(feedPermissionAccNode, feedapi.FeedRoleValues.Contributor),
				),
			},
			{
				Config:             hclFeedPermissionProjectFeed(name, "contributor"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by <project_id>/<feed_id>/<identity_descriptor>.
			{
				ResourceName:      feedPermissionAccNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: feedPermissionAccImportID(feedPermissionAccNode, true),
			},
		},
	})
}

// TestAccFeedPermission_orgFeed covers an organisation-scoped feed (no
// project_id) and the <feed_id>/<identity_descriptor> import form.
func TestAccFeedPermission_orgFeed(t *testing.T) {
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             feedPermissionAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclFeedPermissionOrgFeed(name, "collaborator"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(feedPermissionAccNode, "role", "collaborator"),
					resource.TestCheckNoResourceAttr(feedPermissionAccNode, "project_id"),
					resource.TestCheckResourceAttr(feedPermissionAccNode, "is_inherited_role", "false"),
					feedPermissionAccCheckID(feedPermissionAccNode),
					feedPermissionAccCheckRole(feedPermissionAccNode, feedapi.FeedRoleValues.Collaborator),
				),
			},
			{
				Config:             hclFeedPermissionOrgFeed(name, "collaborator"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      feedPermissionAccNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: feedPermissionAccImportID(feedPermissionAccNode, false),
			},
		},
	})
}

// TestAccFeedPermission_inheritedRoleIsNotTheManagedRole sets a role on an
// identity whose higher role is inherited (Project Collection Administrators
// inherit administrator on every feed). The service then lists only the
// inherited row, so the directly set role is never visible: the resource must
// say so instead of reading the inherited administrator row back as the role
// it set.
func TestAccFeedPermission_inheritedRoleIsNotTheManagedRole(t *testing.T) {
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             feedPermissionAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config:      hclFeedPermissionInheritedAdministrator(name),
				ExpectError: regexp.MustCompile(`inherited\s+administrator`),
			},
		},
	})
}

// feedPermissionAccGet reads the permission rows of the feed in the state for
// one identity straight from the API, inherited rows included.
func feedPermissionAccGet(s *terraform.State, node string) (*[]feedapi.FeedPermission, string, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, "", fmt.Errorf("resource %s not found in state", node)
	}
	attrs := res.Primary.Attributes
	clients, err := getDirectClient()
	if err != nil {
		return nil, "", fmt.Errorf("getting direct client: %w", err)
	}
	feedID := attrs["feed_id"]
	projectID := attrs["project_id"]
	// The identity descriptor the service stores is the one resolved from the
	// subject descriptor; list unfiltered and match on identity_id instead.
	rows, err := clients.FeedClient.GetFeedPermissions(context.Background(), feedapi.GetFeedPermissionsArgs{
		FeedId:     &feedID,
		Project:    feedPermissionAccProject(projectID),
		IncludeIds: feedPermissionAccTrue(),
	})
	if err != nil {
		return nil, "", err
	}

	url := fmt.Sprintf("%s/_apis/packaging/Feeds/%s/Permissions?includeIds=true&api-version=7.1",
		strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), feedID)
	if projectID != "" {
		url = fmt.Sprintf("%s/%s/_apis/packaging/Feeds/%s/Permissions?includeIds=true&api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, feedID)
	}
	return rows, url, nil
}

// feedPermissionAccProject is nil for an organisation-scoped feed.
func feedPermissionAccProject(projectID string) *string {
	if projectID == "" {
		return nil
	}
	return &projectID
}

func feedPermissionAccTrue() *bool {
	v := true
	return &v
}

// feedPermissionAccCheckRole asserts the API holds exactly one direct row for
// the identity with the wanted role.
func feedPermissionAccCheckRole(node string, want feedapi.FeedRole) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		// A permission row written a moment ago can be missing from the list for
		// a few seconds, so the check polls like a destroy check does.
		return testutils.EventuallyGone(func() error {
			return feedPermissionAccCheckRoleOnce(s, node, want)
		})
	}
}

func feedPermissionAccCheckRoleOnce(s *terraform.State, node string, want feedapi.FeedRole) error {
	rows, url, err := feedPermissionAccGet(s, node)
	if err != nil {
		return err
	}
	identityID := s.RootModule().Resources[node].Primary.Attributes["identity_id"]
	_ = testutils.CaptureLiveEvidence("acceptance-resource-feed-permission", url, rows)

	var direct []feedapi.FeedPermission
	for _, row := range *rows {
		if row.IdentityId != nil && strings.EqualFold(row.IdentityId.String(), identityID) &&
			(row.IsInheritedRole == nil || !*row.IsInheritedRole) {
			direct = append(direct, row)
		}
	}
	if len(direct) != 1 {
		return fmt.Errorf("expected one direct permission row for identity %s, got %d (%v)", identityID, len(direct), direct)
	}
	if direct[0].Role == nil || *direct[0].Role != want {
		return fmt.Errorf("API role = %v, want %s", direct[0].Role, want)
	}
	return nil
}

// feedPermissionAccCheckID asserts the id is derived from the configuration
// (the import ID form), not a generated value.
func feedPermissionAccCheckID(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs := s.RootModule().Resources[node].Primary.Attributes
		want := attrs["feed_id"] + "/" + attrs["identity_descriptor"]
		if attrs["project_id"] != "" {
			want = attrs["project_id"] + "/" + want
		}
		if attrs["id"] != want {
			return fmt.Errorf("id = %q, want %q", attrs["id"], want)
		}
		return nil
	}
}

func feedPermissionAccImportID(node string, withProject bool) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", node)
		}
		attrs := res.Primary.Attributes
		id := attrs["feed_id"] + "/" + attrs["identity_descriptor"]
		if withProject {
			id = attrs["project_id"] + "/" + id
		}
		return id, nil
	}
}

// feedPermissionAccCheckDestroyed asserts no betterado_feed_permission leaves a
// direct role behind. The feed is destroyed too, so a 404 on the listing is
// also "gone"; the service can keep answering for a few seconds.
func feedPermissionAccCheckDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("getting direct client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_feed_permission" {
			continue
		}
		attrs := res.Primary.Attributes
		feedID := attrs["feed_id"]
		projectID := attrs["project_id"]
		identityID := attrs["identity_id"]

		err := testutils.EventuallyGone(func() error {
			rows, err := clients.FeedClient.GetFeedPermissions(context.Background(), feedapi.GetFeedPermissionsArgs{
				FeedId:     &feedID,
				Project:    feedPermissionAccProject(projectID),
				IncludeIds: feedPermissionAccTrue(),
			})
			if err != nil {
				return nil // the feed (and with it the permission) is gone
			}
			for _, row := range *rows {
				if row.IdentityId != nil && strings.EqualFold(row.IdentityId.String(), identityID) &&
					(row.IsInheritedRole == nil || !*row.IsInheritedRole) &&
					row.Role != nil && *row.Role != feedapi.FeedRoleValues.None {
					return fmt.Errorf("feed permission %s on feed %s still has role %s", res.Primary.ID, feedID, *row.Role)
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func hclFeedPermissionProjectFeed(name, role string) string {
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
  display_name = %[1]q
}

resource "betterado_feed_permission" "test" {
  feed_id             = betterado_feed.test.id
  project_id          = data.betterado_project.test.id
  identity_descriptor = betterado_group.test.descriptor
  role                = %[2]q
}
`, name, role, SharedFixtureProjectName)
}

func hclFeedPermissionOrgFeed(name, role string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_feed" "test" {
  name = %[1]q
}

resource "betterado_group" "test" {
  scope        = data.betterado_project.test.id
  display_name = %[1]q
}

resource "betterado_feed_permission" "test" {
  feed_id             = betterado_feed.test.id
  identity_descriptor = betterado_group.test.descriptor
  role                = %[2]q
}
`, name, role, SharedFixtureProjectName)
}

func hclFeedPermissionInheritedAdministrator(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_feed" "test" {
  name       = %[1]q
  project_id = data.betterado_project.test.id
}

data "betterado_group" "collection_admins" {
  name = "Project Collection Administrators"
}

resource "betterado_feed_permission" "test" {
  feed_id             = betterado_feed.test.id
  project_id          = data.betterado_project.test.id
  identity_descriptor = data.betterado_group.collection_admins.descriptor
  role                = "reader"
}
`, name, SharedFixtureProjectName)
}
