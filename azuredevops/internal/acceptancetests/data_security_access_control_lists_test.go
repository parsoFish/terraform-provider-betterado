//go:build (all || data_security_access_control_lists) && !exclude_data_security_access_control_lists

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// securityACLLegacyDescriptorRegexp matches the legacy identity descriptor the ACL API keys entries by.
var securityACLLegacyDescriptorRegexp = regexp.MustCompile(`^Microsoft\.TeamFoundation\.Identity;`)

// TestAccDataSecurityAccessControlLists_basic sets permissions of a group the
// test creates on the shared fixture project's "Project" token, then reads the
// ACL back through the data source: the allow and deny bit masks, the
// descriptor filter, the extended information, an update of the masks and the
// recursive listing.
func TestAccDataSecurityAccessControlLists_basic(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	const (
		tfACL   = "data.betterado_security_access_control_lists.test"
		tfTree  = "data.betterado_security_access_control_lists.tree"
		tfNoExt = "data.betterado_security_access_control_lists.noext"
	)
	var aceDescriptor, aclNamespace, aclToken string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(_ *terraform.State) error {
			return checkSecurityACLEntryGone(aclNamespace, aclToken, aceDescriptor)
		},
		Steps: []resource.TestStep{
			{
				Config: hclDataSecurityAccessControlLists(groupName, "allow", "deny", "deny"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfACL, "id"),
					resource.TestCheckResourceAttr(tfACL, "include_extended_info", "true"),
					resource.TestCheckResourceAttr(tfACL, "access_control_lists.#", "1"),
					resource.TestCheckResourceAttrSet(tfACL, "access_control_lists.0.token"),
					resource.TestCheckResourceAttrSet(tfACL, "access_control_lists.0.inherit_permissions"),
					resource.TestCheckResourceAttr(tfACL, "access_control_lists.0.aces.#", "1"),
					resource.TestMatchResourceAttr(tfACL, "access_control_lists.0.aces.0.descriptor", securityACLLegacyDescriptorRegexp),
					// GENERIC_READ is bit 1, GENERIC_WRITE bit 2 and DELETE bit 4.
					resource.TestCheckResourceAttr(tfACL, "access_control_lists.0.aces.0.allow", "1"),
					resource.TestCheckResourceAttr(tfACL, "access_control_lists.0.aces.0.deny", "6"),
					resource.TestCheckResourceAttrSet(tfACL, "access_control_lists.0.aces.0.effective_allow"),
					resource.TestCheckResourceAttrSet(tfACL, "access_control_lists.0.aces.0.effective_deny"),
					resource.TestCheckResourceAttrSet(tfACL, "access_control_lists.0.aces.0.inherited_allow"),
					resource.TestCheckResourceAttrSet(tfACL, "access_control_lists.0.aces.0.inherited_deny"),
					// Without the extended information the effective bits are null.
					resource.TestCheckResourceAttr(tfNoExt, "include_extended_info", "false"),
					resource.TestCheckResourceAttr(tfNoExt, "access_control_lists.0.aces.0.allow", "1"),
					resource.TestCheckNoResourceAttr(tfNoExt, "access_control_lists.0.aces.0.effective_allow"),
					captureSecurityACLState(tfACL, &aclNamespace, &aclToken, &aceDescriptor),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclDataSecurityAccessControlLists(groupName, "allow", "deny", "deny"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: the masks follow the changed permissions.
			{
				Config: hclDataSecurityAccessControlLists(groupName, "allow", "allow", "deny"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("betterado_security_permissions.test", plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfACL, "access_control_lists.0.aces.0.allow", "3"),
					resource.TestCheckResourceAttr(tfACL, "access_control_lists.0.aces.0.deny", "4"),
					resource.TestCheckResourceAttrSet(tfACL, "access_control_lists.0.aces.0.effective_allow"),
					// The recursive listing starts at the token and may add children.
					checkSecurityACLTreeHasToken(tfTree, &aclToken),
				),
			},
		},
	})
}

// TestAccDataSecurityAccessControlLists_namespaceWide reads every ACL of a
// namespace: the list is non-empty and each entry carries a token.
func TestAccDataSecurityAccessControlLists_namespaceWide(t *testing.T) {
	const tfNode = "data.betterado_security_access_control_lists.all"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_security_namespace" "project" {
  name = "Project"
}

data "betterado_security_access_control_lists" "all" {
  namespace_id = data.betterado_security_namespace.project.id
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "access_control_lists.0.token"),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources[tfNode]
						if !ok {
							return fmt.Errorf("not found: %s", tfNode)
						}
						n, err := strconv.Atoi(rs.Primary.Attributes["access_control_lists.#"])
						if err != nil || n == 0 {
							return fmt.Errorf("expected at least one ACL in the Project namespace, got %q", rs.Primary.Attributes["access_control_lists.#"])
						}
						return nil
					},
				),
			},
		},
	})
}

func hclDataSecurityAccessControlLists(groupName, read, write, del string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_security_namespace" "project" {
  name = "Project"
}

data "betterado_security_namespace_token" "project" {
  namespace_name = "Project"
  identifiers = {
    project_id = data.betterado_project.project.id
  }
}

resource "betterado_group" "test" {
  scope        = data.betterado_project.project.id
  display_name = %[2]q
}

resource "betterado_security_permissions" "test" {
  namespace_id = data.betterado_security_namespace.project.id
  token        = data.betterado_security_namespace_token.project.token
  principal    = betterado_group.test.descriptor

  permissions = {
    GENERIC_READ  = %[3]q
    GENERIC_WRITE = %[4]q
    DELETE        = %[5]q
  }
}

data "betterado_security_access_control_lists" "test" {
  namespace_id = data.betterado_security_namespace.project.id
  token        = data.betterado_security_namespace_token.project.token
  descriptors  = [betterado_group.test.descriptor]
  depends_on   = [betterado_security_permissions.test]
}

data "betterado_security_access_control_lists" "noext" {
  namespace_id          = data.betterado_security_namespace.project.id
  token                 = data.betterado_security_namespace_token.project.token
  descriptors           = [betterado_group.test.descriptor]
  include_extended_info = false
  depends_on            = [betterado_security_permissions.test]
}

data "betterado_security_access_control_lists" "tree" {
  namespace_id = data.betterado_security_namespace.project.id
  token        = data.betterado_security_namespace_token.project.token
  recurse      = true
  depends_on   = [betterado_security_permissions.test]
}
`, SharedFixtureProjectName, groupName, read, write, del)
}

// captureSecurityACLState records the namespace, token and legacy descriptor
// the data source returned (for CheckDestroy) and captures live evidence of
// the real ACL query. Best-effort for the evidence: it never fails the test.
func captureSecurityACLState(tfNode string, namespaceID, token, descriptor *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("not found: %s", tfNode)
		}
		*namespaceID = rs.Primary.Attributes["namespace_id"]
		*token = rs.Primary.Attributes["token"]
		*descriptor = rs.Primary.Attributes["access_control_lists.0.aces.0.descriptor"]

		nsUUID, err := uuid.Parse(*namespaceID)
		if err != nil {
			return fmt.Errorf("namespace_id %q: %w", *namespaceID, err)
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		includeExtended := true
		acls, err := clients.SecurityClient.QueryAccessControlLists(context.Background(), security.QueryAccessControlListsArgs{
			SecurityNamespaceId: &nsUUID,
			Token:               token,
			Descriptors:         descriptor,
			IncludeExtendedInfo: &includeExtended,
		})
		if err != nil || acls == nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/accesscontrollists/%s?token=%s&descriptors=%s&includeExtendedInfo=true&api-version=7.1", orgURL, nsUUID, *token, *descriptor)
		_ = testutils.CaptureLiveEvidence("acceptance-data-security-access-control-lists", url, acls)
		return nil
	}
}

// checkSecurityACLTreeHasToken asserts the recursive listing contains the ACL
// of the token the first step recorded.
func checkSecurityACLTreeHasToken(tfNode string, token *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("not found: %s", tfNode)
		}
		n, err := strconv.Atoi(rs.Primary.Attributes["access_control_lists.#"])
		if err != nil || n == 0 {
			return fmt.Errorf("recursive listing is empty: %q", rs.Primary.Attributes["access_control_lists.#"])
		}
		for i := 0; i < n; i++ {
			if rs.Primary.Attributes[fmt.Sprintf("access_control_lists.%d.token", i)] == *token {
				return nil
			}
		}
		return fmt.Errorf("token %q is not among the %d ACLs of the recursive listing", *token, n)
	}
}

// checkSecurityACLEntryGone asserts the group's entry no longer appears in the
// ACL once Terraform has destroyed the permissions and the group.
func checkSecurityACLEntryGone(namespaceID, token, descriptor string) error {
	if namespaceID == "" || descriptor == "" {
		return fmt.Errorf("the first step recorded no ACE: nothing to verify")
	}
	nsUUID, err := uuid.Parse(namespaceID)
	if err != nil {
		return err
	}
	clients, err := getDirectClient()
	if err != nil {
		return err
	}
	return testutils.EventuallyGone(func() error {
		acls, err := clients.SecurityClient.QueryAccessControlLists(context.Background(), security.QueryAccessControlListsArgs{
			SecurityNamespaceId: &nsUUID,
			Token:               &token,
			Descriptors:         &descriptor,
		})
		if err != nil {
			return err
		}
		if acls == nil {
			return nil
		}
		for _, acl := range *acls {
			if acl.AcesDictionary == nil {
				continue
			}
			if ace, ok := (*acl.AcesDictionary)[descriptor]; ok && ((ace.Allow != nil && *ace.Allow != 0) || (ace.Deny != nil && *ace.Deny != 0)) {
				return fmt.Errorf("ACE of %s still present on token %s", descriptor, token)
			}
		}
		return nil
	})
}
