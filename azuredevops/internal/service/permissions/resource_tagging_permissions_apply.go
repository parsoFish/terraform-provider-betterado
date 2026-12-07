package permissions

// resource_tagging_permissions_apply.go is the write path of betterado_tagging_permissions:
// build the entry to write, write it, and wait until the service reports it.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

const (
	// taggingDefaultWriteTimeout bounds the wait for a write to show on a read; the
	// `timeouts` block overrides it.
	taggingDefaultWriteTimeout = 5 * time.Minute
	// taggingDefaultPollInterval is the pause between those reads.
	taggingDefaultPollInterval = 5 * time.Second
)

// taggingWantedPermissions is what the write must leave on the entry: the declared
// permissions, and, when the entry is replaced, notset for every other action of the
// namespace. SetPrincipalPermissions seeds the entry it writes from the entry the
// principal already holds, so naming the unmanaged actions as notset is what makes
// replace = true drop them.
func taggingWantedPermissions(declared map[string]string, replace bool, actions map[string]struct{}) map[securityhelper.ActionName]securityhelper.PermissionType {
	want := make(map[securityhelper.ActionName]securityhelper.PermissionType, len(declared))
	if replace {
		for action := range actions {
			want[securityhelper.ActionName(action)] = securityhelper.PermissionTypeValues.NotSet
		}
	}
	for action, value := range declared {
		want[securityhelper.ActionName(action)] = securityhelper.PermissionType(strings.ToLower(value))
	}
	return want
}

func taggingAllNotSet(want map[securityhelper.ActionName]securityhelper.PermissionType) bool {
	for _, v := range want {
		if v != securityhelper.PermissionTypeValues.NotSet {
			return false
		}
	}
	return true
}

// taggingEmptyEntry is the entry of a token that has no ACL: nothing is set, and the
// token inherits, which is the service's default for a token without an ACL.
func taggingEmptyEntry(actions map[string]struct{}) *taggingACEInfo {
	explicit := make(map[string]string, len(actions))
	for name := range actions {
		explicit[name] = taggingPermissionNotSet
	}
	return &taggingACEInfo{InheritPermissions: true, Explicit: explicit}
}

// taggingMismatches lists, in order, the wanted permissions the entry does not hold yet.
func taggingMismatches(want map[securityhelper.ActionName]securityhelper.PermissionType, explicit map[string]string) []string {
	wantStr := make(map[string]string, len(want))
	for action, value := range want {
		wantStr[string(action)] = string(value)
	}
	var out []string
	for _, action := range taggingSortedKeys(wantStr) {
		got, ok := explicit[action]
		if !ok {
			out = append(out, fmt.Sprintf("%s (want %s, the namespace has no such action)", action, wantStr[action]))
			continue
		}
		if !strings.EqualFold(wantStr[action], got) {
			out = append(out, fmt.Sprintf("%s (want %s, got %s)", action, wantStr[action], got))
		}
	}
	return out
}

// applyPermissions writes the declared permissions and waits, for at most timeout, until
// a read of the entry shows every one of them. It returns that read, so state is built
// from what the service reported and not from the plan. The service is eventually
// consistent: a read straight after the write can still show the old entry.
func (r *taggingPermissionsFrameworkResource) applyPermissions(ctx context.Context, model *taggingPermissionsModel, timeout time.Duration) (*taggingACEInfo, error) {
	sn, err := r.newSecurityNamespace(model)
	if err != nil {
		return nil, fmt.Errorf("creating security namespace: %w", err)
	}
	principal := model.Principal.ValueString()
	declared := map[string]string{}
	if diags := model.Permissions.ElementsAs(ctx, &declared, false); diags.HasError() {
		return nil, fmt.Errorf("reading permissions from plan: %s", taggingDiagsSummary(diags))
	}

	actionDefs, err := sn.GetActionDefinitions()
	if err != nil {
		return nil, err
	}
	actions := make(map[string]struct{}, len(*actionDefs))
	for name := range *actionDefs {
		actions[name] = struct{}{}
	}
	want := taggingWantedPermissions(declared, model.Replace.ValueBool(), actions)

	setPerm := []securityhelper.SetPrincipalPermission{{
		Replace: model.Replace.ValueBool(),
		PrincipalPermission: securityhelper.PrincipalPermission{
			SubjectDescriptor: principal,
			Permissions:       want,
		},
	}}
	if err := sn.SetPrincipalPermissions(&setPerm); err != nil {
		return nil, fmt.Errorf("setting principal permissions: %w", err)
	}

	interval := r.pollInterval
	if interval <= 0 {
		interval = taggingDefaultPollInterval
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var missing []string
	for {
		info, found, err := taggingReadACE(waitCtx, r.client, sn, principal)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if waitCtx.Err() == nil {
				return nil, fmt.Errorf("polling permissions: %w", err)
			}
		} else if found {
			missing = taggingMismatches(want, info.Explicit)
			if len(missing) == 0 {
				model.ID = types.StringValue(fmt.Sprintf("%s/%s", sn.GetToken(), principal))
				return info, nil
			}
		} else if taggingAllNotSet(want) {
			// Nothing is set and the token has no ACL: that is what the write asked for.
			model.ID = types.StringValue(fmt.Sprintf("%s/%s", sn.GetToken(), principal))
			return taggingEmptyEntry(actions), nil
		} else {
			missing = []string{"the principal has no entry on the token yet"}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-waitCtx.Done():
			return nil, fmt.Errorf("the service did not report the written permissions for principal %q on token %q within %s: %s",
				principal, sn.GetToken(), timeout, strings.Join(missing, "; "))
		case <-time.After(interval):
		}
	}
}

// fillState sets the model's permissions and computed attributes from a read of the
// entry. Permissions keep the letter case the configuration used, and only the
// permissions the model already names are reported, so the unmanaged ones never
// produce a diff.
func (r *taggingPermissionsFrameworkResource) fillState(ctx context.Context, model *taggingPermissionsModel, info *taggingACEInfo) diag.Diagnostics {
	var diags diag.Diagnostics
	declared := map[string]string{}
	diags.Append(model.Permissions.ElementsAs(ctx, &declared, false)...)
	if diags.HasError() {
		return diags
	}
	perms, d := taggingStringMap(ctx, taggingDeclaredCase(declared, info.Explicit))
	diags.Append(d...)
	effective, d := taggingStringMap(ctx, info.Effective)
	diags.Append(d...)
	inherited, d := taggingStringMap(ctx, info.Inherited)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	model.Permissions = perms
	model.EffectivePerms = effective
	model.InheritedPerms = inherited
	model.InheritPermissions = types.BoolValue(info.InheritPermissions)
	return diags
}

func taggingDiagsSummary(diags diag.Diagnostics) string {
	parts := make([]string, 0, len(diags))
	for _, d := range diags.Errors() {
		parts = append(parts, d.Summary()+": "+d.Detail())
	}
	return strings.Join(parts, "; ")
}
