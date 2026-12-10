//go:build (all || resource_security_permissions) && !exclude_resource_security_permissions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const securityPermissionsFrameworkNode = "betterado_security_permissions.fw_permissions"

// TestAccSecurityPermissionsFramework exercises betterado_security_permissions
// on the Project namespace of the shared fixture project, for a group the test
// creates (so no other test's ACE is touched):
//
//  1. apply and read back every attribute, including the computed ones
//  2. idempotency (a re-plan is empty)
//  3. update: one permission flips, one is dropped (replace semantics)
//  4. import by <namespace_id>/<token>/<principal>
//  5. destroy: none of the principal's permissions remain on the token
func TestAccSecurityPermissionsFramework(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	var identityDescriptor string

	initial := `{
    GENERIC_READ  = "allow"
    GENERIC_WRITE = "deny"
    DELETE        = "deny"
  }`
	updated := `{
    GENERIC_READ  = "allow"
    GENERIC_WRITE = "allow"
  }`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSecurityPermissionsFrameworkDestroyed(&identityDescriptor),
		Steps: []resource.TestStep{
			{
				Config: hclSecurityPermissionsFramework(groupName, initial),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(securityPermissionsFrameworkNode, "namespace_id"),
					resource.TestCheckResourceAttrSet(securityPermissionsFrameworkNode, "token"),
					resource.TestCheckResourceAttrSet(securityPermissionsFrameworkNode, "principal"),
					resource.TestCheckResourceAttr(securityPermissionsFrameworkNode, "replace", "true"),
					resource.TestCheckResourceAttr(securityPermissionsFrameworkNode, "permissions.%", "3"),
					resource.TestCheckResourceAttr(securityPermissionsFrameworkNode, "permissions.GENERIC_READ", "allow"),
					resource.TestCheckResourceAttr(securityPermissionsFrameworkNode, "permissions.GENERIC_WRITE", "deny"),
					resource.TestCheckResourceAttr(securityPermissionsFrameworkNode, "permissions.DELETE", "deny"),
					resource.TestCheckResourceAttr(securityPermissionsFrameworkNode, "effective_permissions.GENERIC_READ", "allow"),
					resource.TestCheckResourceAttr(securityPermissionsFrameworkNode, "effective_permissions.GENERIC_WRITE", "deny"),
					resource.TestCheckResourceAttr(securityPermissionsFrameworkNode, "effective_permissions.DELETE", "deny"),
					resource.TestCheckResourceAttrSet(securityPermissionsFrameworkNode, "inherited_permissions.%"),
					checkSecurityPermissionsFrameworkMatchesAPI(securityPermissionsFrameworkNode, &identityDescriptor),
				),
			},
			{
				// idempotency: a re-plan after apply must produce no diff
				Config:             hclSecurityPermissionsFramework(groupName, initial),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclSecurityPermissionsFramework(groupName, updated),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(securityPermissionsFrameworkNode, "permissions.%", "2"),
					resource.TestCheckResourceAttr(securityPermissionsFrameworkNode, "permissions.GENERIC_READ", "allow"),
					resource.TestCheckResourceAttr(securityPermissionsFrameworkNode, "permissions.GENERIC_WRITE", "allow"),
					resource.TestCheckResourceAttr(securityPermissionsFrameworkNode, "effective_permissions.GENERIC_WRITE", "allow"),
					resource.TestCheckNoResourceAttr(securityPermissionsFrameworkNode, "effective_permissions.DELETE"),
					checkSecurityPermissionsFrameworkMatchesAPI(securityPermissionsFrameworkNode, &identityDescriptor),
				),
			},
			{
				Config:            hclSecurityPermissionsFramework(groupName, updated),
				ResourceName:      securityPermissionsFrameworkNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources[securityPermissionsFrameworkNode]
					if !ok {
						return "", fmt.Errorf("resource %s not in state", securityPermissionsFrameworkNode)
					}
					return rs.Primary.Attributes["id"], nil
				},
			},
		},
	})
}

// TestAccSecurityPermissionsFramework_CaseInsensitiveValues: a value spelled
// "Allow" or "DENY" is accepted, written, and does not diff on the next plan.
func TestAccSecurityPermissionsFramework_CaseInsensitiveValues(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	var identityDescriptor string
	mixed := `{
    GENERIC_READ  = "Allow"
    GENERIC_WRITE = "DENY"
    DELETE        = "NotSet"
  }`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSecurityPermissionsFrameworkDestroyed(&identityDescriptor),
		Steps: []resource.TestStep{
			{
				Config: hclSecurityPermissionsFramework(groupName, mixed),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(securityPermissionsFrameworkNode, "permissions.GENERIC_READ", "Allow"),
					resource.TestCheckResourceAttr(securityPermissionsFrameworkNode, "permissions.GENERIC_WRITE", "DENY"),
					resource.TestCheckResourceAttr(securityPermissionsFrameworkNode, "permissions.DELETE", "NotSet"),
					checkSecurityPermissionsFrameworkBits(securityPermissionsFrameworkNode, &identityDescriptor, map[string]string{
						"GENERIC_READ": "allow", "GENERIC_WRITE": "deny", "DELETE": "notset",
					}),
				),
			},
			{
				Config:             hclSecurityPermissionsFramework(groupName, mixed),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccSecurityPermissionsFramework_AllNotset: a configuration whose permissions
// are all notset leaves no ACE; the resource must stay in state (not be recreated
// on every plan) and be destroyable.
func TestAccSecurityPermissionsFramework_AllNotset(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	var identityDescriptor string
	allNotset := `{
    GENERIC_READ  = "notset"
    GENERIC_WRITE = "notset"
  }`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSecurityPermissionsFrameworkDestroyed(&identityDescriptor),
		Steps: []resource.TestStep{
			{
				Config: hclSecurityPermissionsFramework(groupName, allNotset),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(securityPermissionsFrameworkNode, "permissions.GENERIC_READ", "notset"),
					resource.TestCheckResourceAttr(securityPermissionsFrameworkNode, "permissions.GENERIC_WRITE", "notset"),
					checkSecurityPermissionsFrameworkBits(securityPermissionsFrameworkNode, &identityDescriptor, map[string]string{
						"GENERIC_READ": "notset", "GENERIC_WRITE": "notset",
					}),
				),
			},
			{
				Config:             hclSecurityPermissionsFramework(groupName, allNotset),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// hclSecurityPermissionsFramework builds HCL for the shared fixture project's
// Project namespace and a group of the test's own; permissions is the
// permissions map as HCL.
func hclSecurityPermissionsFramework(groupName, permissions string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_security_namespace" "project_ns" {
  name = "Project"
}

data "betterado_security_namespace_token" "project_token" {
  namespace_name = "Project"
  identifiers = {
    project_id = data.betterado_project.project.id
  }
}

resource "betterado_group" "principal" {
  scope        = data.betterado_project.project.id
  display_name = %[2]q
}

resource "betterado_security_permissions" "fw_permissions" {
  namespace_id = data.betterado_security_namespace.project_ns.id
  token        = data.betterado_security_namespace_token.project_token.token
  principal    = betterado_group.principal.descriptor

  permissions = %[3]s
}
`, SharedFixtureProjectName, groupName, permissions)
}

// securityPermissionsFrameworkACL reads the ACL of the resource's token with the
// legacy descriptor of its principal, resolving (and remembering) that descriptor
// while the principal still exists.
func securityPermissionsFrameworkACL(s *terraform.State, node string, identityDescriptor *string) (*client.AggregatedClient, *security.AccessControlList, string, error) {
	rs, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, nil, "", fmt.Errorf("resource %s not in state", node)
	}
	clients, err := getDirectClient()
	if err != nil {
		return nil, nil, "", err
	}
	if *identityDescriptor == "" {
		subject := rs.Primary.Attributes["principal"]
		identities, err := clients.IdentityClient.ReadIdentities(context.Background(), identity.ReadIdentitiesArgs{SubjectDescriptors: &subject})
		if err != nil {
			return nil, nil, "", fmt.Errorf("resolving principal %s: %w", subject, err)
		}
		if identities == nil || len(*identities) == 0 || (*identities)[0].Descriptor == nil {
			return nil, nil, "", fmt.Errorf("principal %s resolves to no identity", subject)
		}
		*identityDescriptor = *(*identities)[0].Descriptor
	}
	namespaceID, err := uuid.Parse(rs.Primary.Attributes["namespace_id"])
	if err != nil {
		return nil, nil, "", err
	}
	token := rs.Primary.Attributes["token"]
	withExtended := true
	acls, err := clients.SecurityClient.QueryAccessControlLists(context.Background(), security.QueryAccessControlListsArgs{
		SecurityNamespaceId: &namespaceID,
		Token:               &token,
		Descriptors:         identityDescriptor,
		IncludeExtendedInfo: &withExtended,
	})
	if err != nil {
		return nil, nil, "", err
	}
	if acls == nil || len(*acls) == 0 {
		return clients, nil, token, nil
	}
	return clients, &(*acls)[0], token, nil
}

// checkSecurityPermissionsFrameworkMatchesAPI asserts the computed attributes
// against the REST read and captures the response as live evidence.
func checkSecurityPermissionsFrameworkMatchesAPI(node string, identityDescriptor *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		_, acl, token, err := securityPermissionsFrameworkACL(s, node, identityDescriptor)
		if err != nil {
			return err
		}
		if acl == nil {
			return fmt.Errorf("the service returned no ACL for token %s", token)
		}
		rs := s.RootModule().Resources[node]
		if acl.InheritPermissions == nil {
			return fmt.Errorf("the service returned no inheritPermissions for token %s", token)
		}
		if got, want := rs.Primary.Attributes["inherit_permissions"], strconv.FormatBool(*acl.InheritPermissions); got != want {
			return fmt.Errorf("inherit_permissions is %s, the service says %s", got, want)
		}
		url := fmt.Sprintf("%s/_apis/accesscontrollists/%s?token=%s&includeExtendedInfo=true&api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), rs.Primary.Attributes["namespace_id"], token)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-security-permissions", url, acl)
		return nil
	}
}

// checkSecurityPermissionsFrameworkBits asserts the ACE bits the service holds
// for the principal against the expected permission values.
func checkSecurityPermissionsFrameworkBits(node string, identityDescriptor *string, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, acl, token, err := securityPermissionsFrameworkACL(s, node, identityDescriptor)
		if err != nil {
			return err
		}
		rs := s.RootModule().Resources[node]
		namespaceID, err := uuid.Parse(rs.Primary.Attributes["namespace_id"])
		if err != nil {
			return err
		}
		namespaces, err := clients.SecurityClient.QuerySecurityNamespaces(context.Background(), security.QuerySecurityNamespacesArgs{SecurityNamespaceId: &namespaceID})
		if err != nil || namespaces == nil || len(*namespaces) == 0 || (*namespaces)[0].Actions == nil {
			return fmt.Errorf("reading the actions of namespace %s: %v", namespaceID, err)
		}
		bits := map[string]int{}
		for _, action := range *(*namespaces)[0].Actions {
			if action.Name != nil && action.Bit != nil {
				bits[*action.Name] = *action.Bit
			}
		}
		allow, deny := 0, 0
		if acl != nil && acl.AcesDictionary != nil {
			if ace, found := (*acl.AcesDictionary)[*identityDescriptor]; found {
				if ace.Allow != nil {
					allow = *ace.Allow
				}
				if ace.Deny != nil {
					deny = *ace.Deny
				}
			}
		}
		for name, value := range want {
			bit, known := bits[name]
			if !known {
				return fmt.Errorf("namespace %s has no action %s", namespaceID, name)
			}
			got := "notset"
			switch {
			case allow&bit == bit:
				got = "allow"
			case deny&bit == bit:
				got = "deny"
			}
			if got != value {
				return fmt.Errorf("the service holds %s=%s on token %s, want %s", name, got, token, value)
			}
		}
		return nil
	}
}

// checkSecurityPermissionsFrameworkDestroyed asserts the principal holds no
// permission on the token any more. The service keeps an empty entry for a
// principal once one was written (RemoveAccessControlEntries only zeroes it), so
// "gone" is an absent entry or one with no allow and no deny bits. The descriptor was captured
// while the principal still existed; the state handed to CheckDestroy is the one
// from before the destroy. The service can serve the entry for a few seconds
// after the delete, so the lookup is retried.
func checkSecurityPermissionsFrameworkDestroyed(identityDescriptor *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[securityPermissionsFrameworkNode]
		if !ok {
			return fmt.Errorf("%s is not in the pre-destroy state", securityPermissionsFrameworkNode)
		}
		if *identityDescriptor == "" {
			return fmt.Errorf("the principal's descriptor was never captured: no step read the ACE back")
		}
		namespaceID, err := uuid.Parse(rs.Primary.Attributes["namespace_id"])
		if err != nil {
			return err
		}
		token := rs.Primary.Attributes["token"]
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		return testutils.EventuallyGone(func() error {
			acls, err := clients.SecurityClient.QueryAccessControlLists(context.Background(), security.QueryAccessControlListsArgs{
				SecurityNamespaceId: &namespaceID,
				Token:               &token,
				Descriptors:         identityDescriptor,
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
				ace, found := (*acl.AcesDictionary)[*identityDescriptor]
				if found && ((ace.Allow != nil && *ace.Allow != 0) || (ace.Deny != nil && *ace.Deny != 0)) {
					return fmt.Errorf("principal %s still holds permissions on token %s", *identityDescriptor, token)
				}
			}
			return nil
		})
	}
}
