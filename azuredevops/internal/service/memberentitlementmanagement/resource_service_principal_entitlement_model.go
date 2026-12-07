package memberentitlementmanagement

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// servicePrincipalEntitlementModel is the Terraform model shared by the
// betterado_service_principal_entitlement resource and data source.
type servicePrincipalEntitlementModel struct {
	ID                  types.String `tfsdk:"id"`
	OriginID            types.String `tfsdk:"origin_id"`
	Origin              types.String `tfsdk:"origin"`
	AccountLicenseType  types.String `tfsdk:"account_license_type"`
	LicensingSource     types.String `tfsdk:"licensing_source"`
	MsdnLicenseType     types.String `tfsdk:"msdn_license_type"`
	DisplayName         types.String `tfsdk:"display_name"`
	Descriptor          types.String `tfsdk:"descriptor"`
	PrincipalName       types.String `tfsdk:"principal_name"`
	SubjectKind         types.String `tfsdk:"subject_kind"`
	Domain              types.String `tfsdk:"domain"`
	MailAddress         types.String `tfsdk:"mail_address"`
	DirectoryAlias      types.String `tfsdk:"directory_alias"`
	IsDeletedInOrigin   types.Bool   `tfsdk:"is_deleted_in_origin"`
	MetaType            types.String `tfsdk:"meta_type"`
	ApplicationID       types.String `tfsdk:"application_id"`
	DateCreated         types.String `tfsdk:"date_created"`
	LastAccessedDate    types.String `tfsdk:"last_accessed_date"`
	AssignmentSource    types.String `tfsdk:"assignment_source"`
	LicenseDisplayName  types.String `tfsdk:"license_display_name"`
	LicenseStatus       types.String `tfsdk:"license_status"`
	LicenseStatusMsg    types.String `tfsdk:"license_status_message"`
	GitHubLicenseType   types.String `tfsdk:"github_license_type"`
	GroupAssignments    types.List   `tfsdk:"group_assignments"`
	ProjectEntitlements types.List   `tfsdk:"project_entitlements"`
}

// servicePrincipalEntitlementProjectModel is one element of project_entitlements.
type servicePrincipalEntitlementProjectModel struct {
	ProjectID                  types.String `tfsdk:"project_id"`
	ProjectName                types.String `tfsdk:"project_name"`
	GroupType                  types.String `tfsdk:"group_type"`
	GroupDisplayName           types.String `tfsdk:"group_display_name"`
	TeamIDs                    types.Set    `tfsdk:"team_ids"`
	TeamNames                  types.Set    `tfsdk:"team_names"`
	AssignmentSource           types.String `tfsdk:"assignment_source"`
	ProjectPermissionInherited types.String `tfsdk:"project_permission_inherited"`
}

// servicePrincipalEntitlementGroupModel is one element of group_assignments.
type servicePrincipalEntitlementGroupModel struct {
	ID          types.String `tfsdk:"id"`
	DisplayName types.String `tfsdk:"display_name"`
	Origin      types.String `tfsdk:"origin"`
	OriginID    types.String `tfsdk:"origin_id"`
	Descriptor  types.String `tfsdk:"descriptor"`
	Status      types.String `tfsdk:"status"`
}

var servicePrincipalEntitlementStringSet = types.SetType{ElemType: types.StringType}

var servicePrincipalEntitlementProjectAttrTypes = map[string]attr.Type{
	"project_id":                   types.StringType,
	"project_name":                 types.StringType,
	"group_type":                   types.StringType,
	"group_display_name":           types.StringType,
	"team_ids":                     servicePrincipalEntitlementStringSet,
	"team_names":                   servicePrincipalEntitlementStringSet,
	"assignment_source":            types.StringType,
	"project_permission_inherited": types.StringType,
}

var servicePrincipalEntitlementGroupAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"display_name": types.StringType,
	"origin":       types.StringType,
	"origin_id":    types.StringType,
	"descriptor":   types.StringType,
	"status":       types.StringType,
}

// ── Small value helpers ───────────────────────────────────────────────────────

func servicePrincipalEntitlementString(p *string) types.String {
	if p == nil {
		return types.StringNull()
	}
	return types.StringValue(*p)
}

// servicePrincipalEntitlementStringOrPrior returns the API value, or the prior
// value when the API omitted the field and the prior value is known.
func servicePrincipalEntitlementStringOrPrior(p *string, prior types.String) types.String {
	if p != nil {
		return types.StringValue(*p)
	}
	if prior.IsUnknown() {
		return types.StringNull()
	}
	return prior
}

func servicePrincipalEntitlementTime(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

func servicePrincipalEntitlementIsKnown(v attr.Value) bool {
	return !v.IsNull() && !v.IsUnknown()
}

// ── Case-insensitive value preservation ───────────────────────────────────────

// servicePrincipalEntitlementKeepEquivalent keeps the configured spelling of a
// value when the API's value means the same thing (config "Basic" against the
// API's "express"), so the state matches the plan. Otherwise the API value wins.
func servicePrincipalEntitlementKeepEquivalent(prior types.String, api *string, equivalent func(prior, api string) bool, normalise func(string) string) types.String {
	if api == nil {
		return types.StringNull()
	}
	if servicePrincipalEntitlementIsKnown(prior) && equivalent(prior.ValueString(), *api) {
		return prior
	}
	return types.StringValue(normalise(*api))
}

func servicePrincipalEntitlementLicenseTypeEquivalent(prior, api string) bool {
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

func servicePrincipalEntitlementLicensingSourceEquivalent(prior, api string) bool {
	return strings.EqualFold(prior, api)
}

func servicePrincipalEntitlementIdentity(s string) string { return s }

// ── Flatten ───────────────────────────────────────────────────────────────────

// flattenServicePrincipalEntitlementFramework writes the API object into model.
// The model's current values act as the prior: configured spellings are kept
// where they mean what the API says, and project_entitlements is limited to
// the projects the prior already manages.
func flattenServicePrincipalEntitlementFramework(ctx context.Context, model *servicePrincipalEntitlementModel, spe *memberentitlementmanagement.ServicePrincipalEntitlement) diag.Diagnostics {
	var diags diag.Diagnostics

	sp := spe.ServicePrincipal
	if sp == nil {
		sp = &graph.GraphServicePrincipal{}
	}
	model.Origin = servicePrincipalEntitlementStringOrPrior(sp.Origin, model.Origin)
	model.OriginID = servicePrincipalEntitlementStringOrPrior(sp.OriginId, model.OriginID)
	model.DisplayName = servicePrincipalEntitlementStringOrPrior(sp.DisplayName, model.DisplayName)
	model.Descriptor = servicePrincipalEntitlementStringOrPrior(sp.Descriptor, model.Descriptor)
	model.PrincipalName = servicePrincipalEntitlementStringOrPrior(sp.PrincipalName, model.PrincipalName)
	model.SubjectKind = servicePrincipalEntitlementStringOrPrior(sp.SubjectKind, model.SubjectKind)
	model.Domain = servicePrincipalEntitlementStringOrPrior(sp.Domain, model.Domain)
	model.MailAddress = servicePrincipalEntitlementStringOrPrior(sp.MailAddress, model.MailAddress)
	model.DirectoryAlias = servicePrincipalEntitlementStringOrPrior(sp.DirectoryAlias, model.DirectoryAlias)
	model.MetaType = servicePrincipalEntitlementStringOrPrior(sp.MetaType, model.MetaType)
	model.ApplicationID = servicePrincipalEntitlementStringOrPrior(sp.ApplicationId, model.ApplicationID)
	model.IsDeletedInOrigin = types.BoolValue(sp.IsDeletedInOrigin != nil && *sp.IsDeletedInOrigin)

	model.DateCreated = servicePrincipalEntitlementTime(spe.DateCreated)
	model.LastAccessedDate = servicePrincipalEntitlementTime(spe.LastAccessedDate)

	flattenServicePrincipalEntitlementAccessLevel(model, spe.AccessLevel)

	groups, groupDiags := flattenServicePrincipalEntitlementGroups(ctx, spe.GroupAssignments)
	diags.Append(groupDiags...)
	model.GroupAssignments = groups

	projects, projectDiags := flattenServicePrincipalEntitlementProjects(ctx, spe.ProjectEntitlements, model.ProjectEntitlements)
	diags.Append(projectDiags...)
	model.ProjectEntitlements = projects

	return diags
}

func flattenServicePrincipalEntitlementAccessLevel(model *servicePrincipalEntitlementModel, al *licensing.AccessLevel) {
	if al == nil {
		al = &licensing.AccessLevel{}
	}

	var accountType, source, msdn, assignment, status, gitHub *string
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
		gitHub = &v
	}
	if al.AssignmentSource != nil {
		v := string(*al.AssignmentSource)
		assignment = &v
	}
	if al.Status != nil {
		v := string(*al.Status)
		status = &v
	}

	model.AccountLicenseType = servicePrincipalEntitlementKeepEquivalent(model.AccountLicenseType, accountType,
		servicePrincipalEntitlementLicenseTypeEquivalent, servicePrincipalEntitlementIdentity)
	model.LicensingSource = servicePrincipalEntitlementKeepEquivalent(model.LicensingSource, source,
		servicePrincipalEntitlementLicensingSourceEquivalent, strings.ToLower)
	model.MsdnLicenseType = servicePrincipalEntitlementKeepEquivalent(model.MsdnLicenseType, msdn,
		strings.EqualFold, servicePrincipalEntitlementIdentity)
	model.AssignmentSource = servicePrincipalEntitlementString(assignment)
	model.LicenseDisplayName = servicePrincipalEntitlementString(al.LicenseDisplayName)
	model.LicenseStatus = servicePrincipalEntitlementString(status)
	model.LicenseStatusMsg = servicePrincipalEntitlementString(al.StatusMessage)
	model.GitHubLicenseType = servicePrincipalEntitlementString(gitHub)
}

func flattenServicePrincipalEntitlementGroups(ctx context.Context, in *[]memberentitlementmanagement.GroupEntitlement) (types.List, diag.Diagnostics) {
	out := []servicePrincipalEntitlementGroupModel{}
	if in != nil {
		for _, g := range *in {
			m := servicePrincipalEntitlementGroupModel{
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
				m.DisplayName = servicePrincipalEntitlementString(g.Group.DisplayName)
				m.Origin = servicePrincipalEntitlementString(g.Group.Origin)
				m.OriginID = servicePrincipalEntitlementString(g.Group.OriginId)
				m.Descriptor = servicePrincipalEntitlementString(g.Group.Descriptor)
			}
			if g.Status != nil {
				m.Status = types.StringValue(string(*g.Status))
			}
			out = append(out, m)
		}
	}
	return types.ListValueFrom(ctx, types.ObjectType{AttrTypes: servicePrincipalEntitlementGroupAttrTypes}, out)
}

// flattenServicePrincipalEntitlementProjects maps the API's project placements.
// With a known, non-null prior list only the projects (and, per project, the
// teams) the prior names are kept, in the prior's order: those are the ones
// this resource manages, and a server-side addition outside them must not turn
// into a diff or an inconsistent result. Without a prior everything is listed,
// sorted by project id.
func flattenServicePrincipalEntitlementProjects(ctx context.Context, in *[]memberentitlementmanagement.ProjectEntitlement, prior types.List) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	elemType := types.ObjectType{AttrTypes: servicePrincipalEntitlementProjectAttrTypes}

	byProject := map[string]memberentitlementmanagement.ProjectEntitlement{}
	if in != nil {
		for _, pe := range *in {
			if pe.ProjectRef == nil || pe.ProjectRef.Id == nil {
				continue
			}
			byProject[strings.ToLower(pe.ProjectRef.Id.String())] = pe
		}
	}

	out := []servicePrincipalEntitlementProjectModel{}
	if servicePrincipalEntitlementIsKnown(prior) {
		var priorElems []servicePrincipalEntitlementProjectModel
		diags.Append(prior.ElementsAs(ctx, &priorElems, false)...)
		if diags.HasError() {
			return types.ListNull(elemType), diags
		}
		for _, p := range priorElems {
			pe, ok := byProject[strings.ToLower(p.ProjectID.ValueString())]
			if !ok {
				continue
			}
			out = append(out, servicePrincipalEntitlementProjectFromAPI(pe, p.TeamIDs))
		}
	} else {
		ids := make([]string, 0, len(byProject))
		for id := range byProject {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			out = append(out, servicePrincipalEntitlementProjectFromAPI(byProject[id], types.SetNull(types.StringType)))
		}
	}

	list, listDiags := types.ListValueFrom(ctx, elemType, out)
	diags.Append(listDiags...)
	return list, diags
}

func servicePrincipalEntitlementProjectFromAPI(pe memberentitlementmanagement.ProjectEntitlement, priorTeams types.Set) servicePrincipalEntitlementProjectModel {
	m := servicePrincipalEntitlementProjectModel{
		ProjectID:                  types.StringValue(pe.ProjectRef.Id.String()),
		ProjectName:                servicePrincipalEntitlementString(pe.ProjectRef.Name),
		GroupType:                  types.StringNull(),
		GroupDisplayName:           types.StringNull(),
		AssignmentSource:           types.StringNull(),
		ProjectPermissionInherited: types.StringNull(),
	}
	if pe.Group != nil {
		if pe.Group.GroupType != nil {
			m.GroupType = types.StringValue(string(*pe.Group.GroupType))
		}
		m.GroupDisplayName = servicePrincipalEntitlementString(pe.Group.DisplayName)
	}
	if pe.AssignmentSource != nil {
		m.AssignmentSource = types.StringValue(string(*pe.AssignmentSource))
	}
	if pe.ProjectPermissionInherited != nil {
		m.ProjectPermissionInherited = types.StringValue(string(*pe.ProjectPermissionInherited))
	}

	wanted := map[string]bool{}
	filter := servicePrincipalEntitlementIsKnown(priorTeams)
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

// servicePrincipalEntitlementID parses the model id.
func servicePrincipalEntitlementID(model *servicePrincipalEntitlementModel) (uuid.UUID, error) {
	return uuid.Parse(model.ID.ValueString())
}
