//go:build (all || resource_security_acl) && !exclude_resource_security_acl

package acceptancetests

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccSecurityACL_environmentToken manages the whole ACL of the token of an
// environment of the standing fixture project: inheritance off and one group's
// entry, then inheritance on with two groups, then an import. Destroying the
// resource removes the ACL.
func TestAccSecurityACL_environmentToken(t *testing.T) {
	envName := testutils.GenerateResourceName()
	groupOne := testutils.GenerateResourceName()
	groupTwo := testutils.GenerateResourceName()
	tf := "betterado_security_acl.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             sp20AccCheckACLGone(sp20EnvironmentNamespace, tf),
		Steps: []resource.TestStep{
			{
				Config: hclSecurityACL(envName, groupOne, groupTwo, false, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "namespace_id", sp20EnvironmentNamespace),
					resource.TestCheckResourceAttrSet(tf, "token"),
					resource.TestCheckResourceAttr(tf, "inherit_permissions", "false"),
					resource.TestCheckResourceAttr(tf, "aces.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(tf, "aces.*", map[string]string{
						"permissions.View":          "allow",
						"permissions.Use":           "allow",
						"permissions.ManageHistory": "deny",
					}),
					sp20AccCheckACLLive(tf, false, 1),
				),
			},
			{
				Config:             hclSecurityACL(envName, groupOne, groupTwo, false, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by "<namespace id>/<token>".
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Inheritance on and a second entry: the ACL is overwritten in place.
			{
				Config: hclSecurityACL(envName, groupOne, groupTwo, true, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "inherit_permissions", "true"),
					resource.TestCheckResourceAttr(tf, "aces.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(tf, "aces.*", map[string]string{
						"permissions.View":   "deny",
						"permissions.Create": "allow",
					}),
					sp20AccCheckACLLive(tf, true, 2),
				),
			},
			{
				Config:             hclSecurityACL(envName, groupOne, groupTwo, true, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclSecurityACL(envName, groupOne, groupTwo string, inherit, withSecond bool) string {
	// aces is a set attribute, so the entries are written as a list of objects.
	entries := `{
      principal = betterado_group.principal.descriptor
      permissions = {
        View          = "allow"
        Use           = "allow"
        ManageHistory = "deny"
      }
    }`
	if withSecond {
		entries += `,
    {
      principal = betterado_group.second.descriptor
      permissions = {
        View   = "deny"
        Create = "allow"
      }
    }`
	}
	return hclEnvironmentPermissionsFixture(groupOne) + fmt.Sprintf(`
resource "betterado_group" "second" {
  scope        = data.betterado_project.fixture.id
  display_name = %[2]q
}

resource "betterado_environment" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
}

resource "betterado_security_acl" "test" {
  namespace_id        = %[4]q
  token               = "Environments/${data.betterado_project.fixture.id}/${betterado_environment.test.id}"
  inherit_permissions = %[3]t
  aces = [
    %[5]s
  ]
}
`, envName, groupTwo, inherit, sp20EnvironmentNamespace, entries)
}

// sp20AccCheckACLLive reads the ACL of the resource's token from the live API
// and asserts the inheritance flag and the number of entries holding a bit.
func sp20AccCheckACLLive(tfNode string, inherit bool, entries int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		// Reads are served by replicas that do not all see a write at once: look again for a while.
		return testutils.EventuallyGone(func() error { return sp20AccACLLiveOnce(s, tfNode, inherit, entries) })
	}
}

func sp20AccACLLiveOnce(s *terraform.State, tfNode string, inherit bool, entries int) error {
	{
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		token := res.Primary.Attributes["token"]
		acl, err := sp20AccQueryACL(res.Primary.Attributes["namespace_id"], token, false)
		if err != nil {
			return err
		}
		if acl == nil {
			return fmt.Errorf("the live ACL of token %q does not exist", token)
		}
		if acl.InheritPermissions == nil || *acl.InheritPermissions != inherit {
			return fmt.Errorf("live ACL of token %q: inheritPermissions is %v, want %t", token, acl.InheritPermissions, inherit)
		}
		got := 0
		if acl.AcesDictionary != nil {
			got = len(*acl.AcesDictionary)
		}
		if got != entries {
			return fmt.Errorf("live ACL of token %q has %d entries, want exactly %d (the ACL is authoritative)", token, got, entries)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-security-acl",
			fmt.Sprintf("_apis/accesscontrollists/%s?token=%s", res.Primary.Attributes["namespace_id"], token), acl)
		return nil
	}
}

// sp20AccCheckACLGone is the destroy check of betterado_security_acl: the
// token has no ACL left (or an inheriting one without entries).
func sp20AccCheckACLGone(namespace, tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in the state handed to the destroy check", tfNode)
		}
		token := res.Primary.Attributes["token"]
		if !strings.HasPrefix(token, "Environments/") {
			return fmt.Errorf("unexpected token %q", token)
		}
		return testutils.EventuallyGone(func() error {
			acl, err := sp20AccQueryACL(namespace, token, false)
			if err != nil {
				return err
			}
			if acl == nil {
				return nil
			}
			if acl.InheritPermissions != nil && !*acl.InheritPermissions {
				return fmt.Errorf("token %q still has a non-inheriting ACL", token)
			}
			if acl.AcesDictionary != nil && len(*acl.AcesDictionary) > 0 {
				return fmt.Errorf("token %q still has %d ACL entries", token, len(*acl.AcesDictionary))
			}
			return nil
		})
	}
}
