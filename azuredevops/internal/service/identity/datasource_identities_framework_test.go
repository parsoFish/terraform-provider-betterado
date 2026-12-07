//go:build all || identity

package identity

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func identitiesStrSet(values ...string) tftypes.Value {
	elems := make([]tftypes.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, tftypes.NewValue(tftypes.String, v))
	}
	return tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, elems)
}

// identitiesTestConfig builds a data source config with every attribute null
// except the given overrides.
func identitiesTestConfig(t *testing.T, overrides map[string]tftypes.Value) (datasource.SchemaResponse, tfsdk.Config, tftypes.Object) {
	t.Helper()
	var sch datasource.SchemaResponse
	(&identitiesDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	objType := sch.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	values := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for name, typ := range objType.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range overrides {
		values[name] = v
	}
	return sch, tfsdk.Config{Schema: sch.Schema, Raw: tftypes.NewValue(objType, values)}, objType
}

func identitiesTestRead(t *testing.T, mock *azdosdkmocks.MockIdentityClient, overrides map[string]tftypes.Value) (*datasource.ReadResponse, identitiesDataSourceModel) {
	t.Helper()
	sch, cfg, objType := identitiesTestConfig(t, overrides)
	ds := &identitiesDataSource{client: &client.AggregatedClient{IdentityClient: mock, Ctx: context.Background()}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	var got identitiesDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestIdentitiesDataSource_Schema(t *testing.T) {
	t.Parallel()
	var sch datasource.SchemaResponse
	(&identitiesDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError())
	require.False(t, sch.Schema.ValidateImplementation(context.Background()).HasError())
	for _, name := range []string{
		"descriptors", "identity_ids", "subject_descriptors", "social_descriptors",
		"property_names", "query_membership", "include_restricted_visibility",
	} {
		assert.Truef(t, sch.Schema.Attributes[name].IsOptional(), "%s is optional", name)
	}
	assert.True(t, sch.Schema.Attributes["identities"].IsComputed())
	assert.True(t, sch.Schema.Attributes["id"].IsComputed())
	assert.Len(t, (&identitiesDataSource{}).ConfigValidators(context.Background()), 1)
}

func TestIdentitiesDataSource_QueryMembershipValidator(t *testing.T) {
	t.Parallel()
	var sch datasource.SchemaResponse
	(&identitiesDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	attrValidators := sch.Schema.Attributes["query_membership"].(interface {
		StringValidators() []validator.String
	}).StringValidators()
	require.NotEmpty(t, attrValidators)

	check := func(value string) bool {
		resp := &validator.StringResponse{}
		for _, v := range attrValidators {
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
		}
		return resp.Diagnostics.HasError()
	}
	for _, ok := range []string{"none", "direct", "expanded", "expandedUp", "expandedDown"} {
		assert.Falsef(t, check(ok), "%s is accepted", ok)
	}
	for _, bad := range []string{"", "all", "Direct "} {
		assert.Truef(t, check(bad), "%q is rejected", bad)
	}
}

func TestIdentitiesUUIDValidator(t *testing.T) {
	t.Parallel()
	check := func(value types.String) bool {
		resp := &validator.StringResponse{}
		identitiesUUIDValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: value}, resp)
		return resp.Diagnostics.HasError()
	}
	assert.False(t, check(types.StringValue(uuid.NewString())))
	assert.False(t, check(types.StringNull()))
	assert.False(t, check(types.StringUnknown()))
	assert.True(t, check(types.StringValue("not-a-uuid")))
	assert.True(t, check(types.StringValue("")))
}

func TestIdentitiesDataSource_AtLeastOneKeyIsRequired(t *testing.T) {
	t.Parallel()
	ds := &identitiesDataSource{}
	validators := ds.ConfigValidators(context.Background())
	require.Len(t, validators, 1)

	run := func(overrides map[string]tftypes.Value) bool {
		_, cfg, _ := identitiesTestConfig(t, overrides)
		resp := &datasource.ValidateConfigResponse{}
		validators[0].ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: cfg}, resp)
		return resp.Diagnostics.HasError()
	}
	assert.True(t, run(nil), "no key at all is rejected")
	assert.True(t, run(map[string]tftypes.Value{"property_names": identitiesStrSet("*")}), "property_names alone is not a key")
	for _, key := range []string{"descriptors", "identity_ids", "subject_descriptors", "social_descriptors"} {
		assert.Falsef(t, run(map[string]tftypes.Value{key: identitiesStrSet("x")}), "%s alone is accepted", key)
	}
}

func TestExpandIdentitiesBatchInfo_MapsEveryInput(t *testing.T) {
	t.Parallel()
	idB, idA := uuid.MustParse("bbbbbbbb-0000-0000-0000-000000000000"), uuid.MustParse("aaaaaaaa-0000-0000-0000-000000000000")
	ctx := context.Background()
	set := func(v ...string) types.Set {
		s, d := identitiesStringSet(v)
		require.False(t, d.HasError())
		return s
	}
	got, err := expandIdentitiesBatchInfo(ctx, &identitiesDataSourceModel{
		Descriptors:                 set("d2", "d1"),
		IdentityIDs:                 set(idB.String(), idA.String()),
		SubjectDescriptors:          set("s1"),
		SocialDescriptors:           set("so1"),
		PropertyNames:               set("Account", "Mail"),
		QueryMembership:             types.StringValue("direct"),
		IncludeRestrictedVisibility: types.BoolValue(true),
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"d1", "d2"}, *got.Descriptors)
	assert.Equal(t, []uuid.UUID{idA, idB}, *got.IdentityIds)
	assert.Equal(t, []string{"s1"}, *got.SubjectDescriptors)
	assert.Equal(t, []string{"so1"}, *got.SocialDescriptors)
	assert.Equal(t, []string{"Account", "Mail"}, *got.PropertyNames)
	assert.Equal(t, identity.QueryMembershipValues.Direct, *got.QueryMembership)
	assert.True(t, *got.IncludeRestrictedVisibility)
}

func TestExpandIdentitiesBatchInfo_UnsetInputsAreOmitted(t *testing.T) {
	t.Parallel()
	got, err := expandIdentitiesBatchInfo(context.Background(), &identitiesDataSourceModel{
		Descriptors:                 types.SetNull(types.StringType),
		IdentityIDs:                 types.SetNull(types.StringType),
		SubjectDescriptors:          types.SetNull(types.StringType),
		SocialDescriptors:           types.SetNull(types.StringType),
		PropertyNames:               types.SetNull(types.StringType),
		QueryMembership:             types.StringNull(),
		IncludeRestrictedVisibility: types.BoolNull(),
	})
	require.NoError(t, err)
	assert.Equal(t, &identity.IdentityBatchInfo{}, got)
}

func TestExpandIdentitiesBatchInfo_BadUUIDIsAnError(t *testing.T) {
	t.Parallel()
	bad, d := identitiesStringSet([]string{"nope"})
	require.False(t, d.HasError())
	_, err := expandIdentitiesBatchInfo(context.Background(), &identitiesDataSourceModel{
		Descriptors:        types.SetNull(types.StringType),
		IdentityIDs:        bad,
		SubjectDescriptors: types.SetNull(types.StringType),
		SocialDescriptors:  types.SetNull(types.StringType),
		PropertyNames:      types.SetNull(types.StringType),
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "identity_ids")
}

func identitiesFixture(id uuid.UUID, descriptor string) identity.Identity {
	name, yes, no, n := "Fabrikam "+descriptor, true, false, 7
	memberID := uuid.MustParse("cccccccc-0000-0000-0000-000000000000")
	memberOf, members := []string{"vssgp.up"}, []string{"aad.member"}
	return identity.Identity{
		Id:                  &id,
		Descriptor:          &descriptor,
		SubjectDescriptor:   &descriptor,
		ProviderDisplayName: &name,
		IsActive:            &yes,
		IsContainer:         &no,
		MetaTypeId:          &n,
		MemberIds:           &[]uuid.UUID{memberID},
		MemberOf:            &memberOf,
		Members:             &members,
		Properties: map[string]interface{}{
			"Account": map[string]interface{}{"$type": "System.String", "$value": "amy@example.test"},
			"Count":   map[string]interface{}{"$type": "System.Int32", "$value": float64(3)},
			"Plain":   "bare",
		},
	}
}

func TestFlattenIdentitiesItems_MapsFieldsSortsAndDropsEmpty(t *testing.T) {
	t.Parallel()
	idLow := uuid.MustParse("11111111-0000-0000-0000-000000000000")
	idHigh := uuid.MustParse("99999999-0000-0000-0000-000000000000")
	got, diags := flattenIdentitiesItems(context.Background(), &[]identity.Identity{
		identitiesFixture(idHigh, "high"),
		{}, // a key that matched nothing
		identitiesFixture(idLow, "low"),
	})
	require.False(t, diags.HasError())
	require.Len(t, got, 2, "the empty element is dropped")
	assert.Equal(t, idLow.String(), got[0].ID.ValueString(), "ordered by id")
	assert.Equal(t, idHigh.String(), got[1].ID.ValueString())

	first := got[0]
	assert.Equal(t, "low", first.Descriptor.ValueString())
	assert.Equal(t, "low", first.SubjectDescriptor.ValueString())
	assert.Equal(t, "Fabrikam low", first.ProviderDisplayName.ValueString())
	assert.True(t, first.IsActive.ValueBool())
	assert.False(t, first.IsContainer.ValueBool())
	assert.Equal(t, int64(7), first.MetaTypeID.ValueInt64())
	assert.True(t, first.SocialDescriptor.IsNull(), "an absent field is null")
	assert.True(t, first.CustomDisplayName.IsNull())
	assert.True(t, first.MasterID.IsNull())
	assert.True(t, first.UniqueUserID.IsNull())

	var memberIDs, memberOf, members []string
	require.False(t, first.MemberIDs.ElementsAs(context.Background(), &memberIDs, false).HasError())
	require.False(t, first.MemberOf.ElementsAs(context.Background(), &memberOf, false).HasError())
	require.False(t, first.Members.ElementsAs(context.Background(), &members, false).HasError())
	assert.Equal(t, []string{"cccccccc-0000-0000-0000-000000000000"}, memberIDs)
	assert.Equal(t, []string{"vssgp.up"}, memberOf)
	assert.Equal(t, []string{"aad.member"}, members)

	props := map[string]string{}
	require.False(t, first.Properties.ElementsAs(context.Background(), &props, false).HasError())
	assert.Equal(t, map[string]string{"Account": "amy@example.test", "Count": "3", "Plain": "bare"}, props)
}

func TestFlattenIdentitiesItems_NilAndEmpty(t *testing.T) {
	t.Parallel()
	got, diags := flattenIdentitiesItems(context.Background(), nil)
	require.False(t, diags.HasError())
	assert.Empty(t, got)

	got, diags = flattenIdentitiesItems(context.Background(), &[]identity.Identity{{}})
	require.False(t, diags.HasError())
	assert.Empty(t, got)

	// No properties at all: an empty (not null) map keeps state shape stable.
	id := uuid.New()
	got, diags = flattenIdentitiesItems(context.Background(), &[]identity.Identity{{Id: &id}})
	require.False(t, diags.HasError())
	require.Len(t, got, 1)
	assert.False(t, got[0].Properties.IsNull())
	assert.Empty(t, got[0].Properties.Elements())
}

func TestIdentitiesDataSourceRead_SendsBatchAndSetsState(t *testing.T) {
	t.Parallel()
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	id := uuid.New()
	mock.EXPECT().ReadIdentityBatch(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a identity.ReadIdentityBatchArgs) (*[]identity.Identity, error) {
			require.NotNil(t, a.BatchInfo)
			assert.Equal(t, []uuid.UUID{id}, *a.BatchInfo.IdentityIds)
			assert.Equal(t, []string{"Account"}, *a.BatchInfo.PropertyNames)
			assert.Equal(t, identity.QueryMembershipValues.Expanded, *a.BatchInfo.QueryMembership)
			assert.False(t, *a.BatchInfo.IncludeRestrictedVisibility)
			assert.Nil(t, a.BatchInfo.Descriptors)
			return &[]identity.Identity{identitiesFixture(id, "aad.amy")}, nil
		},
	)

	resp, got := identitiesTestRead(t, mock, map[string]tftypes.Value{
		"identity_ids":                  identitiesStrSet(id.String()),
		"property_names":                identitiesStrSet("Account"),
		"query_membership":              tftypes.NewValue(tftypes.String, "expanded"),
		"include_restricted_visibility": tftypes.NewValue(tftypes.Bool, false),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Contains(t, got.ID.ValueString(), "identities-")
	var items []identitiesItemModel
	require.False(t, got.Identities.ElementsAs(context.Background(), &items, false).HasError())
	require.Len(t, items, 1)
	assert.Equal(t, id.String(), items[0].ID.ValueString())
	assert.Equal(t, "aad.amy", items[0].Descriptor.ValueString())
}

func TestIdentitiesDataSourceRead_IDIsStableForTheSameRequest(t *testing.T) {
	t.Parallel()
	a := &identity.IdentityBatchInfo{Descriptors: &[]string{"d1", "d2"}}
	b := &identity.IdentityBatchInfo{Descriptors: &[]string{"d1", "d2"}}
	c := &identity.IdentityBatchInfo{Descriptors: &[]string{"d1"}}
	assert.Equal(t, identitiesRequestID(a), identitiesRequestID(b))
	assert.NotEqual(t, identitiesRequestID(a), identitiesRequestID(c))
}

func TestIdentitiesDataSourceRead_NothingFoundIsAnEmptyList(t *testing.T) {
	t.Parallel()
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	mock.EXPECT().ReadIdentityBatch(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{{}}, nil)
	resp, got := identitiesTestRead(t, mock, map[string]tftypes.Value{"descriptors": identitiesStrSet("unknown")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, got.Identities.IsNull())
	assert.Empty(t, got.Identities.Elements())
}

func TestIdentitiesDataSourceRead_APIErrorIsADiagnostic(t *testing.T) {
	t.Parallel()
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	mock.EXPECT().ReadIdentityBatch(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := identitiesTestRead(t, mock, map[string]tftypes.Value{"descriptors": identitiesStrSet("d")})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestIdentitiesDataSourceRead_UnconfiguredClientIsADiagnostic(t *testing.T) {
	t.Parallel()
	sch, cfg, objType := identitiesTestConfig(t, map[string]tftypes.Value{"descriptors": identitiesStrSet("d")})
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(objType, nil)}}
	(&identitiesDataSource{}).Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}
