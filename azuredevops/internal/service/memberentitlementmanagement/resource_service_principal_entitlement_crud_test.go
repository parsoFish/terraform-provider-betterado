//go:build all || memberentitlementmanagement

package memberentitlementmanagement

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/accounts"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func speTestNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound), Message: converter.String("not found")}
}

func speTestPostResponse(spe *memberentitlementmanagement.ServicePrincipalEntitlement) *memberentitlementmanagement.ServicePrincipalEntitlementsPostResponse {
	return &memberentitlementmanagement.ServicePrincipalEntitlementsPostResponse{IsSuccess: converter.Bool(true), ServicePrincipalEntitlement: spe}
}

func speTestPatchResponse(spe *memberentitlementmanagement.ServicePrincipalEntitlement) *memberentitlementmanagement.ServicePrincipalEntitlementsPatchResponse {
	return &memberentitlementmanagement.ServicePrincipalEntitlementsPatchResponse{IsSuccess: converter.Bool(true), ServicePrincipalEntitlement: spe}
}

func speTestCreate(t *testing.T, r *ServicePrincipalEntitlementResource, plan servicePrincipalEntitlementModel) (*resource.CreateResponse, servicePrincipalEntitlementModel) {
	t.Helper()
	resp := &resource.CreateResponse{State: speTestEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: speTestPlan(t, plan)}, resp)
	var got servicePrincipalEntitlementModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestServicePrincipalEntitlementCreate_StateComesFromTheWriteResponse(t *testing.T) {
	r, mock := speTestMockedResource(t)
	api := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Stakeholder, licensing.LicensingSourceValues.Account,
		speTestProject(speTestProjectID, memberentitlementmanagement.GroupTypeValues.ProjectReader, speTestTeamID))

	var sent *memberentitlementmanagement.ServicePrincipalEntitlement
	mock.EXPECT().AddServicePrincipalEntitlement(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a memberentitlementmanagement.AddServicePrincipalEntitlementArgs) (*memberentitlementmanagement.ServicePrincipalEntitlementsPostResponse, error) {
			sent = a.ServicePrincipalEntitlement
			return speTestPostResponse(api), nil
		})
	// No GetServicePrincipalEntitlement is expected: gomock fails the test on a read.

	plan := speTestPlanModel("Stakeholder", "account")
	plan.ProjectEntitlements = speTestProjectList(t, speTestPlannedProject(speTestProjectID, "projectReader", speTestStringSet(speTestTeamID)))
	resp, got := speTestCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Equal(t, speTestEntitlementID.String(), got.ID.ValueString())
	require.Equal(t, "Stakeholder", got.AccountLicenseType.ValueString())
	require.Equal(t, "fabrikam-deploy", got.PrincipalName.ValueString())
	require.Equal(t, "2026-01-02T03:04:05Z", got.DateCreated.ValueString())
	require.Len(t, speTestProjectsOf(t, got.ProjectEntitlements), 1)

	require.NotNil(t, sent.ProjectEntitlements)
	require.Equal(t, speTestProjectID, *(*sent.ProjectEntitlements)[0].ProjectRef.Id)
	require.Equal(t, memberentitlementmanagement.GroupTypeValues.ProjectReader, *(*sent.ProjectEntitlements)[0].Group.GroupType)
	require.Equal(t, speTestTeamID, *(*(*sent.ProjectEntitlements)[0].TeamRefs)[0].Id)
}

// The service can acknowledge a write while still serving the old value. State
// must come from a read that shows what was written, not from the first read.
func TestServicePrincipalEntitlementCreate_StaleWriteResponseIsPolledUntilItCatchesUp(t *testing.T) {
	speTestFastPolling(t)
	r, mock := speTestMockedResource(t)
	stale := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	fresh := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Professional, licensing.LicensingSourceValues.Account)

	mock.EXPECT().AddServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(speTestPostResponse(stale), nil)
	gomock.InOrder(
		mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(stale, nil),
		mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(nil, speTestNotFound()),
		mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(fresh, nil).AnyTimes(),
	)

	resp, got := speTestCreate(t, r, speTestPlanModel("professional", "account"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "professional", got.AccountLicenseType.ValueString())
}

func TestServicePrincipalEntitlementCreate_NeverCatchingUpIsAClearError(t *testing.T) {
	speTestFastPolling(t)
	r, mock := speTestMockedResource(t)
	stale := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	mock.EXPECT().AddServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(speTestPostResponse(stale), nil)
	mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(stale, nil).AnyTimes()

	resp, _ := speTestCreate(t, r, speTestPlanModel("professional", "account"))
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show the written")
}

func TestServicePrincipalEntitlementCreate_ReadErrorWhilePollingIsReturned(t *testing.T) {
	speTestFastPolling(t)
	r, mock := speTestMockedResource(t)
	stale := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	mock.EXPECT().AddServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(speTestPostResponse(stale), nil)
	mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp, _ := speTestCreate(t, r, speTestPlanModel("professional", "account"))
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestServicePrincipalEntitlementCreate_AddFailureIsReported(t *testing.T) {
	r, mock := speTestMockedResource(t)
	mock.EXPECT().AddServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))
	resp, _ := speTestCreate(t, r, speTestPlanModel("express", "account"))
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")

	r, mock = speTestMockedResource(t)
	mock.EXPECT().AddServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(
		&memberentitlementmanagement.ServicePrincipalEntitlementsPostResponse{IsSuccess: converter.Bool(false)}, nil,
	)
	resp, _ = speTestCreate(t, r, speTestPlanModel("express", "account"))
	require.True(t, resp.Diagnostics.HasError())
}

func TestServicePrincipalEntitlementCreate_NoIDInResponseIsAnError(t *testing.T) {
	r, mock := speTestMockedResource(t)
	mock.EXPECT().AddServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(speTestPostResponse(nil), nil)
	resp, _ := speTestCreate(t, r, speTestPlanModel("express", "account"))
	require.True(t, resp.Diagnostics.HasError())
}

// ── Update ────────────────────────────────────────────────────────────────────

func speTestStoredModel(t *testing.T, api *memberentitlementmanagement.ServicePrincipalEntitlement, prior servicePrincipalEntitlementModel) servicePrincipalEntitlementModel {
	t.Helper()
	prior.ID = types.StringValue(speTestEntitlementID.String())
	return speTestFlatten(t, prior, api)
}

func speTestUpdate(t *testing.T, r *ServicePrincipalEntitlementResource, state, plan servicePrincipalEntitlementModel) (*resource.UpdateResponse, servicePrincipalEntitlementModel) {
	t.Helper()
	resp := &resource.UpdateResponse{State: speTestState(t, state)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: speTestPlan(t, plan), State: speTestState(t, state)}, resp)
	var got servicePrincipalEntitlementModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestServicePrincipalEntitlementUpdate_LicenceChangeSurvivesAStaleRead(t *testing.T) {
	speTestFastPolling(t)
	r, mock := speTestMockedResource(t)
	old := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	updated := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Stakeholder, licensing.LicensingSourceValues.Account)
	state := speTestStoredModel(t, old, speTestNullModel())

	plan := state
	plan.AccountLicenseType = types.StringValue("stakeholder")

	var ops []webapi.JsonPatchOperation
	mock.EXPECT().UpdateServicePrincipalEntitlement(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a memberentitlementmanagement.UpdateServicePrincipalEntitlementArgs) (*memberentitlementmanagement.ServicePrincipalEntitlementsPatchResponse, error) {
			require.Equal(t, speTestEntitlementID, *a.ServicePrincipalId)
			ops = *a.Document
			return speTestPatchResponse(nil), nil // the response carries no object: poll
		})
	gomock.InOrder(
		mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(old, nil).Times(2),
		mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(updated, nil).AnyTimes(),
	)

	resp, got := speTestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "stakeholder", got.AccountLicenseType.ValueString())

	require.Len(t, ops, 1)
	require.Equal(t, "replace", string(*ops[0].Op))
	require.Equal(t, "/accessLevel", *ops[0].Path)
	require.Equal(t, servicePrincipalEntitlementAccessLevelValue{AccountLicenseType: "stakeholder", LicensingSource: "account"}, ops[0].Value)
}

func TestServicePrincipalEntitlementUpdate_ProjectChangesAreAddedNotRepeated(t *testing.T) {
	r, mock := speTestMockedResource(t)
	api := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account,
		speTestProject(speTestProjectID, memberentitlementmanagement.GroupTypeValues.ProjectReader))
	state := speTestStoredModel(t, api, func() servicePrincipalEntitlementModel {
		m := speTestPlanModel("express", "account")
		m.ProjectEntitlements = speTestProjectList(t, speTestPlannedProject(speTestProjectID, "projectReader", types.SetUnknown(types.StringType)))
		return m
	}())

	plan := state
	plan.ProjectEntitlements = speTestProjectList(
		t,
		speTestPlannedProject(speTestProjectID, "projectReader", speTestProjectsOf(t, state.ProjectEntitlements)[0].TeamIDs),
		speTestPlannedProject(speTestSecondProject, "projectContributor", types.SetUnknown(types.StringType)),
	)

	after := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account,
		speTestProject(speTestProjectID, memberentitlementmanagement.GroupTypeValues.ProjectReader),
		speTestProject(speTestSecondProject, memberentitlementmanagement.GroupTypeValues.ProjectContributor))

	var ops []webapi.JsonPatchOperation
	mock.EXPECT().UpdateServicePrincipalEntitlement(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a memberentitlementmanagement.UpdateServicePrincipalEntitlementArgs) (*memberentitlementmanagement.ServicePrincipalEntitlementsPatchResponse, error) {
			ops = *a.Document
			return speTestPatchResponse(after), nil
		})

	resp, got := speTestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, speTestProjectsOf(t, got.ProjectEntitlements), 2)

	require.Len(t, ops, 1, "the licence did not change and the first project is unchanged")
	require.Equal(t, "add", string(*ops[0].Op))
	require.Equal(t, "/projectEntitlements", *ops[0].Path)
	added, ok := ops[0].Value.(memberentitlementmanagement.ProjectEntitlement)
	require.True(t, ok)
	require.Equal(t, speTestSecondProject, *added.ProjectRef.Id)
}

func TestServicePrincipalEntitlementUpdate_NothingStoredChangedMakesNoWrite(t *testing.T) {
	r, mock := speTestMockedResource(t)
	api := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	state := speTestStoredModel(t, api, speTestNullModel())
	plan := state
	// Only a computed attribute is replanned.
	plan.LastAccessedDate = types.StringUnknown()
	mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(api, nil)

	resp, got := speTestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "2026-02-03T04:05:06Z", got.LastAccessedDate.ValueString())
}

func TestServicePrincipalEntitlementUpdate_FailedPatchIsReported(t *testing.T) {
	r, mock := speTestMockedResource(t)
	api := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	state := speTestStoredModel(t, api, speTestNullModel())
	plan := state
	plan.AccountLicenseType = types.StringValue("stakeholder")

	mock.EXPECT().UpdateServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(
		&memberentitlementmanagement.ServicePrincipalEntitlementsPatchResponse{IsSuccess: converter.Bool(false)}, nil,
	)
	resp, _ := speTestUpdate(t, r, state, plan)
	require.True(t, resp.Diagnostics.HasError())

	r, mock = speTestMockedResource(t)
	mock.EXPECT().UpdateServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(nil, errors.New("conflict"))
	resp, _ = speTestUpdate(t, r, state, plan)
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "conflict")
}

// ── Read / Import ─────────────────────────────────────────────────────────────

func speTestRead(t *testing.T, r *ServicePrincipalEntitlementResource, state servicePrincipalEntitlementModel) (*resource.ReadResponse, servicePrincipalEntitlementModel) {
	t.Helper()
	resp := &resource.ReadResponse{State: speTestState(t, state)}
	r.Read(context.Background(), resource.ReadRequest{State: speTestState(t, state)}, resp)
	var got servicePrincipalEntitlementModel
	if !resp.Diagnostics.HasError() && !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestServicePrincipalEntitlementRead_GoneOnlyOnNotFoundOrDeleted(t *testing.T) {
	api := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	state := speTestStoredModel(t, api, speTestNullModel())

	r, mock := speTestMockedResource(t)
	mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(nil, speTestNotFound())
	resp, _ := speTestRead(t, r, state)
	require.False(t, resp.Diagnostics.HasError())
	require.True(t, resp.State.Raw.IsNull(), "404 removes the resource from state")

	r, mock = speTestMockedResource(t)
	mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 upstream"))
	resp, _ = speTestRead(t, r, state)
	require.True(t, resp.Diagnostics.HasError(), "any other error is a diagnostic")
	require.False(t, resp.State.Raw.IsNull(), "and the resource is kept")

	deleted := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	status := accounts.AccountUserStatusValues.Deleted
	deleted.AccessLevel.Status = &status
	r, mock = speTestMockedResource(t)
	mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(deleted, nil)
	resp, _ = speTestRead(t, r, state)
	require.False(t, resp.Diagnostics.HasError())
	require.True(t, resp.State.Raw.IsNull())

	gone := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	gone.ServicePrincipal.IsDeletedInOrigin = converter.Bool(true)
	r, mock = speTestMockedResource(t)
	mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(gone, nil)
	resp, _ = speTestRead(t, r, state)
	require.True(t, resp.State.Raw.IsNull())
}

func TestServicePrincipalEntitlementRead_RefreshesComputedFields(t *testing.T) {
	api := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	state := speTestStoredModel(t, api, speTestPlanModel("express", "account"))

	newer := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	newer.ServicePrincipal.MailAddress = converter.String("new@fabrikam.example")
	r, mock := speTestMockedResource(t)
	mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(newer, nil)
	resp, got := speTestRead(t, r, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "new@fabrikam.example", got.MailAddress.ValueString())
}

func speTestImport(t *testing.T, r *ServicePrincipalEntitlementResource, id string) (*resource.ImportStateResponse, servicePrincipalEntitlementModel) {
	t.Helper()
	resp := &resource.ImportStateResponse{State: speTestEmptyState(t)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
	var got servicePrincipalEntitlementModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

// memberentitlement-184
func TestServicePrincipalEntitlementImport_MissingRemoteObjectIsAnError(t *testing.T) {
	r, mock := speTestMockedResource(t)
	mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(nil, speTestNotFound())
	resp, _ := speTestImport(t, r, speTestEntitlementID.String())
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "Cannot import non-existent remote object", resp.Diagnostics.Errors()[0].Summary())

	deleted := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	status := accounts.AccountUserStatusValues.None
	deleted.AccessLevel.Status = &status
	r, mock = speTestMockedResource(t)
	mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(deleted, nil)
	resp, _ = speTestImport(t, r, speTestEntitlementID.String())
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "Cannot import non-existent remote object", resp.Diagnostics.Errors()[0].Summary())
}

func TestServicePrincipalEntitlementImport_RejectsNonUUIDAndReportsReadErrors(t *testing.T) {
	r, _ := speTestMockedResource(t)
	resp, _ := speTestImport(t, r, "someone@fabrikam.example")
	require.True(t, resp.Diagnostics.HasError())

	r, mock := speTestMockedResource(t)
	mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(nil, errors.New("503"))
	resp, _ = speTestImport(t, r, speTestEntitlementID.String())
	require.True(t, resp.Diagnostics.HasError())
	require.NotEqual(t, "Cannot import non-existent remote object", resp.Diagnostics.Errors()[0].Summary())
}

func TestServicePrincipalEntitlementImport_PopulatesEveryAttribute(t *testing.T) {
	r, mock := speTestMockedResource(t)
	api := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account,
		speTestProject(speTestProjectID, memberentitlementmanagement.GroupTypeValues.ProjectReader, speTestTeamID))
	mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(api, nil)
	resp, got := speTestImport(t, r, speTestEntitlementID.String())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, speTestEntitlementID.String(), got.ID.ValueString())
	require.Equal(t, speTestOriginID, got.OriginID.ValueString())
	require.Equal(t, "express", got.AccountLicenseType.ValueString())
	require.Len(t, speTestProjectsOf(t, got.ProjectEntitlements), 1)
}
