//go:build (all || resource_task_group_permissions) && !exclude_resource_task_group_permissions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccTaskGroupPermissions_basic grants a group permissions on a task group, updates them,
// imports them, and checks every step against the live ACL of the MetaTask namespace.
func TestAccTaskGroupPermissions_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()
	tfNode := "betterado_task_group_permissions.test"
	var remember tgpIdentity

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             tgpCheckDestroyed(&remember),
		Steps: []resource.TestStep{
			{
				Config: hclTaskGroupPermissions(name, groupName, map[string]string{"Administer": "allow", "Edit": "allow"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "project_id", "betterado_task_group.test", "project_id"),
					resource.TestCheckResourceAttrPair(tfNode, "task_group_id", "betterado_task_group.test", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "principal", "betterado_group.test", "descriptor"),
					resource.TestCheckResourceAttr(tfNode, "replace", "true"),
					resource.TestCheckResourceAttr(tfNode, "permissions.%", "2"),
					resource.TestCheckResourceAttr(tfNode, "permissions.Administer", "allow"),
					resource.TestCheckResourceAttr(tfNode, "permissions.Edit", "allow"),
					tgpCheckLive(tfNode, map[string]string{"Administer": "allow", "Edit": "allow"}, &remember),
				),
			},
			// Idempotency: re-planning the same configuration shows no change.
			{
				Config:             hclTaskGroupPermissions(name, groupName, map[string]string{"Administer": "allow", "Edit": "allow"}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: flip one action and add another.
			{
				Config: hclTaskGroupPermissions(name, groupName, map[string]string{"Administer": "allow", "Edit": "deny", "Delete": "allow"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "permissions.%", "3"),
					resource.TestCheckResourceAttr(tfNode, "permissions.Edit", "deny"),
					resource.TestCheckResourceAttr(tfNode, "permissions.Delete", "allow"),
					tgpCheckLive(tfNode, map[string]string{"Administer": "allow", "Edit": "deny", "Delete": "allow"}, &remember),
				),
			},
			// Import by <project_id>/<task_group_id>/<principal>.
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					res, ok := s.RootModule().Resources[tfNode]
					if !ok {
						return "", fmt.Errorf("resource %s not found in state", tfNode)
					}
					return fmt.Sprintf("%s/%s/%s", res.Primary.Attributes["project_id"], res.Primary.Attributes["task_group_id"], res.Primary.Attributes["principal"]), nil
				},
			},
		},
	})
}

// TestAccTaskGroupPermissions_replace proves what replace does: with replace = false a permission the
// configuration stops naming is kept, with replace = true it is cleared from the principal's entry. The
// replace = true step is written in mixed case, which must not show a change on the next plan.
func TestAccTaskGroupPermissions_replace(t *testing.T) {
	name := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()
	tfNode := "betterado_task_group_permissions.test"
	var remember tgpIdentity
	replaced := hclTaskGroupPermissionsExtra(name, groupName, "replace = true", map[string]string{"Administer": "Allow"})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             tgpCheckDestroyed(&remember),
		Steps: []resource.TestStep{
			{
				Config: hclTaskGroupPermissionsExtra(name, groupName, "replace = false", map[string]string{"Administer": "allow", "Edit": "deny"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "replace", "false"),
					tgpCheckLive(tfNode, map[string]string{"Administer": "allow", "Edit": "deny"}, &remember),
				),
			},
			{
				// Merge: Edit is no longer named and is left as it is.
				Config: hclTaskGroupPermissionsExtra(name, groupName, "replace = false", map[string]string{"Administer": "allow"}),
				Check:  tgpCheckLive(tfNode, map[string]string{"Administer": "allow", "Edit": "deny"}, &remember),
			},
			{
				// Replace: whatever the configuration does not name is cleared from the entry.
				Config: replaced,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "replace", "true"),
					resource.TestCheckResourceAttr(tfNode, "permissions.Administer", "Allow"),
					tgpCheckLive(tfNode, map[string]string{"Administer": "allow", "Edit": "notset"}, &remember),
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

func hclTaskGroupPermissions(name, groupName string, permissions map[string]string) string {
	return hclTaskGroupPermissionsExtra(name, groupName, "", permissions)
}

// hclTaskGroupPermissionsExtra is hclTaskGroupPermissions with more arguments of the resource, such as replace.
func hclTaskGroupPermissionsExtra(name, groupName, extra string, permissions map[string]string) string {
	var lines []string
	for action, value := range permissions {
		lines = append(lines, fmt.Sprintf("    %s = %q", action, value))
	}
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_task_group" "test" {
  project_id    = data.betterado_project.test.id
  name          = %[1]q
  friendly_name = %[1]q
  description   = "task group permissions acceptance test"
  category      = "Build"

  version = [{
    major = 1
    minor = 0
    patch = 0
  }]

  task = [{
    display_name = "Echo Step"
    task_id      = "d9bafed4-0b18-4f58-968d-86655b4d2ce9"
    task_version = "2.*"
  }]
}

resource "betterado_group" "test" {
  scope        = data.betterado_project.test.id
  display_name = %[2]q
}

resource "betterado_task_group_permissions" "test" {
  project_id    = betterado_task_group.test.project_id
  task_group_id = betterado_task_group.test.id
  principal     = betterado_group.test.descriptor
  %[5]s

  permissions = {
%[4]s
  }
}
`, name, groupName, SharedFixtureProjectName, strings.Join(lines, "\n"), extra)
}

const (
	tgpEventuallyTimeout  = 90 * time.Second
	tgpEventuallyInterval = 3 * time.Second
)

// tgpIdentity remembers the identity descriptor and the ACL token of the group the test granted, so
// the destroy check can look for the ACE after the task group and the group are gone.
type tgpIdentity struct{ descriptor, token string }

// tgpACE is the allow and deny bits of one identity on the task group, read straight from the API.
type tgpACE struct {
	allow, deny int
	found       bool
}

// tgpReadACE reads the ACE of an identity descriptor on the token with the SDK security client
// alone, so the check does not depend on the code of the resource under test.
func tgpReadACE(clients *client.AggregatedClient, token, identityDescriptor string) (tgpACE, error) {
	namespaceID := uuid.UUID(securityhelper.SecurityNamespaceIDValues.MetaTask)
	acls, err := clients.SecurityClient.QueryAccessControlLists(context.Background(), security.QueryAccessControlListsArgs{
		SecurityNamespaceId: &namespaceID,
		Token:               &token,
		Descriptors:         &identityDescriptor,
	})
	if err != nil {
		return tgpACE{}, err
	}
	if acls == nil || len(*acls) == 0 || (*acls)[0].AcesDictionary == nil {
		return tgpACE{}, nil
	}
	ace, ok := (*(*acls)[0].AcesDictionary)[identityDescriptor]
	if !ok {
		return tgpACE{}, nil
	}
	return tgpACE{allow: converter.ToInt(ace.Allow, 0), deny: converter.ToInt(ace.Deny, 0), found: true}, nil
}

// tgpActionBits maps the action names of the MetaTask namespace to their bits.
func tgpActionBits(clients *client.AggregatedClient) (map[string]int, error) {
	namespaceID := uuid.UUID(securityhelper.SecurityNamespaceIDValues.MetaTask)
	namespaces, err := clients.SecurityClient.QuerySecurityNamespaces(context.Background(), security.QuerySecurityNamespacesArgs{SecurityNamespaceId: &namespaceID})
	if err != nil {
		return nil, err
	}
	if namespaces == nil || len(*namespaces) == 0 || (*namespaces)[0].Actions == nil {
		return nil, fmt.Errorf("the MetaTask security namespace reports no actions")
	}
	bits := map[string]int{}
	for _, action := range *(*namespaces)[0].Actions {
		if action.Name != nil && action.Bit != nil {
			bits[*action.Name] = *action.Bit
		}
	}
	return bits, nil
}

// tgpCheckLive compares the ACE of the group on the task group with the expected actions.
func tgpCheckLive(tfNode string, want map[string]string, remember *tgpIdentity) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %v", err)
		}
		subject := res.Primary.Attributes["principal"]
		identities, err := clients.IdentityClient.ReadIdentities(context.Background(), identity.ReadIdentitiesArgs{SubjectDescriptors: &subject})
		if err != nil || identities == nil || len(*identities) != 1 || (*identities)[0].Descriptor == nil {
			return fmt.Errorf("resolving the identity of %s: %v", subject, err)
		}
		descriptor := *(*identities)[0].Descriptor
		token := fmt.Sprintf("%s/%s", res.Primary.Attributes["project_id"], res.Primary.Attributes["task_group_id"])
		remember.descriptor, remember.token = descriptor, token

		bits, err := tgpActionBits(clients)
		if err != nil {
			return err
		}
		// The service can serve the old ACL for a few seconds after a write: look until it reads as written.
		var ace tgpACE
		err = tgpEventually(func() error {
			var readErr error
			ace, readErr = tgpReadACE(clients, token, descriptor)
			if readErr != nil {
				return fmt.Errorf("reading the ACL of the task group: %v", readErr)
			}
			if !ace.found {
				return fmt.Errorf("the task group has no ACE for %s", descriptor)
			}
			return tgpCompare(ace, bits, want)
		})
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/_apis/accesscontrollists/%s?token=%s&api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), securityhelper.SecurityNamespaceIDValues.MetaTask, token)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-task-group-permissions", url, ace)
		return nil
	}
}

// tgpCompare compares the allow and deny bits of an ACE with the expected action values.
func tgpCompare(ace tgpACE, bits map[string]int, want map[string]string) error {
	for action, value := range want {
		bit, ok := bits[action]
		if !ok {
			return fmt.Errorf("the MetaTask namespace has no action %q", action)
		}
		got := "notset"
		switch {
		case ace.allow&bit != 0:
			got = "allow"
		case ace.deny&bit != 0:
			got = "deny"
		}
		if got != value {
			return fmt.Errorf("action %s (bit %d) reads %s on the live ACL (allow %d, deny %d), want %s", action, bit, got, ace.allow, ace.deny, value)
		}
	}
	return nil
}

// tgpEventually runs check until it passes, for at most tgpEventuallyTimeout.
func tgpEventually(check func() error) error {
	deadline := time.Now().Add(tgpEventuallyTimeout)
	for {
		err := check()
		if err == nil || !time.Now().Before(deadline) {
			return err
		}
		time.Sleep(tgpEventuallyInterval)
	}
}

// tgpCheckDestroyed checks that the group no longer has any bit set on the task group's token.
func tgpCheckDestroyed(remember *tgpIdentity) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		if remember.descriptor == "" {
			return fmt.Errorf("the test never resolved the identity of the group")
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %v", err)
		}
		return testutils.EventuallyGone(func() error {
			ace, err := tgpReadACE(clients, remember.token, remember.descriptor)
			if err != nil {
				return fmt.Errorf("reading the ACL of the task group: %v", err)
			}
			if ace.allow != 0 || ace.deny != 0 {
				return fmt.Errorf("the task group still has permissions for %s: allow %d deny %d", remember.descriptor, ace.allow, ace.deny)
			}
			return nil
		})
	}
}
