//go:build all || memberentitlementmanagement

package memberentitlementmanagement

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/accounts"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensingrule"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var (
	speTestEntitlementID = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	speTestProjectID     = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	speTestSecondProject = uuid.MustParse("33333333-3333-3333-3333-333333333333")
	speTestTeamID        = uuid.MustParse("44444444-4444-4444-4444-444444444444")
	speTestOtherTeamID   = uuid.MustParse("55555555-5555-5555-5555-555555555555")
)

const speTestOriginID = "66666666-6666-6666-6666-666666666666"

func speTestResourceSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewServicePrincipalEntitlementResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

// speTestNullModel returns a model whose every attribute is a typed null.
func speTestNullModel() servicePrincipalEntitlementModel {
	null := types.StringNull()
	return servicePrincipalEntitlementModel{
		ID: null, OriginID: null, Origin: null, AccountLicenseType: null, LicensingSource: null,
		MsdnLicenseType: null, DisplayName: null, Descriptor: null, PrincipalName: null,
		SubjectKind: null, Domain: null, MailAddress: null, DirectoryAlias: null,
		IsDeletedInOrigin: types.BoolNull(), MetaType: null, ApplicationID: null,
		DateCreated: null, LastAccessedDate: null, AssignmentSource: null,
		LicenseDisplayName: null, LicenseStatus: null, LicenseStatusMsg: null, GitHubLicenseType: null,
		GroupAssignments:    types.ListNull(types.ObjectType{AttrTypes: servicePrincipalEntitlementGroupAttrTypes}),
		ProjectEntitlements: types.ListNull(types.ObjectType{AttrTypes: servicePrincipalEntitlementProjectAttrTypes}),
	}
}

// speTestUnknownComputed returns a plan-shaped model: the configured values
// are set and every computed attribute is unknown.
func speTestPlanModel(accountLicenseType, licensingSource string) servicePrincipalEntitlementModel {
	unknown := types.StringUnknown()
	return servicePrincipalEntitlementModel{
		ID: unknown, OriginID: types.StringValue(speTestOriginID), Origin: types.StringValue("aad"),
		AccountLicenseType: types.StringValue(accountLicenseType), LicensingSource: types.StringValue(licensingSource),
		MsdnLicenseType: unknown, DisplayName: unknown, Descriptor: unknown, PrincipalName: unknown,
		SubjectKind: unknown, Domain: unknown, MailAddress: unknown, DirectoryAlias: unknown,
		IsDeletedInOrigin: types.BoolUnknown(), MetaType: unknown, ApplicationID: unknown,
		DateCreated: unknown, LastAccessedDate: unknown, AssignmentSource: unknown,
		LicenseDisplayName: unknown, LicenseStatus: unknown, LicenseStatusMsg: unknown, GitHubLicenseType: unknown,
		GroupAssignments:    types.ListUnknown(types.ObjectType{AttrTypes: servicePrincipalEntitlementGroupAttrTypes}),
		ProjectEntitlements: types.ListUnknown(types.ObjectType{AttrTypes: servicePrincipalEntitlementProjectAttrTypes}),
	}
}

func speTestProjectList(t *testing.T, elems ...servicePrincipalEntitlementProjectModel) types.List {
	t.Helper()
	if elems == nil {
		elems = []servicePrincipalEntitlementProjectModel{}
	}
	l, diags := types.ListValueFrom(context.Background(), types.ObjectType{AttrTypes: servicePrincipalEntitlementProjectAttrTypes}, elems)
	require.False(t, diags.HasError(), "%v", diags)
	return l
}

// speTestPlannedProject is a project element as a plan holds it: team_ids as
// configured (null or a set), every computed field unknown.
func speTestPlannedProject(projectID uuid.UUID, groupType string, teamIDs types.Set) servicePrincipalEntitlementProjectModel {
	unknown := types.StringUnknown()
	return servicePrincipalEntitlementProjectModel{
		ProjectID: types.StringValue(projectID.String()), ProjectName: unknown,
		GroupType: types.StringValue(groupType), GroupDisplayName: unknown,
		TeamIDs: teamIDs, TeamNames: types.SetUnknown(types.StringType),
		AssignmentSource: unknown, ProjectPermissionInherited: unknown,
	}
}

func speTestStringSet(values ...uuid.UUID) types.Set {
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v.String()))
	}
	return types.SetValueMust(types.StringType, elems)
}

func speTestPlan(t *testing.T, m servicePrincipalEntitlementModel) tfsdk.Plan {
	t.Helper()
	s := speTestResourceSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Plan{Schema: s, Raw: st.Raw}
}

func speTestState(t *testing.T, m servicePrincipalEntitlementModel) tfsdk.State {
	t.Helper()
	s := speTestResourceSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func speTestEmptyState(t *testing.T) tfsdk.State {
	t.Helper()
	s := speTestResourceSchema(t)
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
}

// speTestAPIEntitlement is an entitlement as the service returns it.
func speTestAPIEntitlement(accountLicenseType licensing.AccountLicenseType, source licensing.LicensingSource, projects ...memberentitlementmanagement.ProjectEntitlement) *memberentitlementmanagement.ServicePrincipalEntitlement {
	status := accounts.AccountUserStatusValues.Active
	assignment := licensing.AssignmentSourceValues.None
	created := azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	accessed := azuredevops.Time{Time: time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)}
	groupStatus := licensingrule.GroupLicensingRuleStatusValues.Applied
	return &memberentitlementmanagement.ServicePrincipalEntitlement{
		Id: &speTestEntitlementID,
		AccessLevel: &licensing.AccessLevel{
			AccountLicenseType: &accountLicenseType,
			LicensingSource:    &source,
			AssignmentSource:   &assignment,
			LicenseDisplayName: converter.String("Basic"),
			Status:             &status,
			StatusMessage:      converter.String(""),
		},
		DateCreated:      &created,
		LastAccessedDate: &accessed,
		GroupAssignments: &[]memberentitlementmanagement.GroupEntitlement{{
			Id:     &speTestSecondProject,
			Group:  &graph.GraphGroup{DisplayName: converter.String("Contoso Licensing"), Origin: converter.String("aad"), OriginId: converter.String("grp-origin"), Descriptor: converter.String("aadgp.grp")},
			Status: &groupStatus,
		}},
		ProjectEntitlements: &projects,
		ServicePrincipal: &graph.GraphServicePrincipal{
			Origin:            converter.String("aad"),
			OriginId:          converter.String(speTestOriginID),
			DisplayName:       converter.String("Fabrikam Deploy"),
			Descriptor:        converter.String("aad.spn"),
			PrincipalName:     converter.String("fabrikam-deploy"),
			SubjectKind:       converter.String("servicePrincipal"),
			Domain:            converter.String("tenant-guid"),
			MailAddress:       converter.String("deploy@fabrikam.example"),
			DirectoryAlias:    converter.String("fabrikam"),
			IsDeletedInOrigin: converter.Bool(false),
			MetaType:          converter.String("member"),
			ApplicationId:     converter.String("app-guid"),
		},
	}
}

func speTestProject(projectID uuid.UUID, groupType memberentitlementmanagement.GroupType, teams ...uuid.UUID) memberentitlementmanagement.ProjectEntitlement {
	inherited := memberentitlementmanagement.ProjectPermissionInheritedValues.NotInherited
	assignment := licensing.AssignmentSourceValues.None
	refs := []memberentitlementmanagement.TeamRef{}
	for i := range teams {
		refs = append(refs, memberentitlementmanagement.TeamRef{Id: &teams[i], Name: converter.String("Team " + teams[i].String()[:2])})
	}
	return memberentitlementmanagement.ProjectEntitlement{
		ProjectRef:                 &memberentitlementmanagement.ProjectRef{Id: &projectID, Name: converter.String("Project " + projectID.String()[:2])},
		Group:                      &memberentitlementmanagement.Group{GroupType: &groupType, DisplayName: converter.String("Contributors")},
		TeamRefs:                   &refs,
		AssignmentSource:           &assignment,
		ProjectPermissionInherited: &inherited,
	}
}

func speTestFastPolling(t *testing.T) {
	t.Helper()
	oldInterval, oldTimeout := servicePrincipalEntitlementPollInterval, servicePrincipalEntitlementPollTimeout
	servicePrincipalEntitlementPollInterval = time.Millisecond
	servicePrincipalEntitlementPollTimeout = 80 * time.Millisecond
	t.Cleanup(func() {
		servicePrincipalEntitlementPollInterval, servicePrincipalEntitlementPollTimeout = oldInterval, oldTimeout
	})
}

func speTestMockedResource(t *testing.T) (*ServicePrincipalEntitlementResource, *azdosdkmocks.MockMemberentitlementmanagementClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockMemberentitlementmanagementClient(ctrl)
	return &ServicePrincipalEntitlementResource{client: &client.AggregatedClient{
		MemberEntitleManagementClient: mock,
		Ctx:                           context.Background(),
	}}, mock
}
