package permissions

// resource_tagging_permissions_state.go holds what betterado_tagging_permissions and
// its data source share: reading one principal's entry on a tagging ACL token
// (explicit, effective and inherited permissions plus the token's inheritance flag),
// building the Terraform values from it, and parsing the composite import id.

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// The three values a permission can take, as the service and the schema spell them.
const (
	taggingPermissionAllow  = "allow"
	taggingPermissionDeny   = "deny"
	taggingPermissionNotSet = "notset"
)

// taggingACEInfo is one principal's entry on the tagging ACL of a token.
type taggingACEInfo struct {
	// InheritPermissions is a property of the token, not of the principal.
	InheritPermissions bool
	// Explicit holds every action of the namespace: allow, deny or notset.
	Explicit map[string]string
	// Effective and Inherited are nil when the service sent no extended information.
	Effective map[string]string
	Inherited map[string]string
}

// taggingResolveIdentity resolves a subject descriptor to the active identity that
// owns it. It returns nil when the service knows no active identity for it.
func taggingResolveIdentity(ctx context.Context, c *client.AggregatedClient, subject string) (*identity.Identity, error) {
	ids, err := c.IdentityClient.ReadIdentities(ctx, identity.ReadIdentitiesArgs{
		SubjectDescriptors: &subject,
	})
	if err != nil {
		return nil, fmt.Errorf("resolving principal %q: %w", subject, err)
	}
	if ids == nil {
		return nil, nil
	}
	for i := range *ids {
		candidate := (*ids)[i]
		if candidate.Descriptor == nil {
			continue
		}
		if candidate.IsActive != nil && !*candidate.IsActive {
			continue
		}
		return &candidate, nil
	}
	return nil, nil
}

// taggingPermissionsFromBits maps every action to allow, deny or notset for a pair of
// allow and deny bit masks. A deny bit wins over an allow bit, as it does in the
// service's own evaluation.
func taggingPermissionsFromBits(actions map[string]security.ActionDefinition, allow, deny int) map[string]string {
	out := make(map[string]string, len(actions))
	for name, def := range actions {
		bit := 0
		if def.Bit != nil {
			bit = *def.Bit
		}
		switch {
		case bit != 0 && deny&bit != 0:
			out[name] = taggingPermissionDeny
		case bit != 0 && allow&bit != 0:
			out[name] = taggingPermissionAllow
		default:
			out[name] = taggingPermissionNotSet
		}
	}
	return out
}

func taggingIntValue(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

// taggingReadACE reads the entry the principal holds on the namespace token. found is
// false when the token has no ACL or the principal is unknown to the service; an
// unknown principal is not an error, the caller decides what it means.
func taggingReadACE(ctx context.Context, c *client.AggregatedClient, sn *securityhelper.SecurityNamespace, principal string) (info *taggingACEInfo, found bool, err error) {
	actions, err := sn.GetActionDefinitions()
	if err != nil {
		return nil, false, err
	}
	id, err := taggingResolveIdentity(ctx, c, principal)
	if err != nil {
		return nil, false, err
	}
	if id == nil {
		return nil, false, nil
	}
	acl, err := sn.GetAccessControlList(&[]string{*id.Descriptor})
	if err != nil {
		return nil, false, fmt.Errorf("reading the ACL of token %q: %w", sn.GetToken(), err)
	}
	if acl == nil {
		return nil, false, nil
	}

	info = &taggingACEInfo{InheritPermissions: acl.InheritPermissions != nil && *acl.InheritPermissions}
	var ace *security.AccessControlEntry
	if acl.AcesDictionary != nil {
		entries := *acl.AcesDictionary
		if e, ok := entries[*id.Descriptor]; ok {
			ace = &e
		} else if len(entries) == 1 {
			// The service may key the entry by an equivalent descriptor.
			for _, e := range entries {
				e := e
				ace = &e
			}
		}
	}
	if ace == nil {
		info.Explicit = taggingPermissionsFromBits(*actions, 0, 0)
		return info, true, nil
	}
	info.Explicit = taggingPermissionsFromBits(*actions, taggingIntValue(ace.Allow), taggingIntValue(ace.Deny))
	if ext := ace.ExtendedInfo; ext != nil {
		info.Effective = taggingPermissionsFromBits(*actions, taggingIntValue(ext.EffectiveAllow), taggingIntValue(ext.EffectiveDeny))
		info.Inherited = taggingPermissionsFromBits(*actions, taggingIntValue(ext.InheritedAllow), taggingIntValue(ext.InheritedDeny))
	}
	return info, true, nil
}

// taggingStringMap converts a Go map to a types.Map; a nil map is a null value.
func taggingStringMap(ctx context.Context, m map[string]string) (types.Map, diag.Diagnostics) {
	if m == nil {
		return types.MapNull(types.StringType), nil
	}
	return types.MapValueFrom(ctx, types.StringType, m)
}

// taggingDeclaredCase returns the value as the configuration wrote it when it only
// differs from the service's lower-case spelling in letter case, so a value written
// as "Allow" reads back as "Allow" and does not diff against "allow" forever.
func taggingDeclaredCase(declared map[string]string, live map[string]string) map[string]string {
	out := make(map[string]string, len(declared))
	for action, want := range declared {
		got, ok := live[action]
		if !ok {
			continue
		}
		if strings.EqualFold(want, got) {
			out[action] = want
		} else {
			out[action] = got
		}
	}
	return out
}

// taggingSetBits returns every action the ACE sets explicitly (allow or deny), as the
// import of an existing entry adopts them.
func taggingSetBits(explicit map[string]string) map[string]string {
	out := map[string]string{}
	for action, v := range explicit {
		if v == taggingPermissionAllow || v == taggingPermissionDeny {
			out[action] = v
		}
	}
	return out
}

// taggingTokenForProject is the ACL token of the tagging namespace: the project's
// root token, or the empty token for the organisation root.
func taggingTokenForProject(projectID string) string {
	if projectID == "" {
		return ""
	}
	return "/" + projectID
}

// taggingParseImportID splits "<token>/<principal>" at the last slash, because the
// token itself contains slashes. It returns the project id, empty for the root token.
func taggingParseImportID(id string) (projectID, principal string, err error) {
	idx := strings.LastIndex(id, "/")
	if idx < 0 {
		return "", "", fmt.Errorf("invalid import id %q: expected <token>/<principal descriptor>, for example /<project id>/<principal descriptor>", id)
	}
	token, principal := id[:idx], id[idx+1:]
	if strings.TrimSpace(principal) == "" {
		return "", "", fmt.Errorf("invalid import id %q: the principal descriptor after the last slash is empty", id)
	}
	if token == "" {
		return "", principal, nil
	}
	projectID = strings.TrimPrefix(token, "/")
	if projectID == token || strings.Contains(projectID, "/") || !taggingUUIDPattern.MatchString(projectID) {
		return "", "", fmt.Errorf("invalid import id %q: the token %q must be empty or /<project id>", id, token)
	}
	return projectID, principal, nil
}

// taggingSortedKeys returns the keys of m in order, for stable error messages.
func taggingSortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
