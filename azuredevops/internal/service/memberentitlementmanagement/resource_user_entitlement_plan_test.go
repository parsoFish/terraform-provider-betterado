//go:build all || memberentitlementmanagement

package memberentitlementmanagement

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/stretchr/testify/require"
)

// ── Schema ────────────────────────────────────────────────────────────────────

func TestUserEntitlementSchema_ExposesTheServiceFields(t *testing.T) {
	s := uetestResourceSchema(t)

	computedOnly := []string{
		"id", "descriptor", "display_name", "subject_kind", "domain", "mail_address", "directory_alias",
		"meta_type", "is_deleted_in_origin", "date_created", "last_accessed_date", "assignment_source",
		"license_display_name", "license_status", "license_status_message", "group_assignments",
	}
	for _, name := range computedOnly {
		a, ok := s.Attributes[name]
		require.True(t, ok, "attribute %s must exist", name)
		require.True(t, a.IsComputed(), "%s is computed", name)
		require.False(t, a.IsOptional(), "%s is read-only", name)
		require.False(t, a.IsRequired(), "%s is read-only", name)
	}

	// The attributes that existed before keep their shape.
	for _, name := range []string{"principal_name", "origin_id", "origin", "account_license_type", "licensing_source"} {
		a := s.Attributes[name]
		require.True(t, a.IsOptional() && a.IsComputed(), "%s stays optional and computed", name)
	}

	for _, name := range []string{"msdn_license_type", "project_entitlements"} {
		a, ok := s.Attributes[name]
		require.True(t, ok, "attribute %s must exist", name)
		require.True(t, a.IsOptional() && a.IsComputed(), "%s is writable and defaulted by the service", name)
	}

	nested, ok := s.Attributes["project_entitlements"].(schema.ListNestedAttribute)
	require.True(t, ok)
	require.True(t, nested.NestedObject.Attributes["project_id"].IsRequired())
	require.True(t, nested.NestedObject.Attributes["group_type"].IsRequired())
	require.True(t, nested.NestedObject.Attributes["team_ids"].IsOptional())
	for _, name := range []string{"project_name", "group_display_name", "team_names", "assignment_source", "project_permission_inherited"} {
		a := nested.NestedObject.Attributes[name]
		require.True(t, a.IsComputed() && !a.IsOptional(), "project_entitlements.%s is read-only", name)
	}
}

// ── Validators ────────────────────────────────────────────────────────────────

func uetestRunStringValidators(t *testing.T, attr string, value string) bool {
	t.Helper()
	a, ok := uetestResourceSchema(t).Attributes[attr].(schema.StringAttribute)
	require.True(t, ok)
	for _, v := range a.Validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{
			ConfigValue: types.StringValue(value),
			Config:      buildUEConfig(t, map[string]tftypes.Value{}),
		}, resp)
		if resp.Diagnostics.HasError() {
			return false
		}
	}
	return true
}

// memberentitlement-047
func TestUserEntitlementValidators_AccountLicenseType(t *testing.T) {
	for _, ok := range []string{"none", "earlyAdopter", "express", "basic", "professional", "advanced", "stakeholder", "Express", "STAKEHOLDER", "Basic"} {
		require.True(t, uetestRunStringValidators(t, "account_license_type", ok), "%s is accepted", ok)
	}
	for _, bad := range []string{"", "premium", "free", "stakeholders", "msdn"} {
		require.False(t, uetestRunStringValidators(t, "account_license_type", bad), "%q is rejected", bad)
	}
}

// memberentitlement-048
func TestUserEntitlementValidators_LicensingSource(t *testing.T) {
	for _, ok := range []string{"none", "account", "msdn", "profile", "auto", "trial", "Account", "MSDN"} {
		require.True(t, uetestRunStringValidators(t, "licensing_source", ok), "%s is accepted", ok)
	}
	for _, bad := range []string{"", "invoice", "accounts", "enterprise"} {
		require.False(t, uetestRunStringValidators(t, "licensing_source", bad), "%q is rejected", bad)
	}
}

func TestUserEntitlementValidators_MsdnLicenseType(t *testing.T) {
	// Without a licensing_source the default `account` applies, so only none is allowed.
	require.True(t, uetestRunStringValidators(t, "msdn_license_type", "none"))
	require.False(t, uetestRunStringValidators(t, "msdn_license_type", "professional"))
	require.False(t, uetestRunStringValidators(t, "msdn_license_type", "gold"))

	a, ok := uetestResourceSchema(t).Attributes["msdn_license_type"].(schema.StringAttribute)
	require.True(t, ok)
	cfg := buildUEConfig(t, map[string]tftypes.Value{"licensing_source": tftypes.NewValue(tftypes.String, "msdn")})
	for _, v := range []string{"eligible", "professional", "platforms", "testProfessional", "premium", "ultimate", "enterprise"} {
		for _, val := range a.Validators {
			resp := &validator.StringResponse{}
			val.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(v), Config: cfg}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%s with licensing_source msdn: %v", v, resp.Diagnostics)
		}
	}
}

func TestUserEntitlementValidators_ProjectEntitlementElements(t *testing.T) {
	nested := uetestResourceSchema(t).Attributes["project_entitlements"].(schema.ListNestedAttribute)

	run := func(attr, value string) bool {
		a := nested.NestedObject.Attributes[attr].(schema.StringAttribute)
		for _, v := range a.Validators {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	require.True(t, run("project_id", uetestProjectID.String()))
	require.False(t, run("project_id", "betterado-standing-demo"))
	for _, g := range []string{"projectStakeholder", "projectReader", "projectContributor", "projectAdministrator", "custom"} {
		require.True(t, run("group_type", g), g)
	}
	require.False(t, run("group_type", "projectOwner"))
}

// ── Plan modifiers ────────────────────────────────────────────────────────────

func TestUserEntitlementRequiresReplace(t *testing.T) {
	mod := ueRequiresReplace()
	run := func(plan, state types.String) *planmodifier.StringResponse {
		resp := &planmodifier.StringResponse{PlanValue: plan}
		mod.PlanModifyString(context.Background(), planmodifier.StringRequest{PlanValue: plan, StateValue: state}, resp)
		return resp
	}

	// Create: nothing to replace.
	require.False(t, run(types.StringValue("a@contoso.example"), types.StringNull()).RequiresReplace)
	// A configured change replaces.
	require.True(t, run(types.StringValue("b@contoso.example"), types.StringValue("a@contoso.example")).RequiresReplace)
	// Unchanged does not.
	require.False(t, run(types.StringValue("a@contoso.example"), types.StringValue("a@contoso.example")).RequiresReplace)
	// A letter-case-only change is the same user.
	require.False(t, run(types.StringValue("A@Contoso.example"), types.StringValue("a@contoso.example")).RequiresReplace)

	// memberentitlement-052: an update of the licence replans every computed
	// attribute as unknown; that must neither replace the user nor lose the id.
	resp := run(types.StringUnknown(), types.StringValue("a@contoso.example"))
	require.False(t, resp.RequiresReplace, "an unknown plan value must not recreate the user")
	require.Equal(t, "a@contoso.example", resp.PlanValue.ValueString())
}

func TestUserEntitlementProjectsReplace_OnlyWhenAProjectIsDropped(t *testing.T) {
	mod := userEntitlementProjectsReplace{}
	run := func(state, plan types.List) bool {
		resp := &planmodifier.ListResponse{PlanValue: plan}
		mod.PlanModifyList(context.Background(), planmodifier.ListRequest{StateValue: state, PlanValue: plan}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		return resp.RequiresReplace
	}
	one := uetestProjectList(t, uetestPlannedProject(uetestProjectID, "projectReader", types.SetNull(types.StringType)))
	two := uetestProjectList(t,
		uetestPlannedProject(uetestProjectID, "projectReader", types.SetNull(types.StringType)),
		uetestPlannedProject(uetestSecondProject, "projectReader", types.SetNull(types.StringType)))

	require.False(t, run(one, two), "adding a project updates in place")
	require.True(t, run(two, one), "dropping a project recreates the entitlement")
	require.False(t, run(types.ListNull(types.ObjectType{AttrTypes: userEntitlementProjectAttrTypes}), one), "create")
	require.False(t, run(one, types.ListUnknown(types.ObjectType{AttrTypes: userEntitlementProjectAttrTypes})), "unset in config")
}

func TestUserEntitlementPlanModifiers_StateForUnknown(t *testing.T) {
	resp := &planmodifier.StringResponse{PlanValue: types.StringUnknown()}
	ueStateForUnknown().PlanModifyString(context.Background(),
		planmodifier.StringRequest{PlanValue: types.StringUnknown(), StateValue: types.StringValue("kept")}, resp)
	require.Equal(t, "kept", resp.PlanValue.ValueString())

	resp = &planmodifier.StringResponse{PlanValue: types.StringUnknown()}
	ueStateForUnknown().PlanModifyString(context.Background(),
		planmodifier.StringRequest{PlanValue: types.StringUnknown(), StateValue: types.StringNull()}, resp)
	require.True(t, resp.PlanValue.IsUnknown(), "a create stays unknown")
}

// ── Flatten ───────────────────────────────────────────────────────────────────

func uetestFlatten(t *testing.T, prior userEntitlementModel, api *memberentitlementmanagement.UserEntitlement) userEntitlementModel {
	t.Helper()
	diags := flattenUserEntitlementFramework(context.Background(), &prior, api)
	require.False(t, diags.HasError(), "%v", diags)
	return prior
}

func TestUserEntitlementFlatten_ExposesEveryReadOnlyField(t *testing.T) {
	api := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account,
		uetestProject(uetestProjectID, memberentitlementmanagement.GroupTypeValues.ProjectContributor, uetestTeamID, uetestOtherTeamID))
	got := uetestFlatten(t, uetestNullModel(), api)

	require.Equal(t, "2026-01-02T03:04:05Z", got.DateCreated.ValueString())
	require.Equal(t, "2026-02-03T04:05:06Z", got.LastAccessedDate.ValueString())
	require.Equal(t, "unknown", got.AssignmentSource.ValueString())
	require.Equal(t, "Basic", got.LicenseDisplayName.ValueString())
	require.Equal(t, "active", got.LicenseStatus.ValueString())
	require.Equal(t, "", got.LicenseStatusMsg.ValueString())
	require.False(t, got.LicenseStatusMsg.IsNull(), "an empty status message is a value, not null")
	require.Equal(t, "none", got.MsdnLicenseType.ValueString())
	require.Equal(t, "none", got.GitHubLicenseType.ValueString())
	require.Equal(t, "Jane Doe", got.DisplayName.ValueString())
	require.Equal(t, "user", got.SubjectKind.ValueString())
	require.Equal(t, "tenant-guid", got.Domain.ValueString())
	require.Equal(t, "jane@contoso.example", got.MailAddress.ValueString())
	require.Equal(t, "jane", got.DirectoryAlias.ValueString())
	require.Equal(t, "member", got.MetaType.ValueString())
	require.False(t, got.IsDeletedInOrigin.ValueBool())
	require.Equal(t, "aad.jane", got.Descriptor.ValueString())

	var groups []userEntitlementGroupModel
	require.False(t, got.GroupAssignments.ElementsAs(context.Background(), &groups, false).HasError())
	require.Len(t, groups, 1)
	require.Equal(t, "Contoso Licensing", groups[0].DisplayName.ValueString())
	require.Equal(t, "applied", groups[0].Status.ValueString())

	projects := uetestProjectsOf(t, got.ProjectEntitlements)
	require.Len(t, projects, 1)
	require.Equal(t, uetestProjectID.String(), projects[0].ProjectID.ValueString())
	require.Equal(t, "projectContributor", projects[0].GroupType.ValueString())
	require.Equal(t, "Contributors", projects[0].GroupDisplayName.ValueString())
	require.Equal(t, "Project 22", projects[0].ProjectName.ValueString())
	require.Equal(t, "notInherited", projects[0].ProjectPermissionInherited.ValueString())
	require.Equal(t, "none", projects[0].AssignmentSource.ValueString())
	require.Len(t, projects[0].TeamIDs.Elements(), 2)
	require.Len(t, projects[0].TeamNames.Elements(), 2)
}

func TestUserEntitlementFlatten_EmptyEntitlementDoesNotPanic(t *testing.T) {
	got := uetestFlatten(t, uetestNullModel(), &memberentitlementmanagement.UserEntitlement{})
	require.True(t, got.DateCreated.IsNull())
	require.True(t, got.AccountLicenseType.IsNull())
	require.False(t, got.GroupAssignments.IsNull())
	require.Empty(t, got.GroupAssignments.Elements())
	require.Empty(t, got.ProjectEntitlements.Elements())
}

// memberentitlement-049: config "basic" is an alias the service answers as
// "express"; the state must keep what was planned.
func TestUserEntitlementFlatten_KeepsEquivalentConfiguredSpelling(t *testing.T) {
	api := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)

	for _, configured := range []string{"basic", "express", "Express"} {
		prior := uetestNullModel()
		prior.AccountLicenseType = types.StringValue(configured)
		prior.LicensingSource = types.StringValue("account")
		got := uetestFlatten(t, prior, api)
		require.Equal(t, configured, got.AccountLicenseType.ValueString(), "the planned %q survives the read", configured)
	}

	// A real difference is reported as the service's value.
	prior := uetestNullModel()
	prior.AccountLicenseType = types.StringValue("stakeholder")
	got := uetestFlatten(t, prior, api)
	require.Equal(t, "express", got.AccountLicenseType.ValueString())

	// Without a prior the service value is normalised to lower case.
	api.AccessLevel.LicensingSource = func() *licensing.LicensingSource { v := licensing.LicensingSource("Account"); return &v }()
	got = uetestFlatten(t, uetestNullModel(), api)
	require.Equal(t, "account", got.LicensingSource.ValueString())

	// The principal name keeps the configured letter case.
	prior = uetestNullModel()
	prior.PrincipalName = types.StringValue(uetestPrincipalName)
	got = uetestFlatten(t, prior, api)
	require.Equal(t, uetestPrincipalName, got.PrincipalName.ValueString())
	got = uetestFlatten(t, uetestNullModel(), api)
	require.Equal(t, "jane.doe@contoso.example", got.PrincipalName.ValueString(), "on import the service value is used")
}

func TestUserEntitlementFlatten_ProjectsAreLimitedToThePriorAndOrdered(t *testing.T) {
	api := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account,
		uetestProject(uetestProjectID, memberentitlementmanagement.GroupTypeValues.ProjectReader, uetestTeamID, uetestOtherTeamID),
		uetestProject(uetestSecondProject, memberentitlementmanagement.GroupTypeValues.ProjectContributor))

	// Managed: only the second project, listed first; one team.
	prior := uetestNullModel()
	prior.ProjectEntitlements = uetestProjectList(
		t,
		uetestPlannedProject(uetestSecondProject, "projectContributor", types.SetNull(types.StringType)),
		uetestPlannedProject(uetestProjectID, "projectReader", uetestStringSet(uetestTeamID)),
	)
	got := uetestFlatten(t, prior, api)
	projects := uetestProjectsOf(t, got.ProjectEntitlements)
	require.Len(t, projects, 2)
	require.Equal(t, uetestSecondProject.String(), projects[0].ProjectID.ValueString(), "the prior's order is kept")
	require.Equal(t, uetestProjectID.String(), projects[1].ProjectID.ValueString())
	require.Len(t, projects[1].TeamIDs.Elements(), 1, "a team outside the prior is not reported")

	// Prior manages only the first project: the other is not reported.
	prior = uetestNullModel()
	prior.ProjectEntitlements = uetestProjectList(t, uetestPlannedProject(uetestProjectID, "projectReader", types.SetUnknown(types.StringType)))
	require.Len(t, uetestProjectsOf(t, uetestFlatten(t, prior, api).ProjectEntitlements), 1)

	// Import (no prior): every project, sorted by id.
	projects = uetestProjectsOf(t, uetestFlatten(t, uetestNullModel(), api).ProjectEntitlements)
	require.Len(t, projects, 2)
	require.Equal(t, uetestProjectID.String(), projects[0].ProjectID.ValueString())
}

// ── Expand / patch ────────────────────────────────────────────────────────────

func TestUserEntitlementExpand_SendsWhatWasConfigured(t *testing.T) {
	plan := uetestPlanModel("Basic", "msdn")
	plan.MsdnLicenseType = types.StringValue("professional")
	plan.OriginID = types.StringValue("origin-guid")
	plan.Origin = types.StringValue("aad")
	plan.PrincipalName = types.StringUnknown()
	plan.ProjectEntitlements = uetestProjectList(t,
		uetestPlannedProject(uetestProjectID, "projectContributor", uetestStringSet(uetestTeamID)))

	got, diags := expandUserEntitlementFramework(context.Background(), &plan)
	require.False(t, diags.HasError(), "%v", diags)
	require.Equal(t, licensing.AccountLicenseTypeValues.Express, *got.AccessLevel.AccountLicenseType, "basic is the express licence")
	require.Equal(t, licensing.LicensingSourceValues.Msdn, *got.AccessLevel.LicensingSource)
	require.Equal(t, licensing.MsdnLicenseTypeValues.Professional, *got.AccessLevel.MsdnLicenseType)
	require.Equal(t, "origin-guid", *got.User.OriginId)
	require.Equal(t, "aad", *got.User.Origin)
	require.Nil(t, got.User.PrincipalName, "an unknown principal name is not sent")
	require.Len(t, *got.ProjectEntitlements, 1)
	require.Equal(t, uetestTeamID, *(*(*got.ProjectEntitlements)[0].TeamRefs)[0].Id)
}

func TestUserEntitlementExpand_RejectsBadValues(t *testing.T) {
	plan := uetestPlanModel("premium", "account")
	_, diags := expandUserEntitlementFramework(context.Background(), &plan)
	require.True(t, diags.HasError())

	plan = uetestPlanModel("express", "invoice")
	_, diags = expandUserEntitlementFramework(context.Background(), &plan)
	require.True(t, diags.HasError())

	plan = uetestPlanModel("express", "account")
	plan.MsdnLicenseType = types.StringValue("gold")
	_, diags = expandUserEntitlementFramework(context.Background(), &plan)
	require.True(t, diags.HasError())

	plan = uetestPlanModel("express", "account")
	plan.ProjectEntitlements = uetestProjectList(t, uetestPlannedProject(uetestProjectID, "projectReader", uetestStringSet()))
	elems := uetestProjectsOf(t, plan.ProjectEntitlements)
	elems[0].ProjectID = types.StringValue("not-a-uuid")
	plan.ProjectEntitlements = uetestProjectList(t, elems...)
	_, diags = expandUserEntitlementFramework(context.Background(), &plan)
	require.True(t, diags.HasError())
}

func TestUserEntitlementExpand_DefaultsWhenLicenceIsUnset(t *testing.T) {
	plan := uetestNullModel()
	plan.PrincipalName = types.StringValue(uetestPrincipalName)
	got, diags := expandUserEntitlementFramework(context.Background(), &plan)
	require.False(t, diags.HasError(), "%v", diags)
	require.Equal(t, licensing.AccountLicenseTypeValues.Express, *got.AccessLevel.AccountLicenseType)
	require.Equal(t, licensing.LicensingSourceValues.Account, *got.AccessLevel.LicensingSource)
	require.Nil(t, got.AccessLevel.MsdnLicenseType)
	require.Nil(t, got.ProjectEntitlements)
}

func TestUserEntitlementDefaults_AreExpressAndAccount(t *testing.T) {
	s := uetestResourceSchema(t)
	for attr, want := range map[string]string{"account_license_type": "express", "licensing_source": "account"} {
		a := s.Attributes[attr].(schema.StringAttribute)
		resp := &defaults.StringResponse{}
		a.Default.DefaultString(context.Background(), defaults.StringRequest{}, resp)
		require.Equal(t, want, resp.PlanValue.ValueString(), attr)
	}
}

func TestUserEntitlementSchema_IsValid(t *testing.T) {
	var resp resource.SchemaResponse
	NewUserEntitlementResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
}
