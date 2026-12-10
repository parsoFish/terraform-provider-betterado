package permissions

// acl_permissions_ace.go is the write path and the read-back of an aclPermissionsSpec resource:
// write the principal's entry, wait until the service reports it, and turn what it reported into
// the permissions and computed attributes of the state.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// aclAttrSetter is satisfied by tfsdk.State.
type aclAttrSetter interface {
	SetAttribute(ctx context.Context, p path.Path, val interface{}) diag.Diagnostics
}

// aclPermissionsApply writes the planned permissions on the token of the scope, waits until the
// service reports them, and returns the token and what the service reported.
func (r *aclPermissionsResource) applyPermissions(ctx context.Context, v aclValues, timeout time.Duration) (string, *securityhelper.PrincipalACEDetails, error) {
	sn, err := r.writeNamespace(ctx, v.Scope, timeout)
	if err != nil {
		return "", nil, err
	}
	configPerms := map[string]string{}
	if diags := v.Permissions.ElementsAs(ctx, &configPerms, false); diags.HasError() {
		return "", nil, fmt.Errorf("reading permissions from plan: %v", diags)
	}
	replace := v.Replace
	permMap := make(map[securityhelper.ActionName]securityhelper.PermissionType, len(configPerms))
	for k, val := range configPerms {
		permMap[securityhelper.ActionName(k)] = securityhelper.PermissionType(strings.ToLower(val))
	}
	setPerm := []securityhelper.SetPrincipalPermission{{
		Replace:       replace,
		DropUnmanaged: replace,
		PrincipalPermission: securityhelper.PrincipalPermission{
			SubjectDescriptor: v.Principal,
			Permissions:       permMap,
		},
	}}
	if err := sn.SetPrincipalPermissions(&setPerm); err != nil {
		return "", nil, fmt.Errorf("setting principal permissions: %w", err)
	}
	details, err := aclPermissionsWait(ctx, sn, v.Principal, permMap, replace, timeout, aclPermissionsPollInterval)
	if err != nil {
		return "", nil, err
	}
	// The entry shows, but the replica that answered may not have resolved the effective and inherited
	// permissions yet: the state is built from a read two replicas agree on, as the data source's is.
	settled, err := aclPermissionsSettledDetails(ctx, sn, v.Principal)
	if err != nil {
		return "", nil, fmt.Errorf("reading back the permissions of %q on %q: %w", v.Principal, sn.GetToken(), err)
	}
	if settled == nil || aclPermissionsUnsynced(settled, permMap, replace) != nil {
		// A settle that ended on a read older than the write is not used: the converged read is.
		settled = details
	}
	return sn.GetToken(), settled, nil
}

// writeNamespace opens the namespace for a write: through WriteNamespace when the spec has one.
func (r *aclPermissionsResource) writeNamespace(ctx context.Context, scope map[string]string, timeout time.Duration) (*securityhelper.SecurityNamespace, error) {
	if r.spec.WriteNamespace != nil {
		sn, err := r.spec.WriteNamespace(ctx, r.client, scope, timeout)
		if err != nil {
			return nil, r.spec.resolveFailure(err)
		}
		return sn.WithContext(ctx), nil
	}
	sn, err := r.spec.open(ctx, r.client, scope)
	if err != nil {
		if r.spec.ResolveError != "" {
			return nil, r.spec.resolveFailure(err)
		}
		return nil, fmt.Errorf("creating security namespace: %w", err)
	}
	return sn, nil
}

// resolveFailure prefixes an error of looking the token up with the spec's ResolveError, when it has one.
func (s aclPermissionsSpec) resolveFailure(err error) error {
	if s.ResolveError == "" {
		return err
	}
	return fmt.Errorf("%s: %w", s.ResolveError, err)
}

// namespaceDiagnostic is the text of a diagnostic for an error of opening the namespace.
func (s aclPermissionsSpec) namespaceDiagnostic(err error) string {
	if s.ResolveError == "" {
		return err.Error()
	}
	return fmt.Sprintf("%s: %s", s.ResolveError, err)
}

// aclPermissionsWait polls until the ACE of the principal shows every wanted permission, because a
// read straight after a write can still return the old ACE. It fails with the permissions that never
// showed when the timeout passes.
func aclPermissionsWait(ctx context.Context, sn *securityhelper.SecurityNamespace, principal string,
	want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool, timeout, interval time.Duration,
) (*securityhelper.PrincipalACEDetails, error) {
	var missing []string
	details, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("the service to report the permissions of %q on %q", principal, sn.GetToken()),
		Timeout:  timeout,
		Interval: interval,
	}, func(context.Context) (*securityhelper.PrincipalACEDetails, bool, error) {
		details, err := sn.GetPrincipalACEDetails(principal)
		if err != nil {
			return nil, false, fmt.Errorf("polling permissions: %w", err)
		}
		missing = aclPermissionsUnsynced(details, want, dropUnmanaged)
		// Writing nothing but "notset" can leave no ACL behind, and that is converged too.
		return details, len(missing) == 0 && (details.ACLExists || aclPermissionsAllNotSetTypes(want)), nil
	})
	if err != nil {
		if retry.IsTimeout(err) && !retry.ContextEnded(err) {
			return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
				return fmt.Sprintf("timed out after %s waiting for the service to report the permissions of %q on %q (not yet reflected: %s); raise the timeouts block if the service is slow",
					t.Timeout, principal, sn.GetToken(), strings.Join(missing, ", "))
			})
		}
		return nil, err
	}
	return details, nil
}

// aclPermissionsUnsynced names the permissions the ACE does not show as wanted yet. With dropUnmanaged
// every permission that is not wanted must also show as not set.
func aclPermissionsUnsynced(details *securityhelper.PrincipalACEDetails, want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool) []string {
	var missing []string
	for key, w := range want {
		got, ok := details.Explicit[key]
		if !ok || !strings.EqualFold(string(w), string(got)) {
			missing = append(missing, string(key))
		}
	}
	if dropUnmanaged {
		for key, got := range details.Explicit {
			if _, named := want[key]; !named && got != securityhelper.PermissionTypeValues.NotSet {
				missing = append(missing, string(key))
			}
		}
	}
	sort.Strings(missing)
	return missing
}

func aclPermissionsAllNotSetTypes(perms map[securityhelper.ActionName]securityhelper.PermissionType) bool {
	for _, p := range perms {
		if !strings.EqualFold(string(p), string(securityhelper.PermissionTypeValues.NotSet)) {
			return false
		}
	}
	return true
}

// aclPermissionsAllNotSet reports whether every configured permission is "notset", the one
// configuration an absent ACL satisfies.
func aclPermissionsAllNotSet(perms map[string]string) bool {
	for _, p := range perms {
		if !strings.EqualFold(p, string(securityhelper.PermissionTypeValues.NotSet)) {
			return false
		}
	}
	return true
}

// aclPermissionsManaged is what state holds for the named keys: what the service reports for each,
// except that a value which only differs in letter case from the one already held is kept, so
// "Allow" in configuration does not diff against "allow".
func aclPermissionsManaged(details *securityhelper.PrincipalACEDetails, keys map[string]string) map[string]string {
	managed := make(map[string]string, len(keys))
	for key, prior := range keys {
		got, ok := details.Explicit[securityhelper.ActionName(key)]
		if !ok {
			continue
		}
		if strings.EqualFold(prior, string(got)) {
			managed[key] = prior
			continue
		}
		managed[key] = string(got)
	}
	return managed
}

// aclPermissionsSetManaged sets the permissions in state to what the service reports for the named
// keys, then the computed attributes.
func aclPermissionsSetManaged(ctx context.Context, state aclAttrSetter, details *securityhelper.PrincipalACEDetails, keys map[string]string) diag.Diagnostics {
	permMap, diags := types.MapValueFrom(ctx, types.StringType, aclPermissionsManaged(details, keys))
	if diags.HasError() {
		return diags
	}
	diags.Append(state.SetAttribute(ctx, path.Root("permissions"), permMap)...)
	diags.Append(aclPermissionsSetComputed(ctx, state, details)...)
	return diags
}

// aclPermissionsSetComputed fills the computed attributes from the ACL details.
func aclPermissionsSetComputed(ctx context.Context, state aclAttrSetter, details *securityhelper.PrincipalACEDetails) diag.Diagnostics {
	var diags diag.Diagnostics
	inherit := types.BoolNull()
	if details.InheritPermissions != nil {
		inherit = types.BoolValue(*details.InheritPermissions)
	}
	diags.Append(state.SetAttribute(ctx, path.Root("inherit_permissions"), inherit)...)
	effective, d := aclPermissionsMap(ctx, details.Effective)
	diags.Append(d...)
	inherited, d := aclPermissionsMap(ctx, details.Inherited)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	diags.Append(state.SetAttribute(ctx, path.Root("effective_permissions"), effective)...)
	diags.Append(state.SetAttribute(ctx, path.Root("inherited_permissions"), inherited)...)
	return diags
}

// aclPermissionsMap turns permissions into a string map; nil (the service did not return them) is a null map.
func aclPermissionsMap(ctx context.Context, perms map[securityhelper.ActionName]securityhelper.PermissionType) (types.Map, diag.Diagnostics) {
	if perms == nil {
		return types.MapNull(types.StringType), nil
	}
	out := make(map[string]string, len(perms))
	for action, perm := range perms {
		out[string(action)] = string(perm)
	}
	return types.MapValueFrom(ctx, types.StringType, out)
}

// aclPermissionsSetOnly returns every action an ACE sets explicitly (allow or deny): what an import adopts.
func aclPermissionsSetOnly(details *securityhelper.PrincipalACEDetails) map[string]string {
	set := map[string]string{}
	for action, perm := range details.Explicit {
		if perm != securityhelper.PermissionTypeValues.NotSet {
			set[string(action)] = string(perm)
		}
	}
	return set
}

// aclPermissionsNotFound reports that an error says the object the ACL hangs on, or the ACL, no longer exists:
// a 404 (or the "project does not exist" 400) however deeply it is wrapped, or a classification node that is gone.
func aclPermissionsNotFound(err error) bool {
	if err == nil {
		return false
	}
	// A 404 from the definition of the namespace says the namespace is unavailable: an error, not a removal.
	var definition *securityhelper.NamespaceDefinitionError
	if errors.As(err, &definition) {
		return false
	}
	if errors.Is(err, securityhelper.ErrClassificationNodeNotFound) {
		return true
	}
	var wrapped azuredevops.WrappedError
	if errors.As(err, &wrapped) {
		return utils.ResponseWasNotFound(wrapped)
	}
	return utils.ResponseWasNotFound(err)
}
