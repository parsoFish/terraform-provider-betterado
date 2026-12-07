package permissions

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// buildDefinitionPermissionsPollInterval is how often the sync loop re-reads the ACL after a write.
var buildDefinitionPermissionsPollInterval = 5 * time.Second

// buildDefinitionPermissionsToken derives the ACL token of a build definition from the
// definition itself (its folder is part of the token). The error of a failed lookup is
// returned as the SDK gave it, so callers can tell "the definition is gone" from a
// failure with utils.ResponseWasNotFound.
func buildDefinitionPermissionsToken(ctx context.Context, c *client.AggregatedClient, projectID, buildDefinitionID string) (string, error) {
	definitionID, err := strconv.Atoi(buildDefinitionID)
	if err != nil {
		return "", fmt.Errorf("failed to parse build_definition_id %q as integer: %w", buildDefinitionID, err)
	}
	definition, err := c.BuildClient.GetDefinition(ctx, build.GetDefinitionArgs{
		Project:      converter.String(projectID),
		DefinitionId: converter.Int(definitionID),
	})
	if err != nil {
		return "", err
	}
	if definition == nil {
		return "", fmt.Errorf("build definition %d returned no data", definitionID)
	}
	if definition.Path != nil && *definition.Path != "\\" {
		return fmt.Sprintf("%s/%s/%d", projectID, transformPath(*definition.Path), definitionID), nil
	}
	return fmt.Sprintf("%s/%d", projectID, definitionID), nil
}

// waitForBuildDefinitionPermissionsToken is buildDefinitionPermissionsToken for a
// definition that was created a moment ago: the service can still answer 404 for it,
// so a 404 is retried until the timeout passes. Any other failure is returned at once.
func waitForBuildDefinitionPermissionsToken(ctx context.Context, c *client.AggregatedClient, projectID, buildDefinitionID string, timeout, interval time.Duration) (string, error) {
	pollCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		token, err := buildDefinitionPermissionsToken(pollCtx, c, projectID, buildDefinitionID)
		if err == nil || !utils.ResponseWasNotFound(err) {
			return token, err
		}
		select {
		case <-pollCtx.Done():
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", fmt.Errorf("build definition %s was still not found after %s: %w", buildDefinitionID, timeout, err)
		case <-time.After(interval):
		}
	}
}

// newBuildDefinitionPermissionsNamespace builds the Build security namespace for a token.
func newBuildDefinitionPermissionsNamespace(c *client.AggregatedClient, token string) (*securityhelper.SecurityNamespace, error) {
	return securityhelper.NewSecurityNamespace(
		nil,
		c,
		securityhelper.SecurityNamespaceIDValues.Build,
		func(_ *sdkschema.ResourceData, _ *client.AggregatedClient) (string, error) {
			return token, nil
		},
	)
}

// applyPermissions writes the planned permissions, waits until the service reports
// them, and fills the ID and the computed attributes from what it reported.
func (r *buildDefinitionPermissionsFrameworkResource) applyPermissions(ctx context.Context, model *buildDefinitionPermissionsModel, timeout time.Duration) error {
	token, err := waitForBuildDefinitionPermissionsToken(ctx, r.client, model.ProjectID.ValueString(), model.BuildDefinitionID.ValueString(), timeout, buildDefinitionPermissionsPollInterval)
	if err != nil {
		return fmt.Errorf("getting build definition: %w", err)
	}
	sn, err := newBuildDefinitionPermissionsNamespace(r.client, token)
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
	details, err := waitForBuildDefinitionPermissions(ctx, sn, principal, permMap, replace, timeout, buildDefinitionPermissionsPollInterval)
	if err != nil {
		return err
	}
	model.ID = types.StringValue(fmt.Sprintf("%s/%s", sn.GetToken(), principal))
	if diags := buildDefinitionPermissionsSetComputed(ctx, model, details); diags.HasError() {
		return fmt.Errorf("reading permissions back: %v", diags)
	}
	return nil
}

// waitForBuildDefinitionPermissions polls until the ACE of the principal shows every
// wanted permission, because a read straight after a write can still return the old
// ACE. It fails with the permissions that never showed when the timeout passes.
func waitForBuildDefinitionPermissions(ctx context.Context, sn *securityhelper.SecurityNamespace, principal string,
	want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool, timeout, interval time.Duration,
) (*securityhelper.PrincipalACEDetails, error) {
	pollCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		details, err := sn.GetPrincipalACEDetails(principal)
		if err != nil {
			return nil, fmt.Errorf("polling permissions: %w", err)
		}
		missing := buildDefinitionPermissionsUnsynced(details, want, dropUnmanaged)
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

// buildDefinitionPermissionsUnsynced names the permissions the ACE does not show as
// wanted yet. With dropUnmanaged every permission that is not wanted must also show
// as not set.
func buildDefinitionPermissionsUnsynced(details *securityhelper.PrincipalACEDetails, want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool) []string {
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

// buildDefinitionPermissionsSetManaged sets the permissions in state to what the
// service reports for the named keys (a value that only differs in letter case from
// the one already held is kept, so "Allow" in config does not diff against "allow"),
// then the computed attributes.
func buildDefinitionPermissionsSetManaged(ctx context.Context, model *buildDefinitionPermissionsModel, details *securityhelper.PrincipalACEDetails, keys map[string]string) diag.Diagnostics {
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
	return buildDefinitionPermissionsSetComputed(ctx, model, details)
}

// buildDefinitionPermissionsSetComputed fills the computed attributes from the ACL details.
func buildDefinitionPermissionsSetComputed(ctx context.Context, model *buildDefinitionPermissionsModel, details *securityhelper.PrincipalACEDetails) diag.Diagnostics {
	var diags diag.Diagnostics
	model.InheritPermissions = types.BoolNull()
	if details.InheritPermissions != nil {
		model.InheritPermissions = types.BoolValue(*details.InheritPermissions)
	}
	var d diag.Diagnostics
	model.EffectivePermissions, d = buildDefinitionPermissionsMap(ctx, details.Effective)
	diags.Append(d...)
	model.InheritedPermissions, d = buildDefinitionPermissionsMap(ctx, details.Inherited)
	diags.Append(d...)
	return diags
}

// buildDefinitionPermissionsMap turns permissions into a string map; nil (the service
// did not return them) is a null map.
func buildDefinitionPermissionsMap(ctx context.Context, perms map[securityhelper.ActionName]securityhelper.PermissionType) (types.Map, diag.Diagnostics) {
	if perms == nil {
		return types.MapNull(types.StringType), nil
	}
	out := make(map[string]string, len(perms))
	for action, perm := range perms {
		out[string(action)] = string(perm)
	}
	return types.MapValueFrom(ctx, types.StringType, out)
}

// parseBuildDefinitionPermissionsID splits "<acl token>/<principal>" at the last
// slash (the token holds slashes) and takes the project and the build definition out
// of the token: "<project>/[<folder>/...]<definition id>".
func parseBuildDefinitionPermissionsID(id string) (projectID, buildDefinitionID, principal string, err error) {
	cut := strings.LastIndex(id, "/")
	if cut <= 0 || cut == len(id)-1 {
		return "", "", "", fmt.Errorf("import ID %q must be \"<acl token>/<principal>\"", id)
	}
	token, principal := id[:cut], id[cut+1:]
	segments := strings.Split(token, "/")
	if len(segments) < 2 {
		return "", "", "", fmt.Errorf("the token %q in import ID %q must be \"<project id>/[<folder>/]<build definition id>\"", token, id)
	}
	projectID, buildDefinitionID = segments[0], segments[len(segments)-1]
	if !buildDefinitionPermissionsUUIDRegex.MatchString(projectID) {
		return "", "", "", fmt.Errorf("the token %q in import ID %q must start with the project UUID", token, id)
	}
	if n, convErr := strconv.Atoi(buildDefinitionID); convErr != nil || n <= 0 {
		return "", "", "", fmt.Errorf("the token %q in import ID %q must end with the numeric build definition id", token, id)
	}
	return projectID, buildDefinitionID, principal, nil
}
