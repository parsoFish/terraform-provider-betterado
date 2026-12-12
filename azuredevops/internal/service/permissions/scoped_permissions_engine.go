package permissions

// scoped_permissions_engine.go holds the ACE read/write/poll logic shared by
// the typed permission resources that manage one principal's permissions on one
// security token: betterado_environment_permissions and
// betterado_agent_pool_permissions.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// Environments and agent pools are served by the pipelines service, which settles within a minute: 3m at 2s,
// and a match must repeat before it is trusted, because the replicas that answer disagree for a while.
// The service is eventually consistent after an ACE write: the engine polls the
// read until it reflects what was written. Variables so the unit tests can
// shorten them.
var (
	scopedPermissionsPollTimeout  = 3 * time.Minute
	scopedPermissionsPollInterval time.Duration // zero: the retry package's default
	// Reads are served by replicas that do not all see a write at the same time:
	// a read that matches is followed by another before the write is trusted.
	scopedPermissionsConfirmations = 2
)

// scopedPermissionsTarget names one principal's ACE on one token of a namespace.
type scopedPermissionsTarget struct {
	Namespace securityhelper.SecurityNamespaceID
	Token     string
	Principal string // subject descriptor of the user or group
}

func (t scopedPermissionsTarget) namespace(ctx context.Context, c *client.AggregatedClient) (*securityhelper.SecurityNamespace, error) {
	return securityhelper.NewSecurityNamespace(
		ctx,
		c,
		t.Namespace,
		func(_ *client.AggregatedClient) (string, error) { return t.Token, nil },
	)
}

// scopedPermissionsNormalise lower-cases the permission values and rejects a
// value other than allow, deny or notset.
func scopedPermissionsNormalise(perms map[string]string) (map[securityhelper.ActionName]securityhelper.PermissionType, error) {
	out := make(map[securityhelper.ActionName]securityhelper.PermissionType, len(perms))
	for action, value := range perms {
		v := strings.ToLower(value)
		switch securityhelper.PermissionType(v) {
		case securityhelper.PermissionTypeValues.Allow, securityhelper.PermissionTypeValues.Deny, securityhelper.PermissionTypeValues.NotSet:
		default:
			return nil, fmt.Errorf("invalid permission value %q for %q: must be allow, deny or notset", value, action)
		}
		out[securityhelper.ActionName(action)] = securityhelper.PermissionType(v)
	}
	return out, nil
}

// scopedPermissionsApply writes the ACE and waits until the read reflects it. With dropUnmanaged (replace) the
// write starts from an empty entry, so a permission the principal holds and perms does not name is cleared.
func scopedPermissionsApply(ctx context.Context, sn *securityhelper.SecurityNamespace, principal string, perms map[string]string, replace, dropUnmanaged bool, timeout time.Duration) error {
	want, err := scopedPermissionsNormalise(perms)
	if err != nil {
		return err
	}
	err = sn.SetPrincipalPermissions(&[]securityhelper.SetPrincipalPermission{{
		Replace:       replace,
		DropUnmanaged: dropUnmanaged,
		PrincipalPermission: securityhelper.PrincipalPermission{
			SubjectDescriptor: principal,
			Permissions:       want,
		},
	}})
	if err != nil {
		return fmt.Errorf("setting principal permissions: %w", err)
	}
	return scopedPermissionsWait(ctx, sn, principal, want, dropUnmanaged, timeout)
}

// scopedPermissionsWait polls until every wanted action reads back as wanted and, with dropUnmanaged, every
// other action reads as not set.
func scopedPermissionsWait(ctx context.Context, sn *securityhelper.SecurityNamespace, principal string, want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = scopedPermissionsPollTimeout
	}
	err := retry.UntilDiff(ctx, retry.Options{
		What:     fmt.Sprintf("the permissions of %q on %q to read back as written", principal, sn.GetToken()),
		Timeout:  timeout,
		Interval: scopedPermissionsPollInterval,
		Stable:   scopedPermissionsConfirmations,
	}, func(context.Context) (string, error) {
		current, found, err := scopedPermissionsReadAll(sn, principal)
		if err != nil {
			return "", fmt.Errorf("polling permissions: %w", err)
		}
		return scopedPermissionsDiff(want, current, found, dropUnmanaged), nil
	})
	return retry.Describe(err, func(t *retry.TimeoutError) string {
		return fmt.Sprintf("permissions did not read back as written within %s: %s", t.Timeout, t.LastState)
	})
}

// scopedPermissionsDiff describes the wanted actions that do not read back as wanted and, with dropUnmanaged,
// the unwanted ones that are still set.
func scopedPermissionsDiff(want map[securityhelper.ActionName]securityhelper.PermissionType, current map[string]string, found, dropUnmanaged bool) string {
	var diffs []string
	for action, w := range want {
		got := string(securityhelper.PermissionTypeValues.NotSet)
		if found {
			if g, ok := current[string(action)]; ok {
				got = g
			}
		}
		if !strings.EqualFold(string(w), got) {
			diffs = append(diffs, fmt.Sprintf("%s wanted %s got %s", action, w, got))
		}
	}
	if dropUnmanaged && found {
		wanted := make(map[string]string, len(want))
		for action, w := range want {
			wanted[string(action)] = string(w)
		}
		for _, action := range permissionsUnnamedStillSet(wanted, current) {
			diffs = append(diffs, fmt.Sprintf("%s wanted %s got %s", action, securityhelper.PermissionTypeValues.NotSet, current[action]))
		}
	}
	sort.Strings(diffs)
	return strings.Join(diffs, "; ")
}

// scopedPermissionsReadAll returns every action of the namespace as
// allow/deny/notset for the principal. found is false when the token has no ACL.
func scopedPermissionsReadAll(sn *securityhelper.SecurityNamespace, principal string) (map[string]string, bool, error) {
	pp, err := sn.GetPrincipalPermissions(&[]string{principal})
	if err != nil {
		return nil, false, err
	}
	if pp == nil {
		return nil, false, nil
	}
	out := map[string]string{}
	for _, p := range *pp {
		if !strings.EqualFold(p.SubjectDescriptor, principal) {
			continue
		}
		for action, perm := range p.Permissions {
			out[string(action)] = string(perm)
		}
	}
	return out, true, nil
}

// scopedPermissionsRead reads the principal's permissions on the token. Only
// the declared actions are returned; with none declared (an import) every
// allowed or denied action is. found is false when the token has no ACL (the
// scope was deleted), which the caller treats as gone.
func scopedPermissionsRead(sn *securityhelper.SecurityNamespace, principal string, declared map[string]string) (map[string]string, bool, error) {
	all, found, err := scopedPermissionsReadAll(sn, principal)
	if err != nil {
		return nil, false, fmt.Errorf("getting principal permissions: %w", err)
	}
	if !found {
		return nil, false, nil
	}
	out := map[string]string{}
	if len(declared) == 0 {
		for action, perm := range all {
			if perm != string(securityhelper.PermissionTypeValues.NotSet) {
				out[action] = perm
			}
		}
		return out, true, nil
	}
	for action := range declared {
		if perm, ok := all[action]; ok {
			out[action] = perm
		} else {
			out[action] = string(securityhelper.PermissionTypeValues.NotSet)
		}
	}
	return out, true, nil
}

// scopedPermissionsClear sets the declared actions back to notset and waits
// until they read back that way.
func scopedPermissionsClear(ctx context.Context, sn *securityhelper.SecurityNamespace, principal string, declared map[string]string) error {
	if _, found, err := scopedPermissionsRead(sn, principal, declared); err != nil {
		return err
	} else if !found {
		// The scope (and its ACL) is already gone: nothing to clear.
		return nil
	}
	notset := make(map[string]string, len(declared))
	for action := range declared {
		notset[action] = string(securityhelper.PermissionTypeValues.NotSet)
	}
	return scopedPermissionsApply(ctx, sn, principal, notset, true, false, 0)
}
