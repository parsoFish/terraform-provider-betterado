//go:build all || permissions

package permissions

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	scopedTestProject   = "6ddb680c-093d-4953-9561-2266eb7af800"
	scopedTestPrincipal = "vssgp.Uy0xLTktMTU1MTM3NDI0NQ"
	scopedTestLegacy    = "Microsoft.TeamFoundation.Identity;S-1-9-1551374245"
)

type scopedTestEnvironmentModel struct {
	ID            types.String `tfsdk:"id"`
	ProjectID     types.String `tfsdk:"project_id"`
	EnvironmentID types.String `tfsdk:"environment_id"`
	Principal     types.String `tfsdk:"principal"`
	Permissions   types.Map    `tfsdk:"permissions"`
	Replace       types.Bool   `tfsdk:"replace"`
}

type scopedTestMocks struct {
	client   *client.AggregatedClient
	security *azdosdkmocks.MockSecurityClient
	identity *azdosdkmocks.MockIdentityClient
}

func scopedTestSetup(t *testing.T) scopedTestMocks {
	t.Helper()
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	idc := azdosdkmocks.NewMockIdentityClient(ctrl)
	idc.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ identity.ReadIdentitiesArgs) (*[]identity.Identity, error) {
			return &[]identity.Identity{{
				Descriptor:        converter.String(scopedTestLegacy),
				SubjectDescriptor: converter.String(scopedTestPrincipal),
			}}, nil
		},
	).AnyTimes()
	sec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).Return(&[]security.SecurityNamespaceDescription{{
		Actions: &[]security.ActionDefinition{
			{Name: converter.String("View"), Bit: converter.Int(1)},
			{Name: converter.String("Manage"), Bit: converter.Int(2)},
			{Name: converter.String("Administer"), Bit: converter.Int(8)},
		},
	}}, nil).AnyTimes()
	return scopedTestMocks{
		client:   &client.AggregatedClient{SecurityClient: sec, IdentityClient: idc, Ctx: context.Background()},
		security: sec,
		identity: idc,
	}
}

func scopedTestFastPolling(t *testing.T, timeout time.Duration) {
	t.Helper()
	oldTimeout, oldInterval := scopedPermissionsPollTimeout, scopedPermissionsPollInterval
	scopedPermissionsPollTimeout, scopedPermissionsPollInterval = timeout, time.Millisecond
	t.Cleanup(func() { scopedPermissionsPollTimeout, scopedPermissionsPollInterval = oldTimeout, oldInterval })
}

func scopedTestACL(allow, deny int) *[]security.AccessControlList {
	return &[]security.AccessControlList{{
		Token: converter.String("Environments/" + scopedTestProject + "/7"),
		AcesDictionary: &map[string]security.AccessControlEntry{
			scopedTestLegacy: {Descriptor: converter.String(scopedTestLegacy), Allow: converter.Int(allow), Deny: converter.Int(deny)},
		},
	}}
}

func scopedTestResource(t *testing.T, c *client.AggregatedClient) (resource.Resource, tfsdk.Plan, tfsdk.State) {
	t.Helper()
	r := NewEnvironmentPermissionsResource()
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{ProviderData: c}, &resource.ConfigureResponse{})
	sr := &resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, sr)
	require.False(t, sr.Diagnostics.HasError(), "%v", sr.Diagnostics)
	null := tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)
	return r, tfsdk.Plan{Schema: sr.Schema, Raw: null}, tfsdk.State{Schema: sr.Schema, Raw: null}
}

func scopedTestModel(t *testing.T, id string, perms map[string]string) scopedTestEnvironmentModel {
	t.Helper()
	m, d := types.MapValueFrom(context.Background(), types.StringType, perms)
	require.False(t, d.HasError())
	idVal := types.StringUnknown()
	if id != "" {
		idVal = types.StringValue(id)
	}
	return scopedTestEnvironmentModel{
		ID:            idVal,
		ProjectID:     types.StringValue(scopedTestProject),
		EnvironmentID: types.StringValue("7"),
		Principal:     types.StringValue(scopedTestPrincipal),
		Permissions:   m,
		Replace:       types.BoolValue(true),
	}
}

func scopedTestPermissionsOf(t *testing.T, state tfsdk.State) map[string]string {
	t.Helper()
	var m types.Map
	require.False(t, state.GetAttribute(context.Background(), pathRoot("permissions"), &m).HasError())
	out := map[string]string{}
	require.False(t, m.ElementsAs(context.Background(), &out, false).HasError())
	return out
}

func TestScopedPermissions_Create_StateFromAPollThatWaitsForTheReadToCatchUp(t *testing.T) {
	scopedTestFastPolling(t, 5*time.Second)
	mk := scopedTestSetup(t)
	calls := 0
	mk.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ security.QueryAccessControlListsArgs) (*[]security.AccessControlList, error) {
			calls++
			if calls <= 3 { // the service still answers with the state from before the write
				return scopedTestACL(0, 0), nil
			}
			return scopedTestACL(1|8, 2), nil
		},
	).AnyTimes()
	var written *int
	mk.security.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args security.SetAccessControlEntriesArgs) (*[]security.AccessControlEntry, error) {
			written = &calls
			return &[]security.AccessControlEntry{}, nil
		},
	).Times(1)

	r, plan, state := scopedTestResource(t, mk.client)
	require.False(t, plan.Set(context.Background(), scopedTestModel(t, "", map[string]string{"View": "allow", "Administer": "allow", "Manage": "deny"})).HasError())
	resp := &resource.CreateResponse{State: state}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.NotNil(t, written)
	assert.Greater(t, calls, 3, "Create must keep polling while the read is stale")
	var id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), pathRoot("id"), &id).HasError())
	assert.Equal(t, "Environments/"+scopedTestProject+"/7/"+scopedTestPrincipal, id.ValueString())
}

func TestScopedPermissions_Create_ASingleMatchingReadIsNotTrusted(t *testing.T) {
	scopedTestFastPolling(t, 5*time.Second)
	mk := scopedTestSetup(t)
	calls := 0
	// replicas disagree: match, stale, match, match
	answers := []bool{true, false, true, true}
	mk.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ security.QueryAccessControlListsArgs) (*[]security.AccessControlList, error) {
			defer func() { calls++ }()
			// the first query belongs to the write itself (it loads the current ACL)
			if calls == 0 || (calls-1 < len(answers) && !answers[calls-1]) {
				return scopedTestACL(0, 0), nil
			}
			return scopedTestACL(1, 0), nil
		},
	).AnyTimes()
	mk.security.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlEntry{}, nil)

	r, plan, state := scopedTestResource(t, mk.client)
	require.False(t, plan.Set(context.Background(), scopedTestModel(t, "", map[string]string{"View": "allow"})).HasError())
	resp := &resource.CreateResponse{State: state}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.GreaterOrEqual(t, calls, 5, "the first matching read was followed by a stale one, so two more matches were needed")
}

func TestScopedPermissions_Update_PollTimeoutIsAClearError(t *testing.T) {
	scopedTestFastPolling(t, 30*time.Millisecond)
	mk := scopedTestSetup(t)
	// a fresh ACL per call: the write path edits the ACE it was handed in place
	mk.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ security.QueryAccessControlListsArgs) (*[]security.AccessControlList, error) {
			return scopedTestACL(0, 0), nil
		},
	).AnyTimes()
	mk.security.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlEntry{}, nil)

	r, plan, state := scopedTestResource(t, mk.client)
	require.False(t, plan.Set(context.Background(), scopedTestModel(t, "x", map[string]string{"View": "allow"})).HasError())
	resp := &resource.UpdateResponse{State: state}
	r.Update(context.Background(), resource.UpdateRequest{Plan: plan}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not read back as written")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "View wanted allow got notset")
}

func TestScopedPermissions_Create_WriteErrorIsReturned(t *testing.T) {
	mk := scopedTestSetup(t)
	mk.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(scopedTestACL(0, 0), nil).AnyTimes()
	mk.security.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))

	r, plan, state := scopedTestResource(t, mk.client)
	require.False(t, plan.Set(context.Background(), scopedTestModel(t, "", map[string]string{"View": "allow"})).HasError())
	resp := &resource.CreateResponse{State: state}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}

func scopedTestRead(t *testing.T, acls *[]security.AccessControlList, queryErr error, perms map[string]string) (*resource.ReadResponse, tfsdk.State) {
	t.Helper()
	mk := scopedTestSetup(t)
	mk.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(acls, queryErr).AnyTimes()
	r, _, state := scopedTestResource(t, mk.client)
	require.False(t, state.Set(context.Background(), scopedTestModel(t, "Environments/"+scopedTestProject+"/7/"+scopedTestPrincipal, perms)).HasError())
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	return resp, state
}

func TestScopedPermissions_Read_TracksOnlyDeclaredActions(t *testing.T) {
	resp, _ := scopedTestRead(t, scopedTestACL(1, 2), nil, map[string]string{"View": "notset", "Manage": "notset", "Administer": "deny"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, map[string]string{"View": "allow", "Manage": "deny", "Administer": "notset"}, scopedTestPermissionsOf(t, resp.State))
}

func TestScopedPermissions_Read_NoACLRemovesTheResource(t *testing.T) {
	resp, _ := scopedTestRead(t, &[]security.AccessControlList{}, nil, map[string]string{"View": "allow"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a scope without an ACL is gone")
}

func TestScopedPermissions_Read_OtherErrorIsReturnedNotTreatedAsGone(t *testing.T) {
	resp, _ := scopedTestRead(t, nil, errors.New("boom"), map[string]string{"View": "allow"})
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "an error must not drop the resource from state")
}

func TestScopedPermissions_Delete_ClearsDeclaredActionsAndSkipsAGoneScope(t *testing.T) {
	scopedTestFastPolling(t, 5*time.Second)
	// scope present: the actions are set back to notset
	mk := scopedTestSetup(t)
	cleared := false
	mk.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ security.QueryAccessControlListsArgs) (*[]security.AccessControlList, error) {
			if cleared {
				return scopedTestACL(0, 0), nil
			}
			return scopedTestACL(1, 0), nil
		},
	).AnyTimes()
	mk.security.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args security.SetAccessControlEntriesArgs) (*[]security.AccessControlEntry, error) {
			cleared = true
			return &[]security.AccessControlEntry{}, nil
		},
	).Times(1)
	r, _, state := scopedTestResource(t, mk.client)
	require.False(t, state.Set(context.Background(), scopedTestModel(t, "id", map[string]string{"View": "allow"})).HasError())
	resp := &resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, cleared)

	// scope gone: no write at all
	gone := scopedTestSetup(t)
	gone.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil).AnyTimes()
	r2, _, state2 := scopedTestResource(t, gone.client)
	require.False(t, state2.Set(context.Background(), scopedTestModel(t, "id", map[string]string{"View": "allow"})).HasError())
	resp2 := &resource.DeleteResponse{State: state2}
	r2.Delete(context.Background(), resource.DeleteRequest{State: state2}, resp2)
	require.False(t, resp2.Diagnostics.HasError(), "%v", resp2.Diagnostics)
}

func TestScopedPermissions_Import_ParsesTheIDAndRejectsMalformedOnes(t *testing.T) {
	mk := scopedTestSetup(t)
	r, _, state := scopedTestResource(t, mk.client)
	imp := r.(resource.ResourceWithImportState)

	resp := &resource.ImportStateResponse{State: state}
	imp.ImportState(context.Background(), resource.ImportStateRequest{ID: "Environments/" + scopedTestProject + "/7/" + scopedTestPrincipal}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var proj, env, principal types.String
	require.False(t, resp.State.GetAttribute(context.Background(), pathRoot("project_id"), &proj).HasError())
	require.False(t, resp.State.GetAttribute(context.Background(), pathRoot("environment_id"), &env).HasError())
	require.False(t, resp.State.GetAttribute(context.Background(), pathRoot("principal"), &principal).HasError())
	assert.Equal(t, scopedTestProject, proj.ValueString())
	assert.Equal(t, "7", env.ValueString())
	assert.Equal(t, scopedTestPrincipal, principal.ValueString())

	projectWide := &resource.ImportStateResponse{State: state}
	imp.ImportState(context.Background(), resource.ImportStateRequest{ID: "Environments/" + scopedTestProject + "/" + scopedTestPrincipal}, projectWide)
	require.False(t, projectWide.Diagnostics.HasError(), "%v", projectWide.Diagnostics)
	require.False(t, projectWide.State.GetAttribute(context.Background(), pathRoot("environment_id"), &env).HasError())
	assert.True(t, env.IsNull())

	for _, bad := range []string{"", "nope", "Environments/" + scopedTestPrincipal, "Environments/not-a-uuid/7/" + scopedTestPrincipal, "Environments/" + scopedTestProject + "/abc/" + scopedTestPrincipal, scopedTestProject + "/7/" + scopedTestPrincipal} {
		bad := bad
		r := &resource.ImportStateResponse{State: state}
		imp.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, r)
		assert.True(t, r.Diagnostics.HasError(), "import id %q must be rejected", bad)
	}
}

func TestScopedPermissionsSpecs_TokenAndParseAreInverse(t *testing.T) {
	const poolID, queueID, envID = "12", "345", "7"
	tg := "11111111-2222-3333-4444-555555555555"
	cases := []struct {
		name  string
		spec  scopedPermissionsSpec
		scope map[string]string
		token string
	}{
		{"environment project", environmentPermissionsSpec(), map[string]string{"project_id": scopedTestProject}, "Environments/" + scopedTestProject},
		{"environment one", environmentPermissionsSpec(), map[string]string{"project_id": scopedTestProject, "environment_id": envID}, "Environments/" + scopedTestProject + "/7"},
		{"agent pool", agentPoolPermissionsSpec(), map[string]string{"agent_pool_id": poolID}, "AgentPools/12"},
		{"agent queues of a project", agentPoolPermissionsSpec(), map[string]string{"project_id": scopedTestProject}, "AgentQueues/" + scopedTestProject},
		{"one agent queue", agentPoolPermissionsSpec(), map[string]string{"project_id": scopedTestProject, "queue_id": queueID}, "AgentQueues/" + scopedTestProject + "/345"},
		{"taskgroups of a project", taskGroupPermissionsSpec(), map[string]string{"project_id": scopedTestProject}, scopedTestProject},
		{"one taskgroup", taskGroupPermissionsSpec(), map[string]string{"project_id": scopedTestProject, "task_group_id": tg}, scopedTestProject + "/" + tg},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			token, err := c.spec.Token(c.scope)
			require.NoError(t, err)
			assert.Equal(t, c.token, token)
			back, err := c.spec.ParseToken(token)
			require.NoError(t, err)
			assert.Equal(t, c.scope, back)
		})
	}

	_, err := agentPoolPermissionsSpec().Token(map[string]string{})
	assert.Error(t, err, "an agent pool resource needs a pool or a project")
	_, err = environmentPermissionsSpec().Token(map[string]string{})
	assert.Error(t, err)
	_, err = agentPoolPermissionsSpec().ParseToken("Environments/1")
	assert.Error(t, err)
	_, err = taskGroupPermissionsSpec().ParseToken("a/b/c")
	assert.Error(t, err)
}

func TestScopedPermissions_SchemasValidateAndNamesAreStable(t *testing.T) {
	for _, tc := range []struct {
		r    resource.Resource
		name string
	}{
		{NewEnvironmentPermissionsResource(), "betterado_environment_permissions"},
		{NewAgentPoolPermissionsResource(), "betterado_agent_pool_permissions"},
		{NewTaskGroupPermissionsResource(), "betterado_taskgroup_permissions"},
	} {
		mr := &resource.MetadataResponse{}
		tc.r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, mr)
		assert.Equal(t, tc.name, mr.TypeName)
		sr := &resource.SchemaResponse{}
		tc.r.Schema(context.Background(), resource.SchemaRequest{}, sr)
		require.False(t, sr.Diagnostics.HasError())
		assert.False(t, sr.Schema.ValidateImplementation(context.Background()).HasError(), tc.name)
	}
}

func TestScopedPermissionsNormalise_RejectsAnUnknownValue(t *testing.T) {
	got, err := scopedPermissionsNormalise(map[string]string{"View": "Allow", "Manage": "DENY", "Administer": "notset"})
	require.NoError(t, err)
	assert.Len(t, got, 3)
	_, err = scopedPermissionsNormalise(map[string]string{"View": "maybe"})
	assert.Error(t, err)
}

func pathRoot(name string) path.Path { return path.Root(name) }
