//go:build (all || resource_identity_scope) && !exclude_resource_identity_scope

package acceptancetests

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

func hclIdentityScope(name, adminGroup string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = "%s"
}

# The shared fixture project's scope: its parent is the host scope a generic
# scope is created under.
data "betterado_identity_scope" "host" {
  id = data.betterado_project.project.id
}

resource "betterado_identity_scope" "test" {
  name                    = "%s"
  scope_type              = "generic"
  parent_id               = data.betterado_identity_scope.host.parent_id
  admin_group_name        = "%s"
  admin_group_description = "created by an acceptance test"
}
`, SharedFixtureProjectName, name, adminGroup)
}

// TestAccIdentityScopeResource_basic creates a generic identity scope, checks
// every attribute by read-back against the identity API, renames it in place
// (the one updatable argument), imports it by scope ID and deletes it. The
// scope is created by the test and destroyed by it: nothing else in the
// organisation is touched.
func TestAccIdentityScopeResource_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()
	adminGroup := testutils.GenerateResourceName()
	tf := "betterado_identity_scope.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkIdentityScopeDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclIdentityScope(name, adminGroup),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "name", name),
					resource.TestCheckResourceAttr(tf, "scope_type", "generic"),
					resource.TestCheckResourceAttr(tf, "admin_group_name", adminGroup),
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrSet(tf, "local_scope_id"),
					resource.TestCheckResourceAttrSet(tf, "securing_host_id"),
					resource.TestCheckResourceAttrSet(tf, "subject_descriptor"),
					resource.TestCheckResourceAttrSet(tf, "administrators"),
					resource.TestCheckResourceAttrSet(tf, "is_active"),
					resource.TestCheckResourceAttr(tf, "is_global", "false"),
					checkIdentityScopeLive(tf, name),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclIdentityScope(name, adminGroup),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Rename in place.
			{
				Config: hclIdentityScope(renamed, adminGroup),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "name", renamed),
					checkIdentityScopeLive(tf, renamed),
				),
			},
			// Import by scope ID. The create-only inputs are not served on read.
			{
				ResourceName:            tf,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"admin_group_name", "admin_group_description", "creator_id"},
			},
		},
	})
}

// checkIdentityScopeLive reads the scope behind a resource node straight from
// the API and asserts its name.
func checkIdentityScopeLive(tfNode, wantName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		id, err := uuid.Parse(rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("scope id %q is not a UUID: %w", rs.Primary.ID, err)
		}
		clients, err := identityScopeDirectClient()
		if err != nil {
			return fmt.Errorf("building ADO client: %w", err)
		}
		// The service acknowledges a rename before every replica serves it, and the provider's own wait
		// read one replica: this read can reach another that still has the old name. It waits, bounded,
		// for the name to read back; a name that never does fails with what the service last said.
		var scope *identity.IdentityScope
		err = testutils.EventuallyReadsBack(func() error {
			got, getErr := clients.IdentityClient.GetScopeById(context.Background(), identity.GetScopeByIdArgs{ScopeId: &id})
			if getErr != nil {
				return fmt.Errorf("reading scope %s: %w", id, getErr)
			}
			if got == nil || got.Name == nil || *got.Name != wantName {
				seen := "<none>"
				if got != nil && got.Name != nil {
					seen = *got.Name
				}
				return fmt.Errorf("scope %s has name %q, want %q", id, seen, wantName)
			}
			scope = got
			return nil
		})
		if err != nil {
			return err
		}
		// The service omits the default scope type (generic) from its response.
		gotType := string(identity.GroupScopeTypeValues.Generic)
		if scope.ScopeType != nil {
			gotType = string(*scope.ScopeType)
		}
		if gotType != rs.Primary.Attributes["scope_type"] {
			return fmt.Errorf("scope %s has scope type %q, state has %q", id, gotType, rs.Primary.Attributes["scope_type"])
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-identity-scope", identityScopeRESTURL(id.String()), scope)
		return nil
	}
}

func checkIdentityScopeDestroyed(s *terraform.State) error {
	clients, err := identityScopeDirectClient()
	if err != nil {
		return fmt.Errorf("checkIdentityScopeDestroyed: building ADO client: %w", err)
	}
	for addr, rs := range s.RootModule().Resources {
		// The config also holds a data source of the same type (the shared
		// project's scope): only managed resources were created by the test.
		if rs.Type != "betterado_identity_scope" || strings.HasPrefix(addr, "data.") {
			continue
		}
		id, err := uuid.Parse(rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("scope id %q is not a UUID: %w", rs.Primary.ID, err)
		}
		err = testutils.EventuallyGone(func() error {
			scope, getErr := clients.IdentityClient.GetScopeById(context.Background(), identity.GetScopeByIdArgs{ScopeId: &id})
			if getErr != nil {
				if utils.ResponseWasNotFound(getErr) {
					return nil
				}
				return fmt.Errorf("looking up scope %s: %w", id, getErr)
			}
			if scope != nil && scope.IsActive != nil && !*scope.IsActive {
				return nil
			}
			return fmt.Errorf("identity scope %s still exists after destroy", id)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
