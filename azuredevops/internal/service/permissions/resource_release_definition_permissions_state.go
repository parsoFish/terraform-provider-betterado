package permissions

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

var releaseDefinitionPermissionsProjectID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// releaseDefinitionPermissionsEntry returns the principal's entry on the ACL. When the
// ACL carries exactly one entry (the query is narrowed to the principal) that entry is
// the principal's even if the service wrote its descriptor in another form.
func releaseDefinitionPermissionsEntry(info *securityhelper.ACLInfo, principal string) (securityhelper.PrincipalACEInfo, bool) {
	if info == nil {
		return securityhelper.PrincipalACEInfo{}, false
	}
	for _, entry := range info.Principals {
		if strings.EqualFold(entry.SubjectDescriptor, principal) {
			return entry, true
		}
	}
	if len(info.Principals) == 1 {
		return info.Principals[0], true
	}
	return securityhelper.PrincipalACEInfo{}, false
}

// releaseDefinitionPermissionsFlatten sets permissions, inherit_permissions,
// effective_permissions and inherited_permissions on model from the ACL. Only the
// permissions the model declares are reported, and a value the service reports in
// another case than the one declared keeps the declared case, so `Allow` in the
// configuration does not differ from `allow` on the service.
func releaseDefinitionPermissionsFlatten(ctx context.Context, model *releaseDefinitionPermissionsModel, info *securityhelper.ACLInfo) diag.Diagnostics {
	var diags diag.Diagnostics

	declared := map[string]string{}
	diags.Append(model.Permissions.ElementsAs(ctx, &declared, false)...)
	if diags.HasError() {
		return diags
	}

	entry, _ := releaseDefinitionPermissionsEntry(info, model.Principal.ValueString())

	explicit := make(map[string]string, len(declared))
	for action, want := range declared {
		got, ok := entry.Explicit[securityhelper.ActionName(action)]
		if !ok {
			// The service no longer reports the action, so nothing is set on it.
			got = securityhelper.PermissionTypeValues.NotSet
		}
		explicit[action] = releaseDefinitionPermissionsKeepCase(want, string(got))
	}
	permMap, d := types.MapValueFrom(ctx, types.StringType, explicit)
	diags.Append(d...)

	effective, d := releaseDefinitionPermissionsDeclaredMap(ctx, declared, entry.Effective)
	diags.Append(d...)
	inherited, d := releaseDefinitionPermissionsDeclaredMap(ctx, declared, entry.Inherited)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}

	model.Permissions = permMap
	model.EffectivePerms = effective
	model.InheritedPerms = inherited
	if info == nil {
		model.InheritPermissions = types.BoolNull()
	} else {
		model.InheritPermissions = types.BoolValue(info.InheritPermissions)
	}
	return diags
}

// releaseDefinitionPermissionsKeepCase returns declared when it equals reported
// ignoring case, and reported otherwise.
func releaseDefinitionPermissionsKeepCase(declared, reported string) string {
	if strings.EqualFold(declared, reported) {
		return declared
	}
	return reported
}

// releaseDefinitionPermissionsDeclaredMap narrows a permission map to the declared
// actions. A nil source (the service sent no extended information) is a null map.
func releaseDefinitionPermissionsDeclaredMap(ctx context.Context, declared map[string]string, source map[securityhelper.ActionName]securityhelper.PermissionType) (types.Map, diag.Diagnostics) {
	if source == nil {
		return types.MapNull(types.StringType), nil
	}
	out := make(map[string]string, len(declared))
	for action := range declared {
		if value, ok := source[securityhelper.ActionName(action)]; ok {
			out[action] = string(value)
		}
	}
	return types.MapValueFrom(ctx, types.StringType, out)
}

// releaseDefinitionPermissionsParseID splits `<token>/<principal>`. The token holds
// slashes itself (`<project id>` or `<project id>/<release definition id>`), so the
// principal is what follows the last one.
func releaseDefinitionPermissionsParseID(id string) (projectID string, definitionID *int64, principal string, err error) {
	cut := strings.LastIndex(id, "/")
	if cut <= 0 || cut == len(id)-1 {
		return "", nil, "", fmt.Errorf("unexpected ID format (%q), expected: <project id>[/<release definition id>]/<principal>", id)
	}
	token, principal := id[:cut], id[cut+1:]

	parts := strings.Split(token, "/")
	if len(parts) > 2 || !releaseDefinitionPermissionsProjectID.MatchString(parts[0]) {
		return "", nil, "", fmt.Errorf("the token part of %q must be <project id> or <project id>/<release definition id>", id)
	}
	if len(parts) == 2 {
		n, convErr := strconv.ParseInt(parts[1], 10, 64)
		if convErr != nil || n <= 0 {
			return "", nil, "", fmt.Errorf("the release definition id in %q is not a positive number", id)
		}
		definitionID = &n
	}
	return parts[0], definitionID, principal, nil
}

// ImportState adopts the entry a principal already holds on a release definition (or on
// the project, when the ID names no definition). The ID is `<token>/<principal>`, the
// `id` attribute. Every permission the entry sets, allow or deny, becomes a managed one;
// permissions that are not set are left out, so list them as `notset` only if they
// should be cleared.
func (r *releaseDefinitionPermissionsFrameworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_definition_permissions ImportState: provider client not configured")
		return
	}

	projectID, definitionID, principal, err := releaseDefinitionPermissionsParseID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}

	model := releaseDefinitionPermissionsModel{
		ProjectID: types.StringValue(projectID),
		Principal: types.StringValue(principal),
		Replace:   types.BoolValue(true),
		Timeouts: timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{
			"create": types.StringType,
			"update": types.StringType,
		})},
		ReleaseDefinitionID: types.Int64Null(),
	}
	if definitionID != nil {
		model.ReleaseDefinitionID = types.Int64Value(*definitionID)
	}

	sn, err := r.newSecurityNamespace(&model)
	if err != nil {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("creating security namespace: %s", err))
		return
	}
	info, err := sn.GetPrincipalACLInfo(&[]string{principal})
	if err != nil {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	entry, found := releaseDefinitionPermissionsEntry(info, principal)
	set := map[string]string{}
	for action, value := range entry.Explicit {
		if value != securityhelper.PermissionTypeValues.NotSet {
			set[string(action)] = string(value)
		}
	}
	if !found || len(set) == 0 {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("principal %q holds no permissions on token %q: nothing to import", principal, sn.GetToken()))
		return
	}

	permMap, diags := types.MapValueFrom(ctx, types.StringType, set)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.Permissions = permMap
	model.ID = types.StringValue(req.ID)
	resp.Diagnostics.Append(releaseDefinitionPermissionsFlatten(ctx, &model, info)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
