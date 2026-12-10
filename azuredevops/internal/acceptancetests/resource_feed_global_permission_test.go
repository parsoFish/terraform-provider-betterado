//go:build (all || resource_feed_global_permission) && !exclude_resource_feed_global_permission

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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// feedGlobalPermissionTestConfig gives a group the test creates, in the shared
// fixture project, the organisation-wide role. Only feedCreator is ever granted
// live: administrator would change who can administer every feed in the
// organisation, which a test must not do even on a throwaway group.
func feedGlobalPermissionTestConfig(groupName, role string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_group" "test" {
  scope        = data.betterado_project.test.id
  display_name = %[1]q
}

resource "betterado_feed_global_permission" "test" {
  identity_descriptor = betterado_group.test.descriptor
  role                = %[2]q
}
`, groupName, role, SharedFixtureProjectName)
}

// TestAccFeedGlobalPermissionResource_basic grants feedCreator to a group created
// by the test, reads the row back from the service, checks idempotency and
// import, and checks the group has no role after destroy. The group is the only
// identity touched: the organisation's own feed roles are never written.
func TestAccFeedGlobalPermissionResource_basic(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	tf := "betterado_feed_global_permission.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedGlobalPermissionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: feedGlobalPermissionTestConfig(groupName, "feedCreator"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tf, "identity_descriptor", "betterado_group.test", "descriptor"),
					resource.TestCheckResourceAttrPair(tf, "id", "betterado_group.test", "descriptor"),
					resource.TestCheckResourceAttr(tf, "role", "feedCreator"),
					resource.TestCheckResourceAttrSet(tf, "identity_id"),
					checkFeedGlobalPermissionLive(tf, feedapi.GlobalRoleValues.FeedCreator),
				),
			},
			{
				Config:             feedGlobalPermissionTestConfig(groupName, "feedCreator"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccFeedGlobalPermissionResource_validation rejects at plan time the roles
// the service defines but the resource does not assign.
func TestAccFeedGlobalPermissionResource_validation(t *testing.T) {
	cfg := func(role string) string {
		return fmt.Sprintf(`
resource "betterado_feed_global_permission" "test" {
  identity_descriptor = "vssgp.Uy0xLTktMTU1MTM3NDI0NQ"
  role                = %q
}
`, role)
	}
	steps := []resource.TestStep{}
	for _, role := range []string{"none", "custom", "reader"} {
		steps = append(steps, resource.TestStep{
			Config: cfg(role), PlanOnly: true, ExpectError: regexp.MustCompile(`must be one of`),
		})
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps:                    steps,
	})
}

// feedGlobalPermissionRoleOf returns the role the service serves for an identity id.
func feedGlobalPermissionRoleOf(identityID string) (string, error) {
	clients, err := getDirectClient()
	if err != nil {
		return "", fmt.Errorf("building the API client: %w", err)
	}
	perms, err := clients.FeedClient.GetGlobalPermissions(context.Background(), feedapi.GetGlobalPermissionsArgs{IncludeIds: converter.Bool(true)})
	if err != nil {
		return "", fmt.Errorf("reading the organisation-wide feed roles: %w", err)
	}
	if perms != nil {
		for _, p := range *perms {
			if p.IdentityId != nil && strings.EqualFold(p.IdentityId.String(), identityID) && p.Role != nil {
				return string(*p.Role), nil
			}
		}
	}
	return string(feedapi.GlobalRoleValues.None), nil
}

func checkFeedGlobalPermissionLive(tf string, want feedapi.GlobalRole) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tf]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tf)
		}
		identityID := rs.Primary.Attributes["identity_id"]
		if err := testutils.EventuallyGone(func() error {
			got, err := feedGlobalPermissionRoleOf(identityID)
			if err != nil {
				return err
			}
			if got != string(want) {
				return fmt.Errorf("the service reports role %q for identity %s, want %q", got, identityID, want)
			}
			return nil
		}); err != nil {
			return err
		}
		clients, err := getDirectClient()
		if err == nil {
			perms, gerr := clients.FeedClient.GetGlobalPermissions(context.Background(), feedapi.GetGlobalPermissionsArgs{IncludeIds: converter.Bool(true)})
			if gerr == nil {
				url := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/") + "/_apis/packaging/globalpermissions?includeIds=true&api-version=7.1-preview.1"
				_ = testutils.CaptureLiveEvidence("acceptance-resource-betterado_feed_global_permission", url, perms)
			}
		}
		return nil
	}
}

// checkFeedGlobalPermissionDestroyed asserts the group holds no organisation-wide role after destroy.
func checkFeedGlobalPermissionDestroyed(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_feed_global_permission" {
			continue
		}
		identityID := rs.Primary.Attributes["identity_id"]
		if err := testutils.EventuallyGone(func() error {
			got, err := feedGlobalPermissionRoleOf(identityID)
			if err != nil {
				return err
			}
			if got != string(feedapi.GlobalRoleValues.None) {
				return fmt.Errorf("identity %s still holds the organisation-wide feed role %q after destroy", identityID, got)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}
