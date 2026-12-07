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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// areaPermissionsPollInterval is how often the sync loop re-reads the ACL after a write.
var areaPermissionsPollInterval = 5 * time.Second

// areaPermissionsNotFound reports a 404 (or the "project does not exist" 400) in an
// error however deeply it is wrapped: the token lookup wraps what the service said.
func areaPermissionsNotFound(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, securityhelper.ErrClassificationNodeNotFound) {
		return true
	}
	var wrapped azuredevops.WrappedError
	if errors.As(err, &wrapped) {
		return utils.ResponseWasNotFound(wrapped)
	}
	return false
}

// newAreaPermissionsNamespace builds the CSS security namespace for the token of an
// area node (the project's root area when path is empty). The token is derived from
// a live classification node lookup, so a node that was deleted outside Terraform
// surfaces as an error the callers recognise with areaPermissionsNotFound.
func newAreaPermissionsNamespace(ctx context.Context, c *client.AggregatedClient, projectID, path string) (*securityhelper.SecurityNamespace, error) {
	return securityhelper.NewSecurityNamespace(
		nil,
		c,
		securityhelper.SecurityNamespaceIDValues.CSS,
		func(_ *sdkschema.ResourceData, clients *client.AggregatedClient) (string, error) {
			return securityhelper.CreateClassificationNodeSecurityToken(
				ctx,
				clients.WorkItemTrackingClient,
				workitemtracking.TreeStructureGroupValues.Areas,
				projectID,
				path,
			)
		},
	)
}

func (r *areaPermissionsFrameworkResource) newSecurityNamespace(ctx context.Context, model *areaPermissionsModel) (*securityhelper.SecurityNamespace, error) {
	return newAreaPermissionsNamespace(ctx, r.client, model.ProjectID.ValueString(), model.Path.ValueString())
}

// applyPermissions writes the planned permissions, waits until the service reports
// them, and fills the ID and the computed attributes from what it reported.
func (r *areaPermissionsFrameworkResource) applyPermissions(ctx context.Context, model *areaPermissionsModel, timeout time.Duration) error {
	sn, err := r.newSecurityNamespace(ctx, model)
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
	details, err := waitForAreaPermissions(ctx, sn, principal, permMap, replace, timeout, areaPermissionsPollInterval)
	if err != nil {
		return err
	}
	model.ID = types.StringValue(fmt.Sprintf("%s/%s", sn.GetToken(), principal))
	if diags := areaPermissionsSetComputed(ctx, model, details); diags.HasError() {
		return fmt.Errorf("reading permissions back: %v", diags)
	}
	return nil
}

// waitForAreaPermissions polls until the ACE of the principal shows every wanted
// permission, because a read straight after a write can still return the old ACE.
// It fails with the permissions that never showed when the timeout passes.
func waitForAreaPermissions(ctx context.Context, sn *securityhelper.SecurityNamespace, principal string,
	want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool, timeout, interval time.Duration,
) (*securityhelper.PrincipalACEDetails, error) {
	pollCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		details, err := sn.GetPrincipalACEDetails(principal)
		if err != nil {
			return nil, fmt.Errorf("polling permissions: %w", err)
		}
		missing := areaPermissionsUnsynced(details, want, dropUnmanaged)
		if len(missing) == 0 {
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

// areaPermissionsUnsynced names the permissions the ACE does not show as wanted yet.
// With dropUnmanaged every permission that is not wanted must also show as not set.
func areaPermissionsUnsynced(details *securityhelper.PrincipalACEDetails, want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool) []string {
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

// areaPermissionsSetManaged sets the permissions in state to what the service
// reports for the named keys (a value that only differs in letter case from the
// one already held is kept, so "Allow" in config does not diff against "allow"),
// then the computed attributes.
func areaPermissionsSetManaged(ctx context.Context, model *areaPermissionsModel, details *securityhelper.PrincipalACEDetails, keys map[string]string) diag.Diagnostics {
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
	return areaPermissionsSetComputed(ctx, model, details)
}

// areaPermissionsSetComputed fills the computed attributes from the ACL details.
func areaPermissionsSetComputed(ctx context.Context, model *areaPermissionsModel, details *securityhelper.PrincipalACEDetails) diag.Diagnostics {
	var diags diag.Diagnostics
	model.InheritPermissions = types.BoolNull()
	if details.InheritPermissions != nil {
		model.InheritPermissions = types.BoolValue(*details.InheritPermissions)
	}
	var d diag.Diagnostics
	model.EffectivePermissions, d = areaPermissionsMap(ctx, details.Effective)
	diags.Append(d...)
	model.InheritedPermissions, d = areaPermissionsMap(ctx, details.Inherited)
	diags.Append(d...)
	return diags
}

// areaPermissionsMap turns permissions into a string map; nil (the service did not
// return them) is a null map.
func areaPermissionsMap(ctx context.Context, perms map[securityhelper.ActionName]securityhelper.PermissionType) (types.Map, diag.Diagnostics) {
	if perms == nil {
		return types.MapNull(types.StringType), nil
	}
	out := make(map[string]string, len(perms))
	for action, perm := range perms {
		out[string(action)] = string(perm)
	}
	return types.MapValueFrom(ctx, types.StringType, out)
}

// parseAreaPermissionsImportID splits an import ID "<project id>/<principal>" or
// "<project id>/<area path>/<principal>". The area path holds slashes, so the
// project is the first segment and the principal the last.
func parseAreaPermissionsImportID(id string) (projectID, path, principal string, err error) {
	segments := strings.Split(id, "/")
	if len(segments) < 2 {
		return "", "", "", fmt.Errorf("import ID %q must be \"<project id>/<principal>\" or \"<project id>/<area path>/<principal>\"", id)
	}
	projectID = segments[0]
	principal = segments[len(segments)-1]
	path = strings.Join(segments[1:len(segments)-1], "/")
	if !areaPermissionsUUIDRegex.MatchString(projectID) {
		return "", "", "", fmt.Errorf("import ID %q: the first segment %q is not a project ID (UUID)", id, projectID)
	}
	if !areaPermissionsNotBlankRegex.MatchString(principal) {
		return "", "", "", fmt.Errorf("import ID %q: the principal (last segment) is empty", id)
	}
	return projectID, path, principal, nil
}
