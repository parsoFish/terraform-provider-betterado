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

const identitySnapshotTestScopeID = "00bbd1cc-0575-415d-8f9d-1deae40e7143"

func identitySnapshotTestRead(t *testing.T, mock *azdosdkmocks.MockIdentityClient, scopeID string) (*datasource.ReadResponse, identitySnapshotDataSourceModel) {
	t.Helper()
	var sch datasource.SchemaResponse
	(&identitySnapshotDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	objType := sch.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	values := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for name, typ := range objType.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}
	values["scope_id"] = tftypes.NewValue(tftypes.String, scopeID)
	cfg := tfsdk.Config{Schema: sch.Schema, Raw: tftypes.NewValue(objType, values)}

	ds := &identitySnapshotDataSource{client: &client.AggregatedClient{IdentityClient: mock, Ctx: context.Background()}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	var got identitySnapshotDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func identitySnapshotTestFixture() *identity.IdentitySnapshot {
	scopeID := uuid.MustParse(identitySnapshotTestScopeID)
	projectID := uuid.MustParse("6ddb680c-093d-4953-9561-2266eb7af800")
	parentID := uuid.MustParse("c7331e41-8ebd-4afb-a765-7929e93c660f")
	groupID := uuid.MustParse("8ccc65be-b892-4fae-bfc5-768d5fb64269")
	memberID := uuid.MustParse("aa3741eb-ad8f-44ad-a20d-102d7f987272")
	scopeType := identity.GroupScopeType("teamProject")
	return &identity.IdentitySnapshot{
		ScopeId: &scopeID,
		Scopes: &[]identity.IdentityScope{{
			Id:                &scopeID,
			LocalScopeId:      &projectID,
			ParentId:          &parentID,
			ScopeType:         &scopeType,
			Name:              identitySnapshotStrPtr("Fabrikam"),
			Administrators:    identitySnapshotStrPtr("Microsoft.TeamFoundation.Identity;S-1-9-1"),
			SubjectDescriptor: identitySnapshotStrPtr("scp.abc"),
			IsActive:          identitySnapshotBoolPtr(true),
		}},
		Groups: &[]identity.Identity{{
			Id:                  &groupID,
			ProviderDisplayName: identitySnapshotStrPtr("[Fabrikam]\\Contributors"),
			Descriptor:          identitySnapshotStrPtr("Microsoft.TeamFoundation.Identity;S-1-9-2"),
			IsContainer:         identitySnapshotBoolPtr(true),
			MemberIds:           &[]uuid.UUID{memberID},
			Members:             &[]string{"Microsoft.TeamFoundation.Identity;S-1-9-3"},
			MetaTypeId:          identitySnapshotIntPtr(2),
		}},
		IdentityIds: &[]uuid.UUID{memberID, groupID},
		Memberships: &[]identity.GroupMembership{
			{QueriedId: &memberID, Id: &groupID, Descriptor: identitySnapshotStrPtr("Microsoft.TeamFoundation.Identity;S-1-9-2"), Active: identitySnapshotBoolPtr(true)},
			{QueriedId: &groupID, Id: &memberID, Active: identitySnapshotBoolPtr(false)},
		},
	}
}

func identitySnapshotStrPtr(s string) *string { return &s }
func identitySnapshotBoolPtr(b bool) *bool    { return &b }
func identitySnapshotIntPtr(i int) *int       { return &i }

func TestIdentitySnapshotDataSource_Schema(t *testing.T) {
	t.Parallel()
	var sch datasource.SchemaResponse
	(&identitySnapshotDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError())
	require.False(t, sch.Schema.ValidateImplementation(context.Background()).HasError())
	assert.True(t, sch.Schema.Attributes["scope_id"].IsRequired())
	for _, name := range []string{"id", "scopes", "groups", "identity_ids", "memberships"} {
		assert.Truef(t, sch.Schema.Attributes[name].IsComputed(), "%s is computed", name)
	}

	var meta datasource.MetadataResponse
	(&identitySnapshotDataSource{}).Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_identity_snapshot", meta.TypeName)
}

func TestIdentitySnapshotUUIDValidator(t *testing.T) {
	t.Parallel()
	check := func(value types.String) bool {
		resp := &validator.StringResponse{}
		identitySnapshotUUIDValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: value}, resp)
		return resp.Diagnostics.HasError()
	}
	assert.False(t, check(types.StringValue(identitySnapshotTestScopeID)))
	assert.False(t, check(types.StringNull()))
	assert.False(t, check(types.StringUnknown()))
	assert.True(t, check(types.StringValue("Fabrikam")))
	assert.True(t, check(types.StringValue("")))
}

func TestIdentitySnapshotDataSource_ReadFlattensEveryField(t *testing.T) {
	t.Parallel()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().
		GetIdentitySnapshot(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args identity.GetIdentitySnapshotArgs) (*identity.IdentitySnapshot, error) {
			require.NotNil(t, args.ScopeId)
			assert.Equal(t, identitySnapshotTestScopeID, *args.ScopeId)
			return identitySnapshotTestFixture(), nil
		})

	resp, got := identitySnapshotTestRead(t, mock, identitySnapshotTestScopeID)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, identitySnapshotTestScopeID, got.ID.ValueString())
	assert.Equal(t, identitySnapshotTestScopeID, got.ScopeID.ValueString())

	require.Len(t, got.Scopes.Elements(), 1)
	scope := got.Scopes.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("Fabrikam"), scope["name"])
	assert.Equal(t, types.StringValue("teamProject"), scope["scope_type"])
	assert.Equal(t, types.StringValue("6ddb680c-093d-4953-9561-2266eb7af800"), scope["local_scope_id"])
	assert.Equal(t, types.StringValue("c7331e41-8ebd-4afb-a765-7929e93c660f"), scope["parent_id"])
	assert.Equal(t, types.BoolValue(true), scope["is_active"])
	assert.Equal(t, types.BoolNull(), scope["is_global"], "a flag the service leaves out is null, not false")

	require.Len(t, got.Groups.Elements(), 1)
	group := got.Groups.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("8ccc65be-b892-4fae-bfc5-768d5fb64269"), group["id"])
	assert.Equal(t, types.StringValue("[Fabrikam]\\Contributors"), group["name"])
	assert.Equal(t, types.BoolValue(true), group["is_container"])
	assert.Equal(t, types.Int64Value(2), group["meta_type_id"])
	assert.Equal(t, types.StringNull(), group["custom_display_name"])
	assert.Len(t, group["member_ids"].(types.List).Elements(), 1)
	assert.Len(t, group["members"].(types.List).Elements(), 1)
	assert.Empty(t, group["member_of"].(types.List).Elements(), "an absent list is empty")

	ids := []string{}
	for _, e := range got.IdentityIDs.Elements() {
		ids = append(ids, e.(types.String).ValueString())
	}
	assert.Equal(t, []string{"aa3741eb-ad8f-44ad-a20d-102d7f987272", "8ccc65be-b892-4fae-bfc5-768d5fb64269"}, ids, "server order is kept")

	require.Len(t, got.Memberships.Elements(), 2)
	first := got.Memberships.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("aa3741eb-ad8f-44ad-a20d-102d7f987272"), first["queried_id"])
	assert.Equal(t, types.StringValue("8ccc65be-b892-4fae-bfc5-768d5fb64269"), first["id"])
	assert.Equal(t, types.BoolValue(true), first["active"])
	second := got.Memberships.Elements()[1].(types.Object).Attributes()
	assert.Equal(t, types.BoolValue(false), second["active"])
	assert.Equal(t, types.StringNull(), second["descriptor"])
}

func TestIdentitySnapshotDataSource_ReadKeepsConfiguredScopeID(t *testing.T) {
	t.Parallel()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().GetIdentitySnapshot(gomock.Any(), gomock.Any()).Return(identitySnapshotTestFixture(), nil)

	upper := "00BBD1CC-0575-415D-8F9D-1DEAE40E7143"
	resp, got := identitySnapshotTestRead(t, mock, upper)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, upper, got.ScopeID.ValueString(), "scope_id is a configured attribute and must equal its config")
}

func TestIdentitySnapshotDataSource_ReadEmptySnapshotGivesEmptyLists(t *testing.T) {
	t.Parallel()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().GetIdentitySnapshot(gomock.Any(), gomock.Any()).Return(&identity.IdentitySnapshot{}, nil)

	resp, got := identitySnapshotTestRead(t, mock, identitySnapshotTestScopeID)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	for name, list := range map[string]types.List{"scopes": got.Scopes, "groups": got.Groups, "identity_ids": got.IdentityIDs, "memberships": got.Memberships} {
		assert.Falsef(t, list.IsNull() || list.IsUnknown(), "%s is a known list", name)
		assert.Emptyf(t, list.Elements(), "%s is empty", name)
	}
}

func TestIdentitySnapshotDataSource_ReadReportsServiceError(t *testing.T) {
	t.Parallel()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().GetIdentitySnapshot(gomock.Any(), gomock.Any()).
		Return(nil, errors.New("TF50620: The Azure DevOps identity scope does not exist"))

	resp, _ := identitySnapshotTestRead(t, mock, identitySnapshotTestScopeID)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "TF50620")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), identitySnapshotTestScopeID)
}

func TestIdentitySnapshotDataSource_ReadRejectsNilSnapshot(t *testing.T) {
	t.Parallel()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	mock.EXPECT().GetIdentitySnapshot(gomock.Any(), gomock.Any()).Return(nil, nil)

	resp, _ := identitySnapshotTestRead(t, mock, identitySnapshotTestScopeID)
	require.True(t, resp.Diagnostics.HasError())
}

func TestIdentitySnapshotDataSource_ReadWithoutClient(t *testing.T) {
	t.Parallel()
	resp := &datasource.ReadResponse{}
	(&identitySnapshotDataSource{}).Read(context.Background(), datasource.ReadRequest{}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestIdentitySnapshotDataSource_ConfigureRejectsWrongProviderData(t *testing.T) {
	t.Parallel()
	ds := &identitySnapshotDataSource{}
	resp := &datasource.ConfigureResponse{}
	ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: "not a client"}, resp)
	require.True(t, resp.Diagnostics.HasError())

	resp = &datasource.ConfigureResponse{}
	ds.Configure(context.Background(), datasource.ConfigureRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError())
}
