//go:build all || graph

package graph

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	testGroupDescriptor = "vssgp.group"
	testParent1         = "vssgp.parent1"
	testParent2         = "vssgp.parent2"
)

var testStorageKey = uuid.MustParse("44444444-4444-4444-4444-444444444444")

func groupSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewGroupResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func strSet(vals ...string) types.Set {
	elems := make([]attr.Value, 0, len(vals))
	for _, v := range vals {
		elems = append(elems, types.StringValue(v))
	}
	return types.SetValueMust(types.StringType, elems)
}

// nullGroupModel is a model with every attribute null.
func nullGroupModel() groupResourceModel {
	return groupResourceModel{
		ID: types.StringNull(), Scope: types.StringNull(), OriginID: types.StringNull(),
		Mail: types.StringNull(), DisplayName: types.StringNull(), Description: types.StringNull(),
		Members: types.SetNull(types.StringType), URL: types.StringNull(), Origin: types.StringNull(),
		SubjectKind: types.StringNull(), Domain: types.StringNull(), PrincipalName: types.StringNull(),
		Descriptor: types.StringNull(), GroupID: types.StringNull(),
		MemberOf: types.SetNull(types.StringType), IsDeleted: types.BoolNull(),
	}
}

func groupRaw(t *testing.T, m groupResourceModel) tftypes.Value {
	t.Helper()
	s := groupSchema(t)
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

func newGroupResource(t *testing.T) (*GroupResource, *azdosdkmocks.MockGraphClient) {
	t.Helper()
	fastInterval, fastTimeout := groupConvergeInterval, groupConvergeTimeout
	groupConvergeInterval, groupConvergeTimeout = time.Millisecond, 5*time.Second
	t.Cleanup(func() { groupConvergeInterval, groupConvergeTimeout = fastInterval, fastTimeout })
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockGraphClient(ctrl)
	return &GroupResource{client: &client.AggregatedClient{GraphClient: mock, Ctx: context.Background()}}, mock
}

func notFoundErr() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("not found")}
}

// apiGroup is the group the API returns.
func apiGroup(name, description string) *graph.GraphGroup {
	return &graph.GraphGroup{
		Descriptor:    converter.String(testGroupDescriptor),
		DisplayName:   converter.String(name),
		Description:   converter.String(description),
		Domain:        converter.String("vstfs:///Classification/TeamProject/" + testProjectUUID),
		Origin:        converter.String("vsts"),
		OriginId:      converter.String("origin"),
		SubjectKind:   converter.String("group"),
		PrincipalName: converter.String("[p]\\" + name),
		Url:           converter.String("https://example.invalid/group"),
	}
}

const testProjectUUID = "22222222-2222-2222-2222-222222222222"

// expectRead stubs every call readGroupIntoModel makes.
func expectRead(mock *azdosdkmocks.MockGraphClient, grp *graph.GraphGroup, members, parents []string) {
	expectReadFunc(mock, func() *graph.GraphGroup { return grp }, members, parents)
}

// expectReadFunc is expectRead with the group chosen per call, so a test can
// serve a stale read and then a fresh one.
func expectReadFunc(mock *azdosdkmocks.MockGraphClient, grp func() *graph.GraphGroup, members, parents []string) {
	mock.EXPECT().GetGroup(gomock.Any(), graph.GetGroupArgs{GroupDescriptor: converter.String(testGroupDescriptor)}).DoAndReturn(
		func(context.Context, graph.GetGroupArgs) (*graph.GraphGroup, error) { return grp(), nil },
	).AnyTimes()
	mock.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(&graph.GraphStorageKeyResult{Value: &testStorageKey}, nil).AnyTimes()
	mock.EXPECT().ListMemberships(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.ListMembershipsArgs) (*[]graph.GraphMembership, error) {
			out := []graph.GraphMembership{}
			if *args.Direction == graph.GraphTraversalDirectionValues.Down {
				for _, m := range members {
					out = append(out, graph.GraphMembership{MemberDescriptor: converter.String(m)})
				}
			} else {
				for _, p := range parents {
					out = append(out, graph.GraphMembership{ContainerDescriptor: converter.String(p)})
				}
			}
			return &out, nil
		},
	).AnyTimes()
}

// ── schema ────────────────────────────────────────────────────────────────────

func TestGroupResource_Schema_Attributes(t *testing.T) {
	s := groupSchema(t)

	for _, n := range []string{"group_id", "descriptor"} {
		a, ok := s.Attributes[n]
		require.True(t, ok, n)
		assert.True(t, a.IsOptional(), n)
		assert.True(t, a.IsComputed(), n)
	}

	memberOf, ok := s.Attributes["member_of"]
	require.True(t, ok)
	assert.True(t, memberOf.IsOptional())
	assert.False(t, memberOf.IsComputed(), "member_of manages only the listed parents; service-added parents must not appear in it")

	isDeleted, ok := s.Attributes["is_deleted"]
	require.True(t, ok)
	assert.True(t, isDeleted.IsComputed())
	assert.False(t, isDeleted.IsOptional())

	_, hasLegacy := s.Attributes["legacy_descriptor"]
	assert.False(t, hasLegacy, "the service never serves legacyDescriptor on groups")
}

func TestGroupResource_ImplementsImportState(t *testing.T) {
	var _ resource.ResourceWithImportState = NewGroupResource().(*GroupResource)

	r := NewGroupResource().(*GroupResource)
	s := groupSchema(t)
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: testGroupDescriptor}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, testGroupDescriptor, id.ValueString())
}

func TestUUIDString_Validator(t *testing.T) {
	cases := map[string]bool{
		"22222222-2222-2222-2222-222222222222": true,
		"not-a-uuid":                           false,
		"2222":                                 false,
	}
	for value, valid := range cases {
		resp := &validator.StringResponse{}
		uuidString().ValidateString(context.Background(), validator.StringRequest{
			Path: path.Root("scope"), ConfigValue: types.StringValue(value),
		}, resp)
		assert.Equal(t, !valid, resp.Diagnostics.HasError(), value)
	}
	for _, v := range []types.String{types.StringNull(), types.StringUnknown()} {
		resp := &validator.StringResponse{}
		uuidString().ValidateString(context.Background(), validator.StringRequest{Path: path.Root("scope"), ConfigValue: v}, resp)
		assert.False(t, resp.Diagnostics.HasError(), "null and unknown values are not validated")
	}
}

func TestGroupResource_ScopeRejectsNonUUIDAtPlan(t *testing.T) {
	s := groupSchema(t)
	scope, ok := s.Attributes["scope"].(schema.StringAttribute)
	require.True(t, ok)
	rejected := false
	for _, v := range scope.Validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("scope"), ConfigValue: types.StringValue("my-project")}, resp)
		rejected = rejected || resp.Diagnostics.HasError()
	}
	assert.True(t, rejected, "scope = my-project must be rejected at plan")
}

// ── Read ──────────────────────────────────────────────────────────────────────

func runRead(t *testing.T, r *GroupResource, state groupResourceModel) *resource.ReadResponse {
	t.Helper()
	s := groupSchema(t)
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: groupRaw(t, state)}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: groupRaw(t, state)}}, resp)
	return resp
}

func stateWithID() groupResourceModel {
	m := nullGroupModel()
	m.ID = types.StringValue(testGroupDescriptor)
	return m
}

func TestGroupResource_Read_FillsComputedAttributes(t *testing.T) {
	r, mock := newGroupResource(t)
	expectRead(mock, apiGroup("g", "d"), []string{"m1"}, []string{testParent1, "vssgp.service-added"})

	resp := runRead(t, r, stateWithID())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got groupResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "g", got.DisplayName.ValueString())
	assert.Equal(t, "d", got.Description.ValueString())
	assert.Equal(t, testStorageKey.String(), got.GroupID.ValueString())
	assert.Equal(t, testProjectUUID, got.Scope.ValueString())
	assert.False(t, got.IsDeleted.IsNull())
	assert.False(t, got.IsDeleted.ValueBool())
	assert.True(t, got.MemberOf.IsNull(), "an imported group manages no parents")
	assert.Len(t, got.Members.Elements(), 1)
}

func TestGroupResource_Read_MemberOfIsNarrowedToManagedParents(t *testing.T) {
	r, mock := newGroupResource(t)
	expectRead(mock, apiGroup("g", "d"), nil, []string{testParent1, "vssgp.service-added"})

	state := stateWithID()
	state.MemberOf = strSet(testParent1, testParent2)
	resp := runRead(t, r, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got groupResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.MemberOf.Equal(strSet(testParent1)), "parent2 was removed outside Terraform; the service's own parent is not managed: %v", got.MemberOf)
}

func TestGroupResource_Read_NotFoundRemovesResource(t *testing.T) {
	r, mock := newGroupResource(t)
	mock.EXPECT().GetGroup(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())

	resp := runRead(t, r, stateWithID())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 removes the resource from state")
}

func TestGroupResource_Read_OtherErrorIsADiagnostic(t *testing.T) {
	r, mock := newGroupResource(t)
	mock.EXPECT().GetGroup(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := runRead(t, r, stateWithID())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	assert.False(t, resp.State.Raw.IsNull(), "an error other than 404 must not drop the resource")
}

// graph-131: a failed storage key lookup is an error, not a silent null group_id.
func TestGroupResource_Read_StorageKeyErrorIsReported(t *testing.T) {
	r, mock := newGroupResource(t)
	mock.EXPECT().GetGroup(gomock.Any(), gomock.Any()).Return(apiGroup("g", ""), nil).AnyTimes()
	mock.EXPECT().ListMemberships(gomock.Any(), gomock.Any()).Return(&[]graph.GraphMembership{}, nil).AnyTimes()
	mock.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(nil, errors.New("storage key unavailable"))

	resp := runRead(t, r, stateWithID())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "storage key unavailable")
}

func TestGroupResource_Read_DeletedGroupRemovesResource(t *testing.T) {
	r, mock := newGroupResource(t)
	deleted := apiGroup("g", "")
	deleted.IsDeleted = converter.Bool(true)
	mock.EXPECT().GetGroup(gomock.Any(), gomock.Any()).Return(deleted, nil)

	resp := runRead(t, r, stateWithID())
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

// ── Create ────────────────────────────────────────────────────────────────────

func runCreate(t *testing.T, r *GroupResource, plan groupResourceModel) *resource.CreateResponse {
	t.Helper()
	s := groupSchema(t)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: groupRaw(t, plan)}}, resp)
	return resp
}

func createPlan() groupResourceModel {
	m := nullGroupModel()
	m.DisplayName = types.StringValue("g")
	m.Description = types.StringValue("d")
	m.Scope = types.StringNull()
	m.Descriptor = types.StringUnknown()
	m.GroupID = types.StringUnknown()
	m.Members = types.SetUnknown(types.StringType)
	m.OriginID = types.StringUnknown()
	m.Mail = types.StringUnknown()
	m.ID = types.StringUnknown()
	return m
}

func TestGroupResource_Create_PassesStorageKeyDescriptorAndParents(t *testing.T) {
	r, mock := newGroupResource(t)
	plan := createPlan()
	plan.GroupID = types.StringValue(testStorageKey.String())
	plan.Descriptor = types.StringValue(testGroupDescriptor)
	plan.MemberOf = strSet(testParent1, testParent2)

	mock.EXPECT().CreateGroupVsts(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.CreateGroupVstsArgs) (*graph.GraphGroup, error) {
			require.NotNil(t, args.CreationContext.StorageKey)
			assert.Equal(t, testStorageKey, *args.CreationContext.StorageKey)
			assert.Equal(t, testGroupDescriptor, *args.CreationContext.Descriptor)
			assert.Equal(t, "g", *args.CreationContext.DisplayName)
			require.NotNil(t, args.GroupDescriptors)
			assert.ElementsMatch(t, []string{testParent1, testParent2}, *args.GroupDescriptors)
			return apiGroup("g", "d"), nil
		},
	)
	expectRead(mock, apiGroup("g", "d"), nil, []string{testParent1, testParent2})

	resp := runCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got groupResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.MemberOf.Equal(strSet(testParent1, testParent2)))
	assert.Equal(t, testStorageKey.String(), got.GroupID.ValueString())
}

func TestGroupResource_Create_OmitsUnsetOptionalCreateFields(t *testing.T) {
	r, mock := newGroupResource(t)
	mock.EXPECT().CreateGroupVsts(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.CreateGroupVstsArgs) (*graph.GraphGroup, error) {
			assert.Nil(t, args.CreationContext.StorageKey)
			assert.Nil(t, args.CreationContext.Descriptor)
			assert.Nil(t, args.GroupDescriptors)
			return apiGroup("g", "d"), nil
		},
	)
	expectRead(mock, apiGroup("g", "d"), nil, nil)

	resp := runCreate(t, r, createPlan())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestGroupResource_Create_StorageKeyOnOriginAndMailContexts(t *testing.T) {
	plan := createPlan()
	plan.DisplayName = types.StringNull()
	plan.GroupID = types.StringValue(testStorageKey.String())

	t.Run("origin_id", func(t *testing.T) {
		r, mock := newGroupResource(t)
		p := plan
		p.OriginID = types.StringValue("origin")
		mock.EXPECT().CreateGroupOriginId(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args graph.CreateGroupOriginIdArgs) (*graph.GraphGroup, error) {
				require.NotNil(t, args.CreationContext.StorageKey)
				assert.Equal(t, testStorageKey, *args.CreationContext.StorageKey)
				return apiGroup("g", ""), nil
			},
		)
		expectRead(mock, apiGroup("g", ""), nil, nil)
		resp := runCreate(t, r, p)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})

	t.Run("mail", func(t *testing.T) {
		r, mock := newGroupResource(t)
		p := plan
		p.Mail = types.StringValue("g@example.invalid")
		mock.EXPECT().CreateGroupMailAddress(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args graph.CreateGroupMailAddressArgs) (*graph.GraphGroup, error) {
				require.NotNil(t, args.CreationContext.StorageKey)
				assert.Equal(t, testStorageKey, *args.CreationContext.StorageKey)
				return apiGroup("g", ""), nil
			},
		)
		expectRead(mock, apiGroup("g", ""), nil, nil)
		resp := runCreate(t, r, p)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})
}

func TestGroupResource_Create_InvalidGroupIDIsADiagnostic(t *testing.T) {
	r, _ := newGroupResource(t)
	plan := createPlan()
	plan.GroupID = types.StringValue("nope")
	resp := runCreate(t, r, plan)
	require.True(t, resp.Diagnostics.HasError())
}

// ── Update ────────────────────────────────────────────────────────────────────

func runUpdate(t *testing.T, r *GroupResource, plan, state groupResourceModel) *resource.UpdateResponse {
	t.Helper()
	s := groupSchema(t)
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: groupRaw(t, state)}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: groupRaw(t, plan)},
		State: tfsdk.State{Schema: s, Raw: groupRaw(t, state)},
	}, resp)
	return resp
}

func existingState() groupResourceModel {
	m := nullGroupModel()
	m.ID = types.StringValue(testGroupDescriptor)
	m.Descriptor = types.StringValue(testGroupDescriptor)
	m.DisplayName = types.StringValue("g")
	m.Description = types.StringValue("d")
	m.Members = strSet()
	m.GroupID = types.StringValue(testStorageKey.String())
	return m
}

func updatePlanFrom(state groupResourceModel) groupResourceModel {
	plan := state
	plan.Members = state.Members
	return plan
}

func patchedOps(t *testing.T, args graph.UpdateGroupArgs) map[string]interface{} {
	t.Helper()
	ops := map[string]interface{}{}
	for _, op := range *args.PatchDocument {
		assert.Equal(t, webapi.OperationValues.Replace, *op.Op)
		ops[*op.Path] = op.Value
	}
	return ops
}

// graph-002: removing description from configuration clears it on the server.
func TestGroupResource_Update_RemovedDescriptionIsSentAsEmptyString(t *testing.T) {
	r, mock := newGroupResource(t)
	state := existingState()
	plan := updatePlanFrom(state)
	plan.Description = types.StringNull()

	mock.EXPECT().UpdateGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.UpdateGroupArgs) (*graph.GraphGroup, error) {
			assert.Equal(t, map[string]interface{}{"/description": ""}, patchedOps(t, args))
			return apiGroup("g", ""), nil
		},
	)
	expectRead(mock, apiGroup("g", ""), nil, nil)

	resp := runUpdate(t, r, plan, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got groupResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.Description.IsNull(), "a cleared description reads back as null")
}

func TestGroupResource_Update_PatchesOnlyChangedFields(t *testing.T) {
	r, mock := newGroupResource(t)
	state := existingState()
	plan := updatePlanFrom(state)
	plan.DisplayName = types.StringValue("renamed")

	mock.EXPECT().UpdateGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.UpdateGroupArgs) (*graph.GraphGroup, error) {
			assert.Equal(t, map[string]interface{}{"/displayName": "renamed"}, patchedOps(t, args))
			return apiGroup("renamed", "d"), nil
		},
	)
	expectRead(mock, apiGroup("renamed", "d"), nil, nil)

	resp := runUpdate(t, r, plan, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestGroupResource_Update_UnknownDisplayNameIsNotPatched(t *testing.T) {
	r, mock := newGroupResource(t)
	state := existingState()
	plan := updatePlanFrom(state)
	plan.DisplayName = types.StringUnknown()
	plan.Description = types.StringValue("changed")

	mock.EXPECT().UpdateGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.UpdateGroupArgs) (*graph.GraphGroup, error) {
			assert.Equal(t, map[string]interface{}{"/description": "changed"}, patchedOps(t, args))
			return apiGroup("g", "changed"), nil
		},
	)
	expectRead(mock, apiGroup("g", "changed"), nil, nil)

	resp := runUpdate(t, r, plan, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestGroupResource_Update_NoChangeSendsNoPatch(t *testing.T) {
	r, mock := newGroupResource(t)
	state := existingState()
	expectRead(mock, apiGroup("g", "d"), nil, nil)

	resp := runUpdate(t, r, updatePlanFrom(state), state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestGroupResource_Update_MemberOfAddsAndRemovesTheDifference(t *testing.T) {
	r, mock := newGroupResource(t)
	state := existingState()
	state.MemberOf = strSet(testParent1)
	plan := updatePlanFrom(state)
	plan.MemberOf = strSet(testParent2)

	mock.EXPECT().AddMembership(gomock.Any(), graph.AddMembershipArgs{
		SubjectDescriptor: converter.String(testGroupDescriptor), ContainerDescriptor: converter.String(testParent2),
	}).Return(&graph.GraphMembership{}, nil)
	mock.EXPECT().RemoveMembership(gomock.Any(), graph.RemoveMembershipArgs{
		SubjectDescriptor: converter.String(testGroupDescriptor), ContainerDescriptor: converter.String(testParent1),
	}).Return(nil)
	expectRead(mock, apiGroup("g", "d"), nil, []string{testParent2})

	resp := runUpdate(t, r, plan, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got groupResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.MemberOf.Equal(strSet(testParent2)))
}

func TestGroupResource_Update_RemovedMemberOfLeavesTheParents(t *testing.T) {
	r, mock := newGroupResource(t)
	state := existingState()
	state.MemberOf = strSet(testParent1)
	plan := updatePlanFrom(state)
	plan.MemberOf = types.SetNull(types.StringType)

	mock.EXPECT().RemoveMembership(gomock.Any(), graph.RemoveMembershipArgs{
		SubjectDescriptor: converter.String(testGroupDescriptor), ContainerDescriptor: converter.String(testParent1),
	}).Return(nil)
	expectRead(mock, apiGroup("g", "d"), nil, nil)

	resp := runUpdate(t, r, plan, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestGroupResource_Update_PatchErrorIsReported(t *testing.T) {
	r, mock := newGroupResource(t)
	state := existingState()
	plan := updatePlanFrom(state)
	plan.Description = types.StringValue("x")
	mock.EXPECT().UpdateGroup(gomock.Any(), gomock.Any()).Return(nil, errors.New("patch refused"))

	resp := runUpdate(t, r, plan, state)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "patch refused")
}

// ── helpers ───────────────────────────────────────────────────────────────────

func TestManagedParents(t *testing.T) {
	got, diags := managedParents(types.SetNull(types.StringType), []string{testParent1})
	require.False(t, diags.HasError())
	assert.True(t, got.IsNull())

	got, _ = managedParents(strSet(testParent1, testParent2), []string{testParent1, "other"})
	assert.True(t, got.Equal(strSet(testParent1)))

	got, _ = managedParents(strSet(), []string{testParent1})
	assert.True(t, got.Equal(strSet()), "an empty managed set stays empty, not null")
}

func TestGroupMatchesPlan(t *testing.T) {
	plan := nullGroupModel()
	plan.DisplayName = types.StringValue("g")
	plan.Description = types.StringValue("d")
	plan.Members = strSet("m")

	got := plan
	assert.True(t, groupMatchesPlan(plan, got, false))

	stale := plan
	stale.DisplayName = types.StringValue("old")
	assert.False(t, groupMatchesPlan(plan, stale, false), "a stale display name is not converged")

	stale = plan
	stale.Members = strSet()
	assert.False(t, groupMatchesPlan(plan, stale, false), "stale members are not converged")

	unsetDescription := plan
	unsetDescription.Description = types.StringNull()
	external := plan
	external.Description = types.StringValue("set by the origin")
	assert.True(t, groupMatchesPlan(unsetDescription, external, false), "an unset description is not compared")
	assert.False(t, groupMatchesPlan(unsetDescription, external, true), "a cleared description must read back empty")
	cleared := plan
	cleared.Description = types.StringNull()
	assert.True(t, groupMatchesPlan(unsetDescription, cleared, true))
}

func TestGroupDescriptor_Validator(t *testing.T) {
	sid := func(s string) string { return "vssgp." + base64.RawURLEncoding.EncodeToString([]byte(s)) }
	cases := map[string]bool{
		sid("S-1-9-1551374245-1234567890-1111111111-2222222222-3333333333-1-1-1-1"):  true,
		sid("S-1-9-1551374245-3721265902-2789646924-2379284609-932064081-0-0-0-0-2"): true,
		sid("S-1-9-123456789-1"):    false, // the service creates an unusable "ungrp." group for this
		sid("S-1-5-21-1-2-3-4-5-6"): false,
		"ungrp." + base64.RawURLEncoding.EncodeToString([]byte("S-1-9-1-2-3-4-5-6-7")): false,
		"vssgp.not base64!": false,
		"":                  false,
	}
	for value, valid := range cases {
		resp := &validator.StringResponse{}
		groupDescriptor().ValidateString(context.Background(), validator.StringRequest{
			Path: path.Root("descriptor"), ConfigValue: types.StringValue(value),
		}, resp)
		assert.Equal(t, !valid, resp.Diagnostics.HasError(), value)
	}
	for _, v := range []types.String{types.StringNull(), types.StringUnknown()} {
		resp := &validator.StringResponse{}
		groupDescriptor().ValidateString(context.Background(), validator.StringRequest{Path: path.Root("descriptor"), ConfigValue: v}, resp)
		assert.False(t, resp.Diagnostics.HasError())
	}
}
