//go:build all || identity

package identity

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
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

// identityGroupsConfig holds the optional configuration of one Read.
type identityGroupsConfig struct {
	projectID       string
	queryMembership string
	includeDeleted  *bool
	recurse         *bool
	properties      []string
}

// identityGroupsRead runs Read on a mocked identity client.
func identityGroupsRead(t *testing.T, cfg identityGroupsConfig, setup func(m *azdosdkmocks.MockIdentityClient)) (*datasource.ReadResponse, identityGroupsDataSourceModel) {
	t.Helper()
	m := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	setup(m)
	d := &identityGroupsDataSource{client: &client.AggregatedClient{IdentityClient: m, Ctx: context.Background()}}

	schemaResp := &datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	objType := schemaResp.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	values := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}
	if cfg.projectID != "" {
		values["project_id"] = tftypes.NewValue(tftypes.String, cfg.projectID)
	}
	if cfg.queryMembership != "" {
		values["query_membership"] = tftypes.NewValue(tftypes.String, cfg.queryMembership)
	}
	if cfg.includeDeleted != nil {
		values["include_deleted"] = tftypes.NewValue(tftypes.Bool, *cfg.includeDeleted)
	}
	if cfg.recurse != nil {
		values["recurse"] = tftypes.NewValue(tftypes.Bool, *cfg.recurse)
	}
	if cfg.properties != nil {
		elems := make([]tftypes.Value, 0, len(cfg.properties))
		for _, p := range cfg.properties {
			elems = append(elems, tftypes.NewValue(tftypes.String, p))
		}
		values["properties"] = tftypes.NewValue(objType.AttributeTypes["properties"], elems)
	}
	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, values)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	d.Read(context.Background(), req, resp)

	var model identityGroupsDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &model).HasError())
	}
	return resp, model
}

func identityGroupsItems(t *testing.T, model identityGroupsDataSourceModel) []identityGroupItemModel {
	t.Helper()
	var items []identityGroupItemModel
	require.False(t, model.Groups.ElementsAs(context.Background(), &items, false).HasError())
	return items
}

func identityGroupsIdentity(id uuid.UUID, name string) identity.Identity {
	descriptor := "Microsoft.TeamFoundation.Identity;" + id.String()
	subject := "vssgp." + id.String()
	return identity.Identity{
		Id:                  &id,
		ProviderDisplayName: &name,
		Descriptor:          &descriptor,
		SubjectDescriptor:   &subject,
	}
}

func identityGroupsListed(ids ...uuid.UUID) *[]identity.Identity {
	listed := make([]identity.Identity, 0, len(ids))
	for _, id := range ids {
		listed = append(listed, identity.Identity{Id: &id})
	}
	return &listed
}

func TestIdentityGroupsDataSource_FlattensEveryIdentityField(t *testing.T) {
	t.Parallel()
	scope, id, master, member := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	grp := identityGroupsIdentity(id, "[Fabrikam]\\Contributors")
	active, container := true, true
	custom, social := "Contributors", "sd-social"
	meta, version, unique := 255, 3, 42
	memberIDs := []uuid.UUID{member}
	memberOf := []string{"Microsoft.TeamFoundation.Identity;parent"}
	members := []string{"Microsoft.TeamFoundation.Identity;child"}
	grp.IsActive, grp.IsContainer = &active, &container
	grp.CustomDisplayName, grp.SocialDescriptor = &custom, &social
	grp.MasterId = &master
	grp.MetaTypeId, grp.ResourceVersion, grp.UniqueUserId = &meta, &version, &unique
	grp.MemberIds, grp.MemberOf, grp.Members = &memberIDs, &memberOf, &members
	grp.Properties = map[string]interface{}{
		"Account":    map[string]interface{}{"$type": "System.String", "$value": "Contributors"},
		"ScopeId":    map[string]interface{}{"$type": "System.Guid", "$value": scope.String()},
		"Count":      map[string]interface{}{"$type": "System.Int32", "$value": float64(7)},
		"Bare":       "unwrapped",
		"NoValueKey": map[string]interface{}{"$type": "System.String"},
	}

	resp, model := identityGroupsRead(t, identityGroupsConfig{projectID: scope.String()}, func(m *azdosdkmocks.MockIdentityClient) {
		m.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(identityGroupsListed(id), nil)
		m.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{grp}, nil)
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	items := identityGroupsItems(t, model)
	require.Len(t, items, 1)
	got := items[0]
	assert.Equal(t, id.String(), got.ID.ValueString())
	assert.Equal(t, "[Fabrikam]\\Contributors", got.Name.ValueString())
	assert.Equal(t, *grp.Descriptor, got.Descriptor.ValueString())
	assert.Equal(t, *grp.SubjectDescriptor, got.SubjectDescriptor.ValueString())
	assert.True(t, got.IsActive.ValueBool())
	assert.True(t, got.IsContainer.ValueBool())
	assert.Equal(t, "Contributors", got.CustomDisplayName.ValueString())
	assert.Equal(t, master.String(), got.MasterID.ValueString())
	assert.Equal(t, int64(255), got.MetaTypeID.ValueInt64())
	assert.Equal(t, int64(3), got.ResourceVersion.ValueInt64())
	assert.Equal(t, int64(42), got.UniqueUserID.ValueInt64())
	assert.Equal(t, "sd-social", got.SocialDescriptor.ValueString())

	var ids, ofs, ms []string
	require.False(t, got.MemberIDs.ElementsAs(context.Background(), &ids, false).HasError())
	require.False(t, got.MemberOf.ElementsAs(context.Background(), &ofs, false).HasError())
	require.False(t, got.Members.ElementsAs(context.Background(), &ms, false).HasError())
	assert.Equal(t, []string{member.String()}, ids)
	assert.Equal(t, memberOf, ofs)
	assert.Equal(t, members, ms)

	var props map[string]string
	require.False(t, got.Properties.ElementsAs(context.Background(), &props, false).HasError())
	assert.Equal(t, map[string]string{
		"Account":    "Contributors",
		"ScopeId":    scope.String(),
		"Count":      "7",
		"Bare":       "unwrapped",
		"NoValueKey": "",
	}, props)
}

func TestIdentityGroupsDataSource_FieldsTheLookupLeavesOutComeFromTheListing(t *testing.T) {
	t.Parallel()
	scope, id, master := uuid.New(), uuid.New(), uuid.New()
	listedActive, listedContainer := true, true
	listedMeta, listedVersion, listedUnique := 255, 2, 9
	listedCustom, listedSocial := "listed custom", "listed social"
	readActive := false

	resp, model := identityGroupsRead(t, identityGroupsConfig{projectID: scope.String()}, func(m *azdosdkmocks.MockIdentityClient) {
		listed := []identity.Identity{{
			Id: &id, MasterId: &master, IsActive: &listedActive, IsContainer: &listedContainer,
			MetaTypeId: &listedMeta, ResourceVersion: &listedVersion, UniqueUserId: &listedUnique,
			CustomDisplayName: &listedCustom, SocialDescriptor: &listedSocial,
			Properties: map[string]interface{}{"Account": map[string]interface{}{"$value": "from listing"}},
		}}
		m.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(&listed, nil)
		m.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{{Id: &id, IsActive: &readActive}}, nil)
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := identityGroupsItems(t, model)[0]
	assert.Equal(t, master.String(), got.MasterID.ValueString())
	assert.False(t, got.IsActive.ValueBool(), "a field the lookup returned is never replaced")
	assert.True(t, got.IsContainer.ValueBool())
	assert.Equal(t, int64(255), got.MetaTypeID.ValueInt64())
	assert.Equal(t, int64(2), got.ResourceVersion.ValueInt64())
	assert.Equal(t, int64(9), got.UniqueUserID.ValueInt64())
	assert.Equal(t, "listed custom", got.CustomDisplayName.ValueString())
	assert.Equal(t, "listed social", got.SocialDescriptor.ValueString())
	var props map[string]string
	require.False(t, got.Properties.ElementsAs(context.Background(), &props, false).HasError())
	assert.Equal(t, map[string]string{"Account": "from listing"}, props)
	assert.True(t, got.Members.IsNull(), "membership is never completed from the listing")
}

func TestIdentityGroupsDataSource_AbsentOptionalFieldsAreNull(t *testing.T) {
	t.Parallel()
	scope, id := uuid.New(), uuid.New()
	resp, model := identityGroupsRead(t, identityGroupsConfig{projectID: scope.String()}, func(m *azdosdkmocks.MockIdentityClient) {
		m.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(identityGroupsListed(id), nil)
		m.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{{Id: &id}}, nil)
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := identityGroupsItems(t, model)[0]
	assert.Equal(t, id.String(), got.ID.ValueString())
	// the four attributes that predate the rest keep the empty-string contract
	assert.Equal(t, "", got.Name.ValueString())
	assert.False(t, got.Name.IsNull())
	assert.True(t, got.IsActive.IsNull())
	assert.True(t, got.IsContainer.IsNull())
	assert.True(t, got.CustomDisplayName.IsNull())
	assert.True(t, got.MasterID.IsNull())
	assert.True(t, got.MemberIDs.IsNull())
	assert.True(t, got.MemberOf.IsNull())
	assert.True(t, got.Members.IsNull())
	assert.True(t, got.MetaTypeID.IsNull())
	assert.True(t, got.Properties.IsNull())
	assert.True(t, got.ResourceVersion.IsNull())
	assert.True(t, got.SocialDescriptor.IsNull())
	assert.True(t, got.UniqueUserID.IsNull())
}

func TestIdentityGroupsDataSource_SendsTheConfiguredFilters(t *testing.T) {
	t.Parallel()
	scope, id := uuid.New(), uuid.New()
	yes, no := true, false
	cfg := identityGroupsConfig{
		projectID:       scope.String(),
		queryMembership: "Direct",
		includeDeleted:  &yes,
		recurse:         &no,
		properties:      []string{"Description", "Account"},
	}
	resp, model := identityGroupsRead(t, cfg, func(m *azdosdkmocks.MockIdentityClient) {
		m.EXPECT().ListGroups(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args identity.ListGroupsArgs) (*[]identity.Identity, error) {
			require.NotNil(t, args.ScopeIds)
			assert.Equal(t, scope.String(), *args.ScopeIds)
			require.NotNil(t, args.Deleted)
			assert.True(t, *args.Deleted)
			require.NotNil(t, args.Recurse)
			assert.False(t, *args.Recurse)
			require.NotNil(t, args.Properties)
			assert.Equal(t, "Description,Account", *args.Properties)
			return identityGroupsListed(id), nil
		})
		m.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args identity.ReadIdentitiesArgs) (*[]identity.Identity, error) {
			require.NotNil(t, args.QueryMembership)
			assert.Equal(t, identity.QueryMembership("Direct"), *args.QueryMembership)
			require.NotNil(t, args.Properties)
			assert.Equal(t, "Description,Account", *args.Properties)
			require.NotNil(t, args.IdentityIds)
			assert.Equal(t, id.String(), *args.IdentityIds)
			return &[]identity.Identity{{Id: &id}}, nil
		})
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, model.IncludeDeleted.ValueBool())
	assert.False(t, model.Recurse.ValueBool())
	assert.Equal(t, "Direct", model.QueryMembership.ValueString())
}

func TestIdentityGroupsDataSource_UnsetFiltersAreNotSent(t *testing.T) {
	t.Parallel()
	scope, id := uuid.New(), uuid.New()
	resp, _ := identityGroupsRead(t, identityGroupsConfig{projectID: scope.String()}, func(m *azdosdkmocks.MockIdentityClient) {
		m.EXPECT().ListGroups(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args identity.ListGroupsArgs) (*[]identity.Identity, error) {
			assert.Nil(t, args.Deleted)
			assert.Nil(t, args.Recurse)
			assert.Nil(t, args.Properties)
			return identityGroupsListed(id), nil
		})
		m.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args identity.ReadIdentitiesArgs) (*[]identity.Identity, error) {
			assert.Nil(t, args.QueryMembership)
			assert.Nil(t, args.Properties)
			return &[]identity.Identity{{Id: &id}}, nil
		})
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestIdentityGroupsDataSource_IDIsStableAndDerivedFromTheProject(t *testing.T) {
	t.Parallel()
	scope := uuid.New()
	read := func(project string) string {
		resp, model := identityGroupsRead(t, identityGroupsConfig{projectID: project}, func(m *azdosdkmocks.MockIdentityClient) {
			m.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(identityGroupsListed(), nil)
		})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		return model.ID.ValueString()
	}

	first, second := read(scope.String()), read(scope.String())
	assert.Equal(t, first, second, "the id must not change between reads")
	assert.Equal(t, "identity-groups-"+scope.String(), first)
	assert.Equal(t, "identity-groups", read(""))
}

func TestIdentityGroupsDataSource_AGroupWithoutAnIDIsSkipped(t *testing.T) {
	t.Parallel()
	scope, id := uuid.New(), uuid.New()
	resp, model := identityGroupsRead(t, identityGroupsConfig{projectID: scope.String()}, func(m *azdosdkmocks.MockIdentityClient) {
		listed := []identity.Identity{{}, {Id: &id}}
		m.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(&listed, nil)
		m.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args identity.ReadIdentitiesArgs) (*[]identity.Identity, error) {
			assert.Equal(t, id.String(), *args.IdentityIds)
			return &[]identity.Identity{{Id: &id}, {}}, nil
		})
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	items := identityGroupsItems(t, model)
	require.Len(t, items, 2)
	assert.Contains(t, []string{items[0].ID.ValueString(), items[1].ID.ValueString()}, id.String())
}

func TestIdentityGroupsDataSource_ManyGroupsAreReadInBoundedChunks(t *testing.T) {
	t.Parallel()
	scope := uuid.New()
	total := identityGroupsReadChunkSize*2 + 7
	all := make([]uuid.UUID, 0, total)
	for range total {
		all = append(all, uuid.New())
	}

	var calls []string
	resp, model := identityGroupsRead(t, identityGroupsConfig{projectID: scope.String()}, func(m *azdosdkmocks.MockIdentityClient) {
		m.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(identityGroupsListed(all...), nil)
		m.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args identity.ReadIdentitiesArgs) (*[]identity.Identity, error) {
			calls = append(calls, *args.IdentityIds)
			out := make([]identity.Identity, 0)
			for _, raw := range strings.Split(*args.IdentityIds, ",") {
				id := uuid.MustParse(raw)
				out = append(out, identity.Identity{Id: &id})
			}
			return &out, nil
		}).Times(3)
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, calls, 3)
	seen := 0
	for _, call := range calls {
		assert.False(t, strings.HasSuffix(call, ","), "no trailing comma")
		n := len(strings.Split(call, ","))
		assert.LessOrEqual(t, n, identityGroupsReadChunkSize)
		seen += n
	}
	assert.Equal(t, total, seen)
	assert.Len(t, identityGroupsItems(t, model), total)
}

func TestIdentityGroupsDataSource_NoGroupsMakesNoLookup(t *testing.T) {
	t.Parallel()
	resp, model := identityGroupsRead(t, identityGroupsConfig{projectID: uuid.NewString()}, func(m *azdosdkmocks.MockIdentityClient) {
		m.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(nil, nil)
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, model.Groups.IsNull(), "no groups is an empty set, never null")
	assert.Empty(t, model.Groups.Elements())
}

func TestIdentityGroupsDataSource_ServiceErrorsAreReturned(t *testing.T) {
	t.Parallel()
	scope, id := uuid.New(), uuid.New()

	resp, _ := identityGroupsRead(t, identityGroupsConfig{projectID: scope.String()}, func(m *azdosdkmocks.MockIdentityClient) {
		m.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(nil, errors.New("list boom"))
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "list boom")

	resp, _ = identityGroupsRead(t, identityGroupsConfig{projectID: scope.String()}, func(m *azdosdkmocks.MockIdentityClient) {
		m.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(identityGroupsListed(id), nil)
		m.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(nil, errors.New("read boom"))
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "read boom")
}

func TestIdentityGroupsDataSource_UnexpectedPropertyBagIsAnError(t *testing.T) {
	t.Parallel()
	scope, id := uuid.New(), uuid.New()
	resp, _ := identityGroupsRead(t, identityGroupsConfig{projectID: scope.String()}, func(m *azdosdkmocks.MockIdentityClient) {
		m.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(identityGroupsListed(id), nil)
		m.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{{Id: &id, Properties: "not an object"}}, nil)
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "property bag")
}

func TestIdentityGroupsDataSource_SchemaValidators(t *testing.T) {
	t.Parallel()
	resp := &datasource.SchemaResponse{}
	NewIdentityGroupsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError())

	validate := func(name string, value string) bool {
		validators := resp.Schema.Attributes[name].(interface{ StringValidators() []validator.String }).StringValidators()
		require.NotEmpty(t, validators, name)
		for _, v := range validators {
			out := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(name), ConfigValue: types.StringValue(value)}, out)
			if out.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}

	assert.True(t, validate("project_id", uuid.NewString()))
	assert.False(t, validate("project_id", "my-project"))
	assert.False(t, validate("project_id", ""))
	assert.False(t, validate("project_id", uuid.NewString()+"-extra"))

	for _, ok := range []string{"None", "Direct", "Expanded", "ExpandedUp", "ExpandedDown"} {
		assert.True(t, validate("query_membership", ok), ok)
	}
	for _, bad := range []string{"direct", "All", ""} {
		assert.False(t, validate("query_membership", bad), bad)
	}
}
