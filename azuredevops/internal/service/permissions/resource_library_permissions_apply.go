package permissions

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// libraryPermissionsPollInterval is how often the sync loop re-reads the ACL after a write.
var libraryPermissionsPollInterval = 5 * time.Second

// applyPermissions writes the planned permissions, waits until the service reports
// them, and fills the ID and the computed attributes from what it reported.
func (r *libraryPermissionsFrameworkResource) applyPermissions(ctx context.Context, model *libraryPermissionsModel, timeout time.Duration) error {
	sn, err := newLibraryPermissionsNamespace(r.client, model.ProjectID.ValueString())
	if err != nil {
		return fmt.Errorf("creating security namespace: %w", err)
	}
	principal := model.Principal.ValueString()
	configPerms := map[string]string{}
	if diags := model.Permissions.ElementsAs(ctx, &configPerms, false); diags.HasError() {
		return fmt.Errorf("reading permissions from plan: %v", diags)
	}
	replace := model.Replace.ValueBool()
	permMap := make(map[securityhelper.ActionName]securityhelper.PermissionType, len(configPerms))
	for k, v := range configPerms {
		permMap[securityhelper.ActionName(k)] = securityhelper.PermissionType(strings.ToLower(v))
	}
	setPerm := []securityhelper.SetPrincipalPermission{{
		Replace:       replace,
		DropUnmanaged: replace,
		PrincipalPermission: securityhelper.PrincipalPermission{
			SubjectDescriptor: principal,
			Permissions:       permMap,
		},
	}}
	if err := sn.SetPrincipalPermissions(&setPerm); err != nil {
		return fmt.Errorf("setting principal permissions: %w", err)
	}
	details, err := waitForLibraryPermissions(ctx, sn, principal, permMap, replace, timeout, libraryPermissionsPollInterval)
	if err != nil {
		return err
	}
	model.ID = types.StringValue(fmt.Sprintf("%s/%s", sn.GetToken(), principal))
	if diags := libraryPermissionsSetComputed(ctx, model, details); diags.HasError() {
		return fmt.Errorf("reading permissions back: %v", diags)
	}
	return nil
}

// waitForLibraryPermissions polls until the ACE of the principal shows every wanted
// permission, because a read straight after a write can still return the old ACE. It
// fails with the permissions that never showed when the timeout passes.
func waitForLibraryPermissions(ctx context.Context, sn *securityhelper.SecurityNamespace, principal string,
	want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool, timeout, interval time.Duration,
) (*securityhelper.PrincipalACEDetails, error) {
	pollCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		details, err := sn.GetPrincipalACEDetails(principal)
		if err != nil {
			return nil, fmt.Errorf("polling permissions: %w", err)
		}
		missing := libraryPermissionsUnsynced(details, want, dropUnmanaged)
		// Writing nothing but "notset" can leave no ACL behind, and that is converged too.
		if len(missing) == 0 && (details.ACLExists || libraryPermissionsAllNotSetTypes(want)) {
			return details, nil
		}
		select {
		case <-pollCtx.Done():
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if errors.Is(pollCtx.Err(), context.DeadlineExceeded) {
				return nil, fmt.Errorf("timed out after %s waiting for the service to report the permissions on %q (not yet reflected: %s); raise the timeouts block if the service is slow",
					timeout, sn.GetToken(), strings.Join(missing, ", "))
			}
			return nil, pollCtx.Err()
		case <-time.After(interval):
		}
	}
}

// libraryPermissionsUnsynced names the permissions the ACE does not show as wanted yet.
// With dropUnmanaged every permission that is not wanted must also show as not set.
func libraryPermissionsUnsynced(details *securityhelper.PrincipalACEDetails, want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool) []string {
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

func libraryPermissionsAllNotSetTypes(perms map[securityhelper.ActionName]securityhelper.PermissionType) bool {
	for _, p := range perms {
		if !strings.EqualFold(string(p), string(securityhelper.PermissionTypeValues.NotSet)) {
			return false
		}
	}
	return true
}

// libraryPermissionsAllNotSet reports whether every configured permission is "notset",
// the one configuration an absent ACL satisfies.
func libraryPermissionsAllNotSet(perms map[string]string) bool {
	for _, p := range perms {
		if !strings.EqualFold(p, string(securityhelper.PermissionTypeValues.NotSet)) {
			return false
		}
	}
	return true
}

// libraryPermissionsSetManaged sets the permissions in state to what the service
// reports for the named keys (a value that only differs in letter case from the one
// already held is kept, so "Allow" in config does not diff against "allow"), then the
// computed attributes.
func libraryPermissionsSetManaged(ctx context.Context, model *libraryPermissionsModel, details *securityhelper.PrincipalACEDetails, keys map[string]string) diag.Diagnostics {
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
	permMap, diags := types.MapValueFrom(ctx, types.StringType, managed)
	if diags.HasError() {
		return diags
	}
	model.Permissions = permMap
	return libraryPermissionsSetComputed(ctx, model, details)
}

// libraryPermissionsSetComputed fills the computed attributes from the ACL details.
func libraryPermissionsSetComputed(ctx context.Context, model *libraryPermissionsModel, details *securityhelper.PrincipalACEDetails) diag.Diagnostics {
	var diags diag.Diagnostics
	model.InheritPermissions = types.BoolNull()
	if details.InheritPermissions != nil {
		model.InheritPermissions = types.BoolValue(*details.InheritPermissions)
	}
	var d diag.Diagnostics
	model.EffectivePermissions, d = libraryPermissionsMap(ctx, details.Effective)
	diags.Append(d...)
	model.InheritedPermissions, d = libraryPermissionsMap(ctx, details.Inherited)
	diags.Append(d...)
	return diags
}

// libraryPermissionsMap turns permissions into a string map; nil (the service did not
// return them) is a null map.
func libraryPermissionsMap(ctx context.Context, perms map[securityhelper.ActionName]securityhelper.PermissionType) (types.Map, diag.Diagnostics) {
	if perms == nil {
		return types.MapNull(types.StringType), nil
	}
	out := make(map[string]string, len(perms))
	for action, perm := range perms {
		out[string(action)] = string(perm)
	}
	return types.MapValueFrom(ctx, types.StringType, out)
}
