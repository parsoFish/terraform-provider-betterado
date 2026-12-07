//go:build all || memberentitlementmanagement

package memberentitlementmanagement

import (
	"context"
	"net/http"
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
	uetestEntitlementID = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	uetestProjectID     = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	uetestSecondProject = uuid.MustParse("33333333-3333-3333-3333-333333333333")
	uetestTeamID        = uuid.MustParse("44444444-4444-4444-4444-444444444444")
	uetestOtherTeamID   = uuid.MustParse("55555555-5555-5555-5555-555555555555")
)

const uetestPrincipalName = "Jane.Doe@Contoso.example"

func uetestResourceSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewUserEntitlementResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

// uetestNullModel returns a model whose every attribute is a typed null.
func uetestNullModel() userEntitlementModel {
	null := types.StringNull()
	return userEntitlementModel{
		ID: null, PrincipalName: null, OriginID: null, Origin: null, AccountLicenseType: null,
		LicensingSource: null, MsdnLicenseType: null, GitHubLicenseType: null, Descriptor: null, DisplayName: null,
		SubjectKind: null, Domain: null, MailAddress: null, DirectoryAlias: null, MetaType: null,
		IsDeletedInOrigin: types.BoolNull(), DateCreated: null, LastAccessedDate: null,
		AssignmentSource: null, LicenseDisplayName: null, LicenseStatus: null, LicenseStatusMsg: null,
		GroupAssignments:    types.ListNull(types.ObjectType{AttrTypes: userEntitlementGroupAttrTypes}),
		ProjectEntitlements: types.ListNull(types.ObjectType{AttrTypes: userEntitlementProjectAttrTypes}),
		AccountEntitlement:  types.ObjectNull(userEntitlementAccountAttrTypes),
	}
}

// uetestPlanModel is a plan-shaped model: the configured values are set and
// every computed attribute is unknown.
func uetestPlanModel(accountLicenseType, licensingSource string) userEntitlementModel {
	unknown := types.StringUnknown()
	return userEntitlementModel{
		ID: unknown, PrincipalName: types.StringValue(uetestPrincipalName), OriginID: unknown, Origin: unknown,
		AccountLicenseType: types.StringValue(accountLicenseType), LicensingSource: types.StringValue(licensingSource),
		MsdnLicenseType: unknown, GitHubLicenseType: unknown, Descriptor: unknown, DisplayName: unknown,
		SubjectKind: unknown, Domain: unknown, MailAddress: unknown, DirectoryAlias: unknown, MetaType: unknown,
		IsDeletedInOrigin: types.BoolUnknown(), DateCreated: unknown, LastAccessedDate: unknown,
		AssignmentSource: unknown, LicenseDisplayName: unknown, LicenseStatus: unknown, LicenseStatusMsg: unknown,
		GroupAssignments:    types.ListUnknown(types.ObjectType{AttrTypes: userEntitlementGroupAttrTypes}),
		ProjectEntitlements: types.ListUnknown(types.ObjectType{AttrTypes: userEntitlementProjectAttrTypes}),
		AccountEntitlement:  types.ObjectUnknown(userEntitlementAccountAttrTypes),
	}
}

func uetestProjectList(t *testing.T, elems ...userEntitlementProjectModel) types.List {
	t.Helper()
	if elems == nil {
		elems = []userEntitlementProjectModel{}
	}
	l, diags := types.ListValueFrom(context.Background(), types.ObjectType{AttrTypes: userEntitlementProjectAttrTypes}, elems)
	require.False(t, diags.HasError(), "%v", diags)
	return l
}

// uetestPlannedProject is a project element as a plan holds it: team_ids as
// configured (null or a set), every computed field unknown.
func uetestPlannedProject(projectID uuid.UUID, groupType string, teamIDs types.Set) userEntitlementProjectModel {
	unknown := types.StringUnknown()
	return userEntitlementProjectModel{
		ProjectID: types.StringValue(projectID.String()), ProjectName: unknown,
		GroupType: types.StringValue(groupType), GroupDisplayName: unknown,
		TeamIDs: teamIDs, TeamNames: types.SetUnknown(types.StringType),
		AssignmentSource: unknown, ProjectPermissionInherited: unknown,
	}
}

func uetestStringSet(values ...uuid.UUID) types.Set {
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v.String()))
	}
	return types.SetValueMust(types.StringType, elems)
}

func uetestProjectsOf(t *testing.T, l types.List) []userEntitlementProjectModel {
	t.Helper()
	var out []userEntitlementProjectModel
	require.False(t, l.ElementsAs(context.Background(), &out, false).HasError())
	return out
}

func uetestPlan(t *testing.T, m userEntitlementModel) tfsdk.Plan {
	t.Helper()
	return tfsdk.Plan{Schema: uetestResourceSchema(t), Raw: uetestState(t, m).Raw}
}

func uetestState(t *testing.T, m userEntitlementModel) tfsdk.State {
	t.Helper()
	s := uetestResourceSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func uetestEmptyState(t *testing.T) tfsdk.State {
	t.Helper()
	s := uetestResourceSchema(t)
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
}

// uetestAPIEntitlement is an entitlement as the service returns it.
func uetestAPIEntitlement(accountLicenseType licensing.AccountLicenseType, source licensing.LicensingSource, projects ...memberentitlementmanagement.ProjectEntitlement) *memberentitlementmanagement.UserEntitlement {
	status := accounts.AccountUserStatusValues.Active
	assignment := licensing.AssignmentSourceValues.Unknown
	msdn := licensing.MsdnLicenseTypeValues.None
	github := licensing.GitHubLicenseTypeValues.None
	created := azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	accessed := azuredevops.Time{Time: time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)}
	groupStatus := licensingrule.GroupLicensingRuleStatusValues.Applied
	return &memberentitlementmanagement.UserEntitlement{
		Id: &uetestEntitlementID,
		AccessLevel: &licensing.AccessLevel{
			AccountLicenseType: &accountLicenseType,
			LicensingSource:    &source,
			MsdnLicenseType:    &msdn,
			GitHubLicenseType:  &github,
			AssignmentSource:   &assignment,
			LicenseDisplayName: converter.String("Basic"),
			Status:             &status,
			StatusMessage:      converter.String(""),
		},
		DateCreated:      &created,
		LastAccessedDate: &accessed,
		GroupAssignments: &[]memberentitlementmanagement.GroupEntitlement{{
			Id:     &uetestSecondProject,
			Group:  &graph.GraphGroup{DisplayName: converter.String("Contoso Licensing"), Origin: converter.String("aad"), OriginId: converter.String("grp-origin"), Descriptor: converter.String("aadgp.grp")},
			Status: &groupStatus,
		}},
		ProjectEntitlements: &projects,
		User: &graph.GraphUser{
			Origin:            converter.String("aad"),
			OriginId:          converter.String("origin-guid"),
			DisplayName:       converter.String("Jane Doe"),
			Descriptor:        converter.String("aad.jane"),
			PrincipalName:     converter.String("jane.doe@contoso.example"),
			SubjectKind:       converter.String("user"),
			Domain:            converter.String("tenant-guid"),
			MailAddress:       converter.String("jane@contoso.example"),
			DirectoryAlias:    converter.String("jane"),
			IsDeletedInOrigin: converter.Bool(false),
			MetaType:          converter.String("member"),
		},
	}
}

func uetestProject(projectID uuid.UUID, groupType memberentitlementmanagement.GroupType, teams ...uuid.UUID) memberentitlementmanagement.ProjectEntitlement {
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

func uetestNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound), Message: converter.String("not found")}
}

func uetestFastPolling(t *testing.T) {
	t.Helper()
	oldInterval, oldTimeout := userEntitlementPollInterval, userEntitlementPollTimeout
	userEntitlementPollInterval = time.Millisecond
	userEntitlementPollTimeout = 80 * time.Millisecond
	t.Cleanup(func() {
		userEntitlementPollInterval, userEntitlementPollTimeout = oldInterval, oldTimeout
	})
}

// uetestLicensing is a licensing client that answers GetAccountEntitlement
// only; the embedded nil interface panics on any other call, which no test of
// the user entitlement makes.
type uetestLicensing struct {
	licensing.Client
	entitlement *licensing.AccountEntitlement
	err         error
	requested   []uuid.UUID
}

func (l *uetestLicensing) GetAccountEntitlement(_ context.Context, args licensing.GetAccountEntitlementArgs) (*licensing.AccountEntitlement, error) {
	if args.UserId != nil {
		l.requested = append(l.requested, *args.UserId)
	}
	return l.entitlement, l.err
}

// uetestAccountEntitlement is a licensing entitlement as the service returns it.
func uetestAccountEntitlement() *licensing.AccountEntitlement {
	level := licensing.VisualStudioOnlineServiceLevelValues.Express
	origin := licensing.LicensingOriginValues.None
	assigned := azuredevops.Time{Time: time.Date(2024, 6, 19, 8, 45, 14, 0, time.UTC)}
	updated := azuredevops.Time{Time: time.Date(2024, 6, 20, 1, 2, 3, 0, time.UTC)}
	never := azuredevops.Time{Time: time.Time{}}
	return &licensing.AccountEntitlement{
		Rights:               &licensing.AccountRights{Level: &level, Reason: converter.String("")},
		Origin:               &origin,
		AssignmentDate:       &assigned,
		LastUpdated:          &updated,
		ExternalLastSyncDate: &never,
	}
}

func uetestLicensingOf(t *testing.T, agg *client.AggregatedClient) *uetestLicensing {
	t.Helper()
	l, ok := agg.LicensingClient.(*uetestLicensing)
	require.True(t, ok, "the aggregated client carries the licensing stub")
	return l
}

func uetestAggregated(t *testing.T) (*client.AggregatedClient, *azdosdkmocks.MockMemberentitlementmanagementClient, *azdosdkmocks.MockIdentityClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockMemberentitlementmanagementClient(ctrl)
	idMock := azdosdkmocks.NewMockIdentityClient(ctrl)
	return &client.AggregatedClient{
		MemberEntitleManagementClient: mock,
		LicensingClient:               &uetestLicensing{entitlement: uetestAccountEntitlement()},
		IdentityClient:                idMock,
		Ctx:                           context.Background(),
	}, mock, idMock
}

func uetestMockedResource(t *testing.T) (*UserEntitlementResource, *azdosdkmocks.MockMemberentitlementmanagementClient) {
	t.Helper()
	agg, mock, _ := uetestAggregated(t)
	return &UserEntitlementResource{client: agg}, mock
}
