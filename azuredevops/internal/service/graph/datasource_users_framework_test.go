//go:build all || graph

package graph

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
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

const usersDSScopeDescriptor = "scp.cHJvamVjdA"

func usersDSSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewUsersDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func nullUsersDSModel() usersDataSourceModel {
	return usersDataSourceModel{
		ID: types.StringNull(), PrincipalName: types.StringNull(), Origin: types.StringNull(),
		OriginID: types.StringNull(), ScopeDescriptor: types.StringNull(),
		SubjectTypes: types.SetNull(types.StringType),
		Users:        types.SetNull(types.ObjectType{AttrTypes: userItemAttrTypes}),
	}
}

func usersDSConfig(t *testing.T, m usersDataSourceModel) tfsdk.Config {
	t.Helper()
	s := usersDSSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

func runUsersDS(t *testing.T, mock *azdosdkmocks.MockGraphClient, cfg usersDataSourceModel) (*datasource.ReadResponse, []userItemModel) {
	t.Helper()
	d := &usersDataSource{client: &client.AggregatedClient{GraphClient: mock, Ctx: context.Background()}}
	s := usersDSSchema(t)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: usersDSConfig(t, cfg)}, resp)
	var items []userItemModel
	if !resp.Diagnostics.HasError() {
		var got usersDataSourceModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		require.False(t, got.Users.ElementsAs(context.Background(), &items, false).HasError())
	}
	return resp, items
}

func usersDSMock(t *testing.T) *azdosdkmocks.MockGraphClient {
	t.Helper()
	mock := azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
	mock.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(&graph.GraphStorageKeyResult{Value: &testStorageKey}, nil).AnyTimes()
	return mock
}

func usersDSAPIUser(descriptor, principal, origin string) graph.GraphUser {
	return graph.GraphUser{
		Descriptor:        converter.String(descriptor),
		PrincipalName:     converter.String(principal),
		Origin:            converter.String(origin),
		OriginId:          converter.String("origin-" + descriptor),
		DisplayName:       converter.String("Display " + descriptor),
		MailAddress:       converter.String(principal),
		SubjectKind:       converter.String("user"),
		Domain:            converter.String("tenant-id"),
		DirectoryAlias:    converter.String("alias." + descriptor),
		IsDeletedInOrigin: converter.Bool(true),
		MetaType:          converter.String("guest"),
		LegacyDescriptor:  converter.String("Microsoft.IdentityModel.Claims.ClaimsIdentity;" + descriptor),
	}
}

func usersDSPage(users ...graph.GraphUser) *graph.PagedGraphUsers {
	return &graph.PagedGraphUsers{GraphUsers: &users}
}

func TestUsersDataSource_Schema_ExposesUserFields(t *testing.T) {
	s := usersDSSchema(t)
	nested, ok := s.Attributes["users"].(dsschema.SetNestedAttribute)
	require.True(t, ok)
	for _, n := range []string{
		"id", "descriptor", "principal_name", "origin", "origin_id", "display_name", "mail_address",
		"subject_kind", "domain", "directory_alias", "is_deleted_in_origin", "meta_type", "legacy_descriptor",
	} {
		a, found := nested.NestedObject.Attributes[n]
		require.True(t, found, n)
		assert.True(t, a.IsComputed(), n)
		assert.False(t, a.IsOptional(), n)
	}
	assert.Len(t, userItemAttrTypes, len(nested.NestedObject.Attributes), "model and schema agree")
	assert.IsType(t, types.BoolType, userItemAttrTypes["is_deleted_in_origin"])

	scope := s.Attributes["scope_descriptor"]
	assert.True(t, scope.IsOptional())
	assert.False(t, scope.IsComputed())
}

func TestUsersDataSource_ConfigValidators_PrincipalNameConflicts(t *testing.T) {
	d := NewUsersDataSource().(*usersDataSource)
	invalid := func(m usersDataSourceModel) bool {
		failed := false
		for _, v := range d.ConfigValidators(context.Background()) {
			resp := &datasource.ValidateConfigResponse{}
			v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: usersDSConfig(t, m)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}

	assert.False(t, invalid(nullUsersDSModel()), "no filter is allowed")

	byPrincipal := nullUsersDSModel()
	byPrincipal.PrincipalName = types.StringValue("a@example.invalid")
	assert.False(t, invalid(byPrincipal))

	byOrigin := nullUsersDSModel()
	byOrigin.Origin = types.StringValue("aad")
	byOrigin.OriginID = types.StringValue("oid")
	assert.False(t, invalid(byOrigin), "origin and origin_id combine")

	scoped := byPrincipal
	scoped.ScopeDescriptor = types.StringValue(usersDSScopeDescriptor)
	assert.False(t, invalid(scoped), "scope_descriptor combines with principal_name")

	withOrigin := byPrincipal
	withOrigin.Origin = types.StringValue("aad")
	assert.True(t, invalid(withOrigin), "principal_name conflicts with origin")

	withOriginID := byPrincipal
	withOriginID.OriginID = types.StringValue("oid")
	assert.True(t, invalid(withOriginID), "principal_name conflicts with origin_id")
}

func TestUsersDataSource_Read_PopulatesUserFields(t *testing.T) {
	mock := usersDSMock(t)
	mock.EXPECT().ListUsers(gomock.Any(), gomock.Any()).Return(usersDSPage(usersDSAPIUser("aad.one", "one@example.invalid", "aad")), nil)

	resp, items := runUsersDS(t, mock, nullUsersDSModel())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, items, 1)
	u := items[0]
	assert.Equal(t, "aad.one", u.Descriptor.ValueString())
	assert.Equal(t, testStorageKey.String(), u.ID.ValueString())
	assert.Equal(t, "user", u.SubjectKind.ValueString())
	assert.Equal(t, "tenant-id", u.Domain.ValueString())
	assert.Equal(t, "alias.aad.one", u.DirectoryAlias.ValueString())
	assert.True(t, u.IsDeletedInOrigin.ValueBool())
	assert.Equal(t, "guest", u.MetaType.ValueString())
	assert.Equal(t, "Microsoft.IdentityModel.Claims.ClaimsIdentity;aad.one", u.LegacyDescriptor.ValueString())
}

func TestUsersDataSource_Read_AbsentFieldsAreEmpty(t *testing.T) {
	mock := usersDSMock(t)
	bare := graph.GraphUser{Descriptor: converter.String("svc.bare"), SubjectKind: converter.String("user")}
	mock.EXPECT().ListUsers(gomock.Any(), gomock.Any()).Return(usersDSPage(bare), nil)

	resp, items := runUsersDS(t, mock, nullUsersDSModel())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, items, 1)
	assert.Equal(t, "user", items[0].SubjectKind.ValueString())
	assert.Equal(t, "", items[0].MetaType.ValueString())
	assert.Equal(t, "", items[0].LegacyDescriptor.ValueString())
	assert.False(t, items[0].IsDeletedInOrigin.IsNull())
	assert.False(t, items[0].IsDeletedInOrigin.ValueBool())
}

func TestUsersDataSource_Read_PassesScopeDescriptor(t *testing.T) {
	mock := usersDSMock(t)
	mock.EXPECT().ListUsers(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.ListUsersArgs) (*graph.PagedGraphUsers, error) {
			require.NotNil(t, args.ScopeDescriptor)
			assert.Equal(t, usersDSScopeDescriptor, *args.ScopeDescriptor)
			return usersDSPage(usersDSAPIUser("msa.one", "one@example.invalid", "msa")), nil
		},
	)

	cfg := nullUsersDSModel()
	cfg.ScopeDescriptor = types.StringValue(usersDSScopeDescriptor)
	resp, items := runUsersDS(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, items, 1)
}

func TestUsersDataSource_Read_OmitsScopeWhenUnset(t *testing.T) {
	mock := usersDSMock(t)
	mock.EXPECT().ListUsers(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.ListUsersArgs) (*graph.PagedGraphUsers, error) {
			assert.Nil(t, args.ScopeDescriptor)
			return usersDSPage(), nil
		},
	)

	resp, items := runUsersDS(t, mock, nullUsersDSModel())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, items)
}

func TestUsersDataSource_Read_FollowsContinuationAcrossScope(t *testing.T) {
	mock := usersDSMock(t)
	first := usersDSPage(usersDSAPIUser("aad.one", "one@example.invalid", "aad"))
	first.ContinuationToken = &[]string{"next-page"}
	gomock.InOrder(
		mock.EXPECT().ListUsers(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args graph.ListUsersArgs) (*graph.PagedGraphUsers, error) {
				assert.Nil(t, args.ContinuationToken)
				return first, nil
			},
		),
		mock.EXPECT().ListUsers(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args graph.ListUsersArgs) (*graph.PagedGraphUsers, error) {
				require.NotNil(t, args.ContinuationToken)
				assert.Equal(t, "next-page", *args.ContinuationToken)
				require.NotNil(t, args.ScopeDescriptor, "the scope applies to every page")
				return usersDSPage(usersDSAPIUser("aad.two", "two@example.invalid", "aad")), nil
			},
		),
	)

	cfg := nullUsersDSModel()
	cfg.ScopeDescriptor = types.StringValue(usersDSScopeDescriptor)
	resp, items := runUsersDS(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, items, 2)
}

func TestUsersDataSource_Read_EmptyContinuationEndsPaging(t *testing.T) {
	for name, token := range map[string]*[]string{
		"empty slice":  {},
		"empty string": {""},
	} {
		t.Run(name, func(t *testing.T) {
			mock := usersDSMock(t)
			page := usersDSPage(usersDSAPIUser("aad.one", "one@example.invalid", "aad"))
			page.ContinuationToken = token
			mock.EXPECT().ListUsers(gomock.Any(), gomock.Any()).Return(page, nil).Times(1)

			resp, items := runUsersDS(t, mock, nullUsersDSModel())
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Len(t, items, 1)
		})
	}
}

func TestUsersGetPage_EmptyContinuationSliceDoesNotPanic(t *testing.T) {
	mock := usersDSMock(t)
	page := usersDSPage(usersDSAPIUser("aad.one", "one@example.invalid", "aad"))
	page.ContinuationToken = &[]string{}
	mock.EXPECT().ListUsers(gomock.Any(), gomock.Any()).Return(page, nil)

	c := &client.AggregatedClient{GraphClient: mock, Ctx: context.Background()}
	assert.NotPanics(t, func() {
		users, token, err := getUsersWithContinuationToken(c, nil, "", "")
		require.NoError(t, err)
		assert.Len(t, users, 1)
		assert.Equal(t, "", token)
	})
}

func TestUsersGetPage_NilUsersIsAnEmptyPage(t *testing.T) {
	mock := usersDSMock(t)
	mock.EXPECT().ListUsers(gomock.Any(), gomock.Any()).Return(&graph.PagedGraphUsers{}, nil)

	c := &client.AggregatedClient{GraphClient: mock, Ctx: context.Background()}
	users, token, err := getUsersWithContinuationToken(c, nil, "", "")
	require.NoError(t, err)
	assert.Empty(t, users)
	assert.Equal(t, "", token)
}

func TestUsersGetPage_ListErrorIsReturned(t *testing.T) {
	mock := usersDSMock(t)
	mock.EXPECT().ListUsers(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	c := &client.AggregatedClient{GraphClient: mock, Ctx: context.Background()}
	_, _, err := getUsersWithContinuationToken(c, nil, "", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "boom")
}

func TestUsersDataSource_Read_ListErrorIsADiagnostic(t *testing.T) {
	mock := usersDSMock(t)
	mock.EXPECT().ListUsers(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp, _ := runUsersDS(t, mock, nullUsersDSModel())
	assert.True(t, resp.Diagnostics.HasError())
}
