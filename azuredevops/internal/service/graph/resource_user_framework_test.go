//go:build all || graph

package graph

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	userResDescriptor = "aad.dXNlcg"
	userResMail       = "jane@example.invalid"
	userResOriginID   = "11111111-1111-1111-1111-111111111111"
)

func userResSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewUserResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func userResNullModel() userResourceModel {
	return userResourceModel{
		ID: types.StringNull(), Descriptor: types.StringNull(), MailAddress: types.StringNull(),
		PrincipalName: types.StringNull(), OriginID: types.StringNull(), Origin: types.StringNull(),
		UserID: types.StringNull(), MemberOf: types.SetNull(types.StringType),
		UpdateMapping: types.ObjectNull(userResMappingAttrTypes),
		DisplayName:   types.StringNull(), Domain: types.StringNull(), SubjectKind: types.StringNull(),
	}
}

// userResCreatePlan is what Terraform plans for a user created from a mail
// address: everything the service decides is unknown.
func userResCreatePlan() userResourceModel {
	m := userResNullModel()
	m.MailAddress = types.StringValue(userResMail)
	for _, v := range []*types.String{&m.ID, &m.Descriptor, &m.PrincipalName, &m.OriginID, &m.Origin, &m.UserID, &m.DisplayName, &m.Domain, &m.SubjectKind} {
		*v = types.StringUnknown()
	}
	return m
}

// userResMappingAttrTypes is the object type of update_mapping.
var userResMappingAttrTypes = map[string]attr.Type{
	"origin_id":      types.StringType,
	"principal_name": types.StringType,
}

func userResUpdateMapping(originID, principalName string) types.Object {
	v := func(s string) attr.Value {
		if s == "" {
			return types.StringNull()
		}
		return types.StringValue(s)
	}
	return types.ObjectValueMust(userResMappingAttrTypes, map[string]attr.Value{"origin_id": v(originID), "principal_name": v(principalName)})
}

// userResExistingState is the state of a user created from userResMail.
func userResExistingState() userResourceModel {
	m := userResNullModel()
	m.ID = types.StringValue(userResDescriptor)
	m.Descriptor = types.StringValue(userResDescriptor)
	m.MailAddress = types.StringValue(userResMail)
	m.PrincipalName = types.StringValue(userResMail)
	m.OriginID = types.StringValue(userResOriginID)
	m.Origin = types.StringValue("aad")
	m.UserID = types.StringValue(testStorageKey.String())
	m.DisplayName = types.StringValue("Jane")
	m.Domain = types.StringValue("tenant")
	m.SubjectKind = types.StringValue("user")
	return m
}

func userResAPIUser() *graph.GraphUser {
	return &graph.GraphUser{
		Descriptor:    converter.String(userResDescriptor),
		SubjectKind:   converter.String("user"),
		PrincipalName: converter.String(userResMail),
		MailAddress:   converter.String(userResMail),
		Origin:        converter.String("aad"),
		OriginId:      converter.String(userResOriginID),
		DisplayName:   converter.String("Jane"),
		Domain:        converter.String("tenant"),
	}
}

func userResRaw(t *testing.T, m userResourceModel) tftypes.Value {
	t.Helper()
	s := userResSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st.Raw
}

func newUserRes(t *testing.T) (*userResource, *azdosdkmocks.MockGraphClient) {
	t.Helper()
	fastInterval, fastTimeout := userConvergeInterval, userConvergeTimeout
	userConvergeInterval, userConvergeTimeout = time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { userConvergeInterval, userConvergeTimeout = fastInterval, fastTimeout })
	mock := azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
	return &userResource{client: &client.AggregatedClient{GraphClient: mock, Ctx: context.Background()}}, mock
}

func userResCreate(t *testing.T, r *userResource, plan userResourceModel) (*resource.CreateResponse, userResourceModel) {
	t.Helper()
	s := userResSchema(t)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: userResRaw(t, plan)}}, resp)
	return resp, userResStateOf(t, resp.State)
}

func userResStateOf(t *testing.T, st tfsdk.State) userResourceModel {
	t.Helper()
	var got userResourceModel
	if !st.Raw.IsNull() {
		require.False(t, st.Get(context.Background(), &got).HasError())
	}
	return got
}

func userResUpdate(t *testing.T, r *userResource, plan, state userResourceModel) (*resource.UpdateResponse, userResourceModel) {
	t.Helper()
	s := userResSchema(t)
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: userResRaw(t, state)}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: userResRaw(t, plan)},
		State: tfsdk.State{Schema: s, Raw: userResRaw(t, state)},
	}, resp)
	return resp, userResStateOf(t, resp.State)
}

func userResStorageKeyOK(mock *azdosdkmocks.MockGraphClient) {
	mock.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(&graph.GraphStorageKeyResult{Value: &testStorageKey}, nil).AnyTimes()
}

// ── schema and validators ─────────────────────────────────────────────────────

func TestUserResource_Schema(t *testing.T) {
	s := userResSchema(t)
	for _, n := range []string{"mail_address", "principal_name", "origin_id", "origin", "user_id"} {
		assert.True(t, s.Attributes[n].IsOptional(), n)
		assert.True(t, s.Attributes[n].IsComputed(), n)
	}
	assert.True(t, s.Attributes["member_of"].IsOptional())
	assert.False(t, s.Attributes["member_of"].IsComputed())
	assert.True(t, s.Attributes["update_mapping"].IsOptional())
	for _, n := range []string{"id", "descriptor", "display_name", "domain", "subject_kind"} {
		assert.True(t, s.Attributes[n].IsComputed(), n)
		assert.False(t, s.Attributes[n].IsOptional(), n)
	}
	assert.True(t, s.Attributes["user_id"].(schema.StringAttribute).Validators != nil)
}

func userResConfigInvalid(t *testing.T, m userResourceModel) bool {
	t.Helper()
	s := userResSchema(t)
	cfg := tfsdk.Config{Schema: s, Raw: userResRaw(t, m)}
	failed := false
	for _, v := range NewUserResource().(*userResource).ConfigValidators(context.Background()) {
		resp := &resource.ValidateConfigResponse{}
		v.ValidateResource(context.Background(), resource.ValidateConfigRequest{Config: cfg}, resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return failed
}

func TestUserResource_ConfigValidators(t *testing.T) {
	mail := userResNullModel()
	mail.MailAddress = types.StringValue(userResMail)
	assert.False(t, userResConfigInvalid(t, mail))

	upn := userResNullModel()
	upn.PrincipalName = types.StringValue(userResMail)
	assert.False(t, userResConfigInvalid(t, upn))

	byOrigin := userResNullModel()
	byOrigin.OriginID = types.StringValue(userResOriginID)
	byOrigin.Origin = types.StringValue("aad")
	assert.False(t, userResConfigInvalid(t, byOrigin), "origin goes with origin_id")

	both := mail
	both.PrincipalName = types.StringValue(userResMail)
	assert.True(t, userResConfigInvalid(t, both), "one identity only")

	originWithMail := mail
	originWithMail.Origin = types.StringValue("aad")
	assert.True(t, userResConfigInvalid(t, originWithMail), "origin is only for origin_id")

	mapped := userResNullModel()
	mapped.UpdateMapping = userResUpdateMapping(userResOriginID, "")
	assert.False(t, userResConfigInvalid(t, mapped))

	mappedWithMail := mapped
	mappedWithMail.MailAddress = types.StringValue(userResMail)
	assert.True(t, userResConfigInvalid(t, mappedWithMail), "update_mapping replaces the create-mode attributes")

	mappedWithOrigin := mapped
	mappedWithOrigin.OriginID = types.StringValue(userResOriginID)
	assert.True(t, userResConfigInvalid(t, mappedWithOrigin))
}

func TestUserResource_UpdateMappingNeedsExactlyOneTarget(t *testing.T) {
	s := userResSchema(t)
	mapping := s.Attributes["update_mapping"].(schema.SingleNestedAttribute)
	originID := mapping.Attributes["origin_id"].(schema.StringAttribute)

	check := func(mapped types.Object) bool {
		m := userResNullModel()
		m.UpdateMapping = mapped
		cfg := tfsdk.Config{Schema: s, Raw: userResRaw(t, m)}
		var value types.String
		require.False(t, cfg.GetAttribute(context.Background(), path.Root("update_mapping").AtName("origin_id"), &value).HasError())
		failed := false
		for _, v := range originID.Validators {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{
				Path: path.Root("update_mapping").AtName("origin_id"), PathExpression: path.MatchRoot("update_mapping").AtName("origin_id"),
				Config: cfg, ConfigValue: value,
			}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}
	assert.False(t, check(userResUpdateMapping(userResOriginID, "")))
	assert.False(t, check(userResUpdateMapping("", "new@example.invalid")))
	assert.True(t, check(userResUpdateMapping(userResOriginID, "new@example.invalid")), "both targets")
	assert.True(t, check(userResUpdateMapping("", "")), "no target")
}

func TestUserResource_UserIDRejectsNonUUID(t *testing.T) {
	attribute := userResSchema(t).Attributes["user_id"].(schema.StringAttribute)
	bad := func(v string) bool {
		failed := false
		for _, val := range attribute.Validators {
			resp := &validator.StringResponse{}
			val.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("user_id"), ConfigValue: types.StringValue(v)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}
	assert.False(t, bad(testStorageKey.String()))
	assert.True(t, bad("nope"))
	assert.True(t, bad(""), "empty is not a storage key")
}

func TestUserResource_ImplementsImportState(t *testing.T) {
	r := NewUserResource().(*userResource)
	s := userResSchema(t)
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: userResDescriptor}, resp)
	require.False(t, resp.Diagnostics.HasError())
	var id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, userResDescriptor, id.ValueString())
}

// ── Create ────────────────────────────────────────────────────────────────────

func TestUserResource_Create_ByMailAddress(t *testing.T) {
	r, mock := newUserRes(t)
	plan := userResCreatePlan()
	plan.MemberOf = strSet(testParent1, testParent2)
	mock.EXPECT().CreateUserMailAddress(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.CreateUserMailAddressArgs) (*graph.GraphUser, error) {
			assert.Equal(t, userResMail, *args.CreationContext.MailAddress)
			assert.Nil(t, args.CreationContext.StorageKey)
			require.NotNil(t, args.GroupDescriptors)
			assert.ElementsMatch(t, []string{testParent1, testParent2}, *args.GroupDescriptors)
			return userResAPIUser(), nil
		},
	)
	userResStorageKeyOK(mock)
	// No GetUser is expected: the state is built from the create response, so a
	// replica that does not serve the user yet cannot make the apply fail.

	resp, got := userResCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, userResDescriptor, got.ID.ValueString())
	assert.Equal(t, userResDescriptor, got.Descriptor.ValueString())
	assert.Equal(t, userResMail, got.MailAddress.ValueString())
	assert.Equal(t, userResOriginID, got.OriginID.ValueString())
	assert.Equal(t, "aad", got.Origin.ValueString())
	assert.Equal(t, "Jane", got.DisplayName.ValueString())
	assert.Equal(t, testStorageKey.String(), got.UserID.ValueString())
	assert.True(t, got.MemberOf.Equal(strSet(testParent1, testParent2)))
}

func TestUserResource_Create_ByPrincipalName(t *testing.T) {
	r, mock := newUserRes(t)
	plan := userResCreatePlan()
	plan.MailAddress = types.StringUnknown()
	plan.PrincipalName = types.StringValue("jane@tenant.invalid")
	mock.EXPECT().CreateUserUserPrincipalName(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.CreateUserUserPrincipalNameArgs) (*graph.GraphUser, error) {
			assert.Equal(t, "jane@tenant.invalid", *args.CreationContext.PrincipalName)
			assert.Nil(t, args.GroupDescriptors)
			u := userResAPIUser()
			u.PrincipalName = converter.String("jane@tenant.invalid")
			return u, nil
		},
	)
	userResStorageKeyOK(mock)

	resp, got := userResCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "jane@tenant.invalid", got.PrincipalName.ValueString())
	assert.True(t, got.MemberOf.IsNull())
}

func TestUserResource_Create_ByOriginIDPassesOriginAndStorageKey(t *testing.T) {
	r, mock := newUserRes(t)
	plan := userResCreatePlan()
	plan.MailAddress = types.StringUnknown()
	plan.OriginID = types.StringValue(userResOriginID)
	plan.Origin = types.StringValue("aad")
	plan.UserID = types.StringValue(testStorageKey.String())
	mock.EXPECT().CreateUserOriginId(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.CreateUserOriginIdArgs) (*graph.GraphUser, error) {
			assert.Equal(t, userResOriginID, *args.CreationContext.OriginId)
			assert.Equal(t, "aad", *args.CreationContext.Origin)
			require.NotNil(t, args.CreationContext.StorageKey)
			assert.Equal(t, testStorageKey, *args.CreationContext.StorageKey)
			return userResAPIUser(), nil
		},
	)
	// A user_id the caller chose needs no storage key lookup.

	resp, got := userResCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, testStorageKey.String(), got.UserID.ValueString())
}

func TestUserResource_Create_KeepsTheConfiguredSpellingOfAnIdentity(t *testing.T) {
	r, mock := newUserRes(t)
	plan := userResCreatePlan()
	plan.MailAddress = types.StringValue("Jane@Example.Invalid")
	mock.EXPECT().CreateUserMailAddress(gomock.Any(), gomock.Any()).Return(userResAPIUser(), nil)
	userResStorageKeyOK(mock)

	resp, got := userResCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "Jane@Example.Invalid", got.MailAddress.ValueString(), "the service spells it differently; the plan must hold")
}

func TestUserResource_Create_NeedsAnIdentity(t *testing.T) {
	r, _ := newUserRes(t) // no API call is expected
	plan := userResCreatePlan()
	plan.MailAddress = types.StringUnknown()
	resp, got := userResCreate(t, r, plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "mail_address, principal_name or origin_id")
	assert.True(t, got.ID.IsNull())
}

func TestUserResource_Create_InvalidUserIDIsADiagnostic(t *testing.T) {
	r, _ := newUserRes(t)
	plan := userResCreatePlan()
	plan.UserID = types.StringValue("nope")
	resp, _ := userResCreate(t, r, plan)
	require.True(t, resp.Diagnostics.HasError())
}

func TestUserResource_Create_APIErrorLeavesNoState(t *testing.T) {
	r, mock := newUserRes(t)
	mock.EXPECT().CreateUserMailAddress(gomock.Any(), gomock.Any()).Return(nil, errors.New("create boom"))
	resp, got := userResCreate(t, r, userResCreatePlan())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "create boom")
	assert.True(t, got.ID.IsNull())
}

func TestUserResource_Create_ResponseWithoutDescriptorIsAnError(t *testing.T) {
	r, mock := newUserRes(t)
	mock.EXPECT().CreateUserMailAddress(gomock.Any(), gomock.Any()).Return(&graph.GraphUser{}, nil)
	resp, got := userResCreate(t, r, userResCreatePlan())
	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, got.ID.IsNull())
}

func TestUserResource_Create_WaitsForTheServiceToServeTheNewUser(t *testing.T) {
	r, mock := newUserRes(t)
	mock.EXPECT().CreateUserMailAddress(gomock.Any(), gomock.Any()).Return(userResAPIUser(), nil)
	gomock.InOrder(
		mock.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(nil, notFoundErr()).Times(2),
		mock.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(&graph.GraphStorageKeyResult{Value: &testStorageKey}, nil),
	)
	resp, got := userResCreate(t, r, userResCreatePlan())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, testStorageKey.String(), got.UserID.ValueString())
}

func TestUserResource_Create_StorageKeyNeverServedKeepsTheUserInState(t *testing.T) {
	r, mock := newUserRes(t)
	mock.EXPECT().CreateUserMailAddress(gomock.Any(), gomock.Any()).Return(userResAPIUser(), nil)
	mock.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(nil, notFoundErr()).AnyTimes()
	resp, got := userResCreate(t, r, userResCreatePlan())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "terraform apply again")
	assert.Equal(t, userResDescriptor, got.ID.ValueString(), "the user exists, so it must not be orphaned")
	assert.True(t, got.UserID.IsNull())
}

func TestUserResource_Create_StorageKeyErrorIsReportedNotRetried(t *testing.T) {
	r, mock := newUserRes(t)
	mock.EXPECT().CreateUserMailAddress(gomock.Any(), gomock.Any()).Return(userResAPIUser(), nil)
	mock.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(nil, errors.New("key boom")).Times(1)
	resp, got := userResCreate(t, r, userResCreatePlan())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "key boom")
	assert.Equal(t, userResDescriptor, got.ID.ValueString())
}

// ── Read ──────────────────────────────────────────────────────────────────────

func userResRead(t *testing.T, r *userResource, state userResourceModel) (*resource.ReadResponse, userResourceModel) {
	t.Helper()
	s := userResSchema(t)
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: userResRaw(t, state)}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: userResRaw(t, state)}}, resp)
	return resp, userResStateOf(t, resp.State)
}

func userResExpectParents(mock *azdosdkmocks.MockGraphClient, parents ...string) {
	mock.EXPECT().ListMemberships(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, graph.ListMembershipsArgs) (*[]graph.GraphMembership, error) {
			out := []graph.GraphMembership{}
			for _, p := range parents {
				out = append(out, graph.GraphMembership{ContainerDescriptor: converter.String(p)})
			}
			return &out, nil
		},
	).AnyTimes()
}

func TestUserResource_Read_FillsTheState(t *testing.T) {
	r, mock := newUserRes(t)
	mock.EXPECT().GetUser(gomock.Any(), graph.GetUserArgs{UserDescriptor: converter.String(userResDescriptor)}).Return(userResAPIUser(), nil)
	userResStorageKeyOK(mock)
	userResExpectParents(mock, testParent1, "vssgp.service-added")

	state := userResNullModel()
	state.ID = types.StringValue(userResDescriptor)
	resp, got := userResRead(t, r, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, userResDescriptor, got.Descriptor.ValueString())
	assert.Equal(t, userResMail, got.MailAddress.ValueString())
	assert.Equal(t, userResMail, got.PrincipalName.ValueString())
	assert.Equal(t, userResOriginID, got.OriginID.ValueString())
	assert.Equal(t, "aad", got.Origin.ValueString())
	assert.Equal(t, "tenant", got.Domain.ValueString())
	assert.Equal(t, "user", got.SubjectKind.ValueString())
	assert.Equal(t, testStorageKey.String(), got.UserID.ValueString())
	assert.True(t, got.MemberOf.IsNull(), "an imported user manages no groups")
}

func TestUserResource_Read_MemberOfIsNarrowedToManagedGroups(t *testing.T) {
	r, mock := newUserRes(t)
	mock.EXPECT().GetUser(gomock.Any(), gomock.Any()).Return(userResAPIUser(), nil)
	userResStorageKeyOK(mock)
	userResExpectParents(mock, testParent1, "vssgp.service-added")

	state := userResExistingState()
	state.MemberOf = strSet(testParent1, testParent2)
	resp, got := userResRead(t, r, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.MemberOf.Equal(strSet(testParent1)), "parent2 was removed outside Terraform: %v", got.MemberOf)
}

func TestUserResource_Read_NotFoundRemovesTheResource(t *testing.T) {
	r, mock := newUserRes(t)
	mock.EXPECT().GetUser(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
	resp, _ := userResRead(t, r, userResExistingState())
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func TestUserResource_Read_OtherErrorIsADiagnosticAndKeepsState(t *testing.T) {
	r, mock := newUserRes(t)
	mock.EXPECT().GetUser(gomock.Any(), gomock.Any()).Return(nil, errors.New("read boom"))
	resp, _ := userResRead(t, r, userResExistingState())
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull())
}

func TestUserResource_Read_StorageKeyNotFoundIsADiagnostic(t *testing.T) {
	r, mock := newUserRes(t)
	mock.EXPECT().GetUser(gomock.Any(), gomock.Any()).Return(userResAPIUser(), nil)
	mock.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(nil, notFoundErr()).Times(1)
	resp, _ := userResRead(t, r, userResExistingState())
	require.True(t, resp.Diagnostics.HasError(), "a plain read does not wait for the service")
}

func TestUserResource_Read_ParentsErrorIsADiagnostic(t *testing.T) {
	r, mock := newUserRes(t)
	mock.EXPECT().GetUser(gomock.Any(), gomock.Any()).Return(userResAPIUser(), nil)
	userResStorageKeyOK(mock)
	mock.EXPECT().ListMemberships(gomock.Any(), gomock.Any()).Return(nil, errors.New("memberships boom"))
	resp, _ := userResRead(t, r, userResExistingState())
	require.True(t, resp.Diagnostics.HasError())
}

func TestUserResource_Read_KeepsTheConfiguredCaseOfUserID(t *testing.T) {
	r, mock := newUserRes(t)
	mock.EXPECT().GetUser(gomock.Any(), gomock.Any()).Return(userResAPIUser(), nil)
	userResStorageKeyOK(mock)
	userResExpectParents(mock)
	state := userResExistingState()
	state.UserID = types.StringValue("44444444-4444-4444-4444-444444444444")
	resp, got := userResRead(t, r, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, state.UserID.ValueString(), got.UserID.ValueString())
}

// ── Update ────────────────────────────────────────────────────────────────────

func TestUserResource_Update_MapsToAnotherOriginID(t *testing.T) {
	r, mock := newUserRes(t)
	state := userResExistingState()
	plan := state
	plan.UpdateMapping = userResUpdateMapping("22222222-2222-2222-2222-222222222222", "")
	// The service answers with the mapped identity.
	mapped := userResAPIUser()
	mapped.OriginId = converter.String("22222222-2222-2222-2222-222222222222")
	mapped.PrincipalName = converter.String("jane@new.invalid")
	mapped.DisplayName = converter.String("Jane New")
	// The mapping changes what reads back: the plan does not know it.
	for _, v := range []*types.String{&plan.MailAddress, &plan.PrincipalName, &plan.OriginID, &plan.Origin, &plan.DisplayName, &plan.Domain} {
		*v = types.StringUnknown()
	}
	mock.EXPECT().UpdateUser(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.UpdateUserArgs) (*graph.GraphUser, error) {
			assert.Equal(t, userResDescriptor, *args.UserDescriptor)
			ctx, ok := args.UpdateContext.(*graph.GraphUserOriginIdUpdateContext)
			require.True(t, ok, "%T", args.UpdateContext)
			assert.Equal(t, "22222222-2222-2222-2222-222222222222", *ctx.OriginId)
			return mapped, nil
		},
	)
	// No GetUser is expected: the state is built from the PATCH response.

	resp, got := userResUpdate(t, r, plan, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "22222222-2222-2222-2222-222222222222", got.OriginID.ValueString())
	assert.Equal(t, "jane@new.invalid", got.PrincipalName.ValueString())
	assert.Equal(t, "Jane New", got.DisplayName.ValueString())
	assert.Equal(t, userResDescriptor, got.ID.ValueString(), "the user keeps its descriptor")
	assert.Equal(t, testStorageKey.String(), got.UserID.ValueString())
	assert.True(t, got.UpdateMapping.Equal(plan.UpdateMapping))
}

func TestUserResource_Update_MapsToAnotherPrincipalName(t *testing.T) {
	r, mock := newUserRes(t)
	state := userResExistingState()
	plan := state
	plan.UpdateMapping = userResUpdateMapping("", "jane@new.invalid")
	mock.EXPECT().UpdateUser(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.UpdateUserArgs) (*graph.GraphUser, error) {
			ctx, ok := args.UpdateContext.(*graph.GraphUserPrincipalNameUpdateContext)
			require.True(t, ok, "%T", args.UpdateContext)
			assert.Equal(t, "jane@new.invalid", *ctx.PrincipalName)
			return userResAPIUser(), nil
		},
	)
	resp, _ := userResUpdate(t, r, plan, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestUserResource_Update_MappingErrorIsReportedAndKeepsState(t *testing.T) {
	r, mock := newUserRes(t)
	state := userResExistingState()
	plan := state
	plan.UpdateMapping = userResUpdateMapping(userResOriginID, "")
	mock.EXPECT().UpdateUser(gomock.Any(), gomock.Any()).Return(nil, errors.New("map boom"))
	resp, got := userResUpdate(t, r, plan, state)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "map boom")
	assert.True(t, got.UpdateMapping.IsNull(), "the prior state is kept")
}

func TestUserResource_Update_UnchangedMappingSendsNothing(t *testing.T) {
	r, _ := newUserRes(t) // no API call is expected
	state := userResExistingState()
	state.UpdateMapping = userResUpdateMapping(userResOriginID, "")
	plan := state
	resp, got := userResUpdate(t, r, plan, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.UpdateMapping.Equal(state.UpdateMapping))
}

func TestUserResource_Update_MemberOfAddsAndRemovesTheDifference(t *testing.T) {
	r, mock := newUserRes(t)
	state := userResExistingState()
	state.MemberOf = strSet(testParent1)
	plan := state
	plan.MemberOf = strSet(testParent2)
	mock.EXPECT().AddMembership(gomock.Any(), graph.AddMembershipArgs{
		SubjectDescriptor: converter.String(userResDescriptor), ContainerDescriptor: converter.String(testParent2),
	}).Return(&graph.GraphMembership{}, nil)
	mock.EXPECT().RemoveMembership(gomock.Any(), graph.RemoveMembershipArgs{
		SubjectDescriptor: converter.String(userResDescriptor), ContainerDescriptor: converter.String(testParent1),
	}).Return(nil)

	resp, got := userResUpdate(t, r, plan, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.MemberOf.Equal(strSet(testParent2)))
}

func TestUserResource_Update_RemovedMemberOfLeavesTheGroups(t *testing.T) {
	r, mock := newUserRes(t)
	state := userResExistingState()
	state.MemberOf = strSet(testParent1)
	plan := state
	plan.MemberOf = types.SetNull(types.StringType)
	mock.EXPECT().RemoveMembership(gomock.Any(), graph.RemoveMembershipArgs{
		SubjectDescriptor: converter.String(userResDescriptor), ContainerDescriptor: converter.String(testParent1),
	}).Return(nil)
	resp, got := userResUpdate(t, r, plan, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.MemberOf.IsNull())
}

func TestUserResource_Update_MemberOfErrorKeepsThePriorMemberOf(t *testing.T) {
	r, mock := newUserRes(t)
	state := userResExistingState()
	plan := state
	plan.MemberOf = strSet(testParent2)
	mock.EXPECT().AddMembership(gomock.Any(), gomock.Any()).Return(nil, errors.New("add boom"))
	resp, got := userResUpdate(t, r, plan, state)
	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, got.MemberOf.IsNull())
}

// ── ModifyPlan ────────────────────────────────────────────────────────────────

func userResModifyPlan(t *testing.T, plan, state userResourceModel) userResourceModel {
	t.Helper()
	s := userResSchema(t)
	resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: s, Raw: userResRaw(t, plan)}}
	NewUserResource().(*userResource).ModifyPlan(context.Background(), resource.ModifyPlanRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: userResRaw(t, plan)},
		State: tfsdk.State{Schema: s, Raw: userResRaw(t, state)},
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got userResourceModel
	require.False(t, resp.Plan.Get(context.Background(), &got).HasError())
	return got
}

func TestUserResource_ModifyPlan_ANewMappingMakesTheIdentityUnknown(t *testing.T) {
	state := userResExistingState()
	plan := state
	plan.UpdateMapping = userResUpdateMapping(userResOriginID, "")
	got := userResModifyPlan(t, plan, state)
	for name, v := range map[string]types.String{
		"mail_address": got.MailAddress, "principal_name": got.PrincipalName, "origin_id": got.OriginID,
		"origin": got.Origin, "display_name": got.DisplayName, "domain": got.Domain,
	} {
		assert.True(t, v.IsUnknown(), name)
	}
	assert.False(t, got.UserID.IsUnknown(), "a mapping does not change the storage key")
	assert.False(t, got.ID.IsUnknown())
}

func TestUserResource_ModifyPlan_NoMappingChangeLeavesThePlan(t *testing.T) {
	state := userResExistingState()
	got := userResModifyPlan(t, state, state)
	assert.False(t, got.OriginID.IsUnknown())

	state.UpdateMapping = userResUpdateMapping(userResOriginID, "")
	got = userResModifyPlan(t, state, state)
	assert.False(t, got.OriginID.IsUnknown(), "an applied mapping is not planned again")
}

// ── Delete ────────────────────────────────────────────────────────────────────

func userResDelete(t *testing.T, r *userResource, state userResourceModel) *resource.DeleteResponse {
	t.Helper()
	s := userResSchema(t)
	resp := &resource.DeleteResponse{State: tfsdk.State{Schema: s, Raw: userResRaw(t, state)}}
	r.Delete(context.Background(), resource.DeleteRequest{State: tfsdk.State{Schema: s, Raw: userResRaw(t, state)}}, resp)
	return resp
}

func TestUserResource_Delete(t *testing.T) {
	r, mock := newUserRes(t)
	mock.EXPECT().DeleteUser(gomock.Any(), graph.DeleteUserArgs{UserDescriptor: converter.String(userResDescriptor)}).Return(nil)
	resp := userResDelete(t, r, userResExistingState())
	require.False(t, resp.Diagnostics.HasError())
}

func TestUserResource_Delete_AlreadyGoneIsSuccess(t *testing.T) {
	r, mock := newUserRes(t)
	mock.EXPECT().DeleteUser(gomock.Any(), gomock.Any()).Return(notFoundErr())
	resp := userResDelete(t, r, userResExistingState())
	require.False(t, resp.Diagnostics.HasError())
}

func TestUserResource_Delete_OtherErrorIsReported(t *testing.T) {
	r, mock := newUserRes(t)
	mock.EXPECT().DeleteUser(gomock.Any(), gomock.Any()).Return(errors.New("delete boom"))
	resp := userResDelete(t, r, userResExistingState())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "delete boom")
}
