//go:build all || securityroles

package securityroles

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	sdkroles "github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/securityroles"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	testScope      = "distributedtask.environmentreferencerole"
	testResourceID = "proj_7"
	testIdentity   = "1b1c1d1e-aaaa-4bbb-8ccc-0123456789ab"
)

func init() {
	// Keep the polling unit tests fast.
	sraPollInterval = time.Millisecond
}

// ── helpers ───────────────────────────────────────────────────────────────────

func httpErr(code int) error {
	return azuredevops.WrappedError{StatusCode: converter.Int(code), Message: converter.String("boom")}
}

func testSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewSecurityRoleAssignmentResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func baseModel() securityRoleAssignmentModel {
	return securityRoleAssignmentModel{
		ID:         types.StringValue(testScope + "/" + testResourceID + "/" + testIdentity),
		Scope:      types.StringValue(testScope),
		ResourceID: types.StringValue(testResourceID),
		IdentityID: types.StringValue(testIdentity),
		RoleName:   types.StringValue("Reader"),

		IdentityDisplayName: types.StringNull(),
		IdentityUniqueName:  types.StringNull(),
		RoleDisplayName:     types.StringNull(),
		RoleAllowPerms:      types.Int64Null(),
		RoleDenyPerms:       types.Int64Null(),
		RoleIdentifier:      types.StringNull(),
		RoleDescription:     types.StringNull(),
		Access:              types.StringNull(),
		AccessDisplayName:   types.StringNull(),
		Timeouts:            nullTimeouts(),
	}
}

func apiAssignment(identityID, roleName, access string) *sdkroles.SecurityRoleAssignment {
	return &sdkroles.SecurityRoleAssignment{
		Identity: &sdkroles.SecurityRoleIdentity{
			ID:          converter.String(identityID),
			DisplayName: converter.String("Display"),
			UniqueName:  converter.String("[proj]\\Unique"),
		},
		Role: &sdkroles.SecurityRoleDefinition{
			Name:             converter.String(roleName),
			Scope:            converter.String(testScope),
			DisplayName:      converter.String(roleName + " display"),
			Identifier:       converter.String(testScope + "." + roleName),
			Description:      converter.String("role description"),
			AllowPermissions: converter.Int(3),
			DenyPermissions:  converter.Int(0),
		},
		Access:            converter.String(access),
		AccessDisplayName: converter.String(access + " display"),
	}
}

func newResource(t *testing.T) (*securityRoleAssignmentFrameworkResource, *azdosdkmocks.MockSecurityrolesClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockSecurityrolesClient(ctrl)
	return &securityRoleAssignmentFrameworkResource{client: &client.AggregatedClient{SecurityRolesClient: mock}}, mock
}

func stateWith(t *testing.T, m securityRoleAssignmentModel) tfsdk.State {
	t.Helper()
	sch := testSchema(t).Schema
	st := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func planWith(t *testing.T, m securityRoleAssignmentModel) tfsdk.Plan {
	t.Helper()
	sch := testSchema(t).Schema
	pl := tfsdk.Plan{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	require.False(t, pl.Set(context.Background(), m).HasError())
	return pl
}

func emptyState(t *testing.T) tfsdk.State {
	t.Helper()
	sch := testSchema(t).Schema
	return tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
}

func readModel(t *testing.T, st tfsdk.State) securityRoleAssignmentModel {
	t.Helper()
	var m securityRoleAssignmentModel
	require.False(t, st.Get(context.Background(), &m).HasError())
	return m
}

// ── schema ────────────────────────────────────────────────────────────────────

func TestSecurityRoleAssignment_Schema(t *testing.T) {
	sch := testSchema(t).Schema
	for _, a := range []string{
		"id", "scope", "resource_id", "identity_id", "role_name",
		"identity_display_name", "identity_unique_name", "role_display_name",
		"role_allow_permissions", "role_deny_permissions", "role_identifier",
		"role_description", "access", "access_display_name", "timeouts",
	} {
		_, ok := sch.Attributes[a]
		assert.True(t, ok, "attribute %q must exist", a)
	}
	for _, a := range []string{
		"identity_display_name", "identity_unique_name", "role_display_name",
		"role_allow_permissions", "role_deny_permissions", "role_identifier",
		"role_description", "access", "access_display_name",
	} {
		assert.True(t, sch.Attributes[a].IsComputed(), "%q must be computed", a)
		assert.False(t, sch.Attributes[a].IsRequired(), "%q must not be required", a)
	}
}

// ── plan modifiers (securityroles-012, -013) ──────────────────────────────────

func requiresReplace(t *testing.T, attr, state, plan string) bool {
	t.Helper()
	sch := testSchema(t).Schema
	mods := sch.Attributes[attr].(interface {
		StringPlanModifiers() []planmodifier.String
	}).StringPlanModifiers()
	resp := &planmodifier.StringResponse{}
	for _, m := range mods {
		m.PlanModifyString(context.Background(), planmodifier.StringRequest{
			StateValue: types.StringValue(state),
			PlanValue:  types.StringValue(plan),
		}, resp)
	}
	return resp.RequiresReplace
}

func TestSecurityRoleAssignment_ScopeChangeForcesReplace(t *testing.T) {
	assert.True(t, requiresReplace(t, "scope", "distributedtask.library", "distributedtask.variablegroup"))
	assert.False(t, requiresReplace(t, "scope", "distributedtask.library", "distributedtask.library"))
}

func TestSecurityRoleAssignment_IdentityChangeForcesReplace(t *testing.T) {
	other := "2b1c1d1e-aaaa-4bbb-8ccc-0123456789ab"
	assert.True(t, requiresReplace(t, "identity_id", testIdentity, other))
	assert.False(t, requiresReplace(t, "identity_id", testIdentity, testIdentity))
	// A case-only difference is the same identity.
	assert.False(t, requiresReplace(t, "identity_id", testIdentity, "1B1C1D1E-AAAA-4BBB-8CCC-0123456789AB"))
}

func TestSecurityRoleAssignment_UnknownResourceIDReplaces(t *testing.T) {
	resp := &planmodifier.StringResponse{}
	sraRequiresReplace().PlanModifyString(context.Background(), planmodifier.StringRequest{
		StateValue: types.StringValue("a"), PlanValue: types.StringUnknown(),
	}, resp)
	assert.True(t, resp.RequiresReplace)
}

func TestSecurityRoleAssignment_RoleNameChangeDoesNotReplace(t *testing.T) {
	sch := testSchema(t).Schema
	_, hasMods := sch.Attributes["role_name"].(interface {
		StringPlanModifiers() []planmodifier.String
	})
	if hasMods {
		assert.False(t, requiresReplace(t, "role_name", "Reader", "User"))
	}
}

// ── applyAssignment (securityroles-002..010, -018, -019) ──────────────────────

func TestApplyAssignment_FillsComputedFields(t *testing.T) {
	got := applyAssignment(baseModel(), apiAssignment(testIdentity, "Reader", "assigned"))
	assert.Equal(t, "Display", got.IdentityDisplayName.ValueString())
	assert.Equal(t, "[proj]\\Unique", got.IdentityUniqueName.ValueString())
	assert.Equal(t, "Reader display", got.RoleDisplayName.ValueString())
	assert.Equal(t, int64(3), got.RoleAllowPerms.ValueInt64())
	assert.Equal(t, int64(0), got.RoleDenyPerms.ValueInt64())
	assert.False(t, got.RoleDenyPerms.IsNull(), "a zero bitmask is a value, not null")
	assert.Equal(t, testScope+".Reader", got.RoleIdentifier.ValueString())
	assert.Equal(t, "role description", got.RoleDescription.ValueString())
	assert.Equal(t, "assigned", got.Access.ValueString())
	assert.Equal(t, "assigned display", got.AccessDisplayName.ValueString())
}

func TestApplyAssignment_KeepsConfiguredIdentityCasing(t *testing.T) {
	m := baseModel()
	m.IdentityID = types.StringValue("1B1C1D1E-AAAA-4BBB-8CCC-0123456789AB")
	got := applyAssignment(m, apiAssignment(testIdentity, "Reader", "assigned"))
	assert.Equal(t, "1B1C1D1E-AAAA-4BBB-8CCC-0123456789AB", got.IdentityID.ValueString())
}

func TestApplyAssignment_DoesNotMutateInput(t *testing.T) {
	m := baseModel()
	_ = applyAssignment(m, apiAssignment(testIdentity, "Reader", "assigned"))
	assert.True(t, m.Access.IsNull())
}

func TestApplyAssignment_AdoptsDifferentRole(t *testing.T) {
	got := applyAssignment(baseModel(), apiAssignment(testIdentity, "Administrator", "assigned"))
	assert.Equal(t, "Administrator", got.RoleName.ValueString())
}

// ── import (securityroles-001) ────────────────────────────────────────────────

func TestParseAssignmentID(t *testing.T) {
	scope, resID, id, err := parseAssignmentID(testScope + "/" + testResourceID + "/" + testIdentity)
	require.NoError(t, err)
	assert.Equal(t, testScope, scope)
	assert.Equal(t, testResourceID, resID)
	assert.Equal(t, testIdentity, id.String())

	// A resource_id holding slashes survives.
	_, resID, _, err = parseAssignmentID(testScope + "/a/b/" + testIdentity)
	require.NoError(t, err)
	assert.Equal(t, "a/b", resID)

	for _, bad := range []string{"", "x", "a/b", "/b/" + testIdentity, "a//" + testIdentity, "a/b/", "a/b/not-a-uuid"} {
		_, _, _, err := parseAssignmentID(bad)
		assert.Error(t, err, "id %q must be rejected", bad)
	}
}

func TestSecurityRoleAssignment_ImportState(t *testing.T) {
	r, _ := newResource(t)
	resp := &resource.ImportStateResponse{State: emptyState(t)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: testScope + "/" + testResourceID + "/" + testIdentity}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	m := readModel(t, resp.State)
	assert.Equal(t, testScope, m.Scope.ValueString())
	assert.Equal(t, testResourceID, m.ResourceID.ValueString())
	assert.Equal(t, testIdentity, m.IdentityID.ValueString())
	assert.Equal(t, testScope+"/"+testResourceID+"/"+testIdentity, m.ID.ValueString())
}

func TestSecurityRoleAssignment_ImportState_BadID(t *testing.T) {
	r, _ := newResource(t)
	resp := &resource.ImportStateResponse{State: emptyState(t)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "nope"}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

// ── Read (securityroles-017, -018, -019) ──────────────────────────────────────

func doRead(t *testing.T, r *securityRoleAssignmentFrameworkResource, m securityRoleAssignmentModel) *resource.ReadResponse {
	t.Helper()
	resp := &resource.ReadResponse{State: stateWith(t, m)}
	r.Read(context.Background(), resource.ReadRequest{State: stateWith(t, m)}, resp)
	return resp
}

func TestRead_InheritedOnlyRemovesResource(t *testing.T) {
	r, mock := newResource(t)
	mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).
		Return(apiAssignment(testIdentity, "Reader", "inherited"), nil)
	resp := doRead(t, r, baseModel())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "an inherited-only assignment is drift: the resource leaves state")
}

func TestRead_MissingRemovesResource(t *testing.T) {
	r, mock := newResource(t)
	mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(nil, nil)
	resp := doRead(t, r, baseModel())
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func TestRead_404RemovesResource(t *testing.T) {
	r, mock := newResource(t)
	mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(nil, httpErr(404))
	resp := doRead(t, r, baseModel())
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func TestRead_OtherErrorIsReturned(t *testing.T) {
	for _, err := range []error{httpErr(500), httpErr(403), errors.New("dial tcp: not found in cache")} {
		r, mock := newResource(t)
		mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(nil, err)
		resp := doRead(t, r, baseModel())
		assert.True(t, resp.Diagnostics.HasError(), "error %v must surface as a diagnostic", err)
		assert.False(t, resp.State.Raw.IsNull(), "error %v must not remove the resource", err)
	}
}

func TestRead_AssignedPopulatesComputed(t *testing.T) {
	r, mock := newResource(t)
	mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).
		Return(apiAssignment(testIdentity, "Reader", "assigned"), nil)
	resp := doRead(t, r, baseModel())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	m := readModel(t, resp.State)
	assert.Equal(t, "assigned", m.Access.ValueString())
	assert.Equal(t, "Display", m.IdentityDisplayName.ValueString())
}

func TestRead_IdentityCaseOnlyDifferenceIsNoDrift(t *testing.T) {
	r, mock := newResource(t)
	m := baseModel()
	m.IdentityID = types.StringValue("1B1C1D1E-AAAA-4BBB-8CCC-0123456789AB")
	mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).
		Return(apiAssignment(testIdentity, "Reader", "assigned"), nil)
	resp := doRead(t, r, m)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := readModel(t, resp.State)
	assert.Equal(t, "1B1C1D1E-AAAA-4BBB-8CCC-0123456789AB", got.IdentityID.ValueString())
}

// ── Create / Update / Delete ──────────────────────────────────────────────────

func TestCreate_SetsComputedFromPolledAssignment(t *testing.T) {
	r, mock := newResource(t)
	m := baseModel()
	m.ID = types.StringUnknown()
	mock.EXPECT().SetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(nil)
	gomock.InOrder(
		// First poll: still the inherited row; second: the explicit one.
		mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(apiAssignment(testIdentity, "Reader", "inherited"), nil),
		mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(apiAssignment(testIdentity, "Reader", "assigned"), nil).AnyTimes(),
	)
	resp := &resource.CreateResponse{State: emptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: planWith(t, m)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := readModel(t, resp.State)
	assert.Equal(t, testScope+"/"+testResourceID+"/"+testIdentity, got.ID.ValueString())
	assert.Equal(t, "assigned", got.Access.ValueString())
	assert.False(t, got.RoleDisplayName.IsUnknown())
}

func TestCreate_SetError(t *testing.T) {
	r, mock := newResource(t)
	m := baseModel()
	m.ID = types.StringUnknown()
	mock.EXPECT().SetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(httpErr(403))
	resp := &resource.CreateResponse{State: emptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: planWith(t, m)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUpdate_ChangesRoleAndKeepsID(t *testing.T) {
	r, mock := newResource(t)
	plan := baseModel()
	plan.RoleName = types.StringValue("User")
	plan.RoleDisplayName = types.StringUnknown()
	plan.Access = types.StringUnknown()
	mock.EXPECT().SetSecurityRoleAssignment(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a *sdkroles.SetSecurityRoleAssignmentArgs) error {
			assert.Equal(t, "User", *a.RoleName)
			return nil
		},
	)
	mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).
		Return(apiAssignment(testIdentity, "User", "assigned"), nil).AnyTimes()
	resp := &resource.UpdateResponse{State: stateWith(t, baseModel())}
	r.Update(context.Background(), resource.UpdateRequest{Plan: planWith(t, plan), State: stateWith(t, baseModel())}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := readModel(t, resp.State)
	assert.Equal(t, baseModel().ID.ValueString(), got.ID.ValueString())
	assert.Equal(t, "User", got.RoleName.ValueString())
	assert.Equal(t, "User display", got.RoleDisplayName.ValueString())
}

func TestDelete_WaitsUntilInheritedOrGone(t *testing.T) {
	r, mock := newResource(t)
	mock.EXPECT().DeleteSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(nil)
	gomock.InOrder(
		mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(apiAssignment(testIdentity, "Reader", "assigned"), nil),
		mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(apiAssignment(testIdentity, "Reader", "inherited"), nil).AnyTimes(),
	)
	resp := &resource.DeleteResponse{State: stateWith(t, baseModel())}
	r.Delete(context.Background(), resource.DeleteRequest{State: stateWith(t, baseModel())}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestDelete_DeleteErrorSurfaces(t *testing.T) {
	r, mock := newResource(t)
	mock.EXPECT().DeleteSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(httpErr(500))
	resp := &resource.DeleteResponse{State: stateWith(t, baseModel())}
	r.Delete(context.Background(), resource.DeleteRequest{State: stateWith(t, baseModel())}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

// ── polling (securityroles-020, -021) ─────────────────────────────────────────

func TestWaitForAssignment_PermanentErrorStopsAtOnce(t *testing.T) {
	for _, code := range []int{400, 401, 403} {
		r, mock := newResource(t)
		mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(nil, httpErr(code)).Times(1)
		start := time.Now()
		_, err := r.waitForAssignment(context.Background(), testScope, testResourceID, uuid.MustParse(testIdentity), "Reader", time.Minute)
		require.Error(t, err, "status %d", code)
		assert.Less(t, time.Since(start), 5*time.Second)
	}
}

func TestWaitForAssignment_TransientErrorIsRetried(t *testing.T) {
	r, mock := newResource(t)
	gomock.InOrder(
		mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(nil, httpErr(503)),
		mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(nil, nil),
		mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(apiAssignment(testIdentity, "READER", "assigned"), nil).AnyTimes(),
	)
	got, err := r.waitForAssignment(context.Background(), testScope, testResourceID, uuid.MustParse(testIdentity), "reader", time.Minute)
	require.NoError(t, err)
	assert.Equal(t, "assigned", *got.Access)
}

// A stale replica can answer with the old state straight after a fresh one: a
// single matching read is not enough.
func TestWaitForAssignment_StaleReadAfterMatchResetsTheCount(t *testing.T) {
	r, mock := newResource(t)
	gomock.InOrder(
		mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(apiAssignment(testIdentity, "Reader", "assigned"), nil),
		mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(nil, nil),
		mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(apiAssignment(testIdentity, "Reader", "assigned"), nil),
		mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(apiAssignment(testIdentity, "Reader", "assigned"), nil),
	)
	_, err := r.waitForAssignment(context.Background(), testScope, testResourceID, uuid.MustParse(testIdentity), "Reader", time.Minute)
	require.NoError(t, err)
}

func TestWaitForDeletion_StaleReadAfterGoneResetsTheCount(t *testing.T) {
	r, mock := newResource(t)
	gomock.InOrder(
		mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(nil, nil),
		mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(apiAssignment(testIdentity, "Reader", "assigned"), nil),
		mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(nil, nil),
		mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(nil, nil),
	)
	require.NoError(t, r.waitForDeletion(context.Background(), testScope, testResourceID, uuid.MustParse(testIdentity), time.Minute))
}

func TestWaitForAssignment_RoleScopeNeedNotEqualQueryScope(t *testing.T) {
	// For a per-object assignment (a service connection) the API reports the
	// role definition's project-level scope, not the query scope.
	r, mock := newResource(t)
	a := apiAssignment(testIdentity, "Reader", "assigned")
	a.Role.Scope = converter.String("distributedtask.project.serviceendpointrole")
	mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(a, nil).AnyTimes()
	_, err := r.waitForAssignment(context.Background(), "distributedtask.serviceendpointrole", testResourceID, uuid.MustParse(testIdentity), "Reader", time.Minute)
	require.NoError(t, err)
}

func TestWaitForAssignment_ContextCancellationEndsWait(t *testing.T) {
	r, mock := newResource(t)
	mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	sraPollInterval = time.Hour
	defer func() { sraPollInterval = time.Millisecond }()
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	start := time.Now()
	_, err := r.waitForAssignment(ctx, testScope, testResourceID, uuid.MustParse(testIdentity), "Reader", time.Hour)
	require.Error(t, err)
	assert.Less(t, time.Since(start), 5*time.Second, "cancelling the context must interrupt the poll sleep")
}

func TestWaitForAssignment_TimesOut(t *testing.T) {
	r, mock := newResource(t)
	mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	_, err := r.waitForAssignment(context.Background(), testScope, testResourceID, uuid.MustParse(testIdentity), "Reader", 30*time.Millisecond)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "timed out")
}

func TestWaitForDeletion_NotFoundIsDeleted(t *testing.T) {
	r, mock := newResource(t)
	mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(nil, httpErr(404)).AnyTimes()
	require.NoError(t, r.waitForDeletion(context.Background(), testScope, testResourceID, uuid.MustParse(testIdentity), time.Minute))
}

func TestWaitForDeletion_PermanentErrorStopsAtOnce(t *testing.T) {
	r, mock := newResource(t)
	mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(nil, httpErr(401)).Times(1)
	require.Error(t, r.waitForDeletion(context.Background(), testScope, testResourceID, uuid.MustParse(testIdentity), time.Minute))
}

func TestWaitForDeletion_ContextCancellationEndsWait(t *testing.T) {
	r, mock := newResource(t)
	mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(apiAssignment(testIdentity, "Reader", "assigned"), nil).AnyTimes()
	sraPollInterval = time.Hour
	defer func() { sraPollInterval = time.Millisecond }()
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	start := time.Now()
	require.Error(t, r.waitForDeletion(ctx, testScope, testResourceID, uuid.MustParse(testIdentity), time.Hour))
	assert.Less(t, time.Since(start), 5*time.Second)
}

// ── timeouts block (securityroles-020) ────────────────────────────────────────

func TestSecurityRoleAssignment_TimeoutsBlockInSchema(t *testing.T) {
	sch := testSchema(t).Schema
	attr, ok := sch.Attributes["timeouts"]
	require.True(t, ok)
	assert.True(t, attr.IsOptional())
	assert.Equal(t, defaultAssignmentTimeout, 10*time.Minute)
}

func TestWithLastError(t *testing.T) {
	base := errors.New("timed out")
	assert.Equal(t, base, withLastError(base, nil))
	assert.NoError(t, withLastError(nil, errors.New("x")))
	got := withLastError(base, errors.New("503 service unavailable"))
	assert.ErrorIs(t, got, base)
	assert.Contains(t, got.Error(), "503 service unavailable")
}

// ── no-assignment contract of the SDK client (trunk) ──────────────────────────

// A not-found from the SDK client (the ErrAssignmentNotFound sentinel it
// returns when the identity has no assignment) means the assignment was removed
// outside Terraform.
func TestUnitSecurityRoleAssignment_ReadRemovesResourceWhenNotFound(t *testing.T) {
	r, mock := newResource(t)
	mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).
		Return(nil, fmt.Errorf("%w: scope=s", sdkroles.ErrAssignmentNotFound))

	resp := doRead(t, r, baseModel())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "state must be removed")
}

// Any other error is a diagnostic, never treated as "gone".
func TestUnitSecurityRoleAssignment_ReadReportsOtherErrors(t *testing.T) {
	r, mock := newResource(t)
	mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable"))

	resp := doRead(t, r, baseModel())
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "state must be kept on a non-404 error")
}

// Deleting waits no longer once the client reports the assignment as not found.
func TestWaitForDeletion_ClientNotFoundSentinelIsDeleted(t *testing.T) {
	r, mock := newResource(t)
	mock.EXPECT().GetSecurityRoleAssignment(gomock.Any(), gomock.Any()).
		Return(nil, fmt.Errorf("%w: scope=s", sdkroles.ErrAssignmentNotFound)).AnyTimes()
	require.NoError(t, r.waitForDeletion(context.Background(), testScope, testResourceID, uuid.MustParse(testIdentity), time.Second))
}
