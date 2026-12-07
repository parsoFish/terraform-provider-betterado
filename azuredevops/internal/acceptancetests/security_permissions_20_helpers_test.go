//go:build (all || resource_environment_permissions || resource_agent_pool_permissions || resource_taskgroup_permissions || resource_security_acl || data_security_permission) && !(exclude_resource_environment_permissions && exclude_resource_agent_pool_permissions && exclude_resource_taskgroup_permissions && exclude_resource_security_acl && exclude_data_security_permission)

package acceptancetests

import (
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// Namespace ids of the security namespaces the typed permission tests cover.
const (
	sp20EnvironmentNamespace = "83d4c2e6-e57d-4d6e-892b-b87222b7ad20"
	sp20DistributedTaskNS    = "101eae8c-1709-47f9-b228-0e476c35b3ba"
	sp20MetaTaskNamespace    = "f6a4de49-dbe2-4704-86dc-f8ec1a294436"
)

// sp20AccLegacyDescriptor resolves the subject descriptor held in attribute
// attr of the resource at tfNode to the legacy identity descriptor the ACL
// holds its entry under.
func sp20AccLegacyDescriptor(s *terraform.State, tfNode, attr string) (string, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return "", fmt.Errorf("resource %s not found in state", tfNode)
	}
	subject := res.Primary.Attributes[attr]
	if subject == "" {
		return "", fmt.Errorf("%s has no %s", tfNode, attr)
	}
	clients, err := getDirectClient()
	if err != nil {
		return "", err
	}
	identities, err := clients.IdentityClient.ReadIdentities(clients.Ctx, identity.ReadIdentitiesArgs{SubjectDescriptors: &subject})
	if err != nil {
		return "", fmt.Errorf("reading the identity of %s: %w", subject, err)
	}
	if identities == nil || len(*identities) == 0 || (*identities)[0].Descriptor == nil {
		return "", fmt.Errorf("no identity for %s", subject)
	}
	return *(*identities)[0].Descriptor, nil
}

// sp20AccRememberLegacyDescriptor stores the legacy descriptor of the group at
// groupNode while it exists, for the destroy check that runs after it is gone.
func sp20AccRememberLegacyDescriptor(groupNode string, dst *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		d, err := sp20AccLegacyDescriptor(s, groupNode, "descriptor")
		if err != nil {
			return err
		}
		*dst = d
		return nil
	}
}

// sp20AccQueryACL returns the ACL of token in the namespace (nil when none).
func sp20AccQueryACL(namespace, token string, withExtendedInfo bool) (*security.AccessControlList, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, err
	}
	nsID := uuid.MustParse(namespace)
	acls, err := clients.SecurityClient.QueryAccessControlLists(clients.Ctx, security.QueryAccessControlListsArgs{
		SecurityNamespaceId: &nsID,
		Token:               &token,
		IncludeExtendedInfo: &withExtendedInfo,
	})
	if err != nil {
		return nil, err
	}
	if acls == nil {
		return nil, nil
	}
	for i := range *acls {
		if (*acls)[i].Token != nil && strings.EqualFold(*(*acls)[i].Token, token) {
			return &(*acls)[i], nil
		}
	}
	return nil, nil
}

// sp20AccActionBits returns action name -> bit of the namespace.
func sp20AccActionBits(namespace string) (map[string]int, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, err
	}
	nsID := uuid.MustParse(namespace)
	namespaces, err := clients.SecurityClient.QuerySecurityNamespaces(clients.Ctx, security.QuerySecurityNamespacesArgs{SecurityNamespaceId: &nsID})
	if err != nil || namespaces == nil || len(*namespaces) == 0 || (*namespaces)[0].Actions == nil {
		return nil, fmt.Errorf("reading namespace %s: %v", namespace, err)
	}
	out := map[string]int{}
	for _, a := range *(*namespaces)[0].Actions {
		if a.Name != nil && a.Bit != nil {
			out[*a.Name] = *a.Bit
		}
	}
	return out, nil
}

// sp20AccTokenOfID splits a typed permission resource id `<token>/<principal>`.
func sp20AccTokenOfID(id string) (token, principal string, err error) {
	idx := strings.LastIndex(id, "/")
	if idx <= 0 {
		return "", "", fmt.Errorf("id %q is not <token>/<principal>", id)
	}
	return id[:idx], id[idx+1:], nil
}

// sp20AccCheckServerPermissions reads the ACE of the typed permission resource
// at tfNode from the live API and asserts each wanted action is allow, deny or
// notset there, and records the response as live evidence.
func sp20AccCheckServerPermissions(tfNode, namespace, evidenceLabel string, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		// Reads are served by replicas that do not all see a write at once: look again for a while.
		return testutils.EventuallyGone(func() error {
			return sp20AccServerPermissionsOnce(s, tfNode, namespace, evidenceLabel, want)
		})
	}
}

func sp20AccServerPermissionsOnce(s *terraform.State, tfNode, namespace, evidenceLabel string, want map[string]string) error {
	{
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		token, principal, err := sp20AccTokenOfID(res.Primary.ID)
		if err != nil {
			return err
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		identities, err := clients.IdentityClient.ReadIdentities(clients.Ctx, identity.ReadIdentitiesArgs{SubjectDescriptors: &principal})
		if err != nil || identities == nil || len(*identities) == 0 || (*identities)[0].Descriptor == nil {
			return fmt.Errorf("resolving principal %s: %v", principal, err)
		}
		legacy := *(*identities)[0].Descriptor
		acl, err := sp20AccQueryACL(namespace, token, true)
		if err != nil {
			return err
		}
		if acl == nil || acl.AcesDictionary == nil {
			return fmt.Errorf("the live ACL of token %q has no entries", token)
		}
		ace, ok := (*acl.AcesDictionary)[legacy]
		if !ok {
			return fmt.Errorf("the live ACL of token %q has no entry for %s", token, legacy)
		}
		actions, err := sp20AccActionBits(namespace)
		if err != nil {
			return err
		}
		allow, deny := 0, 0
		if ace.Allow != nil {
			allow = *ace.Allow
		}
		if ace.Deny != nil {
			deny = *ace.Deny
		}
		for action, wanted := range want {
			bit, ok := actions[action]
			if !ok {
				return fmt.Errorf("action %q is not in namespace %s", action, namespace)
			}
			got := "notset"
			switch {
			case allow&bit != 0:
				got = "allow"
			case deny&bit != 0:
				got = "deny"
			}
			if got != wanted {
				return fmt.Errorf("live ACE of %s on token %q: %s is %s, want %s", principal, token, action, got, wanted)
			}
		}
		_ = testutils.CaptureLiveEvidence(evidenceLabel,
			fmt.Sprintf("_apis/accesscontrollists/%s?token=%s&includeExtendedInfo=true", namespace, token), acl)
		return nil
	}
}

// sp20AccCheckACEGone is the destroy check of a typed permission resource: the
// principal (identified by the legacy descriptor remembered while it existed)
// has no allow or deny bit left on the token. The service keeps answering with
// the old entry for a few seconds, hence EventuallyGone.
func sp20AccCheckACEGone(namespace string, tokenOf func(s *terraform.State) (string, bool), legacy *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		token, ok := tokenOf(s)
		if !ok {
			return fmt.Errorf("the permission resource is not in the state handed to the destroy check")
		}
		if *legacy == "" {
			return fmt.Errorf("the legacy descriptor was never captured: the apply checks did not run")
		}
		return testutils.EventuallyGone(func() error {
			acl, err := sp20AccQueryACL(namespace, token, false)
			if err != nil {
				return err
			}
			if acl == nil || acl.AcesDictionary == nil {
				return nil
			}
			ace, ok := (*acl.AcesDictionary)[*legacy]
			if !ok {
				return nil
			}
			if (ace.Allow != nil && *ace.Allow != 0) || (ace.Deny != nil && *ace.Deny != 0) {
				return fmt.Errorf("token %q still has an entry for the destroyed principal: allow=%v deny=%v", token, ace.Allow, ace.Deny)
			}
			return nil
		})
	}
}

// sp20AccTokenFromResource returns a tokenOf for sp20AccCheckACEGone: the token
// part of the id of the resource of that type in the state.
func sp20AccTokenFromResource(resourceType string) func(s *terraform.State) (string, bool) {
	return func(s *terraform.State) (string, bool) {
		for _, res := range s.RootModule().Resources {
			if res.Type != resourceType {
				continue
			}
			token, _, err := sp20AccTokenOfID(res.Primary.ID)
			return token, err == nil
		}
		return "", false
	}
}

// sp20AccHclPermissions renders a permissions map as HCL attribute lines in a
// stable order, for the body of a permissions = { } block.
func sp20AccHclPermissions(perms map[string]string) string {
	names := make([]string, 0, len(perms))
	for name := range perms {
		names = append(names, name)
	}
	sort.Strings(names)
	lines := make([]string, 0, len(names))
	for _, name := range names {
		lines = append(lines, fmt.Sprintf("%s = %q", name, perms[name]))
	}
	return strings.Join(lines, "\n    ")
}
