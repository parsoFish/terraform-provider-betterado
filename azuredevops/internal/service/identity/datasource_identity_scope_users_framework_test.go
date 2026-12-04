//go:build all || identity

package identity

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const identity09ScopeID = "11111111-2222-4333-8444-555555555555"

func identity09ScopeConfig(query, properties string) identityScopeIdentitiesModel {
	m := identityScopeIdentitiesModel{
		ID:              types.StringNull(),
		ScopeID:         types.StringValue(identity09ScopeID),
		QueryMembership: types.StringNull(),
		Properties:      types.StringNull(),
		Identities:      types.SetNull(types.ObjectType{AttrTypes: identityScopeIdentityAttrTypes}),
	}
	if query != "" {
		m.QueryMembership = types.StringValue(query)
	}
	if properties != "" {
		m.Properties = types.StringValue(properties)
	}
	return m
}

func identity09Ptr[T any](v T) *T { return &v }

func TestIdentityScopeIdentities_ListsIdentities(t *testing.T) {
	scopeID := uuid.MustParse(identity09ScopeID)
	idA := uuid.MustParse("2c3d4e5f-6071-4829-9a3b-4c5d6e7f8091")
	idB := uuid.MustParse("059265f3-b8f4-4dc3-bff5-1ae779cdfee4")

	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().ReadIdentitiesByScope(gomock.Any(), identity.ReadIdentitiesByScopeArgs{
		ScopeId:         &scopeID,
		QueryMembership: &identity.QueryMembershipValues.None,
		Properties:      identity09Ptr("*"),
	}).Return(&[]identity.Identity{
		{
			Id:                  &idA,
			Descriptor:          identity09Ptr("Microsoft.TeamFoundation.Identity;S-1-9-1"),
			SubjectDescriptor:   identity09Ptr("vssgp.abc"),
			ProviderDisplayName: identity09Ptr(`[Fabrikam]\Build Administrators`),
			IsActive:            identity09Ptr(true),
			IsContainer:         identity09Ptr(true),
			Properties: map[string]interface{}{
				"Account": map[string]interface{}{"$type": "System.String", "$value": "Build Administrators"},
				"Count":   map[string]interface{}{"$type": "System.Int32", "$value": float64(3)},
				"Skipped": "not an envelope",
			},
		},
		{
			Id:                &idB,
			Descriptor:        identity09Ptr("msa.xyz"),
			CustomDisplayName: identity09Ptr("Alex"),
		},
	}, nil)

	ds := &identityScopeIdentitiesDataSource{client: identity09Client(mock)}
	resp, state := identity09ReadDataSource(t, ds, identity09ScopeConfig("None", "*"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got identityScopeIdentitiesModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.Equal(t, identity09ScopeID, got.ID.ValueString())

	var items []struct {
		ID                types.String `tfsdk:"id"`
		Descriptor        types.String `tfsdk:"descriptor"`
		SubjectDescriptor types.String `tfsdk:"subject_descriptor"`
		DisplayName       types.String `tfsdk:"display_name"`
		CustomDisplayName types.String `tfsdk:"custom_display_name"`
		IsActive          types.Bool   `tfsdk:"is_active"`
		IsContainer       types.Bool   `tfsdk:"is_container"`
		Properties        types.Map    `tfsdk:"properties"`
	}
	require.False(t, got.Identities.ElementsAs(context.Background(), &items, false).HasError())
	require.Len(t, items, 2)
	// Ordered by id, whatever order the service answered in.
	assert.Equal(t, idB.String(), items[0].ID.ValueString())
	assert.Equal(t, "Alex", items[0].CustomDisplayName.ValueString())
	assert.False(t, items[0].IsActive.ValueBool())
	assert.Empty(t, items[0].Properties.Elements())

	assert.Equal(t, idA.String(), items[1].ID.ValueString())
	assert.Equal(t, `[Fabrikam]\Build Administrators`, items[1].DisplayName.ValueString())
	assert.Equal(t, "vssgp.abc", items[1].SubjectDescriptor.ValueString())
	assert.True(t, items[1].IsContainer.ValueBool())
	props := map[string]string{}
	require.False(t, items[1].Properties.ElementsAs(context.Background(), &props, false).HasError())
	assert.Equal(t, map[string]string{"Account": "Build Administrators", "Count": "3"}, props)
}

func TestIdentityScopeIdentities_EmptyScopeIsEmptySet(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().ReadIdentitiesByScope(gomock.Any(), gomock.Any()).Return(nil, nil)
	ds := &identityScopeIdentitiesDataSource{client: identity09Client(mock)}
	resp, state := identity09ReadDataSource(t, ds, identity09ScopeConfig("", ""))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got identityScopeIdentitiesModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.False(t, got.Identities.IsNull())
	assert.Empty(t, got.Identities.Elements())
}

func TestIdentityScopeIdentities_ErrorsAreDiagnostics(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().ReadIdentitiesByScope(gomock.Any(), gomock.Any()).Return(nil, errors.New("scope boom"))
	ds := &identityScopeIdentitiesDataSource{client: identity09Client(mock)}
	resp, _ := identity09ReadDataSource(t, ds, identity09ScopeConfig("", ""))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "scope boom")

	notAGUID := identity09ScopeConfig("", "")
	notAGUID.ScopeID = types.StringValue("not-a-guid")
	resp2, _ := identity09ReadDataSource(t, &identityScopeIdentitiesDataSource{client: identity09Client(azdosdkmocks.NewMockIdentityClient(gomock.NewController(t)))}, notAGUID)
	require.True(t, resp2.Diagnostics.HasError(), "a scope id that is not a GUID must not reach the service")
}

const identity09DomainID = "11111111-2222-3333-4444-555555555555"

func identity09UsersConfig(domain string) identityUsersModel {
	return identityUsersModel{
		ID:       types.StringNull(),
		DomainID: types.StringValue(domain),
		IDs:      types.SetNull(types.StringType),
	}
}

func TestIdentityUsers_ListsUserIDs(t *testing.T) {
	domainID := uuid.MustParse(identity09DomainID)
	idA := uuid.MustParse("7b1c2d3e-4f50-4a61-8b72-0c9d8e7f6a51")
	idB := uuid.MustParse("2c3d4e5f-6071-4829-9a3b-4c5d6e7f8091")

	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().GetUserIdentityIdsByDomainId(gomock.Any(), identity.GetUserIdentityIdsByDomainIdArgs{DomainId: &domainID}).
		Return(&[]uuid.UUID{idA, idB}, nil)

	ds := &identityUsersDataSource{client: identity09Client(mock)}
	resp, state := identity09ReadDataSource(t, ds, identity09UsersConfig(identity09DomainID))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got identityUsersModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.Equal(t, identity09DomainID, got.ID.ValueString())
	var ids []string
	require.False(t, got.IDs.ElementsAs(context.Background(), &ids, false).HasError())
	assert.ElementsMatch(t, []string{idA.String(), idB.String()}, ids)
}

func TestIdentityUsers_AccessDeniedIsADiagnostic(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().GetUserIdentityIdsByDomainId(gomock.Any(), gomock.Any()).
		Return(nil, identity09WrappedError(403, "The requested operation is not allowed."))
	ds := &identityUsersDataSource{client: identity09Client(mock)}
	resp, _ := identity09ReadDataSource(t, ds, identity09UsersConfig(identity09DomainID))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), identity09DomainID)
}

func TestIdentityUsers_NoUsersIsEmptySet(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().GetUserIdentityIdsByDomainId(gomock.Any(), gomock.Any()).Return(&[]uuid.UUID{}, nil)
	ds := &identityUsersDataSource{client: identity09Client(mock)}
	resp, state := identity09ReadDataSource(t, ds, identity09UsersConfig(identity09DomainID))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got identityUsersModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.False(t, got.IDs.IsNull())
	assert.Empty(t, got.IDs.Elements())
}
