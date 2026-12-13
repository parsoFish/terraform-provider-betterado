//go:build (all || resource_security_permissions) && !exclude_resource_security_permissions

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// securityPermissionsReplaceAccEntry is where the principal's entry sits, captured from the state of
// the first step for the step that writes to it outside Terraform.
type securityPermissionsReplaceAccEntry struct {
	namespaceID uuid.UUID
	token       string
	descriptor  string
}

// TestAccSecurityPermissionsFramework_ReplaceClearsWhatItDoesNotName sets permissions on the principal's
// entry outside Terraform, plans a change with replace = true (the default) and proves the plan, which
// warns of what the apply will clear, is not an error and that the apply clears it. The entry is the
// one of a group the test creates, on the Project token of the shared fixture project. The warning is
// asserted by the unit tests (the test harness does not surface plan warnings); here it is the
// apply that is proved: the plan completes, and the permissions the configuration did not name are gone.
func TestAccSecurityPermissionsFramework_ReplaceClearsWhatItDoesNotName(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	var identityDescriptor string
	var entry securityPermissionsReplaceAccEntry

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSecurityPermissionsFrameworkDestroyed(&identityDescriptor),
		Steps: []resource.TestStep{
			{
				Config: hclSecurityPermissionsFramework(groupName, `{
    GENERIC_READ = "allow"
  }`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(securityPermissionsFrameworkNode, "replace", "true"),
					checkSecurityPermissionsFrameworkBits(securityPermissionsFrameworkNode, &identityDescriptor, map[string]string{
						"GENERIC_READ": "allow", "GENERIC_WRITE": "notset", "DELETE": "notset",
					}),
					securityPermissionsReplaceAccCapture(&identityDescriptor, &entry),
				),
			},
			{
				// WRITE (allow) and DELETE (deny) are set outside Terraform: the plan shows only READ changing,
				// and warns of the other two.
				PreConfig: func() {
					securityPermissionsReplaceAccSetOutside(t, &entry, []string{"GENERIC_WRITE"}, []string{"DELETE"})
				},
				Config: hclSecurityPermissionsFramework(groupName, `{
    GENERIC_READ = "deny"
  }`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(securityPermissionsFrameworkNode, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(securityPermissionsFrameworkNode, "permissions.GENERIC_READ", "deny"),
					checkSecurityPermissionsFrameworkBits(securityPermissionsFrameworkNode, &identityDescriptor, map[string]string{
						"GENERIC_READ": "deny", "GENERIC_WRITE": "notset", "DELETE": "notset",
					}),
				),
			},
			{
				Config: hclSecurityPermissionsFramework(groupName, `{
    GENERIC_READ = "deny"
  }`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// securityPermissionsReplaceAccCapture records where the principal's entry sits.
func securityPermissionsReplaceAccCapture(identityDescriptor *string, entry *securityPermissionsReplaceAccEntry) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[securityPermissionsFrameworkNode]
		if !ok {
			return fmt.Errorf("resource %s not in state", securityPermissionsFrameworkNode)
		}
		if *identityDescriptor == "" {
			return fmt.Errorf("the principal's descriptor was not captured by the step's earlier check")
		}
		namespaceID, err := uuid.Parse(rs.Primary.Attributes["namespace_id"])
		if err != nil {
			return err
		}
		*entry = securityPermissionsReplaceAccEntry{
			namespaceID: namespaceID,
			token:       rs.Primary.Attributes["token"],
			descriptor:  *identityDescriptor,
		}
		return nil
	}
}

// securityPermissionsReplaceAccSetOutside adds allows and denies to the principal's entry the way a person
// in the portal would (a merge, so the entry's other bits stay), and waits until the service serves them.
func securityPermissionsReplaceAccSetOutside(t *testing.T, entry *securityPermissionsReplaceAccEntry, allow, deny []string) {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("direct client: %v", err)
	}
	namespaces, err := clients.SecurityClient.QuerySecurityNamespaces(context.Background(), security.QuerySecurityNamespacesArgs{SecurityNamespaceId: &entry.namespaceID})
	if err != nil || namespaces == nil || len(*namespaces) == 0 || (*namespaces)[0].Actions == nil {
		t.Fatalf("reading the actions of namespace %s: %v", entry.namespaceID, err)
	}
	bits := map[string]int{}
	for _, action := range *(*namespaces)[0].Actions {
		if action.Name != nil && action.Bit != nil {
			bits[*action.Name] = *action.Bit
		}
	}
	sum := func(names []string) int {
		total := 0
		for _, name := range names {
			bit, known := bits[name]
			if !known {
				t.Fatalf("namespace %s has no action %s", entry.namespaceID, name)
			}
			total |= bit
		}
		return total
	}
	allowBits, denyBits := sum(allow), sum(deny)

	merge := true
	descriptor := entry.descriptor
	token := entry.token
	container := struct {
		Token                *string                        `json:"token,omitempty"`
		Merge                *bool                          `json:"merge,omitempty"`
		AccessControlEntries *[]security.AccessControlEntry `json:"accessControlEntries,omitempty"`
	}{
		Token:                &token,
		Merge:                &merge,
		AccessControlEntries: &[]security.AccessControlEntry{{Descriptor: &descriptor, Allow: &allowBits, Deny: &denyBits}},
	}
	if _, err := clients.SecurityClient.SetAccessControlEntries(context.Background(), security.SetAccessControlEntriesArgs{
		SecurityNamespaceId: &entry.namespaceID,
		Container:           container,
	}); err != nil {
		t.Fatalf("setting permissions outside Terraform: %v", err)
	}

	// the service is eventually consistent after a write: wait until the entry shows what was written
	err = testutils.EventuallyGone(func() error {
		acls, err := clients.SecurityClient.QueryAccessControlLists(context.Background(), security.QueryAccessControlListsArgs{
			SecurityNamespaceId: &entry.namespaceID,
			Token:               &token,
			Descriptors:         &descriptor,
		})
		if err != nil {
			return err
		}
		if acls != nil {
			for _, acl := range *acls {
				if acl.AcesDictionary == nil {
					continue
				}
				if ace, found := (*acl.AcesDictionary)[descriptor]; found && ace.Allow != nil && ace.Deny != nil &&
					*ace.Allow&allowBits == allowBits && *ace.Deny&denyBits == denyBits {
					return nil
				}
			}
		}
		return fmt.Errorf("the service does not yet serve the permissions set outside Terraform on %s", token)
	})
	if err != nil {
		t.Fatal(err)
	}
}
