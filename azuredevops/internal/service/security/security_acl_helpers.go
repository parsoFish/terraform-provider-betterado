package security

// security_acl_helpers.go holds the ACE/ACL helpers shared by
// data.betterado_security_permission and betterado_security_acl.

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const (
	securityACLAllow  = "allow"
	securityACLDeny   = "deny"
	securityACLNotSet = "notset"
)

// securityACLActionMap returns action name -> bit for a security namespace.
func securityACLActionMap(ctx context.Context, c *client.AggregatedClient, namespaceID uuid.UUID) (map[string]int, error) {
	namespaces, err := c.SecurityClient.QuerySecurityNamespaces(ctx, security.QuerySecurityNamespacesArgs{
		SecurityNamespaceId: &namespaceID,
	})
	if err != nil {
		return nil, fmt.Errorf("querying security namespace %s: %w", namespaceID, err)
	}
	if namespaces == nil || len(*namespaces) == 0 {
		return nil, fmt.Errorf("security namespace %s not found", namespaceID)
	}
	actions := map[string]int{}
	if acts := (*namespaces)[0].Actions; acts != nil {
		for _, a := range *acts {
			if a.Name != nil && a.Bit != nil {
				actions[*a.Name] = *a.Bit
			}
		}
	}
	return actions, nil
}

func securityACLInt(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

// securityACLDescribe maps allow/deny bits to allow, deny or notset for every
// action of the namespace.
func securityACLDescribe(actions map[string]int, allow, deny int) map[string]string {
	out := make(map[string]string, len(actions))
	for name, bit := range actions {
		switch {
		case allow&bit != 0:
			out[name] = securityACLAllow
		case deny&bit != 0:
			out[name] = securityACLDeny
		default:
			out[name] = securityACLNotSet
		}
	}
	return out
}

// securityACLExplicit maps allow/deny bits to the actions that are set (allow or deny only).
func securityACLExplicit(actions map[string]int, allow, deny int) map[string]string {
	out := map[string]string{}
	for name, state := range securityACLDescribe(actions, allow, deny) {
		if state != securityACLNotSet {
			out[name] = state
		}
	}
	return out
}

// securityACLBits turns a name -> allow/deny map into allow and deny bits.
func securityACLBits(actions map[string]int, perms map[string]string) (allow, deny int, err error) {
	names := make([]string, 0, len(perms))
	for name := range perms {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		bit, ok := actions[name]
		if !ok {
			return 0, 0, fmt.Errorf("permission %q does not exist in the namespace; valid permissions are %s", name, strings.Join(securityACLSortedKeys(actions), ", "))
		}
		switch strings.ToLower(perms[name]) {
		case securityACLAllow:
			allow |= bit
		case securityACLDeny:
			deny |= bit
		default:
			return 0, 0, fmt.Errorf("invalid value %q for permission %q: must be allow or deny", perms[name], name)
		}
	}
	return allow, deny, nil
}

func securityACLSortedKeys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// securityACLSubjectsByDescriptor resolves identity descriptors to subject
// descriptors in one call; a descriptor the service cannot resolve is an error.
func securityACLSubjectsByDescriptor(ctx context.Context, c *client.AggregatedClient, descriptors []string) (map[string]string, error) {
	out := map[string]string{}
	if len(descriptors) == 0 {
		return out, nil
	}
	joined := strings.Join(descriptors, ",")
	identities, err := c.IdentityClient.ReadIdentities(ctx, identity.ReadIdentitiesArgs{Descriptors: &joined})
	if err != nil {
		return nil, fmt.Errorf("reading identities of the ACL's entries: %w", err)
	}
	if identities != nil {
		for _, id := range *identities {
			if id.Descriptor != nil && id.SubjectDescriptor != nil {
				out[*id.Descriptor] = *id.SubjectDescriptor
			}
		}
	}
	for _, d := range descriptors {
		if _, ok := out[d]; !ok {
			return nil, fmt.Errorf("no subject descriptor found for the ACL entry identity %q", d)
		}
	}
	return out, nil
}
