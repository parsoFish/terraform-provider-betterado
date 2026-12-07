//go:build all || memberentitlementmanagement

package memberentitlementmanagement

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/accounts"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func uetestPostResponse(ue *memberentitlementmanagement.UserEntitlement) *memberentitlementmanagement.UserEntitlementsPostResponse {
	return &memberentitlementmanagement.UserEntitlementsPostResponse{IsSuccess: converter.Bool(true), UserEntitlement: ue}
}

func uetestPatchResponse(ue *memberentitlementmanagement.UserEntitlement) *memberentitlementmanagement.UserEntitlementsPatchResponse {
	return &memberentitlementmanagement.UserEntitlementsPatchResponse{IsSuccess: converter.Bool(true), UserEntitlement: ue}
}

func uetestCreate(t *testing.T, r *UserEntitlementResource, plan userEntitlementModel) (*resource.CreateResponse, userEntitlementModel) {
	t.Helper()
	resp := &resource.CreateResponse{State: uetestEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: uetestPlan(t, plan)}, resp)
	var got userEntitlementModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestUserEntitlementCreate_StateComesFromTheWriteResponse(t *testing.T) {
	r, mock := uetestMockedResource(t)
	api := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Stakeholder, licensing.LicensingSourceValues.Account,
		uetestProject(uetestProjectID, memberentitlementmanagement.GroupTypeValues.ProjectReader, uetestTeamID))

	var sent *memberentitlementmanagement.UserEntitlement
	mock.EXPECT().AddUserEntitlement(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a memberentitlementmanagement.AddUserEntitlementArgs) (*memberentitlementmanagement.UserEntitlementsPostResponse, error) {
			sent = a.UserEntitlement
			return uetestPostResponse(api), nil
		})
	// No GetUserEntitlement is expected: gomock fails the test on a read.

	plan := uetestPlanModel("Stakeholder", "account")
	plan.ProjectEntitlements = uetestProjectList(t, uetestPlannedProject(uetestProjectID, "projectReader", uetestStringSet(uetestTeamID)))
	resp, got := uetestCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Equal(t, uetestEntitlementID.String(), got.ID.ValueString())
	require.Equal(t, "Stakeholder", got.AccountLicenseType.ValueString())
	require.Equal(t, uetestPrincipalName, got.PrincipalName.ValueString(), "the configured spelling is kept")
	require.Equal(t, "2026-01-02T03:04:05Z", got.DateCreated.ValueString())
	require.Equal(t, "Jane Doe", got.DisplayName.ValueString())
	require.Len(t, uetestProjectsOf(t, got.ProjectEntitlements), 1)

	require.Equal(t, "user", *sent.User.SubjectKind)
	require.Equal(t, uetestPrincipalName, *sent.User.PrincipalName)
	require.Nil(t, sent.User.Origin, "an unset origin is not sent as an empty string")
	require.Nil(t, sent.User.OriginId)
	require.NotNil(t, sent.ProjectEntitlements)
	require.Equal(t, uetestProjectID, *(*sent.ProjectEntitlements)[0].ProjectRef.Id)
	require.Equal(t, memberentitlementmanagement.GroupTypeValues.ProjectReader, *(*sent.ProjectEntitlements)[0].Group.GroupType)
	require.Equal(t, uetestTeamID, *(*(*sent.ProjectEntitlements)[0].TeamRefs)[0].Id)
}

// The service can acknowledge a write while still serving the old value. State
// must come from a read that shows what was written, not from the first read.
func TestUserEntitlementCreate_StaleWriteResponseIsPolledUntilItCatchesUp(t *testing.T) {
	uetestFastPolling(t)
	r, mock := uetestMockedResource(t)
	stale := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	fresh := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Professional, licensing.LicensingSourceValues.Account)

	mock.EXPECT().AddUserEntitlement(gomock.Any(), gomock.Any()).Return(uetestPostResponse(stale), nil)
	gomock.InOrder(
		mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(stale, nil),
		mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(nil, uetestNotFound()),
		mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(fresh, nil).AnyTimes(),
	)

	resp, got := uetestCreate(t, r, uetestPlanModel("professional", "account"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "professional", got.AccountLicenseType.ValueString())
}

func TestUserEntitlementCreate_NeverCatchingUpIsAClearError(t *testing.T) {
	uetestFastPolling(t)
	r, mock := uetestMockedResource(t)
	stale := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	mock.EXPECT().AddUserEntitlement(gomock.Any(), gomock.Any()).Return(uetestPostResponse(stale), nil)
	mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(stale, nil).AnyTimes()

	resp, _ := uetestCreate(t, r, uetestPlanModel("professional", "account"))
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show the written")
}

func TestUserEntitlementCreate_ReadErrorWhilePollingIsReturned(t *testing.T) {
	uetestFastPolling(t)
	r, mock := uetestMockedResource(t)
	stale := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	mock.EXPECT().AddUserEntitlement(gomock.Any(), gomock.Any()).Return(uetestPostResponse(stale), nil)
	mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp, _ := uetestCreate(t, r, uetestPlanModel("professional", "account"))
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

// memberentitlement-050: an empty response body used to be dereferenced.
func TestUserEntitlementCreate_AddFailureIsReportedAndNeverPanics(t *testing.T) {
	cases := map[string]struct {
		response *memberentitlementmanagement.UserEntitlementsPostResponse
		err      error
	}{
		"transport error":      {err: errors.New("denied")},
		"empty body":           {response: &memberentitlementmanagement.UserEntitlementsPostResponse{}},
		"nil response":         {},
		"isSuccess false":      {response: &memberentitlementmanagement.UserEntitlementsPostResponse{IsSuccess: converter.Bool(false)}},
		"failed operation row": {response: &memberentitlementmanagement.UserEntitlementsPostResponse{IsSuccess: converter.Bool(false), OperationResult: &memberentitlementmanagement.UserEntitlementOperationResult{IsSuccess: converter.Bool(false)}}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r, mock := uetestMockedResource(t)
			mock.EXPECT().AddUserEntitlement(gomock.Any(), gomock.Any()).Return(tc.response, tc.err)
			resp, _ := uetestCreate(t, r, uetestPlanModel("express", "account"))
			require.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestUserEntitlementCreate_NoIDInResponseIsAnError(t *testing.T) {
	r, mock := uetestMockedResource(t)
	mock.EXPECT().AddUserEntitlement(gomock.Any(), gomock.Any()).Return(uetestPostResponse(nil), nil)
	resp, _ := uetestCreate(t, r, uetestPlanModel("express", "account"))
	require.True(t, resp.Diagnostics.HasError())
}

// ── Update ────────────────────────────────────────────────────────────────────

func uetestStoredModel(t *testing.T, api *memberentitlementmanagement.UserEntitlement, prior userEntitlementModel) userEntitlementModel {
	t.Helper()
	prior.ID = types.StringValue(uetestEntitlementID.String())
	diags := flattenUserEntitlementFramework(context.Background(), &prior, api)
	require.False(t, diags.HasError(), "%v", diags)
	return prior
}

func uetestUpdate(t *testing.T, r *UserEntitlementResource, state, plan userEntitlementModel) (*resource.UpdateResponse, userEntitlementModel) {
	t.Helper()
	resp := &resource.UpdateResponse{State: uetestState(t, state)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: uetestPlan(t, plan), State: uetestState(t, state)}, resp)
	var got userEntitlementModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

// memberentitlement-052: the licence change is an in-place update.
func TestUserEntitlementUpdate_LicenceChangeSurvivesAStaleRead(t *testing.T) {
	uetestFastPolling(t)
	r, mock := uetestMockedResource(t)
	old := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	updated := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Stakeholder, licensing.LicensingSourceValues.Account)
	state := uetestStoredModel(t, old, uetestNullModel())

	plan := state
	plan.AccountLicenseType = types.StringValue("stakeholder")
	// The framework replans a computed attribute the configuration leaves out as unknown.
	plan.MsdnLicenseType = types.StringUnknown()

	var ops []webapi.JsonPatchOperation
	mock.EXPECT().UpdateUserEntitlement(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a memberentitlementmanagement.UpdateUserEntitlementArgs) (*memberentitlementmanagement.UserEntitlementsPatchResponse, error) {
			require.Equal(t, uetestEntitlementID, *a.UserId)
			ops = *a.Document
			return uetestPatchResponse(nil), nil // the response carries no object: poll
		})
	gomock.InOrder(
		mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(old, nil).Times(2),
		mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(updated, nil).AnyTimes(),
	)

	resp, got := uetestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "stakeholder", got.AccountLicenseType.ValueString())

	require.Len(t, ops, 1)
	require.Equal(t, "replace", string(*ops[0].Op))
	require.Equal(t, "/accessLevel", *ops[0].Path)
	require.Equal(t, userEntitlementAccessLevelValue{AccountLicenseType: "stakeholder", LicensingSource: "account"}, ops[0].Value)
}

func TestUserEntitlementUpdate_MsdnLicenseTypeIsSent(t *testing.T) {
	r, mock := uetestMockedResource(t)
	old := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	state := uetestStoredModel(t, old, uetestNullModel())

	updated := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Msdn)
	msdn := licensing.MsdnLicenseTypeValues.Professional
	updated.AccessLevel.MsdnLicenseType = &msdn

	plan := state
	plan.LicensingSource = types.StringValue("msdn")
	plan.MsdnLicenseType = types.StringValue("professional")

	var ops []webapi.JsonPatchOperation
	mock.EXPECT().UpdateUserEntitlement(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a memberentitlementmanagement.UpdateUserEntitlementArgs) (*memberentitlementmanagement.UserEntitlementsPatchResponse, error) {
			ops = *a.Document
			return uetestPatchResponse(updated), nil
		})

	resp, got := uetestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "professional", got.MsdnLicenseType.ValueString())
	require.Equal(t, "msdn", got.LicensingSource.ValueString())
	require.Equal(t, userEntitlementAccessLevelValue{AccountLicenseType: "express", LicensingSource: "msdn", MsdnLicenseType: "professional"}, ops[0].Value)
}

func TestUserEntitlementUpdate_ProjectChangesAreAddedNotRepeated(t *testing.T) {
	r, mock := uetestMockedResource(t)
	api := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account,
		uetestProject(uetestProjectID, memberentitlementmanagement.GroupTypeValues.ProjectReader))
	state := uetestStoredModel(t, api, func() userEntitlementModel {
		m := uetestPlanModel("express", "account")
		m.ProjectEntitlements = uetestProjectList(t, uetestPlannedProject(uetestProjectID, "projectReader", types.SetUnknown(types.StringType)))
		return m
	}())

	plan := state
	plan.ProjectEntitlements = uetestProjectList(
		t,
		uetestPlannedProject(uetestProjectID, "projectReader", uetestProjectsOf(t, state.ProjectEntitlements)[0].TeamIDs),
		uetestPlannedProject(uetestSecondProject, "projectContributor", types.SetUnknown(types.StringType)),
	)

	after := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account,
		uetestProject(uetestProjectID, memberentitlementmanagement.GroupTypeValues.ProjectReader),
		uetestProject(uetestSecondProject, memberentitlementmanagement.GroupTypeValues.ProjectContributor))

	var ops []webapi.JsonPatchOperation
	mock.EXPECT().UpdateUserEntitlement(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a memberentitlementmanagement.UpdateUserEntitlementArgs) (*memberentitlementmanagement.UserEntitlementsPatchResponse, error) {
			ops = *a.Document
			return uetestPatchResponse(after), nil
		})

	resp, got := uetestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, uetestProjectsOf(t, got.ProjectEntitlements), 2)

	require.Len(t, ops, 1, "the licence did not change and the first project is unchanged")
	require.Equal(t, "add", string(*ops[0].Op))
	require.Equal(t, "/projectEntitlements", *ops[0].Path)
	added, ok := ops[0].Value.(memberentitlementmanagement.ProjectEntitlement)
	require.True(t, ok)
	require.Equal(t, uetestSecondProject, *added.ProjectRef.Id)
}

func TestUserEntitlementUpdate_NothingStoredChangedMakesNoWrite(t *testing.T) {
	r, mock := uetestMockedResource(t)
	api := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	state := uetestStoredModel(t, api, uetestNullModel())
	plan := state
	// Only a computed attribute is replanned, and the licence is spelled as an alias.
	plan.LastAccessedDate = types.StringUnknown()
	plan.AccountLicenseType = types.StringValue("basic")
	mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(api, nil)

	resp, got := uetestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "2026-02-03T04:05:06Z", got.LastAccessedDate.ValueString())
	require.Equal(t, "basic", got.AccountLicenseType.ValueString(), "the configured alias is kept")
}

// memberentitlement-050: the patch response is checked before it is dereferenced.
func TestUserEntitlementUpdate_FailedPatchIsReportedAndNeverPanics(t *testing.T) {
	api := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	state := uetestStoredModel(t, api, uetestNullModel())
	plan := state
	plan.AccountLicenseType = types.StringValue("stakeholder")

	cases := map[string]struct {
		response *memberentitlementmanagement.UserEntitlementsPatchResponse
		err      error
	}{
		"transport error": {err: errors.New("conflict")},
		"isSuccess false": {response: &memberentitlementmanagement.UserEntitlementsPatchResponse{IsSuccess: converter.Bool(false)}},
		"empty body":      {response: &memberentitlementmanagement.UserEntitlementsPatchResponse{}},
		"nil response":    {},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r, mock := uetestMockedResource(t)
			mock.EXPECT().UpdateUserEntitlement(gomock.Any(), gomock.Any()).Return(tc.response, tc.err)
			resp, _ := uetestUpdate(t, r, state, plan)
			require.True(t, resp.Diagnostics.HasError())
		})
	}
}

// ── Read / Import / Delete ────────────────────────────────────────────────────

func uetestRead(t *testing.T, r *UserEntitlementResource, state userEntitlementModel) (*resource.ReadResponse, userEntitlementModel) {
	t.Helper()
	resp := &resource.ReadResponse{State: uetestState(t, state)}
	r.Read(context.Background(), resource.ReadRequest{State: uetestState(t, state)}, resp)
	var got userEntitlementModel
	if !resp.Diagnostics.HasError() && !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestUserEntitlementRead_GoneOnlyOnNotFoundOrDeleted(t *testing.T) {
	api := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	state := uetestStoredModel(t, api, uetestNullModel())

	r, mock := uetestMockedResource(t)
	mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(nil, uetestNotFound())
	resp, _ := uetestRead(t, r, state)
	require.False(t, resp.Diagnostics.HasError())
	require.True(t, resp.State.Raw.IsNull(), "404 removes the resource from state")

	r, mock = uetestMockedResource(t)
	mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 upstream"))
	resp, _ = uetestRead(t, r, state)
	require.True(t, resp.Diagnostics.HasError(), "any other error is a diagnostic")
	require.False(t, resp.State.Raw.IsNull(), "and the resource is kept")

	for _, status := range []accounts.AccountUserStatus{accounts.AccountUserStatusValues.Deleted, accounts.AccountUserStatusValues.None} {
		deleted := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
		deleted.AccessLevel.Status = &status
		r, mock = uetestMockedResource(t)
		mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(deleted, nil)
		resp, _ = uetestRead(t, r, state)
		require.False(t, resp.Diagnostics.HasError())
		require.True(t, resp.State.Raw.IsNull(), "status %s means removed", status)
	}
}

func TestUserEntitlementRead_RefreshesComputedFields(t *testing.T) {
	api := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	state := uetestStoredModel(t, api, uetestPlanModel("express", "account"))

	newer := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	newer.User.MailAddress = converter.String("new@contoso.example")
	r, mock := uetestMockedResource(t)
	mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(newer, nil)
	resp, got := uetestRead(t, r, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "new@contoso.example", got.MailAddress.ValueString())
}

func uetestImport(t *testing.T, r *UserEntitlementResource, id string) (*resource.ImportStateResponse, userEntitlementModel) {
	t.Helper()
	resp := &resource.ImportStateResponse{State: uetestEmptyState(t)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
	var got userEntitlementModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

// memberentitlement-182
func TestUserEntitlementImport_MissingRemoteObjectIsAnError(t *testing.T) {
	r, mock := uetestMockedResource(t)
	mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(nil, uetestNotFound())
	resp, _ := uetestImport(t, r, uetestEntitlementID.String())
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "Cannot import non-existent remote object", resp.Diagnostics.Errors()[0].Summary())

	deleted := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	status := accounts.AccountUserStatusValues.None
	deleted.AccessLevel.Status = &status
	r, mock = uetestMockedResource(t)
	mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(deleted, nil)
	resp, _ = uetestImport(t, r, uetestEntitlementID.String())
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "Cannot import non-existent remote object", resp.Diagnostics.Errors()[0].Summary())
}

func TestUserEntitlementImport_RejectsBadIDsAndReportsReadErrors(t *testing.T) {
	r, _ := uetestMockedResource(t)
	resp, _ := uetestImport(t, r, "not an id")
	require.True(t, resp.Diagnostics.HasError())

	r, mock := uetestMockedResource(t)
	mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(nil, errors.New("503"))
	resp, _ = uetestImport(t, r, uetestEntitlementID.String())
	require.True(t, resp.Diagnostics.HasError())
	require.NotEqual(t, "Cannot import non-existent remote object", resp.Diagnostics.Errors()[0].Summary())
}

func TestUserEntitlementImport_ByUPNResolvesTheIdentity(t *testing.T) {
	agg, mock, idMock := uetestAggregated(t)
	r := &UserEntitlementResource{client: agg}
	idMock.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).
		Return(&[]identity.Identity{{Id: &uetestEntitlementID}}, nil)
	mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).
		Return(uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account), nil)

	resp, got := uetestImport(t, r, "jane.doe@contoso.example")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, uetestEntitlementID.String(), got.ID.ValueString())

	// An identity without an id is an error, not a nil dereference.
	agg, _, idMock = uetestAggregated(t)
	r = &UserEntitlementResource{client: agg}
	idMock.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{{}}, nil)
	resp, _ = uetestImport(t, r, "jane.doe@contoso.example")
	require.True(t, resp.Diagnostics.HasError())
}

func TestUserEntitlementImport_PopulatesEveryAttribute(t *testing.T) {
	r, mock := uetestMockedResource(t)
	api := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account,
		uetestProject(uetestProjectID, memberentitlementmanagement.GroupTypeValues.ProjectReader, uetestTeamID))
	mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(api, nil)
	resp, got := uetestImport(t, r, uetestEntitlementID.String())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, uetestEntitlementID.String(), got.ID.ValueString())
	require.Equal(t, "origin-guid", got.OriginID.ValueString())
	require.Equal(t, "express", got.AccountLicenseType.ValueString())
	require.Len(t, uetestProjectsOf(t, got.ProjectEntitlements), 1)
}

func TestUserEntitlementDelete_RemovesByID(t *testing.T) {
	r, mock := uetestMockedResource(t)
	state := uetestStoredModel(t, uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account), uetestNullModel())

	mock.EXPECT().DeleteUserEntitlement(gomock.Any(), memberentitlementmanagement.DeleteUserEntitlementArgs{UserId: &uetestEntitlementID}).Return(nil)
	resp := &resource.DeleteResponse{State: uetestState(t, state)}
	r.Delete(context.Background(), resource.DeleteRequest{State: uetestState(t, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	r, mock = uetestMockedResource(t)
	mock.EXPECT().DeleteUserEntitlement(gomock.Any(), gomock.Any()).Return(errors.New("forbidden"))
	resp = &resource.DeleteResponse{State: uetestState(t, state)}
	r.Delete(context.Background(), resource.DeleteRequest{State: uetestState(t, state)}, resp)
	require.True(t, resp.Diagnostics.HasError())
}
