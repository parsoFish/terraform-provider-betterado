//go:build (all || resource_release_folder_permissions) && !exclude_resource_release_folder_permissions

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// TestAccReleaseFolderPermissions_basic sets the permissions of the project's Readers group on a
// nested release folder (token <project id>/<folder>/<sub-folder>) in the shared project:
//
//  1. apply: the permissions are set (non-default values) and read back from the ACL.
//  2. idempotency: a re-plan produces no diff.
//  3. update: a value is changed and a permission added; the ACL follows.
//  4. import: the resource is imported by its ID and matches the state.
//  5. destroy: the group's ACE on the folder token no longer carries the permissions.
func TestAccReleaseFolderPermissions_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "betterado_release_folder_permissions.test"

	initial := map[string]string{
		"ViewReleases":           "allow",
		"ViewReleaseDefinition":  "allow",
		"DeleteReleases":         "deny",
		"ManageReleaseApprovers": "deny",
	}
	updated := map[string]string{
		"ViewReleases":                 "allow",
		"ViewReleaseDefinition":        "deny",
		"DeleteReleases":               "deny",
		"ManageReleaseApprovers":       "deny",
		"EditReleaseDefinition":        "allow",
		"AdministerReleasePermissions": "deny",
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkReleaseFolderPermissionsDestroyed(name),
		Steps: []resource.TestStep{
			{
				Config: hclReleaseFolderPermissions(name, initial),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfNode, "principal"),
					resource.TestCheckResourceAttr(tfNode, "path", releaseFolderPermissionsFolderPath(name)),
					resource.TestCheckResourceAttr(tfNode, "replace", "true"),
					resource.TestCheckResourceAttr(tfNode, "permissions.%", "4"),
					resource.TestCheckResourceAttr(tfNode, "permissions.ViewReleases", "allow"),
					resource.TestCheckResourceAttr(tfNode, "permissions.ViewReleaseDefinition", "allow"),
					resource.TestCheckResourceAttr(tfNode, "permissions.DeleteReleases", "deny"),
					resource.TestCheckResourceAttr(tfNode, "permissions.ManageReleaseApprovers", "deny"),
					checkReleaseFolderPermissionsACL(tfNode, name, initial),
				),
			},
			// Idempotency.
			{
				Config:             hclReleaseFolderPermissions(name, initial),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: one value changes and two permissions are added.
			{
				Config: hclReleaseFolderPermissions(name, updated),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "permissions.%", "6"),
					resource.TestCheckResourceAttr(tfNode, "permissions.ViewReleaseDefinition", "deny"),
					resource.TestCheckResourceAttr(tfNode, "permissions.EditReleaseDefinition", "allow"),
					resource.TestCheckResourceAttr(tfNode, "permissions.AdministerReleasePermissions", "deny"),
					checkReleaseFolderPermissionsACL(tfNode, name, updated),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccReleaseFolderPermissions_replace proves what replace does: with replace = false a permission the
// configuration stops naming is kept, with replace = true it is cleared from the principal's entry.
func TestAccReleaseFolderPermissions_replace(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "betterado_release_folder_permissions.test"
	replaced := hclReleaseFolderPermissionsExtra(name, "replace = true", map[string]string{"ViewReleases": "allow"})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkReleaseFolderPermissionsDestroyed(name),
		Steps: []resource.TestStep{
			{
				Config: hclReleaseFolderPermissionsExtra(name, "replace = false", map[string]string{"ViewReleases": "allow", "DeleteReleases": "deny"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "replace", "false"),
					checkReleaseFolderPermissionsACL(tfNode, name, map[string]string{"ViewReleases": "allow", "DeleteReleases": "deny"}),
				),
			},
			{
				// Merge: DeleteReleases is no longer named and is left as it is.
				Config: hclReleaseFolderPermissionsExtra(name, "replace = false", map[string]string{"ViewReleases": "allow"}),
				Check:  checkReleaseFolderPermissionsACL(tfNode, name, map[string]string{"ViewReleases": "allow", "DeleteReleases": "deny"}),
			},
			{
				// Replace: whatever the configuration does not name is cleared from the entry.
				Config: replaced,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "replace", "true"),
					checkReleaseFolderPermissionsACL(tfNode, name, map[string]string{"ViewReleases": "allow", "DeleteReleases": "notset"}),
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

// releaseFolderPermissionsFolderPath is the path of the nested folder the permissions are set on.
func releaseFolderPermissionsFolderPath(name string) string {
	return `\FolderPerms-` + name + `\child`
}

func hclReleaseFolderPermissions(name string, permissions map[string]string) string {
	return hclReleaseFolderPermissionsExtra(name, "", permissions)
}

// hclReleaseFolderPermissionsExtra is hclReleaseFolderPermissions with more arguments of the resource, such as replace.
func hclReleaseFolderPermissionsExtra(name, extra string, permissions map[string]string) string {
	var lines []string
	for action, value := range permissions {
		lines = append(lines, fmt.Sprintf("    %s = %q", action, value))
	}
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[2]q
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.project.id
  name       = "Readers"
}

resource "betterado_release_folder" "parent" {
  project_id  = data.betterado_project.project.id
  path        = "\\FolderPerms-%[1]s"
  description = "Parent of the folder whose permissions are tested"
}

resource "betterado_release_folder" "child" {
  project_id  = data.betterado_project.project.id
  path        = "${betterado_release_folder.parent.path}\\child"
  description = "Folder whose permissions are tested"
}

resource "betterado_release_folder_permissions" "test" {
  project_id = data.betterado_project.project.id
  path       = betterado_release_folder.child.path
  principal  = data.betterado_group.readers.descriptor
  %[4]s

  permissions = {
%[3]s
  }
}
`, name, SharedFixtureProjectName, strings.Join(lines, "\n"), extra)
}

// releaseFolderPermissionsACLReadBack reads the principal's permissions on the folder's token straight from the ACL.
func releaseFolderPermissionsACLReadBack(clients *client.AggregatedClient, projectID, principal, token string) (map[securityhelper.ActionName]securityhelper.PermissionType, error) {
	sn, err := securityhelper.NewSecurityNamespace(nil, clients, securityhelper.SecurityNamespaceIDValues.ReleaseManagement2,
		func(_ *sdkschema.ResourceData, _ *client.AggregatedClient) (string, error) { return token, nil })
	if err != nil {
		return nil, err
	}
	perms, err := sn.GetPrincipalPermissions(&[]string{principal})
	if err != nil {
		return nil, err
	}
	out := map[securityhelper.ActionName]securityhelper.PermissionType{}
	if perms != nil {
		for _, pp := range *perms {
			for action, value := range pp.Permissions {
				out[action] = value
			}
		}
	}
	return out, nil
}

// checkReleaseFolderPermissionsACL asserts the ACL of the folder's token carries the wanted permissions for the
// principal, and captures the ACL as live evidence.
func checkReleaseFolderPermissionsACL(tfNode, name string, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		projectID := res.Primary.Attributes["project_id"]
		token := projectID + "/FolderPerms-" + name + "/child"
		if wantID := token + "/" + res.Primary.Attributes["principal"]; res.Primary.ID != wantID {
			return fmt.Errorf("id = %q, want %q", res.Primary.ID, wantID)
		}
		// The security service answers reads from replicas that lag a write by a few seconds, so the
		// read-back is retried until it reflects what Terraform wrote (EventuallyGone is a bounded retry
		// of a check that returns nil when satisfied).
		if err := testutils.EventuallyGone(func() error {
			got, err := releaseFolderPermissionsACLReadBack(clients, projectID, res.Primary.Attributes["principal"], token)
			if err != nil {
				return err
			}
			for action, value := range want {
				if string(got[securityhelper.ActionName(action)]) != value {
					return fmt.Errorf("ACL of token %q: %s = %q, want %q", token, action, got[securityhelper.ActionName(action)], value)
				}
			}
			return nil
		}); err != nil {
			return err
		}
		namespaceUUID := uuid.UUID(securityhelper.SecurityNamespaceIDValues.ReleaseManagement2)
		acl, err := clients.SecurityClient.QueryAccessControlLists(clients.Ctx, security.QueryAccessControlListsArgs{
			SecurityNamespaceId: &namespaceUUID,
			Token:               &token,
		})
		if err == nil {
			url := fmt.Sprintf("%s/_apis/accesscontrollists/%s?token=%s&api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), namespaceUUID, token)
			_ = testutils.CaptureLiveEvidence("acceptance-resource-release-folder-permissions", url, acl)
		}
		return nil
	}
}

// checkReleaseFolderPermissionsDestroyed asserts that after the destroy the principal's ACE on the folder's token
// carries none of the permissions the test set. The service can lag, so the check retries.
func checkReleaseFolderPermissionsDestroyed(name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		for _, res := range s.RootModule().Resources {
			if res.Type != "betterado_release_folder_permissions" {
				continue
			}
			projectID := res.Primary.Attributes["project_id"]
			principal := res.Primary.Attributes["principal"]
			token := projectID + "/FolderPerms-" + name + "/child"
			if err := testutils.EventuallyGone(func() error {
				got, err := releaseFolderPermissionsACLReadBack(clients, projectID, principal, token)
				if err != nil {
					if utils.ResponseWasNotFound(err) {
						return nil
					}
					return err
				}
				for action, value := range got {
					if value != securityhelper.PermissionTypeValues.NotSet {
						return fmt.Errorf("permission %s is still %q on token %q after destroy", action, value, token)
					}
				}
				return nil
			}); err != nil {
				return err
			}
		}
		return nil
	}
}
