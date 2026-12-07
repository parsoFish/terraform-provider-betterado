//go:build all || memberentitlementmanagement

package memberentitlementmanagement

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/stretchr/testify/require"
)

func speTestFlatten(t *testing.T, m servicePrincipalEntitlementModel, spe *memberentitlementmanagement.ServicePrincipalEntitlement) servicePrincipalEntitlementModel {
	t.Helper()
	diags := flattenServicePrincipalEntitlementFramework(context.Background(), &m, spe)
	require.False(t, diags.HasError(), "%v", diags)
	return m
}

func speTestProjectsOf(t *testing.T, l types.List) []servicePrincipalEntitlementProjectModel {
	t.Helper()
	var out []servicePrincipalEntitlementProjectModel
	require.False(t, l.ElementsAs(context.Background(), &out, false).HasError())
	return out
}

func TestServicePrincipalEntitlementFlatten_ExposesEveryReadOnlyField(t *testing.T) {
	api := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account,
		speTestProject(speTestProjectID, memberentitlementmanagement.GroupTypeValues.ProjectContributor, speTestTeamID))
	status := licensing.MsdnLicenseTypeValues.Professional
	api.AccessLevel.MsdnLicenseType = &status
	gitHub := licensing.GitHubLicenseTypeValues.Enterprise
	api.AccessLevel.GitHubLicenseType = &gitHub

	got := speTestFlatten(t, speTestNullModel(), api)

	require.Equal(t, "2026-01-02T03:04:05Z", got.DateCreated.ValueString())
	require.Equal(t, "2026-02-03T04:05:06Z", got.LastAccessedDate.ValueString())
	require.Equal(t, "none", got.AssignmentSource.ValueString())
	require.Equal(t, "Basic", got.LicenseDisplayName.ValueString())
	require.Equal(t, "active", got.LicenseStatus.ValueString())
	require.True(t, got.LicenseStatusMsg.IsNull() || got.LicenseStatusMsg.ValueString() == "")
	require.Equal(t, "professional", got.MsdnLicenseType.ValueString())
	require.Equal(t, "enterprise", got.GitHubLicenseType.ValueString())
	require.Equal(t, "fabrikam-deploy", got.PrincipalName.ValueString())
	require.Equal(t, "servicePrincipal", got.SubjectKind.ValueString())
	require.Equal(t, "tenant-guid", got.Domain.ValueString())
	require.Equal(t, "deploy@fabrikam.example", got.MailAddress.ValueString())
	require.Equal(t, "fabrikam", got.DirectoryAlias.ValueString())
	require.Equal(t, "member", got.MetaType.ValueString())
	require.Equal(t, "app-guid", got.ApplicationID.ValueString())
	require.False(t, got.IsDeletedInOrigin.ValueBool())
	require.False(t, got.IsDeletedInOrigin.IsNull())

	var groups []servicePrincipalEntitlementGroupModel
	require.False(t, got.GroupAssignments.ElementsAs(context.Background(), &groups, false).HasError())
	require.Len(t, groups, 1)
	require.Equal(t, "Contoso Licensing", groups[0].DisplayName.ValueString())
	require.Equal(t, "applied", groups[0].Status.ValueString())
	require.Equal(t, "aadgp.grp", groups[0].Descriptor.ValueString())

	projects := speTestProjectsOf(t, got.ProjectEntitlements)
	require.Len(t, projects, 1)
	require.Equal(t, speTestProjectID.String(), projects[0].ProjectID.ValueString())
	require.Equal(t, "Project 22", projects[0].ProjectName.ValueString())
	require.Equal(t, "projectContributor", projects[0].GroupType.ValueString())
	require.Equal(t, "Contributors", projects[0].GroupDisplayName.ValueString())
	require.Equal(t, "none", projects[0].AssignmentSource.ValueString())
	require.Equal(t, "notInherited", projects[0].ProjectPermissionInherited.ValueString())
	require.Len(t, projects[0].TeamIDs.Elements(), 1)
	require.Len(t, projects[0].TeamNames.Elements(), 1)
}

// A response without optional parts must leave every computed attribute known
// (null), never unknown: an unknown value after apply is a provider error.
func TestServicePrincipalEntitlementFlatten_SparseResponseLeavesNothingUnknown(t *testing.T) {
	sparse := &memberentitlementmanagement.ServicePrincipalEntitlement{Id: &speTestEntitlementID}
	got := speTestFlatten(t, speTestPlanModel("express", "account"), sparse)

	for name, v := range map[string]types.String{
		"date_created": got.DateCreated, "last_accessed_date": got.LastAccessedDate, "assignment_source": got.AssignmentSource,
		"license_display_name": got.LicenseDisplayName, "license_status": got.LicenseStatus,
		"license_status_message": got.LicenseStatusMsg, "github_license_type": got.GitHubLicenseType, "principal_name": got.PrincipalName,
		"subject_kind": got.SubjectKind, "domain": got.Domain, "mail_address": got.MailAddress,
		"directory_alias": got.DirectoryAlias, "meta_type": got.MetaType, "application_id": got.ApplicationID,
		"msdn_license_type": got.MsdnLicenseType, "display_name": got.DisplayName, "descriptor": got.Descriptor,
	} {
		require.False(t, v.IsUnknown(), name)
	}
	require.False(t, got.IsDeletedInOrigin.IsUnknown())
	require.False(t, got.GroupAssignments.IsUnknown())
	require.False(t, got.ProjectEntitlements.IsUnknown())
	require.Empty(t, got.ProjectEntitlements.Elements())
	require.Empty(t, got.GroupAssignments.Elements())
}

// memberentitlement-124 / -181: the configured spelling must survive the round
// trip when it means what the API reports, or Terraform fails the apply with
// "inconsistent result after apply".
func TestServicePrincipalEntitlementFlatten_KeepsEquivalentConfiguredSpelling(t *testing.T) {
	cases := []struct {
		name                        string
		configLicense, configSource string
		apiLicense                  licensing.AccountLicenseType
		apiSource                   licensing.LicensingSource
		wantLicense, wantSource     string
	}{
		{"mixed case", "Stakeholder", "ACCOUNT", licensing.AccountLicenseTypeValues.Stakeholder, licensing.LicensingSourceValues.Account, "Stakeholder", "ACCOUNT"},
		{"basic is an alias of express", "basic", "account", licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account, "basic", "account"},
		{"camel case early adopter", "earlyadopter", "account", licensing.AccountLicenseTypeValues.EarlyAdopter, licensing.LicensingSourceValues.Account, "earlyadopter", "account"},
		{"a different value is the API's", "express", "account", licensing.AccountLicenseTypeValues.Professional, licensing.LicensingSourceValues.Msdn, "professional", "msdn"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := speTestFlatten(t, speTestPlanModel(tc.configLicense, tc.configSource), speTestAPIEntitlement(tc.apiLicense, tc.apiSource))
			require.Equal(t, tc.wantLicense, got.AccountLicenseType.ValueString())
			require.Equal(t, tc.wantSource, got.LicensingSource.ValueString())
		})
	}
}

func TestServicePrincipalEntitlementFlatten_ImportStoresTheAPIValues(t *testing.T) {
	got := speTestFlatten(t, speTestNullModel(), speTestAPIEntitlement(licensing.AccountLicenseTypeValues.EarlyAdopter, licensing.LicensingSourceValues.Account))
	require.Equal(t, "earlyAdopter", got.AccountLicenseType.ValueString())
	require.Equal(t, "account", got.LicensingSource.ValueString())
}

func TestServicePrincipalEntitlementFlatten_ProjectsLimitedToThePriorsManagedOnes(t *testing.T) {
	api := speTestAPIEntitlement(
		licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account,
		speTestProject(speTestProjectID, memberentitlementmanagement.GroupTypeValues.ProjectReader, speTestTeamID, speTestOtherTeamID),
		speTestProject(speTestSecondProject, memberentitlementmanagement.GroupTypeValues.ProjectContributor),
	)

	// Prior manages the second project only, and only one of the first's teams is irrelevant.
	prior := speTestPlanModel("express", "account")
	prior.ProjectEntitlements = speTestProjectList(
		t,
		speTestPlannedProject(speTestSecondProject, "projectContributor", types.SetUnknown(types.StringType)),
	)
	got := speTestFlatten(t, prior, api)
	projects := speTestProjectsOf(t, got.ProjectEntitlements)
	require.Len(t, projects, 1)
	require.Equal(t, speTestSecondProject.String(), projects[0].ProjectID.ValueString())

	// Teams are limited to the configured ones.
	prior = speTestPlanModel("express", "account")
	prior.ProjectEntitlements = speTestProjectList(
		t,
		speTestPlannedProject(speTestProjectID, "projectReader", speTestStringSet(speTestTeamID)),
	)
	got = speTestFlatten(t, prior, api)
	projects = speTestProjectsOf(t, got.ProjectEntitlements)
	require.Len(t, projects, 1)
	require.Equal(t, []string{speTestTeamID.String()}, speTestSetStrings(t, projects[0].TeamIDs))

	// No prior: everything, sorted by project id.
	got = speTestFlatten(t, speTestNullModel(), api)
	projects = speTestProjectsOf(t, got.ProjectEntitlements)
	require.Len(t, projects, 2)
	require.Equal(t, speTestProjectID.String(), projects[0].ProjectID.ValueString())
	require.Equal(t, speTestSecondProject.String(), projects[1].ProjectID.ValueString())
	require.Len(t, projects[0].TeamIDs.Elements(), 2)
}

func speTestSetStrings(t *testing.T, s types.Set) []string {
	t.Helper()
	var out []string
	require.False(t, s.ElementsAs(context.Background(), &out, false).HasError())
	return out
}

func TestServicePrincipalEntitlementFlatten_ProjectOrderFollowsThePrior(t *testing.T) {
	api := speTestAPIEntitlement(
		licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account,
		speTestProject(speTestProjectID, memberentitlementmanagement.GroupTypeValues.ProjectReader),
		speTestProject(speTestSecondProject, memberentitlementmanagement.GroupTypeValues.ProjectReader),
	)
	prior := speTestPlanModel("express", "account")
	prior.ProjectEntitlements = speTestProjectList(
		t,
		speTestPlannedProject(speTestSecondProject, "projectReader", types.SetUnknown(types.StringType)),
		speTestPlannedProject(speTestProjectID, "projectReader", types.SetUnknown(types.StringType)),
	)
	projects := speTestProjectsOf(t, speTestFlatten(t, prior, api).ProjectEntitlements)
	require.Equal(t, speTestSecondProject.String(), projects[0].ProjectID.ValueString())
	require.Equal(t, speTestProjectID.String(), projects[1].ProjectID.ValueString())
}

func TestServicePrincipalEntitlementExpand_SendsOnlyWhatIsSet(t *testing.T) {
	plan := speTestPlanModel("Basic", "Account")
	plan.Origin = types.StringUnknown()
	spe, diags := expandServicePrincipalEntitlementFramework(context.Background(), &plan)
	require.False(t, diags.HasError(), "%v", diags)
	require.Equal(t, licensing.AccountLicenseTypeValues.Express, *spe.AccessLevel.AccountLicenseType)
	require.Equal(t, licensing.LicensingSourceValues.Account, *spe.AccessLevel.LicensingSource)
	require.Nil(t, spe.AccessLevel.MsdnLicenseType)
	require.Nil(t, spe.ServicePrincipal.Origin, "an unset origin is left to the service")
	require.Equal(t, "servicePrincipal", *spe.ServicePrincipal.SubjectKind)
	require.Nil(t, spe.ProjectEntitlements)
}

func TestServicePrincipalEntitlementExpand_MsdnAndProjects(t *testing.T) {
	plan := speTestPlanModel("professional", "msdn")
	plan.MsdnLicenseType = types.StringValue("Enterprise")
	plan.ProjectEntitlements = speTestProjectList(
		t,
		speTestPlannedProject(speTestProjectID, "projectContributor", speTestStringSet(speTestTeamID)),
		speTestPlannedProject(speTestSecondProject, "projectReader", types.SetUnknown(types.StringType)),
	)
	spe, diags := expandServicePrincipalEntitlementFramework(context.Background(), &plan)
	require.False(t, diags.HasError(), "%v", diags)
	require.Equal(t, licensing.MsdnLicenseTypeValues.Enterprise, *spe.AccessLevel.MsdnLicenseType)

	projects := *spe.ProjectEntitlements
	require.Len(t, projects, 2)
	require.Equal(t, speTestProjectID, *projects[0].ProjectRef.Id)
	require.Equal(t, memberentitlementmanagement.GroupTypeValues.ProjectContributor, *projects[0].Group.GroupType)
	require.Equal(t, speTestTeamID, *(*projects[0].TeamRefs)[0].Id)
	require.Nil(t, projects[1].TeamRefs, "unset team_ids is left to the service")
}

func TestServicePrincipalEntitlementExpand_RejectsUnparsableValues(t *testing.T) {
	plan := speTestPlanModel("express", "account")
	plan.ProjectEntitlements = speTestProjectList(t, speTestPlannedProject(speTestProjectID, "projectReader", types.SetUnknown(types.StringType)))
	elems := speTestProjectsOf(t, plan.ProjectEntitlements)
	elems[0].ProjectID = types.StringValue("nope")
	l, _ := types.ListValueFrom(context.Background(), plan.ProjectEntitlements.ElementType(context.Background()), elems)
	plan.ProjectEntitlements = l
	_, diags := expandServicePrincipalEntitlementFramework(context.Background(), &plan)
	require.True(t, diags.HasError())

	plan = speTestPlanModel("express", "account")
	plan.MsdnLicenseType = types.StringValue("gold")
	_, diags = expandServicePrincipalEntitlementFramework(context.Background(), &plan)
	require.True(t, diags.HasError())
}
