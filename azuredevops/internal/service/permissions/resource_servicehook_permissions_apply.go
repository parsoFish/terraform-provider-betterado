package permissions

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

const (
	// servicehookPermissionsTokenRoot is the ACL token of the service hooks namespace; a
	// project's token is the root followed by "/<project ID>".
	servicehookPermissionsTokenRoot = "PublisherSecurity"
	// servicehookPermissionsDefaultTimeout bounds how long Create and Update wait for the
	// service to report the permissions that were written.
	servicehookPermissionsDefaultTimeout = 10 * time.Minute
)

var (
	servicehookPermissionsUUIDRegex     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	servicehookPermissionsNotBlankRegex = regexp.MustCompile(`\S`)
	// servicehookPermissionsPollInterval is how often the sync loop re-reads the ACL after a write.
	servicehookPermissionsPollInterval = 5 * time.Second
)

// servicehookPermissionsToken is the ACL token of the project, or of the whole
// organisation when projectID is empty.
func servicehookPermissionsToken(projectID string) string {
	if projectID == "" {
		return servicehookPermissionsTokenRoot
	}
	return servicehookPermissionsTokenRoot + "/" + projectID
}

// servicehookPermissionsParseID splits "<acl token>/<principal>". The token holds a
// slash when it names a project, so the ID is split at the last one. It returns the
// project ID, which is empty for the organisation-wide token.
func servicehookPermissionsParseID(id string) (projectID, principal string, err error) {
	i := strings.LastIndex(id, "/")
	if i <= 0 || i == len(id)-1 {
		return "", "", fmt.Errorf("import ID %q must be <acl token>/<principal descriptor>, for example %s/<project ID>/<principal>", id, servicehookPermissionsTokenRoot)
	}
	token, principal := id[:i], id[i+1:]
	if strings.TrimSpace(principal) == "" {
		return "", "", fmt.Errorf("import ID %q has an empty principal", id)
	}
	if token == servicehookPermissionsTokenRoot {
		return "", principal, nil
	}
	projectID, found := strings.CutPrefix(token, servicehookPermissionsTokenRoot+"/")
	if !found || !servicehookPermissionsUUIDRegex.MatchString(projectID) {
		return "", "", fmt.Errorf("import ID %q: the ACL token %q must be %s or %s/<project ID>", id, token, servicehookPermissionsTokenRoot, servicehookPermissionsTokenRoot)
	}
	return projectID, principal, nil
}

// newServicehookPermissionsNamespace builds the service hooks security namespace for
// the token of a project, or of the organisation when projectID is empty.
func newServicehookPermissionsNamespace(c *client.AggregatedClient, projectID string) (*securityhelper.SecurityNamespace, error) {
	token := servicehookPermissionsToken(projectID)
	return securityhelper.NewSecurityNamespace(
		nil,
		c,
		securityhelper.SecurityNamespaceIDValues.ServiceHooks,
		func(_ *sdkschema.ResourceData, _ *client.AggregatedClient) (string, error) {
			return token, nil
		},
	)
}

func (r *servicehookPermissionsFrameworkResource) newSecurityNamespace(model *servicehookPermissionsModel) (*securityhelper.SecurityNamespace, error) {
	return newServicehookPermissionsNamespace(r.client, model.ProjectID.ValueString())
}

// applyPermissions writes the planned permissions, waits until the service reports
// them, and fills the ID and the computed attributes from what it reported.
func (r *servicehookPermissionsFrameworkResource) applyPermissions(ctx context.Context, model *servicehookPermissionsModel, timeout time.Duration) error {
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
	details, err := waitForServicehookPermissions(ctx, sn, principal, permMap, replace, timeout, servicehookPermissionsPollInterval)
	if err != nil {
		return err
	}
	model.ID = types.StringValue(fmt.Sprintf("%s/%s", sn.GetToken(), principal))
	if diags := servicehookPermissionsSetComputed(ctx, model, details); diags.HasError() {
		return fmt.Errorf("reading permissions back: %v", diags)
	}
	return nil
}

// waitForServicehookPermissions polls until the ACE of the principal shows every wanted
// permission, because a read straight after a write can still return the old ACE.
// It fails with the permissions that never showed when the timeout passes.
func waitForServicehookPermissions(ctx context.Context, sn *securityhelper.SecurityNamespace, principal string,
	want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool, timeout, interval time.Duration,
) (*securityhelper.PrincipalACEDetails, error) {
	pollCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		details, err := sn.GetPrincipalACEDetails(principal)
		if err != nil {
			return nil, fmt.Errorf("polling permissions: %w", err)
		}
		missing := servicehookPermissionsUnsynced(details, want, dropUnmanaged)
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

// servicehookPermissionsUnsynced names the permissions the ACE does not show as wanted yet.
// With dropUnmanaged every permission that is not wanted must also show as not set.
func servicehookPermissionsUnsynced(details *securityhelper.PrincipalACEDetails, want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool) []string {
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

// servicehookPermissionsSetManaged sets the permissions in state to what the service
// reports for the named keys (a value that only differs in letter case from the
// one already held is kept, so "Allow" in config does not diff against "allow"),
// then the computed attributes.
func servicehookPermissionsSetManaged(ctx context.Context, model *servicehookPermissionsModel, details *securityhelper.PrincipalACEDetails, keys map[string]string) diag.Diagnostics {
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
	return servicehookPermissionsSetComputed(ctx, model, details)
}

// servicehookPermissionsSetComputed fills the computed attributes from the ACL details.
func servicehookPermissionsSetComputed(ctx context.Context, model *servicehookPermissionsModel, details *securityhelper.PrincipalACEDetails) diag.Diagnostics {
	var diags diag.Diagnostics
	model.InheritPermissions = servicehookPermissionsOptionalBool(details.InheritPermissions)
	var d diag.Diagnostics
	model.EffectivePermissions, d = servicehookPermissionsMap(ctx, details.Effective)
	diags.Append(d...)
	model.InheritedPermissions, d = servicehookPermissionsMap(ctx, details.Inherited)
	diags.Append(d...)
	return diags
}

func servicehookPermissionsOptionalBool(v *bool) types.Bool {
	if v == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*v)
}

// servicehookPermissionsMap turns permissions into a string map; nil (the service did
// not return them) is a null map.
func servicehookPermissionsMap(ctx context.Context, perms map[securityhelper.ActionName]securityhelper.PermissionType) (types.Map, diag.Diagnostics) {
	if perms == nil {
		return types.MapNull(types.StringType), nil
	}
	out := make(map[string]string, len(perms))
	for action, perm := range perms {
		out[string(action)] = string(perm)
	}
	return types.MapValueFrom(ctx, types.StringType, out)
}
