//go:build all || memberentitlementmanagement

package memberentitlementmanagement

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/stretchr/testify/require"
)

const (
	groupEntitlementTestProjectID = "11111111-2222-3333-4444-555555555555"
	groupEntitlementTestTeamID    = "66666666-7777-8888-9999-aaaaaaaaaaaa"
)

// groupEntitlementTestPayload is a group entitlement shaped like the service's
// response (a vsts group with a licence rule and one project placement).
const groupEntitlementTestPayload = `{
  "id": "2e03ed0e-f3e9-4a15-a036-2e9b949e106e",
  "group": {
    "subjectKind": "group", "description": "ops group", "isDeleted": false,
    "domain": "vstfs:///Framework/IdentityDomain/00000000-0000-0000-0000-000000000000",
    "principalName": "[Contoso]\\ops", "mailAddress": null, "origin": "vsts",
    "originId": "2e03ed0e-f3e9-4a15-a036-2e9b949e106e", "displayName": "ops",
    "descriptor": "vssgp.AAAA"
  },
  "licenseRule": {
    "licensingSource": "account", "accountLicenseType": "express", "msdnLicenseType": "none",
    "licenseDisplayName": "Basic", "status": "active", "statusMessage": "", "assignmentSource": "unknown",
    "gitHubLicenseType": "none"
  },
  "projectEntitlements": [{
    "assignmentSource": "unknown",
    "group": {"displayName": "Contributors", "groupType": "projectContributor"},
    "projectPermissionInherited": "notInherited",
    "projectRef": {"id": "` + groupEntitlementTestProjectID + `", "name": "Fabrikam"},
    "teamRefs": [{"id": "` + groupEntitlementTestTeamID + `", "name": "Fabrikam Team"}]
  }],
  "status": "applied",
  "lastExecuted": "2026-12-04T04:09:27.9476798+00:00"
}`

func groupEntitlementTestEntitlement(t *testing.T) *memberentitlementmanagement.GroupEntitlement {
	t.Helper()
	var ge memberentitlementmanagement.GroupEntitlement
	require.NoError(t, json.Unmarshal([]byte(groupEntitlementTestPayload), &ge))
	return &ge
}

func groupEntitlementTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	resp := &resource.SchemaResponse{}
	NewGroupEntitlementResource().Schema(context.Background(), resource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError())
	return resp.Schema
}

func TestGroupEntitlementFlatten_PopulatesEveryComputedAttribute(t *testing.T) {
	model := groupEntitlementImportModel("2e03ed0e-f3e9-4a15-a036-2e9b949e106e")
	diags := flattenGroupEntitlementFramework(&model, groupEntitlementTestEntitlement(t))
	require.False(t, diags.HasError(), "%v", diags)

	require.Equal(t, "ops group", model.Description.ValueString())
	require.Equal(t, "group", model.SubjectKind.ValueString())
	require.Contains(t, model.Domain.ValueString(), "IdentityDomain")
	require.True(t, model.MailAddress.IsNull(), "a vsts group has no mail address")
	require.False(t, model.IsDeleted.ValueBool())
	require.Equal(t, "none", model.MsdnLicenseType.ValueString())
	require.Equal(t, "Basic", model.LicenseDisplayName.ValueString())
	require.Equal(t, "active", model.LicenseStatus.ValueString())
	require.Equal(t, "", model.LicenseStatusMessage.ValueString())
	require.False(t, model.LicenseStatusMessage.IsNull())
	require.Equal(t, "unknown", model.AssignmentSource.ValueString())
	require.Equal(t, "applied", model.Status.ValueString())
	require.Equal(t, "2026-12-04T04:09:27.9476798Z", model.LastExecuted.ValueString())
	require.Equal(t, "none", model.GitHubLicenseType.ValueString())

	projects, err := groupEntitlementProjectModels(context.Background(), model.ProjectEntitlements)
	require.NoError(t, err)
	require.Len(t, projects, 1)
	require.Equal(t, groupEntitlementTestProjectID, projects[0].ProjectID.ValueString())
	require.Equal(t, "Fabrikam", projects[0].ProjectName.ValueString())
	require.Equal(t, "projectContributor", projects[0].GroupType.ValueString())
	require.Equal(t, "Contributors", projects[0].GroupDisplayName.ValueString())
	require.Equal(t, "unknown", projects[0].AssignmentSource.ValueString())
	require.Equal(t, "notInherited", projects[0].ProjectPermissionInherited.ValueString())
	require.Equal(t, []string{groupEntitlementTestTeamID}, groupEntitlementStrings(context.Background(), projects[0].TeamIDs))
}

func TestGroupEntitlementFlatten_NoUnknownSurvives(t *testing.T) {
	model := groupEntitlementImportModel("2e03ed0e-f3e9-4a15-a036-2e9b949e106e")
	// A plan leaves every computed attribute unknown; a sparse response must not keep them so.
	for _, s := range []*types.String{
		&model.Descriptor, &model.PrincipalName, &model.Description, &model.SubjectKind,
		&model.Domain, &model.MailAddress, &model.MsdnLicenseType, &model.AssignmentSource,
		&model.LicenseDisplayName, &model.LicenseStatus, &model.LicenseStatusMessage, &model.Status, &model.LastExecuted,
		&model.GitHubLicenseType,
	} {
		*s = types.StringUnknown()
	}
	model.IsDeleted = types.BoolUnknown()
	model.ProjectEntitlements = types.SetUnknown(types.ObjectType{AttrTypes: groupEntitlementProjectAttrTypes()})

	diags := flattenGroupEntitlementFramework(&model, &memberentitlementmanagement.GroupEntitlement{})
	require.False(t, diags.HasError(), "%v", diags)
	for name, v := range map[string]attr.Value{
		"descriptor": model.Descriptor, "principal_name": model.PrincipalName, "description": model.Description,
		"subject_kind": model.SubjectKind, "domain": model.Domain, "mail_address": model.MailAddress,
		"msdn_license_type": model.MsdnLicenseType, "assignment_source": model.AssignmentSource,
		"license_display_name": model.LicenseDisplayName, "license_status": model.LicenseStatus,
		"license_status_message": model.LicenseStatusMessage, "status": model.Status,
		"last_executed": model.LastExecuted, "github_license_type": model.GitHubLicenseType, "is_deleted": model.IsDeleted, "project_entitlements": model.ProjectEntitlements,
	} {
		require.False(t, v.IsUnknown(), "%s must not stay unknown after apply", name)
	}
}

// Defects 088 and 180: a configuration spelled "Basic" / "Express" / "Account"
// must come back as configured, not as the service's spelling.
func TestGroupEntitlementFlatten_KeepsEquivalentConfiguredSpelling(t *testing.T) {
	cases := []struct{ licenseType, source string }{
		{"basic", "account"}, {"Basic", "Account"}, {"Express", "ACCOUNT"}, {"express", "account"},
	}
	for _, tc := range cases {
		model := groupEntitlementImportModel("2e03ed0e-f3e9-4a15-a036-2e9b949e106e")
		model.AccountLicenseType = types.StringValue(tc.licenseType)
		model.LicensingSource = types.StringValue(tc.source)
		require.False(t, flattenGroupEntitlementFramework(&model, groupEntitlementTestEntitlement(t)).HasError())
		require.Equal(t, tc.licenseType, model.AccountLicenseType.ValueString(), "account_license_type %q", tc.licenseType)
		require.Equal(t, tc.source, model.LicensingSource.ValueString(), "licensing_source %q", tc.source)
	}
}

func TestGroupEntitlementFlatten_ReportsServiceValueWhenDifferent(t *testing.T) {
	model := groupEntitlementImportModel("2e03ed0e-f3e9-4a15-a036-2e9b949e106e")
	model.AccountLicenseType = types.StringValue("stakeholder")
	model.LicensingSource = types.StringValue("msdn")
	require.False(t, flattenGroupEntitlementFramework(&model, groupEntitlementTestEntitlement(t)).HasError())
	require.Equal(t, "express", model.AccountLicenseType.ValueString())
	require.Equal(t, "account", model.LicensingSource.ValueString())
}

func TestGroupEntitlementFlatten_ImportReportsServiceSpelling(t *testing.T) {
	model := groupEntitlementImportModel("2e03ed0e-f3e9-4a15-a036-2e9b949e106e")
	require.False(t, flattenGroupEntitlementFramework(&model, groupEntitlementTestEntitlement(t)).HasError())
	require.Equal(t, "express", model.AccountLicenseType.ValueString())
	require.Equal(t, "account", model.LicensingSource.ValueString())
}

func TestGroupEntitlementExpand_SendsDescriptionMsdnAndProjects(t *testing.T) {
	ctx := context.Background()
	teamIDs, diags := types.SetValueFrom(ctx, types.StringType, []string{groupEntitlementTestTeamID})
	require.False(t, diags.HasError())
	obj, diags := types.ObjectValue(groupEntitlementProjectAttrTypes(), map[string]attr.Value{
		"project_id": types.StringValue(groupEntitlementTestProjectID), "project_name": types.StringUnknown(),
		"group_type": types.StringValue("projectReader"), "group_display_name": types.StringUnknown(),
		"team_ids": teamIDs, "team_names": types.SetUnknown(types.StringType),
		"assignment_source": types.StringUnknown(), "project_permission_inherited": types.StringUnknown(),
	})
	require.False(t, diags.HasError())
	set, diags := types.SetValue(types.ObjectType{AttrTypes: groupEntitlementProjectAttrTypes()}, []attr.Value{obj})
	require.False(t, diags.HasError())

	model := groupEntitlementImportModel("")
	model.DisplayName = types.StringValue("ops")
	model.Origin = types.StringValue("vsts")
	model.OriginID = types.StringValue("")
	model.Description = types.StringValue("ops group")
	model.MsdnLicenseType = types.StringValue("professional")
	model.ProjectEntitlements = set

	ge, err := expandGroupEntitlementFramework(context.Background(), &model, "Basic", "msdn")
	require.NoError(t, err)
	require.Equal(t, "express", string(*ge.LicenseRule.AccountLicenseType), "basic is sent as the service's express")
	require.Equal(t, "professional", string(*ge.LicenseRule.MsdnLicenseType))
	require.Equal(t, "ops group", *ge.Group.Description)
	require.NotNil(t, ge.ProjectEntitlements)
	pe := (*ge.ProjectEntitlements)[0]
	require.Equal(t, groupEntitlementTestProjectID, pe.ProjectRef.Id.String())
	require.Equal(t, "projectReader", string(*pe.Group.GroupType))
	require.Equal(t, groupEntitlementTestTeamID, (*pe.TeamRefs)[0].Id.String())

	// unset optional writables are not sent
	bare := groupEntitlementImportModel("")
	bare.DisplayName = types.StringValue("ops")
	bare.Origin = types.StringValue("vsts")
	bare.OriginID = types.StringValue("")
	ge, err = expandGroupEntitlementFramework(context.Background(), &bare, "express", "account")
	require.NoError(t, err)
	require.Nil(t, ge.LicenseRule.MsdnLicenseType)
	require.Nil(t, ge.Group.Description)
	require.Nil(t, ge.ProjectEntitlements)
}

func TestGroupEntitlementExpand_RejectsBadProjectID(t *testing.T) {
	obj, diags := types.ObjectValue(groupEntitlementProjectAttrTypes(), map[string]attr.Value{
		"project_id": types.StringValue("not-a-uuid"), "project_name": types.StringNull(),
		"group_type": types.StringValue("projectReader"), "group_display_name": types.StringNull(),
		"team_ids": types.SetNull(types.StringType), "team_names": types.SetNull(types.StringType),
		"assignment_source": types.StringNull(), "project_permission_inherited": types.StringNull(),
	})
	require.False(t, diags.HasError())
	set, _ := types.SetValue(types.ObjectType{AttrTypes: groupEntitlementProjectAttrTypes()}, []attr.Value{obj})
	model := groupEntitlementImportModel("")
	model.ProjectEntitlements = set
	_, err := expandGroupEntitlementFramework(context.Background(), &model, "express", "account")
	require.ErrorContains(t, err, "not a UUID")
}

// Item 178: a group entitlement carries its licence under /licenseRule.
func TestGroupEntitlementUpdateOps_LicenceChangePatchesLicenseRule(t *testing.T) {
	state := groupEntitlementImportModel("x")
	require.False(t, flattenGroupEntitlementFramework(&state, groupEntitlementTestEntitlement(t)).HasError())
	plan := state
	plan.AccountLicenseType = types.StringValue("Stakeholder")
	plan.MsdnLicenseType = types.StringUnknown()

	ops, err := groupEntitlementUpdateOps(context.Background(), &plan, &state)
	require.NoError(t, err)
	require.Len(t, ops, 1)
	require.Equal(t, "/licenseRule", *ops[0].Path)
	require.Equal(t, "replace", string(*ops[0].Op))
	require.Equal(t, map[string]string{"accountLicenseType": "stakeholder", "licensingSource": "account"}, ops[0].Value)
}

func TestGroupEntitlementUpdateOps_NoChangeNoOps(t *testing.T) {
	state := groupEntitlementImportModel("x")
	require.False(t, flattenGroupEntitlementFramework(&state, groupEntitlementTestEntitlement(t)).HasError())
	plan := state
	plan.AccountLicenseType = types.StringValue("basic") // alias of the stored express
	plan.LicensingSource = types.StringValue("Account")
	plan.MsdnLicenseType = types.StringUnknown()
	plan.RuleOption = types.StringValue("testApplyGroupRule")

	ops, err := groupEntitlementUpdateOps(context.Background(), &plan, &state)
	require.NoError(t, err)
	require.Empty(t, ops)
}

func TestGroupEntitlementUpdateOps_MsdnChangeIsSent(t *testing.T) {
	state := groupEntitlementImportModel("x")
	require.False(t, flattenGroupEntitlementFramework(&state, groupEntitlementTestEntitlement(t)).HasError())
	plan := state
	plan.LicensingSource = types.StringValue("msdn")
	plan.MsdnLicenseType = types.StringValue("enterprise")

	ops, err := groupEntitlementUpdateOps(context.Background(), &plan, &state)
	require.NoError(t, err)
	require.Len(t, ops, 1)
	require.Equal(t, map[string]string{"accountLicenseType": "express", "licensingSource": "msdn", "msdnLicenseType": "enterprise"}, ops[0].Value)
}

func TestGroupEntitlementUpdateOps_ProjectAddAndRemove(t *testing.T) {
	ctx := context.Background()
	state := groupEntitlementImportModel("x")
	require.False(t, flattenGroupEntitlementFramework(&state, groupEntitlementTestEntitlement(t)).HasError())

	other := "99999999-8888-7777-6666-555555555555"
	plan := state
	obj, diags := types.ObjectValue(groupEntitlementProjectAttrTypes(), map[string]attr.Value{
		"project_id": types.StringValue(other), "project_name": types.StringUnknown(),
		"group_type": types.StringValue("projectAdministrator"), "group_display_name": types.StringUnknown(),
		"team_ids": types.SetUnknown(types.StringType), "team_names": types.SetUnknown(types.StringType),
		"assignment_source": types.StringUnknown(), "project_permission_inherited": types.StringUnknown(),
	})
	require.False(t, diags.HasError())
	plan.ProjectEntitlements, _ = types.SetValue(types.ObjectType{AttrTypes: groupEntitlementProjectAttrTypes()}, []attr.Value{obj})
	plan.MsdnLicenseType = types.StringUnknown()

	ops, err := groupEntitlementUpdateOps(ctx, &plan, &state)
	require.NoError(t, err)
	require.Len(t, ops, 2)
	require.Equal(t, "add", string(*ops[0].Op))
	require.Equal(t, "/projectEntitlements", *ops[0].Path)
	require.Equal(t, other, ops[0].Value.(memberentitlementmanagement.ProjectEntitlement).ProjectRef.Id.String())
	require.Equal(t, "remove", string(*ops[1].Op))
	require.Equal(t, "/projectEntitlements/"+groupEntitlementTestProjectID, *ops[1].Path)

	// an unchanged placement (team ids left unknown) produces no operation
	same := state
	same.MsdnLicenseType = types.StringUnknown()
	ops, err = groupEntitlementUpdateOps(ctx, &same, &state)
	require.NoError(t, err)
	require.Empty(t, ops)
}

// Items 089, 090 and the msdn / rule_option / group_type enums.
func TestGroupEntitlementSchema_Validators(t *testing.T) {
	ctx := context.Background()
	s := groupEntitlementTestSchema(t)
	run := func(vs []validator.String, value string) bool {
		for _, v := range vs {
			resp := &validator.StringResponse{}
			v.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	strValidators := func(name string) []validator.String { return s.Attributes[name].(schema.StringAttribute).Validators }

	cases := []struct {
		attr     string
		accepted []string
		rejected []string
	}{
		{"account_license_type", []string{"none", "earlyAdopter", "basic", "Basic", "express", "EXPRESS", "professional", "advanced", "stakeholder"}, []string{"", "gold", "express "}},
		{"licensing_source", []string{"none", "account", "Account", "msdn", "profile", "auto", "trial"}, []string{"", "subscription"}},
		{"msdn_license_type", []string{"none", "eligible", "professional", "platforms", "testProfessional", "premium", "ultimate", "enterprise"}, []string{"", "gold"}},
		{"rule_option", []string{"applyGroupRule", "testApplyGroupRule"}, []string{"", "applygrouprule", "apply"}},
	}
	for _, tc := range cases {
		for _, v := range tc.accepted {
			require.True(t, run(strValidators(tc.attr), v), "%s should accept %q", tc.attr, v)
		}
		for _, v := range tc.rejected {
			require.False(t, run(strValidators(tc.attr), v), "%s should reject %q", tc.attr, v)
		}
	}

	nested := s.Attributes["project_entitlements"].(schema.SetNestedAttribute).NestedObject.Attributes
	groupType := nested["group_type"].(schema.StringAttribute).Validators
	for _, v := range []string{"projectStakeholder", "projectReader", "projectContributor", "projectAdministrator"} {
		require.True(t, run(groupType, v), "group_type should accept %q", v)
	}
	for _, v := range []string{"custom", "Contributors", ""} {
		require.False(t, run(groupType, v), "group_type should reject %q", v)
	}
	projectID := nested["project_id"].(schema.StringAttribute).Validators
	require.True(t, run(projectID, groupEntitlementTestProjectID))
	require.False(t, run(projectID, "Fabrikam"))
}

func TestGroupEntitlementSchema_NewAttributesAreAdditive(t *testing.T) {
	s := groupEntitlementTestSchema(t)
	for _, name := range []string{"id", "display_name", "origin_id", "origin", "account_license_type", "licensing_source", "principal_name", "descriptor"} {
		require.Contains(t, s.Attributes, name, "existing attribute %s must stay", name)
	}
	computedOnly := []string{
		"subject_kind", "domain", "mail_address", "is_deleted", "assignment_source", "license_display_name",
		"license_status", "license_status_message", "status", "last_executed",
	}
	for _, name := range computedOnly {
		a := s.Attributes[name]
		require.NotNil(t, a, name)
		require.True(t, a.IsComputed() && !a.IsOptional() && !a.IsRequired(), "%s must be computed-only", name)
	}
	for _, name := range []string{"description", "msdn_license_type", "project_entitlements"} {
		require.True(t, s.Attributes[name].IsOptional() && s.Attributes[name].IsComputed(), name)
	}
	for _, name := range []string{"rule_option", "remove_group_membership"} {
		require.True(t, s.Attributes[name].IsOptional() && !s.Attributes[name].IsComputed(), name)
	}
}
