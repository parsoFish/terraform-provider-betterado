package security

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
)

// Permission values accepted by betterado_security_permissions.
const (
	securityPermissionAllow  = "allow"
	securityPermissionDeny   = "deny"
	securityPermissionNotSet = "notset"
)

// securityPermissionsSnapshot is one read of the ACE of a principal on a token,
// plus the inheritance flag of the token's ACL. A principal with no ACE reads as
// all-notset (Found false): the service drops an ACE whose bits are both zero.
type securityPermissionsSnapshot struct {
	Found               bool
	Allow               int
	Deny                int
	EffectiveAllow      int
	EffectiveDeny       int
	InheritedAllow      int
	InheritedDeny       int
	InheritPermissions  *bool
	ExtendedInfoPresent bool
}

// securityPermissionsConverge bounds the wait for the service to serve a write.
type securityPermissionsConverge struct {
	timeout     time.Duration
	interval    time.Duration
	stableReads int
}

// defaultSecurityPermissionsConverge: the service is eventually consistent after
// a write, and one matching read is not proof (a later read can be served by a
// node that has not seen the write yet), so several consecutive reads must agree.
var defaultSecurityPermissionsConverge = securityPermissionsConverge{
	timeout:     5 * time.Minute,
	interval:    time.Second,
	stableReads: 3,
}

func securityPermissionsInt(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

// securityPermissionsSnapshotFromACLs extracts the principal's ACE from the ACLs
// the service returned for the token.
func securityPermissionsSnapshotFromACLs(acls *[]security.AccessControlList, token, descriptor string) securityPermissionsSnapshot {
	snap := securityPermissionsSnapshot{}
	if acls == nil || len(*acls) == 0 {
		return snap
	}
	acl := (*acls)[0]
	for _, candidate := range *acls {
		if candidate.Token != nil && strings.EqualFold(*candidate.Token, token) {
			acl = candidate
			break
		}
	}
	snap.InheritPermissions = acl.InheritPermissions
	if acl.AcesDictionary == nil {
		return snap
	}
	for key, ace := range *acl.AcesDictionary {
		if !strings.EqualFold(key, descriptor) {
			continue
		}
		snap.Found = true
		snap.Allow = securityPermissionsInt(ace.Allow)
		snap.Deny = securityPermissionsInt(ace.Deny)
		if ace.ExtendedInfo != nil {
			snap.ExtendedInfoPresent = true
			snap.EffectiveAllow = securityPermissionsInt(ace.ExtendedInfo.EffectiveAllow)
			snap.EffectiveDeny = securityPermissionsInt(ace.ExtendedInfo.EffectiveDeny)
			snap.InheritedAllow = securityPermissionsInt(ace.ExtendedInfo.InheritedAllow)
			snap.InheritedDeny = securityPermissionsInt(ace.ExtendedInfo.InheritedDeny)
		}
		break
	}
	return snap
}

// securityPermissionsBits turns a permission map into allow and deny bit masks.
// Values are case-insensitive; a name the namespace does not define is an error.
func securityPermissionsBits(perms map[string]string, actions map[string]int) (allow, deny int, err error) {
	for _, name := range securityPermissionsSortedKeys(perms) {
		bit, exists := actions[name]
		if !exists {
			return 0, 0, fmt.Errorf("permission '%s' not found in the security namespace", name)
		}
		switch strings.ToLower(perms[name]) {
		case securityPermissionAllow:
			allow |= bit
		case securityPermissionDeny:
			deny |= bit
		case securityPermissionNotSet:
		default:
			return 0, 0, fmt.Errorf("invalid permission value '%s' for permission '%s'. Must be allow, deny, or notset", perms[name], name)
		}
	}
	return allow, deny, nil
}

// securityPermissionsManagedBits is the mask of every declared permission the
// namespace defines. A name the namespace no longer defines is skipped.
func securityPermissionsManagedBits(perms map[string]string, actions map[string]int) int {
	managed := 0
	for name := range perms {
		if bit, exists := actions[name]; exists {
			managed |= bit
		}
	}
	return managed
}

// securityPermissionValue is the permission value of one action bit.
func securityPermissionValue(allow, deny, bit int) string {
	switch {
	case bit == 0:
		return securityPermissionNotSet
	case allow&bit == bit:
		return securityPermissionAllow
	case deny&bit == bit:
		return securityPermissionDeny
	default:
		return securityPermissionNotSet
	}
}

// securityPermissionsDeclared reads back the declared permissions only (reading
// every action would diff forever). A declared value that differs from the read
// value only in case keeps its spelling, so "Allow" in a configuration is stable.
func securityPermissionsDeclared(declared map[string]string, snap securityPermissionsSnapshot, actions map[string]int) (map[string]string, error) {
	out := make(map[string]string, len(declared))
	for name, written := range declared {
		bit, exists := actions[name]
		if !exists {
			return nil, fmt.Errorf("permission '%s' not found in the security namespace", name)
		}
		value := securityPermissionValue(snap.Allow, snap.Deny, bit)
		if strings.EqualFold(written, value) {
			value = written
		}
		out[name] = value
	}
	return out, nil
}

// securityPermissionsFromBits lists every action the masks allow or deny.
func securityPermissionsFromBits(allow, deny int, actions map[string]int) map[string]string {
	out := map[string]string{}
	for name, bit := range actions {
		if value := securityPermissionValue(allow, deny, bit); value != securityPermissionNotSet {
			out[name] = value
		}
	}
	return out
}

// securityPermissionsMatchesWrite reports whether the snapshot shows the write.
// Replace: the ACE equals the written bits. Merge: it holds at least those bits.
func securityPermissionsMatchesWrite(snap securityPermissionsSnapshot, allow, deny int, replace bool) bool {
	if replace {
		return snap.Allow == allow && snap.Deny == deny
	}
	return snap.Allow&allow == allow && snap.Deny&deny == deny
}

// securityPermissionsManagedCleared reports whether none of the managed bits is
// still set on the ACE (an absent ACE has none).
func securityPermissionsManagedCleared(snap securityPermissionsSnapshot, managed int) bool {
	return snap.Allow&managed == 0 && snap.Deny&managed == 0
}

// waitForSecurityPermissions reads until the snapshot settles on stableReads
// consecutive reads, then returns it. A read error, a cancelled context and the
// timeout each stop the wait with an error.
func waitForSecurityPermissions(ctx context.Context, cfg securityPermissionsConverge, what string, read func(context.Context) (securityPermissionsSnapshot, error), settled func(securityPermissionsSnapshot) bool) (securityPermissionsSnapshot, error) {
	deadline := time.Now().Add(cfg.timeout)
	stable := 0
	for {
		snap, err := read(ctx)
		if err != nil {
			return snap, err
		}
		if settled(snap) {
			stable++
			if stable >= cfg.stableReads {
				return snap, nil
			}
		} else {
			stable = 0
		}
		if !time.Now().Before(deadline) {
			return snap, fmt.Errorf("timed out after %s waiting for %s", cfg.timeout, what)
		}
		select {
		case <-ctx.Done():
			return snap, ctx.Err()
		case <-time.After(cfg.interval):
		}
	}
}

// parseSecurityPermissionsImportID splits "<namespace_id>/<token>/<principal>".
// The token itself contains slashes, so the namespace is the part before the
// first slash and the principal the part after the last.
func parseSecurityPermissionsImportID(id string) (namespaceID, token, principal string, err error) {
	first := strings.Index(id, "/")
	last := strings.LastIndex(id, "/")
	if first <= 0 || last <= first+1 || last == len(id)-1 {
		return "", "", "", fmt.Errorf("unexpected ID format (%q), expected: <namespace_id>/<token>/<principal>", id)
	}
	if _, parseErr := uuid.Parse(id[:first]); parseErr != nil {
		return "", "", "", fmt.Errorf("the namespace_id part of %q is not a UUID: %w", id, parseErr)
	}
	return id[:first], id[first+1 : last], id[last+1:], nil
}

func securityPermissionsSortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
