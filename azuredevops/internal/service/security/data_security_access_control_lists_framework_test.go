//go:build all || security

package security

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const securityACLListTestNamespace = "52d39943-cb85-4d7f-8fa8-c6baac873819"

func securityACLStrp(s string) *string { return &s }
func securityACLIntp(i int) *int       { return &i }
func securityACLBoolp(b bool) *bool    { return &b }

// securityACLRead drives the data source Read with the given config values (all
// other attributes null) so the real schema, config decoding and state encoding
// are exercised.
func securityACLRead(t *testing.T, c *client.AggregatedClient, cfg map[string]tftypes.Value) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	ds := NewSecurityAccessControlListsDataSource()
	var cfgResp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{ProviderData: c}, &cfgResp)
	require.False(t, cfgResp.Diagnostics.HasError(), "%v", cfgResp.Diagnostics)

	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	vals := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		vals[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range cfg {
		vals[name] = v
	}
	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, vals)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, req, resp)
	return resp
}

func securityACLSample() *[]security.AccessControlList {
	return &[]security.AccessControlList{
		{
			Token:              securityACLStrp("repoV2/p/r/b"),
			InheritPermissions: securityACLBoolp(false),
			AcesDictionary: &map[string]security.AccessControlEntry{
				"Microsoft.TeamFoundation.Identity;S-1-9-2": {
					Descriptor: securityACLStrp("Microsoft.TeamFoundation.Identity;S-1-9-2"),
					Allow:      securityACLIntp(2), Deny: securityACLIntp(4),
					ExtendedInfo: &security.AceExtendedInformation{
						EffectiveAllow: securityACLIntp(2), EffectiveDeny: securityACLIntp(4),
						InheritedAllow: securityACLIntp(8), InheritedDeny: securityACLIntp(16),
					},
				},
				"Microsoft.TeamFoundation.Identity;S-1-9-1": {
					Descriptor: securityACLStrp("Microsoft.TeamFoundation.Identity;S-1-9-1"),
					Allow:      securityACLIntp(1), Deny: securityACLIntp(0),
					// the service omits zero-valued extended fields
					ExtendedInfo: &security.AceExtendedInformation{EffectiveAllow: securityACLIntp(1)},
				},
			},
		},
		{
			Token:              securityACLStrp("repoV2/p/r"),
			InheritPermissions: securityACLBoolp(true),
			AcesDictionary:     &map[string]security.AccessControlEntry{},
		},
	}
}

func securityACLStr(v string) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }

func TestUnitSecurityACLDataSource_ReadMapsListsAcesAndExtendedInfo(t *testing.T) {
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	nsID := uuid.MustParse(securityACLListTestNamespace)
	sec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a security.QueryAccessControlListsArgs) (*[]security.AccessControlList, error) {
			assert.Equal(t, nsID, *a.SecurityNamespaceId)
			assert.Equal(t, "repoV2/p/r", *a.Token)
			require.NotNil(t, a.Recurse)
			assert.True(t, *a.Recurse)
			require.NotNil(t, a.IncludeExtendedInfo)
			assert.True(t, *a.IncludeExtendedInfo, "extended info defaults to on")
			assert.Nil(t, a.Descriptors)
			return securityACLSample(), nil
		},
	)

	resp := securityACLRead(t, &client.AggregatedClient{SecurityClient: sec}, map[string]tftypes.Value{
		"namespace_id": securityACLStr(securityACLListTestNamespace),
		"token":        securityACLStr("repoV2/p/r"),
		"recurse":      tftypes.NewValue(tftypes.Bool, true),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model securityAccessControlListsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, securityACLListTestNamespace+"/repoV2/p/r", model.ID.ValueString())

	var lists []securityACLListModel
	require.False(t, model.AccessControlLists.ElementsAs(context.Background(), &lists, false).HasError())
	require.Len(t, lists, 2)
	// ACLs are ordered by token so the result is stable between reads.
	assert.Equal(t, "repoV2/p/r", lists[0].Token.ValueString())
	assert.True(t, lists[0].InheritPermissions.ValueBool())
	assert.Empty(t, lists[0].Aces.Elements())
	assert.Equal(t, "repoV2/p/r/b", lists[1].Token.ValueString())
	assert.False(t, lists[1].InheritPermissions.ValueBool())

	var aces []securityACLAceModel
	require.False(t, lists[1].Aces.ElementsAs(context.Background(), &aces, false).HasError())
	require.Len(t, aces, 2)
	// ACEs are ordered by descriptor.
	assert.Equal(t, "Microsoft.TeamFoundation.Identity;S-1-9-1", aces[0].Descriptor.ValueString())
	assert.EqualValues(t, 1, aces[0].Allow.ValueInt64())
	assert.EqualValues(t, 0, aces[0].Deny.ValueInt64())
	assert.EqualValues(t, 1, aces[0].EffectiveAllow.ValueInt64())
	assert.EqualValues(t, 0, aces[0].EffectiveDeny.ValueInt64(), "omitted extended field reads as 0")
	assert.EqualValues(t, 0, aces[0].InheritedAllow.ValueInt64())
	assert.EqualValues(t, 0, aces[0].InheritedDeny.ValueInt64())
	assert.EqualValues(t, 2, aces[1].Allow.ValueInt64())
	assert.EqualValues(t, 4, aces[1].Deny.ValueInt64())
	assert.EqualValues(t, 2, aces[1].EffectiveAllow.ValueInt64())
	assert.EqualValues(t, 4, aces[1].EffectiveDeny.ValueInt64())
	assert.EqualValues(t, 8, aces[1].InheritedAllow.ValueInt64())
	assert.EqualValues(t, 16, aces[1].InheritedDeny.ValueInt64())
}

func TestUnitSecurityACLDataSource_ExtendedInfoOffLeavesEffectiveBitsNull(t *testing.T) {
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	sec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a security.QueryAccessControlListsArgs) (*[]security.AccessControlList, error) {
			assert.False(t, *a.IncludeExtendedInfo)
			assert.Nil(t, a.Recurse, "recurse is only sent when configured")
			return &[]security.AccessControlList{{
				Token:              securityACLStrp("t"),
				InheritPermissions: securityACLBoolp(true),
				AcesDictionary: &map[string]security.AccessControlEntry{
					"d": {Descriptor: securityACLStrp("d"), Allow: securityACLIntp(3), Deny: securityACLIntp(0)},
				},
			}}, nil
		},
	)

	resp := securityACLRead(t, &client.AggregatedClient{SecurityClient: sec}, map[string]tftypes.Value{
		"namespace_id":          securityACLStr(securityACLListTestNamespace),
		"include_extended_info": tftypes.NewValue(tftypes.Bool, false),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model securityAccessControlListsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	var lists []securityACLListModel
	require.False(t, model.AccessControlLists.ElementsAs(context.Background(), &lists, false).HasError())
	var aces []securityACLAceModel
	require.False(t, lists[0].Aces.ElementsAs(context.Background(), &aces, false).HasError())
	require.Len(t, aces, 1)
	assert.EqualValues(t, 3, aces[0].Allow.ValueInt64())
	assert.True(t, aces[0].EffectiveAllow.IsNull())
	assert.True(t, aces[0].EffectiveDeny.IsNull())
	assert.True(t, aces[0].InheritedAllow.IsNull())
	assert.True(t, aces[0].InheritedDeny.IsNull())
}

func TestUnitSecurityACLDataSource_DescriptorsAreResolvedAndPassedThrough(t *testing.T) {
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	idc := azdosdkmocks.NewMockIdentityClient(ctrl)
	idc.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a identity.ReadIdentitiesArgs) (*[]identity.Identity, error) {
			assert.Equal(t, "vssgp.Uy0xLTk", *a.SubjectDescriptors)
			legacy := "Microsoft.TeamFoundation.Identity;S-1-9-1"
			return &[]identity.Identity{{Descriptor: &legacy}}, nil
		},
	)
	sec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a security.QueryAccessControlListsArgs) (*[]security.AccessControlList, error) {
			require.NotNil(t, a.Descriptors)
			assert.Equal(t, "Microsoft.TeamFoundation.Identity;S-1-9-1,Microsoft.TeamFoundation.Identity;S-1-9-7", *a.Descriptors)
			return &[]security.AccessControlList{}, nil
		},
	)

	resp := securityACLRead(t, &client.AggregatedClient{SecurityClient: sec, IdentityClient: idc}, map[string]tftypes.Value{
		"namespace_id": securityACLStr(securityACLListTestNamespace),
		"descriptors": tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, []tftypes.Value{
			securityACLStr("vssgp.Uy0xLTk"),
			securityACLStr("Microsoft.TeamFoundation.Identity;S-1-9-7"),
		}),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var lists []securityACLListModel
	var model securityAccessControlListsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	require.False(t, model.AccessControlLists.ElementsAs(context.Background(), &lists, false).HasError())
	assert.Empty(t, lists, "no ACL is an empty list, not an error")
}

func TestUnitSecurityACLDataSource_ReadErrors(t *testing.T) {
	t.Run("api error", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		sec := azdosdkmocks.NewMockSecurityClient(ctrl)
		sec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp := securityACLRead(t, &client.AggregatedClient{SecurityClient: sec}, map[string]tftypes.Value{
			"namespace_id": securityACLStr(securityACLListTestNamespace),
		})
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	})
	t.Run("descriptor resolution error", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		idc := azdosdkmocks.NewMockIdentityClient(ctrl)
		idc.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{}, nil)
		resp := securityACLRead(t, &client.AggregatedClient{SecurityClient: azdosdkmocks.NewMockSecurityClient(ctrl), IdentityClient: idc},
			map[string]tftypes.Value{
				"namespace_id": securityACLStr(securityACLListTestNamespace),
				"descriptors":  tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, []tftypes.Value{securityACLStr("vssgp.none")}),
			})
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no identity found")
	})
	t.Run("invalid namespace id", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		resp := securityACLRead(t, &client.AggregatedClient{SecurityClient: azdosdkmocks.NewMockSecurityClient(ctrl)}, map[string]tftypes.Value{
			"namespace_id": securityACLStr("not-a-uuid"),
		})
		require.True(t, resp.Diagnostics.HasError())
	})
}

func TestUnitSecurityACLDataSource_SchemaValidators(t *testing.T) {
	ctx := context.Background()
	var schemaResp datasource.SchemaResponse
	NewSecurityAccessControlListsDataSource().Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	attrs := schemaResp.Schema.Attributes
	for _, name := range []string{"namespace_id", "token", "descriptors", "include_extended_info", "recurse", "access_control_lists", "id"} {
		assert.Contains(t, attrs, name)
	}
	assert.True(t, attrs["namespace_id"].IsRequired())
	assert.True(t, attrs["access_control_lists"].IsComputed())
	_ = path.Root("id")
}
