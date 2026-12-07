package memberentitlementmanagement

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// userEntitlementModel is the Terraform model shared by the
// betterado_user_entitlement resource and data source.
type userEntitlementModel struct {
	ID                  types.String `tfsdk:"id"`
	PrincipalName       types.String `tfsdk:"principal_name"`
	OriginID            types.String `tfsdk:"origin_id"`
	Origin              types.String `tfsdk:"origin"`
	AccountLicenseType  types.String `tfsdk:"account_license_type"`
	LicensingSource     types.String `tfsdk:"licensing_source"`
	MsdnLicenseType     types.String `tfsdk:"msdn_license_type"`
	GitHubLicenseType   types.String `tfsdk:"github_license_type"`
	Descriptor          types.String `tfsdk:"descriptor"`
	DisplayName         types.String `tfsdk:"display_name"`
	SubjectKind         types.String `tfsdk:"subject_kind"`
	Domain              types.String `tfsdk:"domain"`
	MailAddress         types.String `tfsdk:"mail_address"`
	DirectoryAlias      types.String `tfsdk:"directory_alias"`
	MetaType            types.String `tfsdk:"meta_type"`
	IsDeletedInOrigin   types.Bool   `tfsdk:"is_deleted_in_origin"`
	DateCreated         types.String `tfsdk:"date_created"`
	LastAccessedDate    types.String `tfsdk:"last_accessed_date"`
	AssignmentSource    types.String `tfsdk:"assignment_source"`
	LicenseDisplayName  types.String `tfsdk:"license_display_name"`
	LicenseStatus       types.String `tfsdk:"license_status"`
	LicenseStatusMsg    types.String `tfsdk:"license_status_message"`
	GroupAssignments    types.List   `tfsdk:"group_assignments"`
	ProjectEntitlements types.List   `tfsdk:"project_entitlements"`
	AccountEntitlement  types.Object `tfsdk:"account_entitlement"`
}

// userEntitlementProjectModel is one element of project_entitlements.
type userEntitlementProjectModel struct {
	ProjectID                  types.String `tfsdk:"project_id"`
	ProjectName                types.String `tfsdk:"project_name"`
	GroupType                  types.String `tfsdk:"group_type"`
	GroupDisplayName           types.String `tfsdk:"group_display_name"`
	TeamIDs                    types.Set    `tfsdk:"team_ids"`
	TeamNames                  types.Set    `tfsdk:"team_names"`
	AssignmentSource           types.String `tfsdk:"assignment_source"`
	ProjectPermissionInherited types.String `tfsdk:"project_permission_inherited"`
}

// userEntitlementGroupModel is one element of group_assignments.
type userEntitlementGroupModel struct {
	ID          types.String `tfsdk:"id"`
	DisplayName types.String `tfsdk:"display_name"`
	Origin      types.String `tfsdk:"origin"`
	OriginID    types.String `tfsdk:"origin_id"`
	Descriptor  types.String `tfsdk:"descriptor"`
	Status      types.String `tfsdk:"status"`
}

var userEntitlementStringSet = types.SetType{ElemType: types.StringType}

var userEntitlementProjectAttrTypes = map[string]attr.Type{
	"project_id":                   types.StringType,
	"project_name":                 types.StringType,
	"group_type":                   types.StringType,
	"group_display_name":           types.StringType,
	"team_ids":                     userEntitlementStringSet,
	"team_names":                   userEntitlementStringSet,
	"assignment_source":            types.StringType,
	"project_permission_inherited": types.StringType,
}

var userEntitlementGroupAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"display_name": types.StringType,
	"origin":       types.StringType,
	"origin_id":    types.StringType,
	"descriptor":   types.StringType,
	"status":       types.StringType,
}

// ── Schema default ────────────────────────────────────────────────────────────

// userEntitlementStaticDefault is a defaults.String that always returns a fixed value.
type userEntitlementStaticDefault struct{ value string }

func userEntitlementStringDefault(v string) defaults.String {
	return userEntitlementStaticDefault{value: v}
}

func (s userEntitlementStaticDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", s.value)
}

func (s userEntitlementStaticDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to `%s`", s.value)
}

func (s userEntitlementStaticDefault) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(s.value)
}

// ── Small value helpers ───────────────────────────────────────────────────────

func userEntitlementString(p *string) types.String {
	if p == nil {
		return types.StringNull()
	}
	return types.StringValue(*p)
}

// userEntitlementStringOrPrior returns the API value, or the prior value when
// the API omitted the field and the prior value is known.
func userEntitlementStringOrPrior(p *string, prior types.String) types.String {
	if p != nil {
		return types.StringValue(*p)
	}
	if prior.IsUnknown() {
		return types.StringNull()
	}
	return prior
}

func userEntitlementTime(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

func userEntitlementIsKnown(v attr.Value) bool {
	return !v.IsNull() && !v.IsUnknown()
}

// ── Case-insensitive value preservation ───────────────────────────────────────

// userEntitlementKeepEquivalent keeps the configured spelling of a value when
// the API's value means the same thing (config "Basic" against the API's
// "express"), so the state matches the plan. Otherwise the API value wins.
func userEntitlementKeepEquivalent(prior types.String, api *string, equivalent func(prior, api string) bool, normalise func(string) string) types.String {
	if api == nil {
		return types.StringNull()
	}
	if userEntitlementIsKnown(prior) && equivalent(prior.ValueString(), *api) {
		return prior
	}
	return types.StringValue(normalise(*api))
}

func userEntitlementLicenseTypeEquivalent(prior, api string) bool {
	a, err := converter.AccountLicenseType(prior)
	if err != nil {
		return false
	}
	b, err := converter.AccountLicenseType(api)
	if err != nil {
		return strings.EqualFold(prior, api)
	}
	return *a == *b
}

func userEntitlementIdentity(s string) string { return s }

// ── Flatten ───────────────────────────────────────────────────────────────────

// flattenUserEntitlementFramework writes the API object into model. The
// model's current values act as the prior: configured spellings are kept where
// they mean what the API says, and project_entitlements is limited to the
// projects the prior already manages.
func flattenUserEntitlementFramework(ctx context.Context, model *userEntitlementModel, ue *memberentitlementmanagement.UserEntitlement) diag.Diagnostics {
	var diags diag.Diagnostics

	user := ue.User
	if user == nil {
		user = &graph.GraphUser{}
	}
	model.Descriptor = userEntitlementStringOrPrior(user.Descriptor, model.Descriptor)
	model.Origin = userEntitlementStringOrPrior(user.Origin, model.Origin)
	model.OriginID = userEntitlementStringOrPrior(user.OriginId, model.OriginID)
	model.DisplayName = userEntitlementStringOrPrior(user.DisplayName, model.DisplayName)
	model.SubjectKind = userEntitlementStringOrPrior(user.SubjectKind, model.SubjectKind)
	model.Domain = userEntitlementStringOrPrior(user.Domain, model.Domain)
	model.MailAddress = userEntitlementStringOrPrior(user.MailAddress, model.MailAddress)
	model.DirectoryAlias = userEntitlementStringOrPrior(user.DirectoryAlias, model.DirectoryAlias)
	model.MetaType = userEntitlementStringOrPrior(user.MetaType, model.MetaType)
	model.IsDeletedInOrigin = types.BoolValue(user.IsDeletedInOrigin != nil && *user.IsDeletedInOrigin)
	// The service may store the principal name in another letter case than the
	// configured one; the configured spelling is kept when it means the same.
	if user.PrincipalName != nil {
		model.PrincipalName = userEntitlementKeepEquivalent(model.PrincipalName, user.PrincipalName, strings.EqualFold, userEntitlementIdentity)
	} else {
		model.PrincipalName = userEntitlementStringOrPrior(nil, model.PrincipalName)
	}

	model.DateCreated = userEntitlementTime(ue.DateCreated)
	model.LastAccessedDate = userEntitlementTime(ue.LastAccessedDate)

	flattenUserEntitlementAccessLevel(model, ue.AccessLevel)

	groups, groupDiags := flattenUserEntitlementGroups(ctx, ue.GroupAssignments)
	diags.Append(groupDiags...)
	model.GroupAssignments = groups

	projects, projectDiags := flattenUserEntitlementProjects(ctx, ue.ProjectEntitlements, model.ProjectEntitlements)
	diags.Append(projectDiags...)
	model.ProjectEntitlements = projects

	return diags
}

func flattenUserEntitlementAccessLevel(model *userEntitlementModel, al *licensing.AccessLevel) {
	if al == nil {
		al = &licensing.AccessLevel{}
	}

	var accountType, source, msdn, github, assignment, status *string
	if al.AccountLicenseType != nil {
		v := string(*al.AccountLicenseType)
		accountType = &v
	}
	if al.LicensingSource != nil {
		v := string(*al.LicensingSource)
		source = &v
	}
	if al.MsdnLicenseType != nil {
		v := string(*al.MsdnLicenseType)
		msdn = &v
	}
	if al.GitHubLicenseType != nil {
		v := string(*al.GitHubLicenseType)
		github = &v
	}
	if al.AssignmentSource != nil {
		v := string(*al.AssignmentSource)
		assignment = &v
	}
	if al.Status != nil {
		v := string(*al.Status)
		status = &v
	}

	// A configured spelling that means the same as the API's value is kept, so
	// the state equals the plan; otherwise the API value is stored lower-case.
	model.AccountLicenseType = userEntitlementKeepEquivalent(model.AccountLicenseType, accountType,
		userEntitlementLicenseTypeEquivalent, strings.ToLower)
	model.LicensingSource = userEntitlementKeepEquivalent(model.LicensingSource, source,
		strings.EqualFold, strings.ToLower)
	model.MsdnLicenseType = userEntitlementKeepEquivalent(model.MsdnLicenseType, msdn,
		strings.EqualFold, userEntitlementIdentity)
	model.GitHubLicenseType = userEntitlementString(github)
	model.AssignmentSource = userEntitlementString(assignment)
	model.LicenseDisplayName = userEntitlementString(al.LicenseDisplayName)
	model.LicenseStatus = userEntitlementString(status)
	model.LicenseStatusMsg = userEntitlementString(al.StatusMessage)
}

func flattenUserEntitlementGroups(ctx context.Context, in *[]memberentitlementmanagement.GroupEntitlement) (types.List, diag.Diagnostics) {
	out := []userEntitlementGroupModel{}
	if in != nil {
		for _, g := range *in {
			m := userEntitlementGroupModel{
				ID:          types.StringNull(),
				DisplayName: types.StringNull(),
				Origin:      types.StringNull(),
				OriginID:    types.StringNull(),
				Descriptor:  types.StringNull(),
				Status:      types.StringNull(),
			}
			if g.Id != nil {
				m.ID = types.StringValue(g.Id.String())
			}
			if g.Group != nil {
				m.DisplayName = userEntitlementString(g.Group.DisplayName)
				m.Origin = userEntitlementString(g.Group.Origin)
				m.OriginID = userEntitlementString(g.Group.OriginId)
				m.Descriptor = userEntitlementString(g.Group.Descriptor)
			}
			if g.Status != nil {
				m.Status = types.StringValue(string(*g.Status))
			}
			out = append(out, m)
		}
	}
	return types.ListValueFrom(ctx, types.ObjectType{AttrTypes: userEntitlementGroupAttrTypes}, out)
}

// flattenUserEntitlementProjects maps the API's project placements. With a
// known, non-null prior list only the projects (and, per project, the teams)
// the prior names are kept, in the prior's order: those are the ones this
// resource manages, and a server-side addition outside them must not turn into
// a diff or an inconsistent result. Without a prior everything is listed,
// sorted by project id.
func flattenUserEntitlementProjects(ctx context.Context, in *[]memberentitlementmanagement.ProjectEntitlement, prior types.List) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	elemType := types.ObjectType{AttrTypes: userEntitlementProjectAttrTypes}

	byProject := map[string]memberentitlementmanagement.ProjectEntitlement{}
	if in != nil {
		for _, pe := range *in {
			if pe.ProjectRef == nil || pe.ProjectRef.Id == nil {
				continue
			}
			byProject[strings.ToLower(pe.ProjectRef.Id.String())] = pe
		}
	}

	out := []userEntitlementProjectModel{}
	if userEntitlementIsKnown(prior) {
		var priorElems []userEntitlementProjectModel
		diags.Append(prior.ElementsAs(ctx, &priorElems, false)...)
		if diags.HasError() {
			return types.ListNull(elemType), diags
		}
		for _, p := range priorElems {
			pe, ok := byProject[strings.ToLower(p.ProjectID.ValueString())]
			if !ok {
				continue
			}
			out = append(out, userEntitlementProjectFromAPI(pe, p.TeamIDs))
		}
	} else {
		ids := make([]string, 0, len(byProject))
		for id := range byProject {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			out = append(out, userEntitlementProjectFromAPI(byProject[id], types.SetNull(types.StringType)))
		}
	}

	list, listDiags := types.ListValueFrom(ctx, elemType, out)
	diags.Append(listDiags...)
	return list, diags
}

func userEntitlementProjectFromAPI(pe memberentitlementmanagement.ProjectEntitlement, priorTeams types.Set) userEntitlementProjectModel {
	m := userEntitlementProjectModel{
		ProjectID:                  types.StringValue(pe.ProjectRef.Id.String()),
		ProjectName:                userEntitlementString(pe.ProjectRef.Name),
		GroupType:                  types.StringNull(),
		GroupDisplayName:           types.StringNull(),
		AssignmentSource:           types.StringNull(),
		ProjectPermissionInherited: types.StringNull(),
	}
	if pe.Group != nil {
		if pe.Group.GroupType != nil {
			m.GroupType = types.StringValue(string(*pe.Group.GroupType))
		}
		m.GroupDisplayName = userEntitlementString(pe.Group.DisplayName)
	}
	if pe.AssignmentSource != nil {
		m.AssignmentSource = types.StringValue(string(*pe.AssignmentSource))
	}
	if pe.ProjectPermissionInherited != nil {
		m.ProjectPermissionInherited = types.StringValue(string(*pe.ProjectPermissionInherited))
	}

	wanted := map[string]bool{}
	filter := userEntitlementIsKnown(priorTeams)
	if filter {
		for _, e := range priorTeams.Elements() {
			if s, ok := e.(types.String); ok {
				wanted[strings.ToLower(s.ValueString())] = true
			}
		}
	}
	ids := []attr.Value{}
	names := []attr.Value{}
	if pe.TeamRefs != nil {
		for _, t := range *pe.TeamRefs {
			if t.Id == nil {
				continue
			}
			if filter && !wanted[strings.ToLower(t.Id.String())] {
				continue
			}
			ids = append(ids, types.StringValue(t.Id.String()))
			if t.Name != nil {
				names = append(names, types.StringValue(*t.Name))
			}
		}
	}
	m.TeamIDs = types.SetValueMust(types.StringType, ids)
	m.TeamNames = types.SetValueMust(types.StringType, names)
	return m
}
