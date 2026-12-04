//go:build all || identity

package identity

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	identity09DescriptorA = "Microsoft.IdentityModel.Claims.ClaimsIdentity;00000000-0000-0000-0000-000000000001\\alex@fabrikam.example"
	identity09DescriptorB = "Microsoft.TeamFoundation.Identity;S-1-9-1551374245-1-2-3-4-0-0-0-0-1"
)

func identity09GroupMembersConfig(container, member, query string) identityGroupMembersModel {
	m := identityGroupMembersModel{
		ID:              types.StringNull(),
		ContainerID:     types.StringValue(container),
		MemberID:        types.StringNull(),
		QueryMembership: types.StringNull(),
		Members:         types.SetNull(types.StringType),
		IsMember:        types.BoolNull(),
	}
	if member != "" {
		m.MemberID = types.StringValue(member)
	}
	if query != "" {
		m.QueryMembership = types.StringValue(query)
	}
	return m
}

func identity09MemberOfConfig(member, container, query string) identityMemberOfModel {
	m := identityMemberOfModel{
		ID:              types.StringNull(),
		MemberID:        types.StringValue(member),
		ContainerID:     types.StringNull(),
		QueryMembership: types.StringNull(),
		MemberOf:        types.SetNull(types.StringType),
		IsMemberOf:      types.BoolNull(),
	}
	if container != "" {
		m.ContainerID = types.StringValue(container)
	}
	if query != "" {
		m.QueryMembership = types.StringValue(query)
	}
	return m
}

func TestIdentityGroupMembers_ListsMembers(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().ReadMembers(gomock.Any(), identity.ReadMembersArgs{
		ContainerId:     converter.String(identity09ContainerID),
		QueryMembership: &identity.QueryMembershipValues.Expanded,
	}).Return(&[]string{identity09DescriptorB, identity09DescriptorA}, nil)

	ds := &identityGroupMembersDataSource{client: identity09Client(mock)}
	resp, state := identity09ReadDataSource(t, ds, identity09GroupMembersConfig(identity09ContainerID, "", "Expanded"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got identityGroupMembersModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.Equal(t, identity09ContainerID, got.ID.ValueString())
	assert.True(t, got.IsMember.IsNull(), "is_member is set only when member_id is")
	var members []string
	require.False(t, got.Members.ElementsAs(context.Background(), &members, false).HasError())
	assert.ElementsMatch(t, []string{identity09DescriptorA, identity09DescriptorB}, members)
}

func TestIdentityGroupMembers_NoQueryUsesServiceDefault(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().ReadMembers(gomock.Any(), identity.ReadMembersArgs{
		ContainerId: converter.String(identity09ContainerID),
	}).Return(nil, nil)

	ds := &identityGroupMembersDataSource{client: identity09Client(mock)}
	resp, state := identity09ReadDataSource(t, ds, identity09GroupMembersConfig(identity09ContainerID, "", ""))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got identityGroupMembersModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.False(t, got.Members.IsNull(), "an empty membership is an empty set, not null")
	assert.Empty(t, got.Members.Elements())
}

func TestIdentityGroupMembers_MemberCheck(t *testing.T) {
	cases := []struct {
		name       string
		answer     string
		wantMember bool
		wantSet    []string
	}{
		{"member", identity09DescriptorA, true, []string{identity09DescriptorA}},
		{"not a member (null answer)", "", false, []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mock := azdosdkmocks.NewMockIdentityClient(ctrl)
			answer := tc.answer
			mock.EXPECT().ReadMember(gomock.Any(), identity.ReadMemberArgs{
				ContainerId: converter.String(identity09ContainerID),
				MemberId:    converter.String(identity09MemberID),
			}).Return(&answer, nil)

			ds := &identityGroupMembersDataSource{client: identity09Client(mock)}
			resp, state := identity09ReadDataSource(t, ds, identity09GroupMembersConfig(identity09ContainerID, identity09MemberID, ""))
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			var got identityGroupMembersModel
			require.False(t, state.Get(context.Background(), &got).HasError())
			assert.Equal(t, identity09ContainerID+"/"+identity09MemberID, got.ID.ValueString())
			assert.Equal(t, tc.wantMember, got.IsMember.ValueBool())
			assert.False(t, got.IsMember.IsNull())
			var members []string
			require.False(t, got.Members.ElementsAs(context.Background(), &members, false).HasError())
			assert.ElementsMatch(t, tc.wantSet, members)
		})
	}
}

func TestIdentityGroupMembers_ReadErrorsAreDiagnostics(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().ReadMembers(gomock.Any(), gomock.Any()).Return(nil, identity09WrappedError(404, "TF14045 identity not found"))
	ds := &identityGroupMembersDataSource{client: identity09Client(mock)}
	resp, _ := identity09ReadDataSource(t, ds, identity09GroupMembersConfig(identity09ContainerID, "", ""))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), identity09ContainerID)

	ctrl2 := gomock.NewController(t)
	mock2 := azdosdkmocks.NewMockIdentityClient(ctrl2)
	mock2.EXPECT().ReadMember(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	ds2 := &identityGroupMembersDataSource{client: identity09Client(mock2)}
	resp2, _ := identity09ReadDataSource(t, ds2, identity09GroupMembersConfig(identity09ContainerID, identity09MemberID, ""))
	require.True(t, resp2.Diagnostics.HasError())
	assert.Contains(t, resp2.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestIdentityGroupMembers_UnconfiguredClient(t *testing.T) {
	ds := &identityGroupMembersDataSource{}
	resp, _ := identity09ReadDataSource(t, ds, identity09GroupMembersConfig(identity09ContainerID, "", ""))
	require.True(t, resp.Diagnostics.HasError())
}

func TestIdentityMemberOf_ListsGroups(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().ReadMembersOf(gomock.Any(), identity.ReadMembersOfArgs{
		MemberId:        converter.String(identity09MemberID),
		QueryMembership: &identity.QueryMembershipValues.Direct,
	}).Return(&[]string{identity09DescriptorB}, nil)

	ds := &identityMemberOfDataSource{client: identity09Client(mock)}
	resp, state := identity09ReadDataSource(t, ds, identity09MemberOfConfig(identity09MemberID, "", "Direct"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got identityMemberOfModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.Equal(t, identity09MemberID, got.ID.ValueString())
	assert.True(t, got.IsMemberOf.IsNull())
	var groups []string
	require.False(t, got.MemberOf.ElementsAs(context.Background(), &groups, false).HasError())
	assert.Equal(t, []string{identity09DescriptorB}, groups)
}

func TestIdentityMemberOf_ContainerCheck(t *testing.T) {
	cases := []struct {
		name   string
		answer string
		want   bool
	}{
		{"member of the container", identity09DescriptorB, true},
		{"not a member (null answer)", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mock := azdosdkmocks.NewMockIdentityClient(ctrl)
			answer := tc.answer
			mock.EXPECT().ReadMemberOf(gomock.Any(), identity.ReadMemberOfArgs{
				MemberId:    converter.String(identity09MemberID),
				ContainerId: converter.String(identity09ContainerID),
			}).Return(&answer, nil)

			ds := &identityMemberOfDataSource{client: identity09Client(mock)}
			resp, state := identity09ReadDataSource(t, ds, identity09MemberOfConfig(identity09MemberID, identity09ContainerID, ""))
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			var got identityMemberOfModel
			require.False(t, state.Get(context.Background(), &got).HasError())
			assert.Equal(t, identity09MemberID+"/"+identity09ContainerID, got.ID.ValueString())
			assert.Equal(t, tc.want, got.IsMemberOf.ValueBool())
			assert.Equal(t, tc.want, len(got.MemberOf.Elements()) == 1)
		})
	}
}

func TestIdentityMemberOf_ReadErrorIsDiagnostic(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().ReadMembersOf(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))
	ds := &identityMemberOfDataSource{client: identity09Client(mock)}
	resp, _ := identity09ReadDataSource(t, ds, identity09MemberOfConfig(identity09MemberID, "", ""))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}

func TestIdentityMembership_Validators(t *testing.T) {
	ids := identityMembershipIDValidators()
	assert.True(t, identity09Validate(t, ids, identity09ContainerID))
	for _, bad := range []string{"", "not-a-guid", "1a4e7c9d-3b25-4f68-a0c1-5e7f2b8d6a3", "1a4e7c9d3b254f68a0c15e7f2b8d6a39"} {
		assert.False(t, identity09Validate(t, ids, bad), "%q must be rejected", bad)
	}

	queries := identityMembershipQueryValidators()
	for _, ok := range []string{"None", "Direct", "Expanded", "ExpandedUp", "ExpandedDown"} {
		assert.True(t, identity09Validate(t, queries, ok), "%q must be accepted", ok)
	}
	for _, bad := range []string{"", "direct", "Recursive"} {
		assert.False(t, identity09Validate(t, queries, bad), "%q must be rejected", bad)
	}
}

func TestIdentityMembership_Metadata(t *testing.T) {
	assert.Equal(t, "betterado_identity_group_members", identity09TypeName(t, NewIdentityGroupMembersDataSource()))
	assert.Equal(t, "betterado_identity_member_of", identity09TypeName(t, NewIdentityMemberOfDataSource()))
	assert.Equal(t, "betterado_identity_users", identity09TypeName(t, NewIdentityUsersDataSource()))
	assert.Equal(t, "betterado_identity_scope_identities", identity09TypeName(t, NewIdentityScopeIdentitiesDataSource()))
}

func TestIdentityMembership_QueryMapsToSDKValues(t *testing.T) {
	assert.Nil(t, identityMembershipQuery(types.StringNull()))
	assert.Nil(t, identityMembershipQuery(types.StringUnknown()))
	values := identity.QueryMembershipValues
	cases := map[string]identity.QueryMembership{
		"None":         values.None,
		"Direct":       values.Direct,
		"Expanded":     values.Expanded,
		"ExpandedUp":   values.ExpandedUp,
		"ExpandedDown": values.ExpandedDown,
	}
	for in, want := range cases {
		got := identityMembershipQuery(types.StringValue(in))
		require.NotNil(t, got, in)
		assert.Equal(t, want, *got, in)
	}
}
