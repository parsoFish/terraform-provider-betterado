package memberentitlementmanagement

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// groupEntitlementProjectModel is one element of the project_entitlements set.
type groupEntitlementProjectModel struct {
	ProjectID                  types.String `tfsdk:"project_id"`
	ProjectName                types.String `tfsdk:"project_name"`
	GroupType                  types.String `tfsdk:"group_type"`
	GroupDisplayName           types.String `tfsdk:"group_display_name"`
	TeamIDs                    types.Set    `tfsdk:"team_ids"`
	TeamNames                  types.Set    `tfsdk:"team_names"`
	AssignmentSource           types.String `tfsdk:"assignment_source"`
	ProjectPermissionInherited types.String `tfsdk:"project_permission_inherited"`
}

// groupEntitlementProjectAttrTypes is the object type of a project_entitlements element.
func groupEntitlementProjectAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"project_id":                   types.StringType,
		"project_name":                 types.StringType,
		"group_type":                   types.StringType,
		"group_display_name":           types.StringType,
		"team_ids":                     types.SetType{ElemType: types.StringType},
		"team_names":                   types.SetType{ElemType: types.StringType},
		"assignment_source":            types.StringType,
		"project_permission_inherited": types.StringType,
	}
}

// ── Expand ────────────────────────────────────────────────────────────────────

// expandGroupEntitlementFramework builds the request body of an add (create) call.
func expandGroupEntitlementFramework(ctx context.Context, model *groupEntitlementModel, accountLicenseType, licensingSource string) (*memberentitlementmanagement.GroupEntitlement, error) {
	alt, err := converter.AccountLicenseType(accountLicenseType)
	if err != nil {
		return nil, err
	}
	ls, err := converter.AccountLicensingSource(licensingSource)
	if err != nil {
		return nil, err
	}

	origin := model.Origin.ValueString()
	originID := model.OriginID.ValueString()
	displayName := model.DisplayName.ValueString()

	level := &licensing.AccessLevel{
		AccountLicenseType: alt,
		LicensingSource:    ls,
	}
	if msdn := groupEntitlementKnownString(model.MsdnLicenseType); msdn != "" {
		mt := licensing.MsdnLicenseType(msdn)
		level.MsdnLicenseType = &mt
	}

	group := &graph.GraphGroup{
		Origin:      &origin,
		OriginId:    &originID,
		DisplayName: &displayName,
		SubjectKind: converter.String("group"),
	}
	if desc := groupEntitlementKnownString(model.Description); desc != "" {
		group.Description = &desc
	}

	projects, err := groupEntitlementExpandProjects(ctx, model.ProjectEntitlements)
	if err != nil {
		return nil, err
	}

	ge := &memberentitlementmanagement.GroupEntitlement{LicenseRule: level, Group: group}
	if len(projects) > 0 {
		ge.ProjectEntitlements = &projects
	}
	return ge, nil
}

// groupEntitlementKnownString returns the string value, or "" when null or unknown.
func groupEntitlementKnownString(v types.String) string {
	if v.IsNull() || v.IsUnknown() {
		return ""
	}
	return v.ValueString()
}

// groupEntitlementProjectModels decodes the project_entitlements set; it is
// empty when the set is null or unknown.
func groupEntitlementProjectModels(ctx context.Context, set types.Set) ([]groupEntitlementProjectModel, error) {
	if set.IsNull() || set.IsUnknown() {
		return nil, nil
	}
	var elems []groupEntitlementProjectModel
	if diags := set.ElementsAs(ctx, &elems, false); diags.HasError() {
		return nil, fmt.Errorf("reading project_entitlements: %s", groupEntitlementDiagText(diags))
	}
	return elems, nil
}

func groupEntitlementDiagText(diags diag.Diagnostics) string {
	parts := make([]string, 0, len(diags))
	for _, d := range diags {
		parts = append(parts, d.Summary()+": "+d.Detail())
	}
	return strings.Join(parts, "; ")
}

func groupEntitlementExpandProjects(ctx context.Context, set types.Set) ([]memberentitlementmanagement.ProjectEntitlement, error) {
	elems, err := groupEntitlementProjectModels(ctx, set)
	if err != nil {
		return nil, err
	}
	out := make([]memberentitlementmanagement.ProjectEntitlement, 0, len(elems))
	for _, e := range elems {
		pe, err := groupEntitlementExpandProject(ctx, e)
		if err != nil {
			return nil, err
		}
		out = append(out, pe)
	}
	return out, nil
}

func groupEntitlementExpandProject(ctx context.Context, e groupEntitlementProjectModel) (memberentitlementmanagement.ProjectEntitlement, error) {
	projectID, err := uuid.Parse(e.ProjectID.ValueString())
	if err != nil {
		return memberentitlementmanagement.ProjectEntitlement{}, fmt.Errorf("project_entitlements.project_id %q is not a UUID: %w", e.ProjectID.ValueString(), err)
	}
	groupType := memberentitlementmanagement.GroupType(e.GroupType.ValueString())
	pe := memberentitlementmanagement.ProjectEntitlement{
		ProjectRef: &memberentitlementmanagement.ProjectRef{Id: &projectID},
		Group:      &memberentitlementmanagement.Group{GroupType: &groupType},
	}
	if !e.TeamIDs.IsNull() && !e.TeamIDs.IsUnknown() {
		var ids []string
		if diags := e.TeamIDs.ElementsAs(ctx, &ids, false); diags.HasError() {
			return pe, fmt.Errorf("reading project_entitlements.team_ids: %s", groupEntitlementDiagText(diags))
		}
		refs := make([]memberentitlementmanagement.TeamRef, 0, len(ids))
		for _, raw := range ids {
			teamID, err := uuid.Parse(raw)
			if err != nil {
				return pe, fmt.Errorf("project_entitlements.team_ids value %q is not a UUID: %w", raw, err)
			}
			id := teamID
			refs = append(refs, memberentitlementmanagement.TeamRef{Id: &id})
		}
		if len(refs) > 0 {
			pe.TeamRefs = &refs
		}
	}
	return pe, nil
}

// ── Update patch ──────────────────────────────────────────────────────────────

// groupEntitlementUpdateOps lists the JSON-patch operations that move the
// service from the prior state to the plan. The licence rule lives under
// /licenseRule on a group entitlement (a group payload has no accessLevel).
// Project placement is added per project and removed by project id.
func groupEntitlementUpdateOps(ctx context.Context, plan, state *groupEntitlementModel) ([]webapi.JsonPatchOperation, error) {
	var ops []webapi.JsonPatchOperation

	if groupEntitlementLicenseChanged(plan, state) {
		alt, err := converter.AccountLicenseType(plan.AccountLicenseType.ValueString())
		if err != nil {
			return nil, fmt.Errorf("invalid account_license_type: %w", err)
		}
		ls, err := converter.AccountLicensingSource(plan.LicensingSource.ValueString())
		if err != nil {
			return nil, fmt.Errorf("invalid licensing_source: %w", err)
		}
		value := map[string]string{
			"accountLicenseType": string(*alt),
			"licensingSource":    string(*ls),
		}
		if msdn := groupEntitlementKnownString(plan.MsdnLicenseType); msdn != "" {
			value["msdnLicenseType"] = msdn
		}
		ops = append(ops, webapi.JsonPatchOperation{
			Op:    &webapi.OperationValues.Replace,
			Path:  converter.String("/licenseRule"),
			Value: value,
		})
	}

	projectOps, err := groupEntitlementProjectOps(ctx, plan, state)
	if err != nil {
		return nil, err
	}
	return append(ops, projectOps...), nil
}

func groupEntitlementLicenseChanged(plan, state *groupEntitlementModel) bool {
	if !groupEntitlementSameLicenseType(plan.AccountLicenseType.ValueString(), state.AccountLicenseType.ValueString()) {
		return true
	}
	if !strings.EqualFold(plan.LicensingSource.ValueString(), state.LicensingSource.ValueString()) {
		return true
	}
	msdn := groupEntitlementKnownString(plan.MsdnLicenseType)
	return msdn != "" && !strings.EqualFold(msdn, groupEntitlementKnownString(state.MsdnLicenseType))
}

// groupEntitlementSameLicenseType compares two licence-type spellings after
// resolving aliases and case ("basic" and "Express" are both "express").
func groupEntitlementSameLicenseType(a, b string) bool {
	ca, errA := converter.AccountLicenseType(a)
	cb, errB := converter.AccountLicenseType(b)
	if errA != nil || errB != nil {
		return a == b
	}
	return *ca == *cb
}

func groupEntitlementProjectOps(ctx context.Context, plan, state *groupEntitlementModel) ([]webapi.JsonPatchOperation, error) {
	if plan.ProjectEntitlements.IsNull() || plan.ProjectEntitlements.IsUnknown() {
		return nil, nil
	}
	want, err := groupEntitlementProjectModels(ctx, plan.ProjectEntitlements)
	if err != nil {
		return nil, err
	}
	have, err := groupEntitlementProjectModels(ctx, state.ProjectEntitlements)
	if err != nil {
		return nil, err
	}
	haveByProject := make(map[string]groupEntitlementProjectModel, len(have))
	for _, h := range have {
		haveByProject[strings.ToLower(h.ProjectID.ValueString())] = h
	}

	var ops []webapi.JsonPatchOperation
	wantProjects := make(map[string]struct{}, len(want))
	for _, w := range want {
		key := strings.ToLower(w.ProjectID.ValueString())
		wantProjects[key] = struct{}{}
		if h, ok := haveByProject[key]; ok && groupEntitlementSameProjectPlacement(ctx, w, h) {
			continue
		}
		pe, err := groupEntitlementExpandProject(ctx, w)
		if err != nil {
			return nil, err
		}
		ops = append(ops, webapi.JsonPatchOperation{
			Op:    &webapi.OperationValues.Add,
			Path:  converter.String("/projectEntitlements"),
			Value: pe,
		})
	}

	removed := make([]string, 0)
	for key := range haveByProject {
		if _, ok := wantProjects[key]; !ok {
			removed = append(removed, key)
		}
	}
	sort.Strings(removed)
	for _, key := range removed {
		ops = append(ops, webapi.JsonPatchOperation{
			Op:   &webapi.OperationValues.Remove,
			Path: converter.String("/projectEntitlements/" + key),
		})
	}
	return ops, nil
}

// groupEntitlementSameProjectPlacement is true when the planned element asks
// for what the state already holds: the same group type and, when the plan
// names teams, the same team ids.
func groupEntitlementSameProjectPlacement(ctx context.Context, want, have groupEntitlementProjectModel) bool {
	if want.GroupType.ValueString() != have.GroupType.ValueString() {
		return false
	}
	if want.TeamIDs.IsNull() || want.TeamIDs.IsUnknown() {
		return true
	}
	return groupEntitlementSameStringSet(ctx, want.TeamIDs, have.TeamIDs)
}

func groupEntitlementSameStringSet(ctx context.Context, a, b types.Set) bool {
	as, bs := groupEntitlementStrings(ctx, a), groupEntitlementStrings(ctx, b)
	if len(as) != len(bs) {
		return false
	}
	for i := range as {
		if as[i] != bs[i] {
			return false
		}
	}
	return true
}

func groupEntitlementStrings(ctx context.Context, set types.Set) []string {
	if set.IsNull() || set.IsUnknown() {
		return nil
	}
	var out []string
	if diags := set.ElementsAs(ctx, &out, false); diags.HasError() {
		return nil
	}
	for i := range out {
		out[i] = strings.ToLower(out[i])
	}
	sort.Strings(out)
	return out
}

// ── Flatten ───────────────────────────────────────────────────────────────────

// geSetString stores p in dst; when the service omits the value an unknown
// planned value becomes null and a known one is left as configured.
func geSetString(dst *types.String, p *string) {
	switch {
	case p != nil:
		*dst = types.StringValue(*p)
	case dst.IsUnknown():
		*dst = types.StringNull()
	}
}

// geKeepEquivalent keeps the configured spelling when it means the same as the
// service's value (case, alias), so a configuration such as "Basic" does not
// come back as "express" and fail with "inconsistent result after apply".
func geKeepEquivalent(current types.String, api string, equal func(current, api string) bool) types.String {
	if !current.IsNull() && !current.IsUnknown() && equal(current.ValueString(), api) {
		return current
	}
	return types.StringValue(api)
}

func geLicenseTypeEquivalent(current, api string) bool {
	return groupEntitlementSameLicenseType(current, api)
}

func geFoldEquivalent(current, api string) bool { return strings.EqualFold(current, api) }

// flattenGroupEntitlementFramework copies a service group entitlement into the
// model. Every computed attribute is set (null when the service omits it) so
// no unknown survives an apply.
func flattenGroupEntitlementFramework(model *groupEntitlementModel, ge *memberentitlementmanagement.GroupEntitlement) diag.Diagnostics {
	var diags diag.Diagnostics

	isDeleted := false
	if g := ge.Group; g != nil {
		geSetString(&model.Descriptor, g.Descriptor)
		geSetString(&model.Origin, g.Origin)
		geSetString(&model.OriginID, g.OriginId)
		geSetString(&model.PrincipalName, g.PrincipalName)
		geSetString(&model.DisplayName, g.DisplayName)
		geSetString(&model.Description, g.Description)
		geSetString(&model.SubjectKind, g.SubjectKind)
		geSetString(&model.Domain, g.Domain)
		geSetString(&model.MailAddress, g.MailAddress)
		if g.IsDeleted != nil {
			isDeleted = *g.IsDeleted
		}
	} else {
		for _, s := range []*types.String{&model.Descriptor, &model.PrincipalName, &model.Description, &model.SubjectKind, &model.Domain, &model.MailAddress} {
			geSetString(s, nil)
		}
	}
	model.IsDeleted = types.BoolValue(isDeleted)

	flattenGroupEntitlementLicense(model, ge.LicenseRule)

	status := (*string)(nil)
	if ge.Status != nil {
		s := string(*ge.Status)
		status = &s
	}
	model.Status = types.StringPointerValue(status)
	model.LastExecuted = types.StringNull()
	if ge.LastExecuted != nil {
		model.LastExecuted = types.StringValue(ge.LastExecuted.Time.UTC().Format(time.RFC3339Nano))
	}

	projects, d := groupEntitlementFlattenProjects(ge.ProjectEntitlements)
	diags.Append(d...)
	model.ProjectEntitlements = projects
	return diags
}

func flattenGroupEntitlementLicense(model *groupEntitlementModel, lr *licensing.AccessLevel) {
	if lr == nil {
		model.AssignmentSource = types.StringNull()
		model.LicenseDisplayName = types.StringNull()
		model.LicenseStatus = types.StringNull()
		model.LicenseStatusMessage = types.StringNull()
		model.GitHubLicenseType = types.StringNull()
		geSetString(&model.MsdnLicenseType, nil)
		return
	}
	if lr.AccountLicenseType != nil {
		model.AccountLicenseType = geKeepEquivalent(model.AccountLicenseType, string(*lr.AccountLicenseType), geLicenseTypeEquivalent)
	}
	if lr.LicensingSource != nil {
		model.LicensingSource = geKeepEquivalent(model.LicensingSource, strings.ToLower(string(*lr.LicensingSource)), geFoldEquivalent)
	}
	if lr.MsdnLicenseType != nil {
		model.MsdnLicenseType = geKeepEquivalent(model.MsdnLicenseType, string(*lr.MsdnLicenseType), geFoldEquivalent)
	} else {
		geSetString(&model.MsdnLicenseType, nil)
	}
	model.AssignmentSource = types.StringNull()
	if lr.AssignmentSource != nil {
		model.AssignmentSource = types.StringValue(string(*lr.AssignmentSource))
	}
	model.LicenseDisplayName = types.StringPointerValue(lr.LicenseDisplayName)
	model.LicenseStatus = types.StringNull()
	if lr.Status != nil {
		model.LicenseStatus = types.StringValue(string(*lr.Status))
	}
	model.LicenseStatusMessage = types.StringPointerValue(lr.StatusMessage)
	model.GitHubLicenseType = types.StringNull()
	if lr.GitHubLicenseType != nil {
		model.GitHubLicenseType = types.StringValue(string(*lr.GitHubLicenseType))
	}
}

func groupEntitlementFlattenProjects(in *[]memberentitlementmanagement.ProjectEntitlement) (types.Set, diag.Diagnostics) {
	objType := types.ObjectType{AttrTypes: groupEntitlementProjectAttrTypes()}
	var diags diag.Diagnostics
	elems := []attr.Value{}
	if in != nil {
		for _, pe := range *in {
			obj, d := groupEntitlementFlattenProject(pe)
			diags.Append(d...)
			elems = append(elems, obj)
		}
	}
	set, d := types.SetValue(objType, elems)
	diags.Append(d...)
	return set, diags
}

func groupEntitlementFlattenProject(pe memberentitlementmanagement.ProjectEntitlement) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	projectID, projectName := types.StringNull(), types.StringNull()
	if pe.ProjectRef != nil {
		if pe.ProjectRef.Id != nil {
			projectID = types.StringValue(pe.ProjectRef.Id.String())
		}
		projectName = types.StringPointerValue(pe.ProjectRef.Name)
	}
	groupType, groupName := types.StringNull(), types.StringNull()
	if pe.Group != nil {
		if pe.Group.GroupType != nil {
			groupType = types.StringValue(string(*pe.Group.GroupType))
		}
		groupName = types.StringPointerValue(pe.Group.DisplayName)
	}
	teamIDs, teamNames := []attr.Value{}, []attr.Value{}
	if pe.TeamRefs != nil {
		for _, t := range *pe.TeamRefs {
			if t.Id != nil {
				teamIDs = append(teamIDs, types.StringValue(t.Id.String()))
			}
			if t.Name != nil {
				teamNames = append(teamNames, types.StringValue(*t.Name))
			}
		}
	}
	idSet, d := types.SetValue(types.StringType, teamIDs)
	diags.Append(d...)
	nameSet, d := types.SetValue(types.StringType, teamNames)
	diags.Append(d...)

	assignment := types.StringNull()
	if pe.AssignmentSource != nil {
		assignment = types.StringValue(string(*pe.AssignmentSource))
	}
	inherited := types.StringNull()
	if pe.ProjectPermissionInherited != nil {
		inherited = types.StringValue(string(*pe.ProjectPermissionInherited))
	}
	obj, d := types.ObjectValue(groupEntitlementProjectAttrTypes(), map[string]attr.Value{
		"project_id":                   projectID,
		"project_name":                 projectName,
		"group_type":                   groupType,
		"group_display_name":           groupName,
		"team_ids":                     idSet,
		"team_names":                   nameSet,
		"assignment_source":            assignment,
		"project_permission_inherited": inherited,
	})
	diags.Append(d...)
	return obj, diags
}
