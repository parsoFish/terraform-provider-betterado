//go:build all || identity

package identity

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const identityGroupDSProjectID = "6ddb680c-093d-4953-9561-2266eb7af800"

func identityGroupDSSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewIdentityGroupDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

// identityGroupDSNullModel is a configuration with every attribute null.
func identityGroupDSNullModel() identityGroupDataSourceModel {
	return identityGroupDataSourceModel{
		ID: types.StringNull(), Name: types.StringNull(), ProjectID: types.StringNull(),
		Descriptor: types.StringNull(), SubjectDescriptor: types.StringNull(),
		QueryMembership: types.StringNull(), IncludeDeleted: types.BoolNull(), Recurse: types.BoolNull(),
		PropertyNames:       types.ListNull(types.StringType),
		ProviderDisplayName: types.StringNull(), CustomDisplayName: types.StringNull(),
		IsActive: types.BoolNull(), IsContainer: types.BoolNull(), MasterID: types.StringNull(),
		MemberIDs: types.ListNull(types.StringType), MemberOf: types.ListNull(types.StringType),
		Members: types.ListNull(types.StringType), MetaTypeID: types.Int64Null(),
		Properties: types.MapNull(types.StringType), ResourceVersion: types.Int64Null(),
		SocialDescriptor: types.StringNull(), UniqueUserID: types.Int64Null(),
	}
}

func identityGroupDSConfig(t *testing.T, m identityGroupDataSourceModel) tfsdk.Config {
	t.Helper()
	s := identityGroupDSSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

func runIdentityGroupDS(t *testing.T, mock *azdosdkmocks.MockIdentityClient, cfg identityGroupDataSourceModel) (*datasource.ReadResponse, identityGroupDataSourceModel) {
	t.Helper()
	d := &identityGroupDataSource{client: &client.AggregatedClient{IdentityClient: mock, Ctx: context.Background()}}
	s := identityGroupDSSchema(t)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: identityGroupDSConfig(t, cfg)}, resp)
	var got identityGroupDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func newIdentityGroupDSMock(t *testing.T) *azdosdkmocks.MockIdentityClient {
	t.Helper()
	return azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
}

func identityGroupDSConfigFor(name string) identityGroupDataSourceModel {
	cfg := identityGroupDSNullModel()
	cfg.Name = types.StringValue(name)
	cfg.ProjectID = types.StringValue(identityGroupDSProjectID)
	return cfg
}

func identityGroupDSProp(value interface{}) map[string]interface{} {
	return map[string]interface{}{"$type": "System.String", "$value": value}
}

func identityGroupDSFullIdentity() identity.Identity {
	id := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	master := uuid.MustParse("66666666-7777-8888-9999-000000000000")
	member := uuid.MustParse("aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee")
	return identity.Identity{
		Id:                  &id,
		Descriptor:          converter.String("Microsoft.TeamFoundation.Identity;S-1"),
		SubjectDescriptor:   converter.String("vssgp.abc"),
		SocialDescriptor:    converter.String("msa.abc"),
		ProviderDisplayName: converter.String("[Fabrikam]\\Contributors"),
		CustomDisplayName:   converter.String("Contributors"),
		IsActive:            converter.Bool(true),
		IsContainer:         converter.Bool(true),
		MasterId:            &master,
		MemberIds:           &[]uuid.UUID{member},
		MemberOf:            &[]string{"vssgp.parent"},
		Members:             &[]string{"vssgp.member1"},
		MetaTypeId:          converter.Int(255),
		ResourceVersion:     converter.Int(2),
		UniqueUserId:        converter.Int(0),
		Properties: map[string]interface{}{
			"Description": identityGroupDSProp("Project contributors"),
			"ScopeType":   identityGroupDSProp("TeamProject"),
			"Counter":     map[string]interface{}{"$type": "System.Int32", "$value": float64(3)},
			"Nothing":     map[string]interface{}{"$type": "System.String"},
		},
	}
}

func TestIdentityGroupDataSource_Schema(t *testing.T) {
	s := identityGroupDSSchema(t)
	assert.True(t, s.Attributes["name"].IsRequired())
	assert.True(t, s.Attributes["project_id"].IsRequired())
	for _, n := range []string{"query_membership", "include_deleted", "recurse", "property_names"} {
		assert.True(t, s.Attributes[n].IsOptional(), n)
		assert.False(t, s.Attributes[n].IsComputed(), n)
	}
	for _, n := range []string{
		"id", "descriptor", "subject_descriptor", "provider_display_name", "custom_display_name",
		"is_active", "is_container", "master_id", "member_ids", "member_of", "members",
		"meta_type_id", "properties", "resource_version", "social_descriptor", "unique_user_id",
	} {
		a, ok := s.Attributes[n]
		require.True(t, ok, n)
		assert.True(t, a.IsComputed(), n)
		assert.False(t, a.IsOptional(), n)
	}
}

func identityGroupDSStringValidationErrors(t *testing.T, attr string, value types.String) bool {
	t.Helper()
	a, ok := identityGroupDSSchema(t).Attributes[attr].(dsschema.StringAttribute)
	require.True(t, ok, attr)
	failed := false
	for _, v := range a.Validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: value}, resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return failed
}

func TestIdentityGroupDataSource_NameValidator(t *testing.T) {
	assert.False(t, identityGroupDSStringValidationErrors(t, "name", types.StringValue("[Fabrikam]\\Readers")))
	assert.True(t, identityGroupDSStringValidationErrors(t, "name", types.StringValue("")))
	assert.True(t, identityGroupDSStringValidationErrors(t, "name", types.StringValue("   ")))
}

func TestIdentityGroupDataSource_ProjectIDValidator(t *testing.T) {
	assert.False(t, identityGroupDSStringValidationErrors(t, "project_id", types.StringValue(identityGroupDSProjectID)))
	for _, bad := range []string{"", "Fabrikam", "6ddb680c-093d-4953-9561", identityGroupDSProjectID + "0"} {
		assert.True(t, identityGroupDSStringValidationErrors(t, "project_id", types.StringValue(bad)), bad)
	}
}

func TestIdentityGroupDataSource_QueryMembershipValidator(t *testing.T) {
	for _, ok := range []string{"none", "direct", "expanded", "expandedUp", "expandedDown", "Direct"} {
		assert.False(t, identityGroupDSStringValidationErrors(t, "query_membership", types.StringValue(ok)), ok)
	}
	for _, bad := range []string{"", "all", "up"} {
		assert.True(t, identityGroupDSStringValidationErrors(t, "query_membership", types.StringValue(bad)), bad)
	}
}

func TestIdentityGroupDataSource_ReadPopulatesEveryAttribute(t *testing.T) {
	mock := newIdentityGroupDSMock(t)
	full := identityGroupDSFullIdentity()
	listed := identity.Identity{
		Id:                  full.Id,
		Descriptor:          converter.String("Microsoft.TeamFoundation.Identity;S-1"),
		ProviderDisplayName: converter.String("[Fabrikam]\\Contributors"),
	}
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args identity.ListGroupsArgs) (*[]identity.Identity, error) {
			assert.Equal(t, identityGroupDSProjectID, *args.ScopeIds)
			assert.True(t, *args.Recurse)
			assert.Nil(t, args.Deleted, "live groups are searched first")
			assert.Equal(t, "Description,ScopeType", *args.Properties)
			return &[]identity.Identity{listed}, nil
		},
	)
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args identity.ReadIdentityArgs) (*identity.Identity, error) {
			assert.Equal(t, "11111111-2222-3333-4444-555555555555", *args.IdentityId)
			assert.Equal(t, identity.QueryMembershipValues.Direct, *args.QueryMembership)
			assert.Equal(t, "Description,ScopeType", *args.Properties)
			return &full, nil
		},
	)

	cfg := identityGroupDSConfigFor("[fabrikam]\\contributors")
	cfg.QueryMembership = types.StringValue("direct")
	cfg.IncludeDeleted = types.BoolValue(true)
	cfg.Recurse = types.BoolValue(true)
	cfg.PropertyNames = types.ListValueMust(types.StringType, []attr.Value{
		types.StringValue("Description"), types.StringValue("ScopeType"),
	})

	resp, got := runIdentityGroupDS(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "[fabrikam]\\contributors", got.Name.ValueString(), "the configured spelling is kept")
	assert.Equal(t, "[Fabrikam]\\Contributors", got.ProviderDisplayName.ValueString(), "the canonical spelling is read back")
	assert.Equal(t, "11111111-2222-3333-4444-555555555555", got.ID.ValueString())
	assert.Equal(t, "Microsoft.TeamFoundation.Identity;S-1", got.Descriptor.ValueString())
	assert.Equal(t, "vssgp.abc", got.SubjectDescriptor.ValueString())
	assert.Equal(t, "msa.abc", got.SocialDescriptor.ValueString())
	assert.Equal(t, "Contributors", got.CustomDisplayName.ValueString())
	assert.True(t, got.IsActive.ValueBool())
	assert.True(t, got.IsContainer.ValueBool())
	assert.Equal(t, "66666666-7777-8888-9999-000000000000", got.MasterID.ValueString())
	assert.Equal(t, int64(255), got.MetaTypeID.ValueInt64())
	assert.Equal(t, int64(2), got.ResourceVersion.ValueInt64())
	assert.Equal(t, int64(0), got.UniqueUserID.ValueInt64())

	var ids, memberOf, members []string
	require.False(t, got.MemberIDs.ElementsAs(context.Background(), &ids, false).HasError())
	require.False(t, got.MemberOf.ElementsAs(context.Background(), &memberOf, false).HasError())
	require.False(t, got.Members.ElementsAs(context.Background(), &members, false).HasError())
	assert.Equal(t, []string{"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"}, ids)
	assert.Equal(t, []string{"vssgp.parent"}, memberOf)
	assert.Equal(t, []string{"vssgp.member1"}, members)

	var props map[string]string
	require.False(t, got.Properties.ElementsAs(context.Background(), &props, false).HasError())
	assert.Equal(t, map[string]string{
		"Description": "Project contributors", "ScopeType": "TeamProject", "Counter": "3", "Nothing": "",
	}, props)
}

func TestIdentityGroupDataSource_IncludeDeletedFallsBackToDeletedGroups(t *testing.T) {
	mock := newIdentityGroupDSMock(t)
	id := uuid.New()
	master := uuid.New()
	calls := 0
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args identity.ListGroupsArgs) (*[]identity.Identity, error) {
			calls++
			if calls == 1 {
				assert.Nil(t, args.Deleted)
				return &[]identity.Identity{}, nil
			}
			require.NotNil(t, args.Deleted)
			assert.True(t, *args.Deleted)
			return &[]identity.Identity{{Id: &id, MasterId: &master, ProviderDisplayName: converter.String("[Fabrikam]\\Old")}}, nil
		},
	).Times(2)
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(&identity.Identity{Id: &id}, nil)
	cfg := identityGroupDSConfigFor("[Fabrikam]\\Old")
	cfg.IncludeDeleted = types.BoolValue(true)
	resp, got := runIdentityGroupDS(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, id.String(), got.ID.ValueString())
	assert.Equal(t, master.String(), got.MasterID.ValueString(), "master id falls back to the listing")
}

func TestIdentityGroupDataSource_DeletedGroupsAreNotSearchedUnlessAsked(t *testing.T) {
	mock := newIdentityGroupDSMock(t)
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{}, nil).Times(1)
	resp, _ := runIdentityGroupDS(t, mock, identityGroupDSConfigFor("[Fabrikam]\\Old"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Not found", resp.Diagnostics.Errors()[0].Summary())
}

func TestIdentityGroupDataSource_IncludeDeletedStopsAtALiveMatch(t *testing.T) {
	mock := newIdentityGroupDSMock(t)
	id := uuid.New()
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(
		&[]identity.Identity{{Id: &id, ProviderDisplayName: converter.String("[Fabrikam]\\Readers")}}, nil,
	).Times(1)
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(&identity.Identity{Id: &id}, nil)
	cfg := identityGroupDSConfigFor("[Fabrikam]\\Readers")
	cfg.IncludeDeleted = types.BoolValue(true)
	resp, _ := runIdentityGroupDS(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestIdentityGroupDataSource_ReadWithoutOptionsSendsNoFilters(t *testing.T) {
	mock := newIdentityGroupDSMock(t)
	id := uuid.New()
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args identity.ListGroupsArgs) (*[]identity.Identity, error) {
			assert.Nil(t, args.Recurse)
			assert.Nil(t, args.Deleted)
			assert.Nil(t, args.Properties)
			return &[]identity.Identity{{Id: &id, ProviderDisplayName: converter.String("[Fabrikam]\\Readers")}}, nil
		},
	)
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args identity.ReadIdentityArgs) (*identity.Identity, error) {
			assert.Nil(t, args.QueryMembership)
			assert.Nil(t, args.Properties)
			return &identity.Identity{Id: &id, ProviderDisplayName: converter.String("[Fabrikam]\\Readers")}, nil
		},
	)
	resp, got := runIdentityGroupDS(t, mock, identityGroupDSConfigFor("[Fabrikam]\\Readers"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, id.String(), got.ID.ValueString())
	assert.Equal(t, "", got.Descriptor.ValueString())
	assert.Equal(t, "", got.SubjectDescriptor.ValueString())
	assert.False(t, got.IsActive.IsNull(), "the service omits a false flag")
	assert.False(t, got.IsActive.ValueBool())
	assert.False(t, got.IsContainer.ValueBool())
	assert.False(t, got.MemberOf.IsNull())
	assert.Empty(t, got.MemberOf.Elements())
	assert.Empty(t, got.Members.Elements())
	assert.Empty(t, got.MemberIDs.Elements())
	assert.Empty(t, got.Properties.Elements())
}

func TestIdentityGroupDataSource_ReadSkipsGroupsWithoutADisplayName(t *testing.T) {
	mock := newIdentityGroupDSMock(t)
	noName, id := uuid.New(), uuid.New()
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(
		&[]identity.Identity{
			{Id: &noName},
			{Id: &id, ProviderDisplayName: converter.String("[Fabrikam]\\Readers")},
		}, nil,
	)
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(&identity.Identity{Id: &id}, nil)
	assert.NotPanics(t, func() {
		resp, got := runIdentityGroupDS(t, mock, identityGroupDSConfigFor("[Fabrikam]\\Readers"))
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, id.String(), got.ID.ValueString())
	})
}

func TestIdentityGroupDataSource_ReadErrorsOnAGroupWithoutID(t *testing.T) {
	mock := newIdentityGroupDSMock(t)
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(
		&[]identity.Identity{{ProviderDisplayName: converter.String("[Fabrikam]\\Readers")}}, nil,
	)
	assert.NotPanics(t, func() {
		resp, _ := runIdentityGroupDS(t, mock, identityGroupDSConfigFor("[Fabrikam]\\Readers"))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "without an identity ID")
	})
}

func TestIdentityGroupDataSource_ReadReportsNotFound(t *testing.T) {
	mock := newIdentityGroupDSMock(t)
	id := uuid.New()
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(
		&[]identity.Identity{{Id: &id, ProviderDisplayName: converter.String("[Fabrikam]\\Other")}}, nil,
	)
	resp, _ := runIdentityGroupDS(t, mock, identityGroupDSConfigFor("[Fabrikam]\\Readers"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Not found", resp.Diagnostics.Errors()[0].Summary())
}

func TestIdentityGroupDataSource_ReadReturnsListError(t *testing.T) {
	mock := newIdentityGroupDSMock(t)
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := runIdentityGroupDS(t, mock, identityGroupDSConfigFor("[Fabrikam]\\Readers"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestIdentityGroupDataSource_ReadReturnsIdentityError(t *testing.T) {
	mock := newIdentityGroupDSMock(t)
	id := uuid.New()
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(
		&[]identity.Identity{{Id: &id, ProviderDisplayName: converter.String("[Fabrikam]\\Readers")}}, nil,
	)
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := runIdentityGroupDS(t, mock, identityGroupDSConfigFor("[Fabrikam]\\Readers"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestIdentityGroupDataSource_ReadErrorsOnAnEmptyIdentityResponse(t *testing.T) {
	mock := newIdentityGroupDSMock(t)
	id := uuid.New()
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(
		&[]identity.Identity{{Id: &id, ProviderDisplayName: converter.String("[Fabrikam]\\Readers")}}, nil,
	)
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(nil, nil)
	assert.NotPanics(t, func() {
		resp, _ := runIdentityGroupDS(t, mock, identityGroupDSConfigFor("[Fabrikam]\\Readers"))
		require.True(t, resp.Diagnostics.HasError())
	})
}

func TestIdentityGroupPropertyStrings(t *testing.T) {
	assert.Empty(t, identityGroupPropertyStrings(nil))
	assert.Empty(t, identityGroupPropertyStrings("not a bag"))
	assert.Equal(t, map[string]string{"A": "x"}, identityGroupPropertyStrings(map[string]interface{}{
		"A": identityGroupDSProp("x"), "Skipped": "not an entry",
	}))
}

func TestIdentityGroupPropertyFilter(t *testing.T) {
	assert.Nil(t, identityGroupPropertyFilter(nil))
	assert.Equal(t, "*", *identityGroupPropertyFilter([]string{"*"}))
	assert.Equal(t, "A,B", *identityGroupPropertyFilter([]string{"A", "B"}))
}
