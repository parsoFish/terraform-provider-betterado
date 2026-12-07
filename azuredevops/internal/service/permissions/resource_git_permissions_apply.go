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
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// gitPermissionsPollInterval is how often the sync loop re-reads the ACL after a write.
var gitPermissionsPollInterval = 5 * time.Second

func (r *gitPermissionsFrameworkResource) newSecurityNamespace(model *gitPermissionsModel) (*securityhelper.SecurityNamespace, error) {
	return newGitPermissionsNamespace(r.client, model.ProjectID.ValueString(),
		model.RepositoryID.ValueString(), model.BranchName.ValueString())
}

// newGitPermissionsNamespace builds the Git repositories security namespace for the
// token of a project, repository or branch (a null or unknown value reads as "").
func newGitPermissionsNamespace(c *client.AggregatedClient, projectID, repositoryID, branchName string) (*securityhelper.SecurityNamespace, error) {
	token, err := buildGitToken(projectID, repositoryID, branchName)
	if err != nil {
		return nil, err
	}
	return securityhelper.NewSecurityNamespace(
		nil,
		c,
		securityhelper.SecurityNamespaceIDValues.GitRepositories,
		func(_ *sdkschema.ResourceData, _ *client.AggregatedClient) (string, error) {
			return token, nil
		},
	)
}

// applyPermissions writes the planned permissions, waits until the service reports
// them, and fills the ID and the computed attributes from what it reported.
func (r *gitPermissionsFrameworkResource) applyPermissions(ctx context.Context, model *gitPermissionsModel, timeout time.Duration) error {
	sn, err := r.newSecurityNamespace(model)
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
	details, err := waitForGitPermissions(ctx, sn, principal, permMap, replace, timeout, gitPermissionsPollInterval)
	if err != nil {
		return err
	}
	model.ID = types.StringValue(fmt.Sprintf("%s/%s", sn.GetToken(), principal))
	if diags := gitPermissionsSetComputed(ctx, model, details); diags.HasError() {
		return fmt.Errorf("reading permissions back: %v", diags)
	}
	return nil
}

// waitForGitPermissions polls until the ACE of the principal shows every wanted
// permission, because a read straight after a write can still return the old ACE.
// It fails with the permissions that never showed when the timeout passes.
func waitForGitPermissions(ctx context.Context, sn *securityhelper.SecurityNamespace, principal string,
	want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool, timeout, interval time.Duration,
) (*securityhelper.PrincipalACEDetails, error) {
	pollCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		details, err := sn.GetPrincipalACEDetails(principal)
		if err != nil {
			return nil, fmt.Errorf("polling permissions: %w", err)
		}
		missing := gitPermissionsUnsynced(details, want, dropUnmanaged)
		if details.ACLExists && len(missing) == 0 {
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

// gitPermissionsUnsynced names the permissions the ACE does not show as wanted yet.
// With dropUnmanaged every permission that is not wanted must also show as not set.
func gitPermissionsUnsynced(details *securityhelper.PrincipalACEDetails, want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool) []string {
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

// gitPermissionsSetManaged sets the permissions in state to what the service
// reports for the named keys (a value that only differs in letter case from the
// one already held is kept, so "Allow" in config does not diff against "allow"),
// then the computed attributes.
func gitPermissionsSetManaged(ctx context.Context, model *gitPermissionsModel, details *securityhelper.PrincipalACEDetails, keys map[string]string) diag.Diagnostics {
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
	return gitPermissionsSetComputed(ctx, model, details)
}

// gitPermissionsSetComputed fills the computed attributes from the ACL details.
func gitPermissionsSetComputed(ctx context.Context, model *gitPermissionsModel, details *securityhelper.PrincipalACEDetails) diag.Diagnostics {
	var diags diag.Diagnostics
	model.InheritPermissions = types.BoolNull()
	if details.InheritPermissions != nil {
		model.InheritPermissions = types.BoolValue(*details.InheritPermissions)
	}
	var d diag.Diagnostics
	model.EffectivePermissions, d = gitPermissionsMap(ctx, details.Effective)
	diags.Append(d...)
	model.InheritedPermissions, d = gitPermissionsMap(ctx, details.Inherited)
	diags.Append(d...)
	return diags
}

// gitPermissionsMap turns permissions into a string map; nil (the service did not
// return them) is a null map.
func gitPermissionsMap(ctx context.Context, perms map[securityhelper.ActionName]securityhelper.PermissionType) (types.Map, diag.Diagnostics) {
	if perms == nil {
		return types.MapNull(types.StringType), nil
	}
	out := make(map[string]string, len(perms))
	for action, perm := range perms {
		out[string(action)] = string(perm)
	}
	return types.MapValueFrom(ctx, types.StringType, out)
}
