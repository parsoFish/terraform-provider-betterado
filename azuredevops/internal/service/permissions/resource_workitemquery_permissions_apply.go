package permissions

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// workitemqueryPermissionsDefaultTimeout bounds how long Create and Update wait
	// for the service to show the permissions they wrote.
	workitemqueryPermissionsDefaultTimeout = 10 * time.Minute
	// workitemqueryPermissionNotSet is how the namespace names an unset permission.
	workitemqueryPermissionNotSet = "notset"
)

// workitemqueryPermissionsPollInterval is how often the sync loop re-reads the ACL after a write.
var workitemqueryPermissionsPollInterval = 5 * time.Second

// workitemqueryPermissionsACE is what the ACL of one token says about one principal.
type workitemqueryPermissionsACE struct {
	// PrincipalFound is false when the service knows no (active) identity for the principal.
	PrincipalFound bool
	// ACLExists is false when the token has no ACL at all; the maps then say "notset" everywhere.
	ACLExists bool
	// Inherit is the ACL's inheritance flag; nil when the service did not return it.
	Inherit *bool
	// Explicit holds every action of the namespace: what the principal's own ACE sets on the token.
	Explicit map[string]string
	// Effective (explicit and inherited together) and Inherited are nil without extended information.
	Effective map[string]string
	Inherited map[string]string
}

// newWorkItemQueryPermissionsNamespaceForPath builds the query namespace for the token of a
// query folder or of the project's query root, resolving the path against the live hierarchy.
func newWorkItemQueryPermissionsNamespaceForPath(ctx context.Context, c *client.AggregatedClient, projectID, path string) (*securityhelper.SecurityNamespace, error) {
	return securityhelper.NewSecurityNamespace(
		nil,
		c,
		securityhelper.SecurityNamespaceIDValues.WorkItemQueryFolders,
		func(_ *sdkschema.ResourceData, clients *client.AggregatedClient) (string, error) {
			aclToken := fmt.Sprintf("%s%s", workitemqueryPermissionsTokenPrefix, projectID)
			if path != "" {
				idList, err := getQueryIDsFromPath(ctx, clients.WorkItemTrackingClient, projectID, path)
				if err != nil {
					return "", err
				}
				aclToken = fmt.Sprintf("%s/%s", aclToken, strings.Join(*idList, "/"))
			}
			return aclToken, nil
		},
	)
}

// newWorkItemQueryPermissionsNamespaceForToken builds the query namespace for a token that
// is already known, with no lookup of the objects the token was derived from.
func newWorkItemQueryPermissionsNamespaceForToken(c *client.AggregatedClient, token string) (*securityhelper.SecurityNamespace, error) {
	return securityhelper.NewSecurityNamespace(
		nil,
		c,
		securityhelper.SecurityNamespaceIDValues.WorkItemQueryFolders,
		func(_ *sdkschema.ResourceData, _ *client.AggregatedClient) (string, error) { return token, nil },
	)
}

// workitemqueryPermissionsParentGone reports whether the query object the token was
// derived from no longer exists (deleted, soft-deleted or its project gone). A token of
// the project's query root has no such object and is never reported gone.
func workitemqueryPermissionsParentGone(ctx context.Context, c *client.AggregatedClient, token string) (bool, error) {
	projectID, queryIDs := workitemqueryPermissionsTokenParts(token)
	if len(queryIDs) == 0 {
		return false, nil
	}
	query, err := c.WorkItemTrackingClient.GetQuery(ctx, workitemtracking.GetQueryArgs{
		Project: &projectID,
		Query:   &queryIDs[len(queryIDs)-1],
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return true, nil
		}
		return false, fmt.Errorf("looking up the query the permissions are set on: %w", err)
	}
	if query == nil || (query.IsDeleted != nil && *query.IsDeleted) {
		return true, nil
	}
	return false, nil
}

// workitemqueryPermissionsReadACE reads the ACL of the namespace token for one principal
// (a subject descriptor), with the extended information the service keeps on each entry.
func workitemqueryPermissionsReadACE(ctx context.Context, c *client.AggregatedClient, sn *securityhelper.SecurityNamespace, principal string) (*workitemqueryPermissionsACE, error) {
	actions, err := sn.GetActionDefinitions()
	if err != nil {
		return nil, err
	}
	ids, err := c.IdentityClient.ReadIdentities(ctx, identity.ReadIdentitiesArgs{SubjectDescriptors: converter.String(principal)})
	if err != nil {
		return nil, fmt.Errorf("reading the identity of principal %q: %w", principal, err)
	}
	var active []identity.Identity
	var descriptors []string
	if ids != nil {
		for _, id := range *ids {
			if id.Descriptor == nil || (id.IsActive != nil && !*id.IsActive) {
				continue
			}
			active = append(active, id)
			descriptors = append(descriptors, *id.Descriptor)
		}
	}
	result := &workitemqueryPermissionsACE{Explicit: workitemqueryPermissionsBits(actions, 0, 0)}
	if len(active) == 0 {
		return result, nil
	}
	result.PrincipalFound = true
	acl, err := sn.GetAccessControlList(&descriptors)
	if err != nil {
		return nil, err
	}
	if acl == nil {
		return result, nil
	}
	result.ACLExists = true
	result.Inherit = acl.InheritPermissions
	ace := workitemqueryPermissionsFindACE(acl, active)
	if ace == nil {
		return result, nil
	}
	result.Explicit = workitemqueryPermissionsBits(actions, workitemqueryPermissionsInt(ace.Allow), workitemqueryPermissionsInt(ace.Deny))
	if ext := ace.ExtendedInfo; ext != nil {
		result.Effective = workitemqueryPermissionsBits(actions, workitemqueryPermissionsInt(ext.EffectiveAllow), workitemqueryPermissionsInt(ext.EffectiveDeny))
		result.Inherited = workitemqueryPermissionsBits(actions, workitemqueryPermissionsInt(ext.InheritedAllow), workitemqueryPermissionsInt(ext.InheritedDeny))
	}
	return result, nil
}

// workitemqueryPermissionsFindACE finds the entry of the principal in an ACL. The key the
// service files an entry under can differ from the descriptor that was asked for, so an
// ACL narrowed to the principal that holds exactly one entry answers for it.
func workitemqueryPermissionsFindACE(acl *security.AccessControlList, ids []identity.Identity) *security.AccessControlEntry {
	if acl.AcesDictionary == nil || len(*acl.AcesDictionary) == 0 {
		return nil
	}
	aces := *acl.AcesDictionary
	for _, id := range ids {
		if ace, ok := aces[*id.Descriptor]; ok {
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

func workitemqueryPermissionsBits(actions *map[string]security.ActionDefinition, allow, deny int) map[string]string {
	out := make(map[string]string, len(*actions))
	for name, def := range *actions {
		bit := workitemqueryPermissionsInt(def.Bit)
		switch {
		case allow&bit != 0:
			out[name] = string(securityhelper.PermissionTypeValues.Allow)
		case deny&bit != 0:
			out[name] = string(securityhelper.PermissionTypeValues.Deny)
		default:
			out[name] = workitemqueryPermissionNotSet
		}
	}
	return out
}

func workitemqueryPermissionsInt(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

// workitemqueryPermissionsUnsynced lists the actions the ACE does not show as wanted yet.
// With dropUnmanaged every action that is not wanted must also be unset.
func workitemqueryPermissionsUnsynced(ace *workitemqueryPermissionsACE, want map[string]string, dropUnmanaged bool) []string {
	var missing []string
	for action, wanted := range want {
		if !strings.EqualFold(wanted, ace.Explicit[action]) {
			missing = append(missing, action)
		}
	}
	if dropUnmanaged {
		for action, got := range ace.Explicit {
			if _, managed := want[action]; !managed && got != workitemqueryPermissionNotSet {
				missing = append(missing, action)
			}
		}
	}
	sort.Strings(missing)
	return missing
}

// workitemqueryPermissionsWait polls until the ACE of the principal shows every wanted
// permission, because a read straight after a write can still return the old ACE. It
// fails with the actions that never showed when the timeout passes or the context ends.
func workitemqueryPermissionsWait(ctx context.Context, c *client.AggregatedClient, sn *securityhelper.SecurityNamespace, principal string,
	want map[string]string, dropUnmanaged bool, timeout, interval time.Duration,
) (*workitemqueryPermissionsACE, error) {
	pollCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		ace, err := workitemqueryPermissionsReadACE(pollCtx, c, sn, principal)
		if err != nil {
			return nil, fmt.Errorf("polling permissions: %w", err)
		}
		if !ace.PrincipalFound {
			return nil, fmt.Errorf("polling permissions: the service knows no identity for principal %q", principal)
		}
		missing := workitemqueryPermissionsUnsynced(ace, want, dropUnmanaged)
		if len(missing) == 0 {
			return ace, nil
		}
		select {
		case <-pollCtx.Done():
			return nil, fmt.Errorf("timed out after %s waiting for the service to show the permissions that were written (not yet visible: %s)",
				timeout, strings.Join(missing, ", "))
		case <-time.After(interval):
		}
	}
}

// applyPermissions writes the planned permissions, waits until the service reports them,
// and fills the ID and the computed attributes from what it reported.
func (r *workitemqueryPermissionsFrameworkResource) applyPermissions(ctx context.Context, model *workitemqueryPermissionsModel, timeout time.Duration) error {
	sn, err := newWorkItemQueryPermissionsNamespaceForPath(ctx, r.client, model.ProjectID.ValueString(), model.Path.ValueString())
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
	want := make(map[string]string, len(configPerms))
	for k, v := range configPerms {
		permMap[securityhelper.ActionName(k)] = securityhelper.PermissionType(strings.ToLower(v))
		want[k] = strings.ToLower(v)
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
	ace, err := workitemqueryPermissionsWait(ctx, r.client, sn, principal, want, replace, timeout, workitemqueryPermissionsPollInterval)
	if err != nil {
		return err
	}
	model.ID = types.StringValue(fmt.Sprintf("%s/%s", sn.GetToken(), principal))
	if diags := workitemqueryPermissionsSetComputed(ctx, model, ace); diags.HasError() {
		return fmt.Errorf("reading permissions back: %v", diags)
	}
	return nil
}
