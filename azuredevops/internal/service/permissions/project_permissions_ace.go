package permissions

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// projectPermissionsTokenPrefix is the ACL token of a project up to its id.
	projectPermissionsTokenPrefix = "$PROJECT:vstfs:///Classification/TeamProject/"

	// projectPermissionsDefaultSyncTimeout bounds the wait for a written ACE to read back.
	projectPermissionsDefaultSyncTimeout = 10 * time.Minute
	// projectPermissionsDefaultPollInterval is the pause between two reads of the ACE while waiting.
	projectPermissionsDefaultPollInterval = 5 * time.Second
)

// projectPermissionsACE is what the project ACL says about one principal. The
// maps name every action of the Project namespace as allow, deny or notset.
type projectPermissionsACE struct {
	// PrincipalFound is false when no active identity exists for the principal.
	PrincipalFound bool
	// ACLExists is false when the project token has no ACL for the principal.
	ACLExists bool
	// ACEFound is false when the ACL holds no entry for the principal; Explicit is then all notset.
	ACEFound bool
	// InheritPermissions is the ACL's inheritance flag; nil when the service did not send it.
	InheritPermissions *bool
	// Explicit are the permissions the principal's own entry sets on the token.
	Explicit map[string]string
	// Effective are the inheritance-resolved permissions; nil without extended information.
	Effective map[string]string
	// Inherited are the permissions inherited from parent tokens; nil without extended information.
	Inherited map[string]string
}

// projectPermissionsReadACE reads the project ACL for one principal (a subject
// descriptor) with the extended information the service keeps on each entry.
func projectPermissionsReadACE(sn *securityhelper.SecurityNamespace, c *client.AggregatedClient, principal string) (*projectPermissionsACE, error) {
	actions, err := sn.GetActionDefinitions()
	if err != nil {
		return nil, fmt.Errorf("loading the Project namespace actions: %w", err)
	}

	ids, err := c.IdentityClient.ReadIdentities(c.Ctx, identity.ReadIdentitiesArgs{
		SubjectDescriptors: converter.String(principal),
	})
	if err != nil {
		return nil, fmt.Errorf("resolving principal %q: %w", principal, err)
	}
	var descriptors []string
	if ids != nil {
		for _, id := range *ids {
			if id.Descriptor == nil || (id.IsActive != nil && !*id.IsActive) {
				continue
			}
			descriptors = append(descriptors, *id.Descriptor)
		}
	}
	if len(descriptors) == 0 {
		return &projectPermissionsACE{}, nil
	}

	acl, err := sn.GetAccessControlList(&descriptors)
	if err != nil {
		return nil, fmt.Errorf("reading the ACL of token %q: %w", sn.GetToken(), err)
	}
	out := &projectPermissionsACE{PrincipalFound: true, Explicit: projectPermissionsBits(actions, 0, 0)}
	if acl == nil {
		return out, nil
	}
	out.ACLExists = true
	out.InheritPermissions = acl.InheritPermissions

	ace := projectPermissionsPickACE(acl, descriptors)
	if ace == nil {
		return out, nil
	}
	out.ACEFound = true
	out.Explicit = projectPermissionsBits(actions, projectPermissionsInt(ace.Allow), projectPermissionsInt(ace.Deny))
	if ext := ace.ExtendedInfo; ext != nil {
		out.Effective = projectPermissionsBits(actions, projectPermissionsInt(ext.EffectiveAllow), projectPermissionsInt(ext.EffectiveDeny))
		out.Inherited = projectPermissionsBits(actions, projectPermissionsInt(ext.InheritedAllow), projectPermissionsInt(ext.InheritedDeny))
	}
	return out, nil
}

// projectPermissionsPickACE finds the entry of the principal. The service can
// file an entry under another descriptor than the one asked for, so an ACL
// holding exactly one entry answers for the one principal that was asked about.
func projectPermissionsPickACE(acl *security.AccessControlList, descriptors []string) *security.AccessControlEntry {
	if acl.AcesDictionary == nil || len(*acl.AcesDictionary) == 0 {
		return nil
	}
	aces := *acl.AcesDictionary
	for _, d := range descriptors {
		if ace, ok := aces[d]; ok {
			return &ace
		}
	}
	if len(aces) == 1 {
		for _, ace := range aces {
			return &ace
		}
	}
	return nil
}

// projectPermissionsBits names every action allow, deny or notset from an allow
// and a deny mask. An allow bit wins over a deny bit, as it does when reading.
func projectPermissionsBits(actions *map[string]security.ActionDefinition, allow, deny int) map[string]string {
	out := make(map[string]string, len(*actions))
	for name, def := range *actions {
		bit := projectPermissionsInt(def.Bit)
		switch {
		case bit != 0 && allow&bit != 0:
			out[name] = string(securityhelper.PermissionTypeValues.Allow)
		case bit != 0 && deny&bit != 0:
			out[name] = string(securityhelper.PermissionTypeValues.Deny)
		default:
			out[name] = string(securityhelper.PermissionTypeValues.NotSet)
		}
	}
	return out
}

func projectPermissionsInt(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

// projectPermissionsOnlySet keeps the entries that are not notset.
func projectPermissionsOnlySet(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		if !strings.EqualFold(v, string(securityhelper.PermissionTypeValues.NotSet)) {
			out[k] = v
		}
	}
	return out
}

// projectPermissionsRestrictTo keeps the keys of in that are also keys of keys; nil stays nil.
func projectPermissionsRestrictTo(in map[string]string, keys map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(keys))
	for k := range keys {
		if v, ok := in[k]; ok {
			out[k] = v
		}
	}
	return out
}

// projectPermissionsKeepCase returns read, except that a value that equals the
// configured one ignoring case keeps the configured spelling, so a config that
// says "Allow" does not diff against what the service reports as "allow".
func projectPermissionsKeepCase(read, configured map[string]string) map[string]string {
	out := make(map[string]string, len(read))
	for k, v := range read {
		if want, ok := configured[k]; ok && strings.EqualFold(want, v) {
			out[k] = want
			continue
		}
		out[k] = v
	}
	return out
}

// projectPermissionsWantedACE is the permission map to write. With replace the
// entry ends up holding exactly the configured permissions: every other action
// of the namespace is written as notset. Without it only the configured ones change.
func projectPermissionsWantedACE(configured map[string]string, actions *map[string]security.ActionDefinition, replace bool) map[securityhelper.ActionName]securityhelper.PermissionType {
	want := make(map[securityhelper.ActionName]securityhelper.PermissionType, len(configured))
	if replace && actions != nil {
		for name := range *actions {
			want[securityhelper.ActionName(name)] = securityhelper.PermissionTypeValues.NotSet
		}
	}
	for k, v := range configured {
		want[securityhelper.ActionName(k)] = securityhelper.PermissionType(strings.ToLower(v))
	}
	return want
}

// projectPermissionsWaitForSync reads the ACE until every wanted permission shows
// up, or the timeout passes. It returns the last ACE read, or an error naming the
// permissions that never converged. The service is eventually consistent after a write.
func projectPermissionsWaitForSync(
	ctx context.Context,
	timeout, interval time.Duration,
	read func() (*projectPermissionsACE, error),
	want map[securityhelper.ActionName]securityhelper.PermissionType,
) (*projectPermissionsACE, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var lastDiff []string
	for {
		current, err := read()
		if err != nil {
			return nil, fmt.Errorf("polling permissions: %w", err)
		}
		lastDiff = projectPermissionsUnsynced(current, want)
		if len(lastDiff) == 0 {
			return current, nil
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("timed out after %s waiting for the permissions to read back as written; still different: %s",
				timeout, strings.Join(lastDiff, ", "))
		case <-time.After(interval):
		}
	}
}

// projectPermissionsUnsynced lists, sorted, the wanted permissions the ACE does not show yet.
func projectPermissionsUnsynced(current *projectPermissionsACE, want map[securityhelper.ActionName]securityhelper.PermissionType) []string {
	var diff []string
	for key, w := range want {
		got := string(securityhelper.PermissionTypeValues.NotSet)
		if current != nil {
			if v, ok := current.Explicit[string(key)]; ok {
				got = v
			} else if current.ACEFound {
				diff = append(diff, fmt.Sprintf("%s (unknown action)", key))
				continue
			}
		}
		if !strings.EqualFold(string(w), got) {
			diff = append(diff, fmt.Sprintf("%s (want %s, have %s)", key, w, got))
		}
	}
	sort.Strings(diff)
	return diff
}

// projectPermissionsID is the id of the resource: "<token>/<principal>".
func projectPermissionsID(projectID, principal string) string {
	return projectPermissionsTokenPrefix + projectID + "/" + principal
}

// projectPermissionsParseID splits "<token>/<principal>" from the right: the token
// holds slashes, a subject descriptor does not.
func projectPermissionsParseID(id string) (projectID, principal string, err error) {
	if !strings.HasPrefix(id, projectPermissionsTokenPrefix) {
		return "", "", fmt.Errorf("import id %q must look like %s<project id>/<principal>", id, projectPermissionsTokenPrefix)
	}
	cut := strings.LastIndex(id, "/")
	token, principal := id[:cut], id[cut+1:]
	projectID = strings.TrimPrefix(token, projectPermissionsTokenPrefix)
	if _, err := uuid.Parse(projectID); err != nil {
		return "", "", fmt.Errorf("import id %q: the project id %q is not a UUID", id, projectID)
	}
	if strings.TrimSpace(principal) == "" {
		return "", "", fmt.Errorf("import id %q has no principal after the token", id)
	}
	return projectID, principal, nil
}
