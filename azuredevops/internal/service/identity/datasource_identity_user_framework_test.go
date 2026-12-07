//go:build all || identity

package identity

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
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

func identityUserDSSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewIdentityUserDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

// identityUserDSNullModel is a configuration with every attribute null.
func identityUserDSNullModel() identityUserDataSourceModel {
	return identityUserDataSourceModel{
		ID: types.StringNull(), Name: types.StringNull(), SearchFilter: types.StringNull(),
		QueryMembership: types.StringNull(), PropertiesFilter: types.StringNull(),
		IncludeRestrictedVisibility: types.BoolNull(), Options: types.StringNull(),
		Descriptor: types.StringNull(), SubjectDescriptor: types.StringNull(),
		ProviderDisplayName: types.StringNull(), CustomDisplayName: types.StringNull(),
		IsActive: types.BoolNull(), IsContainer: types.BoolNull(), MasterID: types.StringNull(),
		MemberIDs: types.ListNull(types.StringType), MemberOf: types.ListNull(types.StringType),
		Members: types.ListNull(types.StringType), MetaTypeID: types.Int64Null(),
		Properties: types.MapNull(types.StringType), ResourceVersion: types.Int64Null(),
		SocialDescriptor: types.StringNull(), UniqueUserID: types.Int64Null(),
	}
}

func identityUserDSConfig(t *testing.T, m identityUserDataSourceModel) tfsdk.Config {
	t.Helper()
	s := identityUserDSSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

func runIdentityUserDS(t *testing.T, mock *azdosdkmocks.MockIdentityClient, cfg identityUserDataSourceModel) (*datasource.ReadResponse, identityUserDataSourceModel) {
	t.Helper()
	d := &identityUserDataSource{client: &client.AggregatedClient{IdentityClient: mock, Ctx: context.Background()}}
	s := identityUserDSSchema(t)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: identityUserDSConfig(t, cfg)}, resp)
	var got identityUserDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func newIdentityUserDSMock(t *testing.T) *azdosdkmocks.MockIdentityClient {
	t.Helper()
	return azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
}

func identityUserDSFullIdentity() identity.Identity {
	id := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	master := uuid.MustParse("66666666-7777-8888-9999-000000000000")
	member := uuid.MustParse("aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee")
	return identity.Identity{
		Id:                  &id,
		Descriptor:          converter.String("Microsoft.IdentityModel.Claims.ClaimsIdentity;abc"),
		SubjectDescriptor:   converter.String("aad.abc"),
		SocialDescriptor:    converter.String("msa.abc"),
		ProviderDisplayName: converter.String("Alex Doe"),
		CustomDisplayName:   converter.String("alex"),
		IsActive:            converter.Bool(true),
		IsContainer:         converter.Bool(false),
		MasterId:            &master,
		MemberIds:           &[]uuid.UUID{member},
		MemberOf:            &[]string{"vssgp.group1"},
		Members:             &[]string{"vssgp.member1"},
		MetaTypeId:          converter.Int(255),
		ResourceVersion:     converter.Int(2),
		UniqueUserId:        converter.Int(42),
		Properties: map[string]interface{}{
			"Account": identityUserTestProp("alex@contoso.invalid"),
			"Mail":    identityUserTestProp("alex@contoso.invalid"),
		},
	}
}

func TestIdentityUserDataSource_Schema(t *testing.T) {
	s := identityUserDSSchema(t)
	assert.True(t, s.Attributes["name"].IsRequired())
	assert.True(t, s.Attributes["search_filter"].IsOptional())
	assert.True(t, s.Attributes["search_filter"].IsComputed())
	for _, n := range []string{"query_membership", "properties_filter", "include_restricted_visibility", "options"} {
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

func identityUserDSStringValidationErrors(t *testing.T, attr string, value types.String) bool {
	t.Helper()
	a, ok := identityUserDSSchema(t).Attributes[attr].(dsschema.StringAttribute)
	require.True(t, ok, attr)
	failed := false
	for _, v := range a.Validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: value}, resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return failed
}

func TestIdentityUserDataSource_SearchFilterValidator(t *testing.T) {
	for _, ok := range []string{"General", "AccountName", "DisplayName", "MailAddress", "LocalGroupName"} {
		assert.False(t, identityUserDSStringValidationErrors(t, "search_filter", types.StringValue(ok)), ok)
	}
	for _, bad := range []string{"", "general", "Email", "Bogus"} {
		assert.True(t, identityUserDSStringValidationErrors(t, "search_filter", types.StringValue(bad)), bad)
	}
}

func TestIdentityUserDataSource_NameValidator(t *testing.T) {
	assert.False(t, identityUserDSStringValidationErrors(t, "name", types.StringValue("a")))
	assert.False(t, identityUserDSStringValidationErrors(t, "name", types.StringValue(" a b ")))
	assert.True(t, identityUserDSStringValidationErrors(t, "name", types.StringValue("")))
	assert.True(t, identityUserDSStringValidationErrors(t, "name", types.StringValue("   ")))
}

func TestIdentityUserDataSource_EnumValidators(t *testing.T) {
	for _, ok := range []string{"none", "direct", "expanded", "expandedUp", "expandedDown"} {
		assert.False(t, identityUserDSStringValidationErrors(t, "query_membership", types.StringValue(ok)), ok)
	}
	assert.True(t, identityUserDSStringValidationErrors(t, "query_membership", types.StringValue("all")))
	for _, ok := range []string{"none", "filterIllegalMemberships"} {
		assert.False(t, identityUserDSStringValidationErrors(t, "options", types.StringValue(ok)), ok)
	}
	assert.True(t, identityUserDSStringValidationErrors(t, "options", types.StringValue("everything")))
	assert.True(t, identityUserDSStringValidationErrors(t, "properties_filter", types.StringValue("")))
	assert.False(t, identityUserDSStringValidationErrors(t, "properties_filter", types.StringValue("*")))
}

func TestIdentityUserDataSource_ReadPopulatesEveryAttribute(t *testing.T) {
	mock := newIdentityUserDSMock(t)
	full := identityUserDSFullIdentity()
	mock.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args identity.ReadIdentitiesArgs) (*[]identity.Identity, error) {
			assert.Equal(t, "MailAddress", *args.SearchFilter)
			assert.Equal(t, "alex@contoso.invalid", *args.FilterValue)
			assert.Equal(t, identity.QueryMembershipValues.Direct, *args.QueryMembership)
			assert.Equal(t, "Mail,Account", *args.Properties)
			assert.True(t, *args.IncludeRestrictedVisibility)
			assert.Equal(t, identity.ReadIdentitiesOptionsValues.FilterIllegalMemberships, *args.Options)
			return &[]identity.Identity{full}, nil
		},
	)

	cfg := identityUserDSNullModel()
	cfg.Name = types.StringValue("alex@contoso.invalid")
	cfg.SearchFilter = types.StringValue("MailAddress")
	cfg.QueryMembership = types.StringValue("direct")
	cfg.PropertiesFilter = types.StringValue("Mail,Account")
	cfg.IncludeRestrictedVisibility = types.BoolValue(true)
	cfg.Options = types.StringValue("filterIllegalMemberships")

	resp, got := runIdentityUserDS(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "11111111-2222-3333-4444-555555555555", got.ID.ValueString())
	assert.Equal(t, "Microsoft.IdentityModel.Claims.ClaimsIdentity;abc", got.Descriptor.ValueString())
	assert.Equal(t, "aad.abc", got.SubjectDescriptor.ValueString())
	assert.Equal(t, "msa.abc", got.SocialDescriptor.ValueString())
	assert.Equal(t, "Alex Doe", got.ProviderDisplayName.ValueString())
	assert.Equal(t, "alex", got.CustomDisplayName.ValueString())
	assert.True(t, got.IsActive.ValueBool())
	assert.False(t, got.IsContainer.IsNull())
	assert.False(t, got.IsContainer.ValueBool())
	assert.Equal(t, "66666666-7777-8888-9999-000000000000", got.MasterID.ValueString())
	assert.Equal(t, int64(255), got.MetaTypeID.ValueInt64())
	assert.Equal(t, int64(2), got.ResourceVersion.ValueInt64())
	assert.Equal(t, int64(42), got.UniqueUserID.ValueInt64())

	var ids, memberOf, members []string
	require.False(t, got.MemberIDs.ElementsAs(context.Background(), &ids, false).HasError())
	require.False(t, got.MemberOf.ElementsAs(context.Background(), &memberOf, false).HasError())
	require.False(t, got.Members.ElementsAs(context.Background(), &members, false).HasError())
	assert.Equal(t, []string{"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"}, ids)
	assert.Equal(t, []string{"vssgp.group1"}, memberOf)
	assert.Equal(t, []string{"vssgp.member1"}, members)

	var props map[string]string
	require.False(t, got.Properties.ElementsAs(context.Background(), &props, false).HasError())
	assert.Equal(t, map[string]string{"Account": "alex@contoso.invalid", "Mail": "alex@contoso.invalid"}, props)
	assert.Equal(t, "MailAddress", got.SearchFilter.ValueString())
}

func TestIdentityUserDataSource_ReadWithoutMembershipLeavesListsNull(t *testing.T) {
	mock := newIdentityUserDSMock(t)
	id := uuid.New()
	mock.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args identity.ReadIdentitiesArgs) (*[]identity.Identity, error) {
			assert.Equal(t, "General", *args.SearchFilter, "search_filter defaults to General")
			assert.Nil(t, args.QueryMembership)
			assert.Nil(t, args.Properties)
			return &[]identity.Identity{{Id: &id, ProviderDisplayName: converter.String("Alex Doe")}}, nil
		},
	)
	cfg := identityUserDSNullModel()
	cfg.Name = types.StringValue("Alex Doe")
	resp, got := runIdentityUserDS(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.MemberIDs.IsNull())
	assert.True(t, got.MemberOf.IsNull())
	assert.True(t, got.Members.IsNull())
	assert.False(t, got.IsActive.IsNull(), "the service omits a false flag")
	assert.False(t, got.IsActive.ValueBool())
	assert.False(t, got.IsContainer.IsNull())
	assert.False(t, got.IsContainer.ValueBool())
	assert.Equal(t, "", got.Descriptor.ValueString())
	assert.Empty(t, got.Properties.Elements())
	assert.Equal(t, "General", got.SearchFilter.ValueString())
}

func TestIdentityUserDataSource_ReadSurvivesNilPropertiesAndGeneral(t *testing.T) {
	mock := newIdentityUserDSMock(t)
	id := uuid.New()
	mock.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(
		&[]identity.Identity{{Id: &id, ProviderDisplayName: converter.String("Alex Doe"), Properties: nil}}, nil,
	)
	cfg := identityUserDSNullModel()
	cfg.Name = types.StringValue("Alex Doe")
	assert.NotPanics(t, func() {
		resp, _ := runIdentityUserDS(t, mock, cfg)
		assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})
}

func TestIdentityUserDataSource_ReadRejectsAnUnrelatedFirstResult(t *testing.T) {
	mock := newIdentityUserDSMock(t)
	id := uuid.New()
	mock.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(
		&[]identity.Identity{{Id: &id, ProviderDisplayName: converter.String("Somebody Else")}}, nil,
	)
	cfg := identityUserDSNullModel()
	cfg.Name = types.StringValue("Alex Doe")
	resp, _ := runIdentityUserDS(t, mock, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Not found")
}

func TestIdentityUserDataSource_ReadReportsMultipleMatches(t *testing.T) {
	mock := newIdentityUserDSMock(t)
	a, b := uuid.New(), uuid.New()
	mock.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(
		&[]identity.Identity{
			{Id: &a, ProviderDisplayName: converter.String("Sam Jones")},
			{Id: &b, ProviderDisplayName: converter.String("sam jones")},
		}, nil,
	)
	cfg := identityUserDSNullModel()
	cfg.Name = types.StringValue("Sam Jones")
	cfg.SearchFilter = types.StringValue("DisplayName")
	resp, _ := runIdentityUserDS(t, mock, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), a.String())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), b.String())
}

func TestIdentityUserDataSource_ReadErrorsOnAnIdentityWithoutID(t *testing.T) {
	mock := newIdentityUserDSMock(t)
	mock.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(
		&[]identity.Identity{{ProviderDisplayName: converter.String("Alex Doe"), Descriptor: converter.String("d")}}, nil,
	)
	cfg := identityUserDSNullModel()
	cfg.Name = types.StringValue("Alex Doe")
	assert.NotPanics(t, func() {
		resp, _ := runIdentityUserDS(t, mock, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no id")
	})
}

func TestIdentityUserDataSource_ReadReturnsAPIError(t *testing.T) {
	mock := newIdentityUserDSMock(t)
	mock.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	cfg := identityUserDSNullModel()
	cfg.Name = types.StringValue("Alex Doe")
	resp, _ := runIdentityUserDS(t, mock, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
