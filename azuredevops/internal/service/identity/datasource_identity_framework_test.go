//go:build all || identity

package identity

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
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

const (
	identityDSTestID         = "38554ab3-9894-475a-b85f-f4b5e3c6167b"
	identityDSTestMasterID   = "38554ab3-9894-475a-b85f-f4b5e3c6167c"
	identityDSTestDescriptor = "Microsoft.TeamFoundation.Identity;S-1-9-1551374245-1-2-3"
	identityDSTestSubject    = "vssgp.Uy0xLTktMTU1MTM3NDI0NS0x"
	identityDSTestSocial     = "msa.MDAwMzAwMDA3QTVDNUFCRg"
)

func identityDSSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewIdentityDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func identityDSNullModel() identityDataSourceModel {
	return identityDataSourceModel{
		ID: types.StringNull(), Descriptor: types.StringNull(), SubjectDescriptor: types.StringNull(),
		SocialDescriptor: types.StringNull(), IsMasterID: types.BoolNull(),
		QueryMembership: types.StringNull(), PropertiesFilter: types.StringNull(),
		ProviderDisplayName: types.StringNull(), CustomDisplayName: types.StringNull(),
		IsActive: types.BoolNull(), IsContainer: types.BoolNull(), MasterID: types.StringNull(),
		MemberIDs: types.ListNull(types.StringType), MemberOf: types.ListNull(types.StringType),
		Members: types.ListNull(types.StringType), MetaTypeID: types.Int64Null(),
		Properties: types.MapNull(types.StringType), ResourceVersion: types.Int64Null(),
		UniqueUserID: types.Int64Null(),
	}
}

func identityDSConfig(t *testing.T, m identityDataSourceModel) tfsdk.Config {
	t.Helper()
	s := identityDSSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

func identityDSRun(t *testing.T, mock *azdosdkmocks.MockIdentityClient, cfg identityDataSourceModel) (*datasource.ReadResponse, identityDataSourceModel) {
	t.Helper()
	d := &identityDataSource{client: &client.AggregatedClient{IdentityClient: mock, Ctx: context.Background()}}
	s := identityDSSchema(t)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: identityDSConfig(t, cfg)}, resp)
	var got identityDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func identityDSFullRecord() *identity.Identity {
	id := uuid.MustParse(identityDSTestID)
	master := uuid.MustParse(identityDSTestMasterID)
	member := uuid.MustParse("49e26c2f-ec33-6e72-b494-dedb0aee09e1")
	return &identity.Identity{
		Id:                  &id,
		Descriptor:          converter.String(identityDSTestDescriptor),
		SubjectDescriptor:   converter.String(identityDSTestSubject),
		SocialDescriptor:    converter.String(identityDSTestSocial),
		ProviderDisplayName: converter.String("[Fabrikam]\\Contoso Web Team"),
		CustomDisplayName:   converter.String("Contoso Web"),
		IsActive:            converter.Bool(true),
		IsContainer:         converter.Bool(true),
		MasterId:            &master,
		MemberIds:           &[]uuid.UUID{member},
		MemberOf:            &[]string{"Microsoft.TeamFoundation.Identity;S-1-9-parent"},
		Members:             &[]string{"Microsoft.IdentityModel.Claims.ClaimsIdentity;fabrikam@example.invalid"},
		MetaTypeId:          converter.Int(255),
		ResourceVersion:     converter.Int(2),
		UniqueUserId:        converter.Int(0),
		Properties: map[string]interface{}{
			"Description": map[string]interface{}{"$type": "System.String", "$value": "The default team."},
		},
	}
}

func TestIdentityDataSource_Schema(t *testing.T) {
	s := identityDSSchema(t)
	for _, n := range []string{"id", "descriptor", "subject_descriptor", "social_descriptor"} {
		assert.True(t, s.Attributes[n].IsOptional(), n)
		assert.True(t, s.Attributes[n].IsComputed(), n)
	}
	for _, n := range []string{"is_master_id", "query_membership", "properties_filter"} {
		assert.True(t, s.Attributes[n].IsOptional(), n)
		assert.False(t, s.Attributes[n].IsComputed(), n)
	}
	for _, n := range []string{
		"provider_display_name", "custom_display_name", "is_active", "is_container", "master_id",
		"member_ids", "member_of", "members", "meta_type_id", "properties", "resource_version", "unique_user_id",
	} {
		a, ok := s.Attributes[n]
		require.True(t, ok, n)
		assert.True(t, a.IsComputed(), n)
		assert.False(t, a.IsOptional(), n)
	}
}

func TestIdentityDataSource_ConfigValidators(t *testing.T) {
	d := NewIdentityDataSource().(*identityDataSource)
	invalid := func(m identityDataSourceModel) bool {
		failed := false
		for _, v := range d.ConfigValidators(context.Background()) {
			resp := &datasource.ValidateConfigResponse{}
			v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: identityDSConfig(t, m)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}

	byID := identityDSNullModel()
	byID.ID = types.StringValue(identityDSTestID)
	assert.False(t, invalid(byID))

	byIDMaster := byID
	byIDMaster.IsMasterID = types.BoolValue(true)
	assert.False(t, invalid(byIDMaster))

	bySubject := identityDSNullModel()
	bySubject.SubjectDescriptor = types.StringValue(identityDSTestSubject)
	assert.False(t, invalid(bySubject))

	assert.True(t, invalid(identityDSNullModel()), "one key is required")

	two := byID
	two.Descriptor = types.StringValue(identityDSTestDescriptor)
	assert.True(t, invalid(two), "two keys conflict")
}

func TestIdentityDataSource_IsMasterIDRequiresID(t *testing.T) {
	s := identityDSSchema(t)
	attr, ok := s.Attributes["is_master_id"].(dsschema.BoolAttribute)
	require.True(t, ok)
	invalid := func(m identityDataSourceModel) bool {
		failed := false
		for _, val := range attr.Validators {
			resp := &validator.BoolResponse{}
			val.ValidateBool(context.Background(), validator.BoolRequest{
				Path:           path.Root("is_master_id"),
				PathExpression: path.MatchRoot("is_master_id"),
				Config:         identityDSConfig(t, m),
				ConfigValue:    m.IsMasterID,
			}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}

	withID := identityDSNullModel()
	withID.ID = types.StringValue(identityDSTestID)
	withID.IsMasterID = types.BoolValue(true)
	assert.False(t, invalid(withID))

	withoutID := identityDSNullModel()
	withoutID.Descriptor = types.StringValue(identityDSTestDescriptor)
	withoutID.IsMasterID = types.BoolValue(true)
	assert.True(t, invalid(withoutID), "is_master_id only qualifies an id")
}

func TestIdentityDataSource_QueryMembershipValidator(t *testing.T) {
	s := identityDSSchema(t)
	attr, ok := s.Attributes["query_membership"].(dsschema.StringAttribute)
	require.True(t, ok)
	check := func(v string) bool {
		failed := false
		for _, val := range attr.Validators {
			resp := &validator.StringResponse{}
			val.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("query_membership"), ConfigValue: types.StringValue(v)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}
	for _, good := range []string{"None", "Direct", "Expanded", "ExpandedUp", "ExpandedDown"} {
		assert.False(t, check(good), good)
	}
	for _, bad := range []string{"", "direct", "All", "Down"} {
		assert.True(t, check(bad), bad)
	}
}

func TestIdentityDataSource_ReadByID(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args identity.ReadIdentityArgs) (*identity.Identity, error) {
			assert.Equal(t, identityDSTestID, *args.IdentityId)
			require.NotNil(t, args.QueryMembership)
			assert.Equal(t, identity.QueryMembership("Direct"), *args.QueryMembership)
			require.NotNil(t, args.Properties)
			assert.Equal(t, "*", *args.Properties)
			return identityDSFullRecord(), nil
		},
	).MinTimes(1)

	cfg := identityDSNullModel()
	cfg.ID = types.StringValue(identityDSTestID)
	cfg.QueryMembership = types.StringValue("Direct")
	cfg.PropertiesFilter = types.StringValue("*")
	resp, got := identityDSRun(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, identityDSTestID, got.ID.ValueString())
	assert.Equal(t, identityDSTestDescriptor, got.Descriptor.ValueString())
	assert.Equal(t, identityDSTestSubject, got.SubjectDescriptor.ValueString())
	assert.Equal(t, identityDSTestSocial, got.SocialDescriptor.ValueString())
	assert.Equal(t, "[Fabrikam]\\Contoso Web Team", got.ProviderDisplayName.ValueString())
	assert.Equal(t, "Contoso Web", got.CustomDisplayName.ValueString())
	assert.True(t, got.IsActive.ValueBool())
	assert.True(t, got.IsContainer.ValueBool())
	assert.Equal(t, identityDSTestMasterID, got.MasterID.ValueString())
	assert.Equal(t, int64(255), got.MetaTypeID.ValueInt64())
	assert.Equal(t, int64(2), got.ResourceVersion.ValueInt64())
	assert.Equal(t, int64(0), got.UniqueUserID.ValueInt64())

	var memberIDs, memberOf, members []string
	require.False(t, got.MemberIDs.ElementsAs(context.Background(), &memberIDs, false).HasError())
	require.False(t, got.MemberOf.ElementsAs(context.Background(), &memberOf, false).HasError())
	require.False(t, got.Members.ElementsAs(context.Background(), &members, false).HasError())
	assert.Equal(t, []string{"49e26c2f-ec33-6e72-b494-dedb0aee09e1"}, memberIDs)
	assert.Equal(t, []string{"Microsoft.TeamFoundation.Identity;S-1-9-parent"}, memberOf)
	assert.Equal(t, []string{"Microsoft.IdentityModel.Claims.ClaimsIdentity;fabrikam@example.invalid"}, members)

	props := map[string]string{}
	require.False(t, got.Properties.ElementsAs(context.Background(), &props, false).HasError())
	assert.Equal(t, map[string]string{"Description": "The default team."}, props)
}

func TestIdentityDataSource_ReadByIDNotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	// The service answers an unknown id with 200 and a null body, which decodes to an empty identity.
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(&identity.Identity{}, nil)

	cfg := identityDSNullModel()
	cfg.ID = types.StringValue(identityDSTestID)
	resp, _ := identityDSRun(t, mock, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), identityDSTestID)
}

func TestIdentityDataSource_ReadByIDError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	cfg := identityDSNullModel()
	cfg.ID = types.StringValue(identityDSTestID)
	resp, _ := identityDSRun(t, mock, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestIdentityDataSource_ReadByKeys(t *testing.T) {
	cases := map[string]struct {
		set  func(*identityDataSourceModel)
		want func(identity.ReadIdentitiesArgs) *string
		val  string
	}{
		"descriptor": {
			set:  func(m *identityDataSourceModel) { m.Descriptor = types.StringValue(identityDSTestDescriptor) },
			want: func(a identity.ReadIdentitiesArgs) *string { return a.Descriptors },
			val:  identityDSTestDescriptor,
		},
		"subject_descriptor": {
			set:  func(m *identityDataSourceModel) { m.SubjectDescriptor = types.StringValue(identityDSTestSubject) },
			want: func(a identity.ReadIdentitiesArgs) *string { return a.SubjectDescriptors },
			val:  identityDSTestSubject,
		},
		"social_descriptor": {
			set:  func(m *identityDataSourceModel) { m.SocialDescriptor = types.StringValue(identityDSTestSocial) },
			want: func(a identity.ReadIdentitiesArgs) *string { return a.SocialDescriptors },
			val:  identityDSTestSocial,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mock := azdosdkmocks.NewMockIdentityClient(ctrl)
			mock.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args identity.ReadIdentitiesArgs) (*[]identity.Identity, error) {
					got := tc.want(args)
					require.NotNil(t, got)
					assert.Equal(t, tc.val, *got)
					// An unknown key yields a null element next to the match; it is ignored.
					return &[]identity.Identity{{}, *identityDSFullRecord()}, nil
				},
			).MinTimes(1)
			cfg := identityDSNullModel()
			tc.set(&cfg)
			resp, got := identityDSRun(t, mock, cfg)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, identityDSTestID, got.ID.ValueString())
		})
	}
}

func TestIdentityDataSource_ReadByKeyNotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{{}}, nil)

	cfg := identityDSNullModel()
	cfg.SubjectDescriptor = types.StringValue(identityDSTestSubject)
	resp, _ := identityDSRun(t, mock, cfg)
	require.True(t, resp.Diagnostics.HasError())
}

func TestIdentityDataSource_ReadByKeyAmbiguous(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{*identityDSFullRecord(), *identityDSFullRecord()}, nil)

	cfg := identityDSNullModel()
	cfg.Descriptor = types.StringValue(identityDSTestDescriptor)
	resp, _ := identityDSRun(t, mock, cfg)
	require.True(t, resp.Diagnostics.HasError())
}

func TestIdentityDataSource_ReadByMasterID(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().GetDescriptorById(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args identity.GetDescriptorByIdArgs) (*string, error) {
			assert.Equal(t, identityDSTestMasterID, args.Id.String())
			require.NotNil(t, args.IsMasterId)
			assert.True(t, *args.IsMasterId)
			return converter.String(identityDSTestDescriptor), nil
		},
	).MinTimes(1)
	mock.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args identity.ReadIdentitiesArgs) (*[]identity.Identity, error) {
			assert.Equal(t, identityDSTestDescriptor, *args.Descriptors)
			return &[]identity.Identity{*identityDSFullRecord()}, nil
		},
	).MinTimes(1)

	cfg := identityDSNullModel()
	cfg.ID = types.StringValue(identityDSTestMasterID)
	cfg.IsMasterID = types.BoolValue(true)
	resp, got := identityDSRun(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, identityDSTestID, got.ID.ValueString())
	assert.Equal(t, identityDSTestDescriptor, got.Descriptor.ValueString())
}

func TestIdentityDataSource_ReadByIDExplicitNotMaster(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().GetDescriptorById(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args identity.GetDescriptorByIdArgs) (*string, error) {
			require.NotNil(t, args.IsMasterId)
			assert.False(t, *args.IsMasterId)
			return converter.String(identityDSTestDescriptor), nil
		},
	).MinTimes(1)
	mock.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{*identityDSFullRecord()}, nil).MinTimes(1)

	cfg := identityDSNullModel()
	cfg.ID = types.StringValue(identityDSTestID)
	cfg.IsMasterID = types.BoolValue(false)
	resp, _ := identityDSRun(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestIdentityDataSource_AbsentFieldsAreNullOrFalse(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	id := uuid.MustParse(identityDSTestID)
	mock.EXPECT().ReadIdentity(gomock.Any(), gomock.Any()).Return(&identity.Identity{Id: &id}, nil).MinTimes(1)

	cfg := identityDSNullModel()
	cfg.ID = types.StringValue(identityDSTestID)
	resp, got := identityDSRun(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.Descriptor.IsNull())
	assert.False(t, got.IsActive.IsNull(), "a flag the service leaves out is false")
	assert.False(t, got.IsActive.ValueBool())
	assert.False(t, got.IsContainer.ValueBool())
	assert.True(t, got.MemberIDs.IsNull())
	assert.True(t, got.MetaTypeID.IsNull())
	assert.False(t, got.Properties.IsNull(), "an empty bag is an empty map")
	assert.Equal(t, 0, len(got.Properties.Elements()))
}

func TestIdentityDataSource_ClientNotConfigured(t *testing.T) {
	d := &identityDataSource{}
	s := identityDSSchema(t)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	cfg := identityDSNullModel()
	cfg.ID = types.StringValue(identityDSTestID)
	d.Read(context.Background(), datasource.ReadRequest{Config: identityDSConfig(t, cfg)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}
