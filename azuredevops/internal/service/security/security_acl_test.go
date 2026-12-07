//go:build all || security

package security

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	adosecurity "github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	securityACLTestNamespace = "83d4c2e6-e57d-4d6e-892b-b87222b7ad20"
	securityACLTestToken     = "Environments/6ddb680c-093d-4953-9561-2266eb7af800/7"
	securityACLTestSubject   = "vssgp.Uy0xLTktMTU1MTM3NDI0NQ"
	securityACLTestLegacy    = "Microsoft.TeamFoundation.Identity;S-1-9-1551374245"
)

type securityACLTestMocks struct {
	client   *client.AggregatedClient
	security *azdosdkmocks.MockSecurityClient
}

func securityACLTestSetup(t *testing.T) securityACLTestMocks {
	t.Helper()
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	idc := azdosdkmocks.NewMockIdentityClient(ctrl)
	idc.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ identity.ReadIdentitiesArgs) (*[]identity.Identity, error) {
			return &[]identity.Identity{{
				Descriptor:        converter.String(securityACLTestLegacy),
				SubjectDescriptor: converter.String(securityACLTestSubject),
			}}, nil
		},
	).AnyTimes()
	sec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).Return(&[]adosecurity.SecurityNamespaceDescription{{
		Actions: &[]adosecurity.ActionDefinition{
			{Name: converter.String("View"), Bit: converter.Int(1)},
			{Name: converter.String("Manage"), Bit: converter.Int(2)},
			{Name: converter.String("Administer"), Bit: converter.Int(8)},
		},
	}}, nil).AnyTimes()
	return securityACLTestMocks{
		client:   &client.AggregatedClient{SecurityClient: sec, IdentityClient: idc, Ctx: context.Background()},
		security: sec,
	}
}

func securityACLTestFastPolling(t *testing.T, timeout time.Duration) {
	t.Helper()
	oldTimeout, oldInterval := securityACLPollTimeout, securityACLPollInterval
	securityACLPollTimeout, securityACLPollInterval = timeout, time.Millisecond
	t.Cleanup(func() { securityACLPollTimeout, securityACLPollInterval = oldTimeout, oldInterval })
}

func securityACLTestACL(inherit bool, allow, deny int) *[]adosecurity.AccessControlList {
	return &[]adosecurity.AccessControlList{{
		Token:              converter.String(securityACLTestToken),
		InheritPermissions: converter.Bool(inherit),
		AcesDictionary: &map[string]adosecurity.AccessControlEntry{
			securityACLTestLegacy: {Descriptor: converter.String(securityACLTestLegacy), Allow: converter.Int(allow), Deny: converter.Int(deny)},
		},
	}}
}

func securityACLTestResource(t *testing.T, c *client.AggregatedClient) (resource.Resource, tfsdk.Plan, tfsdk.State) {
	t.Helper()
	r := NewSecurityACLResource()
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{ProviderData: c}, &resource.ConfigureResponse{})
	sr := &resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, sr)
	require.False(t, sr.Diagnostics.HasError(), "%v", sr.Diagnostics)
	require.False(t, sr.Schema.ValidateImplementation(context.Background()).HasError())
	null := tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)
	return r, tfsdk.Plan{Schema: sr.Schema, Raw: null}, tfsdk.State{Schema: sr.Schema, Raw: null}
}

func securityACLTestModel(t *testing.T, id string, inherit bool, perms map[string]string) securityACLModel {
	t.Helper()
	aces := types.SetNull(types.ObjectType{AttrTypes: securityACLEntryAttrTypes})
	if perms != nil {
		pm, d := types.MapValueFrom(context.Background(), types.StringType, perms)
		require.False(t, d.HasError())
		set, d := types.SetValueFrom(context.Background(), types.ObjectType{AttrTypes: securityACLEntryAttrTypes},
			[]securityACLEntryModel{{Principal: types.StringValue(securityACLTestSubject), Permissions: pm}})
		require.False(t, d.HasError())
		aces = set
	}
	idVal := types.StringUnknown()
	if id != "" {
		idVal = types.StringValue(id)
	}
	return securityACLModel{
		ID:                 idVal,
		NamespaceID:        types.StringValue(securityACLTestNamespace),
		Token:              types.StringValue(securityACLTestToken),
		InheritPermissions: types.BoolValue(inherit),
		ACEs:               aces,
	}
}

func TestSecurityACLResource_Create_SendsTheWholeACLAndWaitsForTheReadToCatchUp(t *testing.T) {
	securityACLTestFastPolling(t, 5*time.Second)
	mk := securityACLTestSetup(t)
	written := false
	calls := 0
	mk.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ adosecurity.QueryAccessControlListsArgs) (*[]adosecurity.AccessControlList, error) {
			calls++
			if !written || calls < 4 { // the service still answers with the old ACL for a few reads
				return securityACLTestACL(true, 0, 0), nil
			}
			return securityACLTestACL(false, 1|8, 2), nil
		},
	).AnyTimes()
	mk.security.EXPECT().SetAccessControlLists(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adosecurity.SetAccessControlListsArgs) error {
			written = true
			require.Equal(t, securityACLTestNamespace, args.SecurityNamespaceId.String())
			values := *args.AccessControlLists.Value
			require.Len(t, values, 1)
			acl, ok := values[0].(adosecurity.AccessControlList)
			require.True(t, ok)
			assert.Equal(t, securityACLTestToken, *acl.Token)
			assert.False(t, *acl.InheritPermissions)
			ace := (*acl.AcesDictionary)[securityACLTestLegacy]
			assert.Equal(t, 1|8, *ace.Allow)
			assert.Equal(t, 2, *ace.Deny)
			return nil
		},
	).Times(1)

	r, plan, state := securityACLTestResource(t, mk.client)
	m := securityACLTestModel(t, "", false, map[string]string{"View": "allow", "Administer": "allow", "Manage": "deny"})
	require.False(t, plan.Set(context.Background(), &m).HasError())
	resp := &resource.CreateResponse{State: state}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.GreaterOrEqual(t, calls, 4, "Create must keep polling while the read is stale")
	var id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, securityACLTestNamespace+"/"+securityACLTestToken, id.ValueString())
}

func TestSecurityACLResource_Create_PollTimeoutAndWriteErrorsAreReturned(t *testing.T) {
	securityACLTestFastPolling(t, 20*time.Millisecond)
	mk := securityACLTestSetup(t)
	mk.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ adosecurity.QueryAccessControlListsArgs) (*[]adosecurity.AccessControlList, error) {
			return securityACLTestACL(true, 0, 0), nil
		},
	).AnyTimes()
	mk.security.EXPECT().SetAccessControlLists(gomock.Any(), gomock.Any()).Return(nil)

	r, plan, state := securityACLTestResource(t, mk.client)
	m := securityACLTestModel(t, "", true, map[string]string{"View": "allow"})
	require.False(t, plan.Set(context.Background(), &m).HasError())
	resp := &resource.CreateResponse{State: state}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not read back as written")

	failing := securityACLTestSetup(t)
	failing.security.EXPECT().SetAccessControlLists(gomock.Any(), gomock.Any()).Return(errors.New("denied"))
	r2, plan2, state2 := securityACLTestResource(t, failing.client)
	require.False(t, plan2.Set(context.Background(), &m).HasError())
	resp2 := &resource.CreateResponse{State: state2}
	r2.Create(context.Background(), resource.CreateRequest{Plan: plan2}, resp2)
	require.True(t, resp2.Diagnostics.HasError())
	assert.Contains(t, resp2.Diagnostics.Errors()[0].Detail(), "denied")
}

func TestSecurityACLResource_Create_RejectsAnUnknownPermission(t *testing.T) {
	mk := securityACLTestSetup(t)
	r, plan, state := securityACLTestResource(t, mk.client)
	m := securityACLTestModel(t, "", true, map[string]string{"Fly": "allow"})
	require.False(t, plan.Set(context.Background(), &m).HasError())
	resp := &resource.CreateResponse{State: state}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), `"Fly" does not exist`)
}

func securityACLTestRead(t *testing.T, acls *[]adosecurity.AccessControlList, queryErr error, current types.Set) (*resource.ReadResponse, tfsdk.State) {
	t.Helper()
	mk := securityACLTestSetup(t)
	mk.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(acls, queryErr).AnyTimes()
	r, _, state := securityACLTestResource(t, mk.client)
	m := securityACLTestModel(t, "id", true, nil)
	m.ACEs = current
	require.False(t, state.Set(context.Background(), &m).HasError())
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	return resp, resp.State
}

func TestSecurityACLResource_Read_MapsEntriesBackToSubjectDescriptors(t *testing.T) {
	resp, state := securityACLTestRead(t, securityACLTestACL(false, 1|8, 2), nil, types.SetNull(types.ObjectType{AttrTypes: securityACLEntryAttrTypes}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var m securityACLModel
	require.False(t, state.Get(context.Background(), &m).HasError())
	assert.False(t, m.InheritPermissions.ValueBool())
	entries, d := securityACLEntries(context.Background(), m.ACEs)
	require.False(t, d.HasError())
	require.Len(t, entries, 1)
	assert.Equal(t, securityACLTestSubject, entries[0].Principal.ValueString())
	perms := map[string]string{}
	require.False(t, entries[0].Permissions.ElementsAs(context.Background(), &perms, false).HasError())
	assert.Equal(t, map[string]string{"View": "allow", "Administer": "allow", "Manage": "deny"}, perms)
}

func TestSecurityACLResource_Read_NoACLRemovesTheResourceAndOtherErrorsDoNot(t *testing.T) {
	none := types.SetNull(types.ObjectType{AttrTypes: securityACLEntryAttrTypes})
	resp, state := securityACLTestRead(t, &[]adosecurity.AccessControlList{}, nil, none)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, state.Raw.IsNull())

	resp, state = securityACLTestRead(t, nil, errors.New("boom"), none)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, state.Raw.IsNull())
}

func TestSecurityACLResource_Read_EmptyACLKeepsAcesNullWhenUnset(t *testing.T) {
	empty := &[]adosecurity.AccessControlList{{
		Token: converter.String(securityACLTestToken), InheritPermissions: converter.Bool(true),
		AcesDictionary: &map[string]adosecurity.AccessControlEntry{},
	}}
	resp, state := securityACLTestRead(t, empty, nil, types.SetNull(types.ObjectType{AttrTypes: securityACLEntryAttrTypes}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var m securityACLModel
	require.False(t, state.Get(context.Background(), &m).HasError())
	assert.True(t, m.ACEs.IsNull())
}

func TestSecurityACLResource_Delete_RemovesTheACLAndWaitsUntilItIsGone(t *testing.T) {
	securityACLTestFastPolling(t, 5*time.Second)
	mk := securityACLTestSetup(t)
	removed := false
	reads := 0
	mk.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ adosecurity.QueryAccessControlListsArgs) (*[]adosecurity.AccessControlList, error) {
			reads++
			if removed && reads > 3 {
				return &[]adosecurity.AccessControlList{}, nil
			}
			return securityACLTestACL(false, 1, 0), nil
		},
	).AnyTimes()
	mk.security.EXPECT().RemoveAccessControlLists(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adosecurity.RemoveAccessControlListsArgs) (*bool, error) {
			removed = true
			assert.Equal(t, securityACLTestToken, *args.Tokens)
			assert.False(t, *args.Recurse, "a token's children must survive its ACL")
			return converter.Bool(true), nil
		},
	).Times(1)

	r, _, state := securityACLTestResource(t, mk.client)
	m := securityACLTestModel(t, "id", false, map[string]string{"View": "allow"})
	require.False(t, state.Set(context.Background(), &m).HasError())
	resp := &resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, removed)
	assert.Greater(t, reads, 3)
}

func TestSecurityACLResource_Delete_GoneACLIsNotAnError(t *testing.T) {
	mk := securityACLTestSetup(t)
	mk.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]adosecurity.AccessControlList{}, nil).AnyTimes()
	r, _, state := securityACLTestResource(t, mk.client)
	m := securityACLTestModel(t, "id", true, nil)
	require.False(t, state.Set(context.Background(), &m).HasError())
	resp := &resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestSecurityACLResource_Import_ParsesNamespaceAndTokenAndRejectsMalformedIDs(t *testing.T) {
	mk := securityACLTestSetup(t)
	r, _, state := securityACLTestResource(t, mk.client)
	imp := r.(resource.ResourceWithImportState)

	resp := &resource.ImportStateResponse{State: state}
	imp.ImportState(context.Background(), resource.ImportStateRequest{ID: securityACLTestNamespace + "/" + securityACLTestToken}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var ns, token types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("namespace_id"), &ns).HasError())
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("token"), &token).HasError())
	assert.Equal(t, securityACLTestNamespace, ns.ValueString())
	assert.Equal(t, securityACLTestToken, token.ValueString(), "a token keeps its slashes")

	for _, bad := range []string{"", "nope", "not-a-uuid/token", securityACLTestNamespace + "/", securityACLTestNamespace + "/a,b"} {
		resp := &resource.ImportStateResponse{State: state}
		imp.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "import id %q must be rejected", bad)
	}
}

func TestSecurityACLHelpers_BitsAndDescriptions(t *testing.T) {
	actions := map[string]int{"View": 1, "Manage": 2, "Administer": 8}
	allow, deny, err := securityACLBits(actions, map[string]string{"View": "Allow", "Manage": "deny"})
	require.NoError(t, err)
	assert.Equal(t, 1, allow)
	assert.Equal(t, 2, deny)
	_, _, err = securityACLBits(actions, map[string]string{"View": "notset"})
	assert.Error(t, err, "notset is not a value of an ACE entry")
	assert.Equal(t, map[string]string{"View": "allow", "Manage": "deny", "Administer": "notset"}, securityACLDescribe(actions, 1, 2))
	assert.Equal(t, map[string]string{"View": "allow", "Manage": "deny"}, securityACLExplicit(actions, 1, 2))

	assert.True(t, securityACLEmpty(securityACLSnapshot{}, false))
	assert.True(t, securityACLEmpty(securityACLSnapshot{Inherit: true}, true))
	assert.False(t, securityACLEmpty(securityACLSnapshot{Inherit: false}, true))
	assert.False(t, securityACLEqual(securityACLSnapshot{Inherit: true}, securityACLSnapshot{Inherit: false}))
}

func securityPermissionTestRead(t *testing.T, acls *[]adosecurity.AccessControlList, queryErr error) (*datasource.ReadResponse, tfsdk.State) {
	t.Helper()
	mk := securityACLTestSetup(t)
	mk.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(acls, queryErr).AnyTimes()
	d := NewSecurityPermissionDataSource()
	d.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: mk.client}, &datasource.ConfigureResponse{})
	sr := &datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, sr)
	require.False(t, sr.Diagnostics.HasError())
	require.False(t, sr.Schema.ValidateImplementation(context.Background()).HasError())
	null := tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)
	configPlan := tfsdk.Plan{Schema: sr.Schema, Raw: null}
	empty := types.MapNull(types.StringType)
	cfgModel := securityPermissionDataModel{
		ID:                   types.StringNull(),
		NamespaceID:          types.StringValue(securityACLTestNamespace),
		Token:                types.StringValue(securityACLTestToken),
		Principal:            types.StringValue(securityACLTestSubject),
		InheritPermissions:   types.BoolNull(),
		Permissions:          empty,
		EffectivePermissions: empty,
		InheritedPermissions: empty,
	}
	state := tfsdk.State{Schema: sr.Schema, Raw: null}
	require.False(t, configPlan.Set(context.Background(), &cfgModel).HasError())
	config := tfsdk.Config{Schema: sr.Schema, Raw: configPlan.Raw}
	resp := &datasource.ReadResponse{State: state}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	return resp, resp.State
}

func TestSecurityPermissionDataSource_Read_ReturnsExplicitEffectiveAndInheritedPermissions(t *testing.T) {
	acls := &[]adosecurity.AccessControlList{{
		Token: converter.String(securityACLTestToken), InheritPermissions: converter.Bool(true),
		AcesDictionary: &map[string]adosecurity.AccessControlEntry{securityACLTestLegacy: {
			Allow: converter.Int(1), Deny: converter.Int(2),
			ExtendedInfo: &adosecurity.AceExtendedInformation{
				EffectiveAllow: converter.Int(1 | 8), EffectiveDeny: converter.Int(2),
				InheritedAllow: converter.Int(8), InheritedDeny: converter.Int(0),
			},
		}},
	}}
	resp, state := securityPermissionTestRead(t, acls, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var m securityPermissionDataModel
	require.False(t, state.Get(context.Background(), &m).HasError())
	assert.Equal(t, securityACLTestNamespace+"/"+securityACLTestToken+"/"+securityACLTestSubject, m.ID.ValueString())
	assert.True(t, m.InheritPermissions.ValueBool())
	get := func(v types.Map) map[string]string {
		out := map[string]string{}
		require.False(t, v.ElementsAs(context.Background(), &out, false).HasError())
		return out
	}
	assert.Equal(t, map[string]string{"View": "allow", "Manage": "deny", "Administer": "notset"}, get(m.Permissions))
	assert.Equal(t, map[string]string{"View": "allow", "Manage": "deny", "Administer": "allow"}, get(m.EffectivePermissions))
	assert.Equal(t, map[string]string{"View": "notset", "Manage": "notset", "Administer": "allow"}, get(m.InheritedPermissions))
}

func TestSecurityPermissionDataSource_Read_NoACLIsAllNotSetAndErrorsAreReturned(t *testing.T) {
	resp, state := securityPermissionTestRead(t, &[]adosecurity.AccessControlList{}, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var m securityPermissionDataModel
	require.False(t, state.Get(context.Background(), &m).HasError())
	assert.True(t, m.InheritPermissions.IsNull())
	perms := map[string]string{}
	require.False(t, m.Permissions.ElementsAs(context.Background(), &perms, false).HasError())
	assert.Equal(t, map[string]string{"View": "notset", "Manage": "notset", "Administer": "notset"}, perms)

	resp, _ = securityPermissionTestRead(t, nil, errors.New("boom"))
	require.True(t, resp.Diagnostics.HasError())
}
