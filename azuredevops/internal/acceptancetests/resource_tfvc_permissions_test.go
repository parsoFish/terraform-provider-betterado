//go:build (all || resource_tfvc_permissions) && !exclude_resource_tfvc_permissions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// VersionControlItems permission bits (security namespace a39371cf).
const (
	tfvcPermsAccBitRead    = 1
	tfvcPermsAccBitCheckin = 4
	tfvcPermsAccBitLabel   = 8
	tfvcPermsAccBitMerge   = 4096
)

// TestAccTfvcPermissions_lifecycle sets, updates, re-plans and imports the
// permissions of a project group on a folder path of the version control
// namespace. The ACL of a path is data the service accepts whether or not the
// project uses TFVC, so the shared fixture project serves: the path is unique to
// the test and Terraform's destroy clears the entry. Whether the permissions are
// enforced needs a TFVC project, which the organisation cannot create.
func TestAccTfvcPermissions_lifecycle(t *testing.T) {
	folder := testutils.GenerateResourceName()
	node := "betterado_tfvc_permissions.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTfvcPermissionsDestroyed(node),
		Steps: []resource.TestStep{
			{
				Config: hclTfvcPermissions(folder, map[string]string{"Read": "allow", "Checkin": "allow", "Merge": "deny"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "project_id"),
					resource.TestCheckResourceAttrSet(node, "principal"),
					resource.TestCheckResourceAttr(node, "path", folder),
					resource.TestCheckResourceAttr(node, "replace", "true"),
					resource.TestCheckResourceAttr(node, "permissions.%", "3"),
					resource.TestCheckResourceAttr(node, "permissions.Read", "allow"),
					resource.TestCheckResourceAttr(node, "permissions.Checkin", "allow"),
					resource.TestCheckResourceAttr(node, "permissions.Merge", "deny"),
					checkTfvcPermissionsLive(node, tfvcPermsAccBitRead|tfvcPermsAccBitCheckin, tfvcPermsAccBitMerge),
				),
			},
			{
				Config:             hclTfvcPermissions(folder, map[string]string{"Read": "allow", "Checkin": "allow", "Merge": "deny"}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclTfvcPermissions(folder, map[string]string{"Read": "allow", "Checkin": "deny", "Merge": "allow", "Label": "deny"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "permissions.%", "4"),
					resource.TestCheckResourceAttr(node, "permissions.Read", "allow"),
					resource.TestCheckResourceAttr(node, "permissions.Checkin", "deny"),
					resource.TestCheckResourceAttr(node, "permissions.Merge", "allow"),
					resource.TestCheckResourceAttr(node, "permissions.Label", "deny"),
					checkTfvcPermissionsLive(node, tfvcPermsAccBitRead|tfvcPermsAccBitMerge, tfvcPermsAccBitCheckin|tfvcPermsAccBitLabel),
				),
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccTfvcPermissions_replace proves what replace does: with replace = false a permission the
// configuration stops naming is kept, with replace = true it is cleared from the principal's entry. The
// replace = true step is written in mixed case, which must not show a change on the next plan. Like the
// lifecycle test it works on a path of the shared fixture project: the ACL of a path is data the service
// accepts whether or not the project uses TFVC.
func TestAccTfvcPermissions_replace(t *testing.T) {
	folder := testutils.GenerateResourceName()
	node := "betterado_tfvc_permissions.test"
	replaced := hclTfvcPermissionsExtra(folder, "replace = true", map[string]string{"Read": "Allow"})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTfvcPermissionsDestroyed(node),
		Steps: []resource.TestStep{
			{
				Config: hclTfvcPermissionsExtra(folder, "replace = false", map[string]string{"Read": "allow", "Checkin": "deny"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "replace", "false"),
					checkTfvcPermissionsLive(node, tfvcPermsAccBitRead, tfvcPermsAccBitCheckin),
				),
			},
			{
				// Merge: Checkin is no longer named and is left as it is.
				Config: hclTfvcPermissionsExtra(folder, "replace = false", map[string]string{"Read": "allow"}),
				Check:  checkTfvcPermissionsLive(node, tfvcPermsAccBitRead, tfvcPermsAccBitCheckin),
			},
			{
				// Replace: whatever the configuration does not name is cleared from the entry.
				Config: replaced,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "replace", "true"),
					resource.TestCheckResourceAttr(node, "permissions.Read", "Allow"),
					checkTfvcPermissionsLive(node, tfvcPermsAccBitRead, 0),
				),
			},
			{
				Config:             replaced,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclTfvcPermissions(folder string, perms map[string]string) string {
	return hclTfvcPermissionsExtra(folder, "", perms)
}

// hclTfvcPermissionsExtra is hclTfvcPermissions with more arguments of the resource, such as replace.
func hclTfvcPermissionsExtra(folder, extra string, perms map[string]string) string {
	var lines []string
	for _, k := range []string{"Read", "Checkin", "Merge", "Label"} {
		if v, ok := perms[k]; ok {
			lines = append(lines, fmt.Sprintf("    %s = %q", k, v))
		}
	}
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.project.id
  name       = "Readers"
}

resource "betterado_tfvc_permissions" "test" {
  project_id = data.betterado_project.project.id
  path       = %[2]q
  principal  = data.betterado_group.readers.descriptor
  %[4]s
  permissions = {
%[3]s
  }
}
`, SharedFixtureProjectName, folder, strings.Join(lines, "\n"), extra)
}

// tfvcPermissionsLiveACL reads the ACL of the resource's token straight from the API.
func tfvcPermissionsLiveACL(s *terraform.State, node string) (*security.AccessControlList, string, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, "", fmt.Errorf("resource %s not found in state", node)
	}
	token := "$/" + res.Primary.Attributes["project_id"]
	if p := res.Primary.Attributes["path"]; p != "" {
		token += "/" + p
	}
	clients, err := getDirectClient()
	if err != nil {
		return nil, token, err
	}
	nsID := uuid.UUID(securityhelper.SecurityNamespaceIDValues.VersionControlItems)
	includeExtended := true
	acls, err := clients.SecurityClient.QueryAccessControlLists(context.Background(), security.QueryAccessControlListsArgs{
		SecurityNamespaceId: &nsID,
		Token:               &token,
		IncludeExtendedInfo: &includeExtended,
	})
	if err != nil {
		return nil, token, err
	}
	if acls == nil || len(*acls) == 0 {
		return nil, token, nil
	}
	return &(*acls)[0], token, nil
}

// checkTfvcPermissionsLive asserts the bits the API holds for the path. The ACL also lists
// zero-bit entries the service adds for inherited permissions; exactly one entry carries explicit
// bits, and it holds the wanted allow and deny masks.
func checkTfvcPermissionsLive(node string, wantAllow, wantDeny int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		acl, token, err := tfvcPermissionsLiveACL(s, node)
		if err != nil {
			return err
		}
		if acl == nil || acl.AcesDictionary == nil {
			return fmt.Errorf("no ACL on %s", token)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		nsID := securityhelper.SecurityNamespaceIDValues.VersionControlItems
		_ = testutils.CaptureLiveEvidence("acceptance-resource-tfvc-permissions",
			fmt.Sprintf("%s/_apis/accesscontrollists/%s?token=%s&includeExtendedInfo=true&api-version=7.1", orgURL, uuid.UUID(nsID), token), acl)
		var explicit []string
		for descriptor, ace := range *acl.AcesDictionary {
			allow, deny := 0, 0
			if ace.Allow != nil {
				allow = *ace.Allow
			}
			if ace.Deny != nil {
				deny = *ace.Deny
			}
			if allow == 0 && deny == 0 {
				continue
			}
			explicit = append(explicit, descriptor)
			if allow != wantAllow || deny != wantDeny {
				return fmt.Errorf("ACE %s on %s holds allow=%d deny=%d, want allow=%d deny=%d", descriptor, token, allow, deny, wantAllow, wantDeny)
			}
		}
		if len(explicit) != 1 {
			return fmt.Errorf("expected exactly one ACE with explicit bits on %s, got %v", token, explicit)
		}
		return nil
	}
}

// checkTfvcPermissionsDestroyed asserts that no bit is left on the path's ACL: destroy sets the managed
// permissions to NotSet, so an ACE with allow or deny bits is a leak.
func checkTfvcPermissionsDestroyed(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			acl, token, err := tfvcPermissionsLiveACL(s, node)
			if err != nil {
				return err
			}
			if acl == nil || acl.AcesDictionary == nil {
				return nil
			}
			for descriptor, ace := range *acl.AcesDictionary {
				if (ace.Allow != nil && *ace.Allow != 0) || (ace.Deny != nil && *ace.Deny != 0) {
					return fmt.Errorf("ACE %s on %s still holds permission bits after destroy", descriptor, token)
				}
			}
			return nil
		})
	}
}
