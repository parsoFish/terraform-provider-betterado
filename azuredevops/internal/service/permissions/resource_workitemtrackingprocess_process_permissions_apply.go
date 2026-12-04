package permissions

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// witProcessPermissionsPollInterval is how often the sync loop re-reads the ACL after a write.
var witProcessPermissionsPollInterval = 5 * time.Second

// errWitProcessPermissionsProcessGone reports that the process the permissions belong to no longer exists.
var errWitProcessPermissionsProcessGone = errors.New("the process no longer exists")

// witProcessPermissionsTokenRegex matches an ACL token of the process namespace:
// "$PROCESS:<process id>:" for a system process, "$PROCESS:<parent id>:<process id>:"
// for one that inherits from another.
var witProcessPermissionsTokenRegex = regexp.MustCompile(
	`^\$PROCESS:(?:[0-9a-fA-F-]{36}:)?([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}):$`,
)

// witProcessPermissionsToken builds the ACL token of a process.
func witProcessPermissionsToken(processID uuid.UUID, parentID *uuid.UUID) string {
	if parentID != nil && *parentID != uuid.Nil {
		return fmt.Sprintf("$PROCESS:%s:%s:", parentID.String(), processID.String())
	}
	return fmt.Sprintf("$PROCESS:%s:", processID.String())
}

// parseWitProcessPermissionsID splits "<acl token>/<principal>" at the last slash and
// returns the token, the principal and the id of the process the token belongs to.
func parseWitProcessPermissionsID(id string) (token, principal, processID string, err error) {
	i := strings.LastIndex(id, "/")
	if i <= 0 || i == len(id)-1 {
		return "", "", "", fmt.Errorf("expected an ID of the form <acl token>/<principal descriptor>, got %q", id)
	}
	token, principal = id[:i], id[i+1:]
	m := witProcessPermissionsTokenRegex.FindStringSubmatch(token)
	if m == nil {
		return "", "", "", fmt.Errorf("%q is not a process ACL token ($PROCESS:<process id>: or $PROCESS:<parent id>:<process id>:)", token)
	}
	return token, principal, strings.ToLower(m[1]), nil
}

// newWitProcessPermissionsNamespace builds the process security namespace for a process.
// The ACL token is derived from the process (a custom process inherits from a parent), so
// the process is read; a process that does not exist yields errWitProcessPermissionsProcessGone.
func newWitProcessPermissionsNamespace(ctx context.Context, c *client.AggregatedClient, processIDStr string) (*securityhelper.SecurityNamespace, error) {
	return securityhelper.NewSecurityNamespace(
		nil,
		c,
		securityhelper.SecurityNamespaceIDValues.Process,
		func(_ *sdkschema.ResourceData, clients *client.AggregatedClient) (string, error) {
			processID, err := uuid.Parse(processIDStr)
			if err != nil {
				return "", fmt.Errorf("failed to parse process_id %q as UUID: %w", processIDStr, err)
			}
			process, err := clients.WorkItemTrackingProcessClient.GetProcessByItsId(ctx, workitemtrackingprocess.GetProcessByItsIdArgs{
				ProcessTypeId: &processID,
			})
			if utils.ResponseWasNotFound(err) {
				return "", errWitProcessPermissionsProcessGone
			}
			if err != nil {
				return "", fmt.Errorf("failed to get process: %w", err)
			}
			return witProcessPermissionsToken(processID, process.ParentProcessTypeId), nil
		},
	)
}

// applyWitProcessPermissions writes the planned permissions, waits until the service
// reports them, and fills the ID and the computed attributes from what it reported.
func (r *workitemtrackingprocessPermissionsFrameworkResource) applyPermissions(ctx context.Context, model *workitemtrackingprocessPermissionsModel, timeout time.Duration) error {
	sn, err := newWitProcessPermissionsNamespace(ctx, r.client, model.ProcessID.ValueString())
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
	details, err := waitForWitProcessPermissions(ctx, sn, principal, permMap, replace, timeout, witProcessPermissionsPollInterval)
	if err != nil {
		return err
	}
	model.ID = types.StringValue(fmt.Sprintf("%s/%s", sn.GetToken(), principal))
	if diags := witProcessPermissionsSetComputed(ctx, model, details); diags.HasError() {
		return fmt.Errorf("reading permissions back: %v", diags)
	}
	return nil
}

// waitForWitProcessPermissions polls until the ACE of the principal shows every wanted
// permission, because a read straight after a write can still return the old ACE.
// It fails with the permissions that never showed when the timeout passes.
func waitForWitProcessPermissions(ctx context.Context, sn *securityhelper.SecurityNamespace, principal string,
	want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool, timeout, interval time.Duration,
) (*securityhelper.PrincipalACEDetails, error) {
	pollCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		details, err := sn.GetPrincipalACEDetails(principal)
		if err != nil {
			return nil, fmt.Errorf("polling permissions: %w", err)
		}
		missing := witProcessPermissionsUnsynced(details, want, dropUnmanaged)
		if details.ACLExists && len(missing) == 0 {
			return details, nil
		}
		select {
		case <-pollCtx.Done():
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("timed out after %s waiting for the service to report the permissions on %q (not yet reflected: %s); raise the timeouts block if the service is slow",
				timeout, sn.GetToken(), strings.Join(missing, ", "))
		case <-time.After(interval):
		}
	}
}

// witProcessPermissionsUnsynced names the permissions the ACE does not show as wanted yet.
// With dropUnmanaged every permission that is not wanted must also show as not set.
func witProcessPermissionsUnsynced(details *securityhelper.PrincipalACEDetails, want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool) []string {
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

// witProcessPermissionsSetManaged sets the permissions in state to what the service
// reports for the named keys (a value that only differs in letter case from the one
// already held is kept, so "Allow" in config does not diff against "allow"), then the
// computed attributes.
func witProcessPermissionsSetManaged(ctx context.Context, model *workitemtrackingprocessPermissionsModel, details *securityhelper.PrincipalACEDetails, keys map[string]string) diag.Diagnostics {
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
	return witProcessPermissionsSetComputed(ctx, model, details)
}

// witProcessPermissionsSetComputed fills the computed attributes from the ACL details.
func witProcessPermissionsSetComputed(ctx context.Context, model *workitemtrackingprocessPermissionsModel, details *securityhelper.PrincipalACEDetails) diag.Diagnostics {
	var diags diag.Diagnostics
	model.InheritPermissions = types.BoolNull()
	if details.InheritPermissions != nil {
		model.InheritPermissions = types.BoolValue(*details.InheritPermissions)
	}
	var d diag.Diagnostics
	model.EffectivePermissions, d = witProcessPermissionsMap(ctx, details.Effective)
	diags.Append(d...)
	model.InheritedPermissions, d = witProcessPermissionsMap(ctx, details.Inherited)
	diags.Append(d...)
	return diags
}

// witProcessPermissionsMap turns permissions into a string map; nil (the service did
// not return them) is a null map.
func witProcessPermissionsMap(ctx context.Context, perms map[securityhelper.ActionName]securityhelper.PermissionType) (types.Map, diag.Diagnostics) {
	if perms == nil {
		return types.MapNull(types.StringType), nil
	}
	out := make(map[string]string, len(perms))
	for action, perm := range perms {
		out[string(action)] = string(perm)
	}
	return types.MapValueFrom(ctx, types.StringType, out)
}
