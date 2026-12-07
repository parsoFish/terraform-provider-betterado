//go:build all || permissions

package permissions

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	wiqPermsTestDescriptor = "Microsoft.TeamFoundation.Identity;S-1-9-1551374245-1"
	wiqPermsTestGroup      = "vssgp.Uy0xLTktMTU1MTM3NDI0NS0x"
	wiqPermsTestProject    = "11111111-2222-3333-4444-555555555555"
	wiqPermsTestShared     = "aaaaaaaa-0000-0000-0000-000000000001"
	wiqPermsTestFolder     = "bbbbbbbb-0000-0000-0000-000000000002"
	wiqPermsTestFolderName = "Team"
	wiqPermsBitRead        = 1
	wiqPermsBitContribute  = 2
	wiqPermsBitDelete      = 4
)

func init() {
	// Keep the sync-loop unit tests fast.
	workitemqueryPermissionsPollInterval = time.Millisecond
}

type wiqPermsFakes struct {
	security *azdosdkmocks.MockSecurityClient
	wit      *azdosdkmocks.MockWorkitemtrackingClient
	client   *client.AggregatedClient
}

func wiqPermsUUID(s string) uuid.UUID { return uuid.MustParse(s) }

func wiqPermsStatusError(status int, message string) error {
	return azuredevops.WrappedError{StatusCode: &status, Message: converter.String(message)}
}

// wiqPermsQueryTree answers GetQuery for the hierarchy Shared Queries > Team.
func wiqPermsQueryTree(_ context.Context, args workitemtracking.GetQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
	shared := wiqPermsUUID(wiqPermsTestShared)
	folder := wiqPermsUUID(wiqPermsTestFolder)
	switch *args.Query {
	case "Shared Queries", wiqPermsTestShared:
		return &workitemtracking.QueryHierarchyItem{
			Id: &shared, Name: converter.String("Shared Queries"),
			Children: &[]workitemtracking.QueryHierarchyItem{{Id: &folder, Name: converter.String(wiqPermsTestFolderName)}},
		}, nil
	case wiqPermsTestFolderName, wiqPermsTestFolder:
		return &workitemtracking.QueryHierarchyItem{Id: &folder, Name: converter.String(wiqPermsTestFolderName)}, nil
	}
	return nil, wiqPermsStatusError(404, "query not found")
}

// newWiqPermsFakes wires mocks for the namespace definition, the identity lookup and
// the query hierarchy the token is derived from.
func newWiqPermsFakes(t *testing.T) *wiqPermsFakes {
	t.Helper()
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	ident := azdosdkmocks.NewMockIdentityClient(ctrl)
	wit := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)

	sec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).
		Return(&[]security.SecurityNamespaceDescription{{Actions: &[]security.ActionDefinition{
			{Name: converter.String("Read"), Bit: converter.Int(wiqPermsBitRead)},
			{Name: converter.String("Contribute"), Bit: converter.Int(wiqPermsBitContribute)},
			{Name: converter.String("Delete"), Bit: converter.Int(wiqPermsBitDelete)},
		}}}, nil).AnyTimes()
	ident.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).
		Return(&[]identity.Identity{{
			Descriptor:        converter.String(wiqPermsTestDescriptor),
			SubjectDescriptor: converter.String(wiqPermsTestGroup),
		}}, nil).AnyTimes()
	wit.EXPECT().GetQuery(gomock.Any(), gomock.Any()).DoAndReturn(wiqPermsQueryTree).AnyTimes()

	return &wiqPermsFakes{
		security: sec,
		wit:      wit,
		client: &client.AggregatedClient{
			Ctx:                    context.Background(),
			SecurityClient:         sec,
			IdentityClient:         ident,
			WorkItemTrackingClient: wit,
		},
	}
}

// wiqPermsACL builds the ACL the service returns for the test principal.
func wiqPermsACL(allow, deny int, ext *security.AceExtendedInformation, inherit bool) *[]security.AccessControlList {
	return &[]security.AccessControlList{{
		InheritPermissions: &inherit,
		AcesDictionary: &map[string]security.AccessControlEntry{
			wiqPermsTestDescriptor: {
				Descriptor:   converter.String(wiqPermsTestDescriptor),
				Allow:        &allow,
				Deny:         &deny,
				ExtendedInfo: ext,
			},
		},
	}}
}

func wiqPermsTestToken() string {
	return "$/" + wiqPermsTestProject + "/" + wiqPermsTestShared + "/" + wiqPermsTestFolder
}

func wiqPermsTestNamespace(t *testing.T, f *wiqPermsFakes) *securityhelper.SecurityNamespace {
	t.Helper()
	sn, err := newWorkItemQueryPermissionsNamespaceForToken(f.client, wiqPermsTestToken())
	require.NoError(t, err)
	return sn
}

func TestWorkItemQueryPermissions_splitIDSplitsAtTheLastSlash(t *testing.T) {
	token, principal, err := workitemqueryPermissionsSplitID(wiqPermsTestToken() + "/" + wiqPermsTestGroup)
	require.NoError(t, err)
	assert.Equal(t, wiqPermsTestToken(), token)
	assert.Equal(t, wiqPermsTestGroup, principal)

	for _, bad := range []string{"", "no-slash", "$/", "$/" + wiqPermsTestProject + "/", "proj/group"} {
		_, _, err := workitemqueryPermissionsSplitID(bad)
		assert.Error(t, err, "ID %q", bad)
	}
}

func TestWorkItemQueryPermissions_parseImportID(t *testing.T) {
	root, err := workitemqueryPermissionsParseImportID(wiqPermsTestProject + "/" + wiqPermsTestGroup)
	require.NoError(t, err)
	assert.Equal(t, wiqPermsTestProject, root.ProjectID)
	assert.Equal(t, wiqPermsTestGroup, root.Principal)
	assert.Empty(t, root.Segments)
	assert.False(t, root.FromToken)

	nested, err := workitemqueryPermissionsParseImportID(wiqPermsTestProject + "/Team/Sub/" + wiqPermsTestGroup)
	require.NoError(t, err)
	assert.Equal(t, []string{"Team", "Sub"}, nested.Segments)

	token, err := workitemqueryPermissionsParseImportID(wiqPermsTestToken() + "/" + wiqPermsTestGroup)
	require.NoError(t, err)
	assert.True(t, token.FromToken)
	assert.Equal(t, []string{wiqPermsTestShared, wiqPermsTestFolder}, token.Segments)

	for _, bad := range []string{"", wiqPermsTestProject, "not-a-uuid/" + wiqPermsTestGroup, wiqPermsTestProject + "//" + wiqPermsTestGroup, wiqPermsTestProject + "/ "} {
		_, err := workitemqueryPermissionsParseImportID(bad)
		assert.Error(t, err, "ID %q", bad)
	}
}

func TestWorkItemQueryPermissions_keepCasePreservesTheConfiguredSpelling(t *testing.T) {
	got := workitemqueryPermissionsKeepCase(
		map[string]string{"Read": "Allow", "Contribute": "DENY", "Delete": "allow"},
		map[string]string{"Read": "allow", "Contribute": "allow", "Delete": "allow", "Other": "deny"},
	)
	assert.Equal(t, map[string]string{"Read": "Allow", "Contribute": "allow", "Delete": "allow"}, got,
		"same value in another case keeps the configured spelling; a different value is reported; unmanaged actions are left out")
}

func TestWorkItemQueryPermissions_permissionsValidator(t *testing.T) {
	var resp resource.SchemaResponse
	NewWorkItemQueryPermissionsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	validate := func(values map[string]attr.Value) bool {
		return wiqPermsRunPermissionsValidators(t, resp, types.MapValueMust(types.StringType, values))
	}
	for _, ok := range []string{"allow", "Allow", "DENY", "NotSet", "notset"} {
		assert.True(t, validate(map[string]attr.Value{"Read": types.StringValue(ok)}), "%q must be accepted", ok)
	}
	for _, bad := range []string{"", "permit", "allowed", "inherited"} {
		assert.False(t, validate(map[string]attr.Value{"Read": types.StringValue(bad)}), "%q must be rejected", bad)
	}
}

// wiqPermsRunPermissionsValidators reports whether the schema's validators accept the map.
func wiqPermsRunPermissionsValidators(t *testing.T, resp resource.SchemaResponse, value types.Map) bool {
	t.Helper()
	attribute, ok := resp.Schema.Attributes["permissions"].(rschema.MapAttribute)
	require.True(t, ok, "permissions must be a map attribute")
	for _, v := range attribute.Validators {
		var out validator.MapResponse
		v.ValidateMap(context.Background(), validator.MapRequest{Path: path.Root("permissions"), ConfigValue: value}, &out)
		if out.Diagnostics.HasError() {
			return false
		}
	}
	return true
}

func TestWorkItemQueryPermissions_waitSurvivesAStaleRead(t *testing.T) {
	f := newWiqPermsFakes(t)
	gomock.InOrder(
		// the write is not visible yet
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(wiqPermsACL(0, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(wiqPermsACL(wiqPermsBitRead, wiqPermsBitContribute, nil, true), nil),
	)
	want := map[string]string{"Read": "allow", "Contribute": "deny"}

	ace, err := workitemqueryPermissionsWait(context.Background(), f.client, wiqPermsTestNamespace(t, f),
		wiqPermsTestGroup, want, false, time.Second, time.Millisecond)

	require.NoError(t, err)
	assert.Equal(t, "allow", ace.Explicit["Read"])
}

func TestWorkItemQueryPermissions_waitFailsWhenTheServiceNeverConverges(t *testing.T) {
	f := newWiqPermsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(wiqPermsACL(0, 0, nil, true), nil).AnyTimes()

	_, err := workitemqueryPermissionsWait(context.Background(), f.client, wiqPermsTestNamespace(t, f),
		wiqPermsTestGroup, map[string]string{"Read": "allow"}, false, 30*time.Millisecond, time.Millisecond)

	require.Error(t, err, "a deadline that passes must fail, not report success")
	assert.Contains(t, err.Error(), "timed out")
	assert.Contains(t, err.Error(), "Read")
}

func TestWorkItemQueryPermissions_waitHonoursACancelledContext(t *testing.T) {
	f := newWiqPermsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(wiqPermsACL(0, 0, nil, true), nil).AnyTimes()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := workitemqueryPermissionsWait(ctx, f.client, wiqPermsTestNamespace(t, f), wiqPermsTestGroup,
		map[string]string{"Read": "allow"}, false, time.Minute, time.Millisecond)

	require.Error(t, err)
}

func TestWorkItemQueryPermissions_waitForAReplaceSeesUnmanagedBitsDropped(t *testing.T) {
	f := newWiqPermsFakes(t)
	gomock.InOrder(
		// the named permission is set, the unmanaged Delete has not been cleared yet
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(wiqPermsACL(wiqPermsBitRead|wiqPermsBitDelete, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(wiqPermsACL(wiqPermsBitRead, 0, nil, true), nil),
	)

	ace, err := workitemqueryPermissionsWait(context.Background(), f.client, wiqPermsTestNamespace(t, f),
		wiqPermsTestGroup, map[string]string{"Read": "allow"}, true, time.Second, time.Millisecond)

	require.NoError(t, err)
	assert.Equal(t, "notset", ace.Explicit["Delete"])
}

// wiqPermsCaptureWrite records the ACE the next SetAccessControlEntries call posts.
func wiqPermsCaptureWrite(f *wiqPermsFakes, posted *security.AccessControlEntry, merge *bool) {
	f.security.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args security.SetAccessControlEntriesArgs) (*[]security.AccessControlEntry, error) {
			container := args.Container.(struct {
				Token                *string                        `json:"token,omitempty"`
				Merge                *bool                          `json:"merge,omitempty"`
				AccessControlEntries *[]security.AccessControlEntry `json:"accessControlEntries,omitempty"`
			})
			*posted = (*container.AccessControlEntries)[0]
			*merge = *container.Merge
			return &[]security.AccessControlEntry{}, nil
		})
}

func wiqPermsPlannedModel(replace bool, perms map[string]string) workitemqueryPermissionsModel {
	values := map[string]attr.Value{}
	for k, v := range perms {
		values[k] = types.StringValue(v)
	}
	return workitemqueryPermissionsModel{
		ID:          types.StringUnknown(),
		ProjectID:   types.StringValue(wiqPermsTestProject),
		Path:        types.StringValue(wiqPermsTestFolderName),
		Principal:   types.StringValue(wiqPermsTestGroup),
		Replace:     types.BoolValue(replace),
		Permissions: types.MapValueMust(types.StringType, values),
		Timeouts:    workitemqueryPermissionsNullTimeouts(),
	}
}

// replace = true must clear what the ACE holds beyond the configured permissions,
// replace = false must keep it.
func TestWorkItemQueryPermissions_replaceDropsPermissionsTheConfigDoesNotName(t *testing.T) {
	for _, tc := range []struct {
		name      string
		replace   bool
		wantAllow int
		wantMerge bool
	}{
		// Delete is allowed on the ACE and not named by the config.
		{"replace drops it", true, wiqPermsBitRead, false},
		{"merge keeps it", false, wiqPermsBitRead | wiqPermsBitDelete, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newWiqPermsFakes(t)
			var posted security.AccessControlEntry
			var merge bool
			wiqPermsCaptureWrite(f, &posted, &merge)
			gomock.InOrder(
				// the pre-write lookup, then the sync poll
				f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(wiqPermsACL(wiqPermsBitDelete, 0, nil, true), nil),
				f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(wiqPermsACL(tc.wantAllow, 0, nil, true), nil),
			)
			r := &workitemqueryPermissionsFrameworkResource{client: f.client}
			model := wiqPermsPlannedModel(tc.replace, map[string]string{"Read": "Allow"})

			err := r.applyPermissions(context.Background(), &model, time.Second)

			require.NoError(t, err)
			assert.Equal(t, tc.wantAllow, *posted.Allow)
			assert.Equal(t, tc.wantMerge, merge)
			assert.Equal(t, wiqPermsTestToken()+"/"+wiqPermsTestGroup, model.ID.ValueString())
			assert.True(t, model.InheritPermissions.ValueBool())
			assert.Equal(t, types.StringValue("Allow"), model.Permissions.Elements()["Read"], "the planned value is what state keeps")
		})
	}
}

func wiqPermsTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewWorkItemQueryPermissionsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func wiqPermsTestResource(t *testing.T, c *client.AggregatedClient) resource.Resource {
	t.Helper()
	r := NewWorkItemQueryPermissionsResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{ProviderData: c}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return r
}

func wiqPermsStateOf(t *testing.T, model workitemqueryPermissionsModel) tfsdk.State {
	t.Helper()
	sch := wiqPermsTestSchema(t).Schema
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &model).HasError())
	return state
}

func wiqPermsStoredModel() workitemqueryPermissionsModel {
	return workitemqueryPermissionsModel{
		ID:                   types.StringValue(wiqPermsTestToken() + "/" + wiqPermsTestGroup),
		ProjectID:            types.StringValue(wiqPermsTestProject),
		Path:                 types.StringValue(wiqPermsTestFolderName),
		Principal:            types.StringValue(wiqPermsTestGroup),
		Replace:              types.BoolValue(true),
		Permissions:          types.MapValueMust(types.StringType, map[string]attr.Value{"Read": types.StringValue("allow")}),
		Timeouts:             workitemqueryPermissionsNullTimeouts(),
		InheritPermissions:   types.BoolValue(true),
		EffectivePermissions: types.MapNull(types.StringType),
		InheritedPermissions: types.MapNull(types.StringType),
	}
}

// wiqPermsDeletedParent answers every lookup of the folder with a 404, as the service
// does once the folder is deleted, and still serves the rest of the hierarchy.
func wiqPermsDeletedParent(f *wiqPermsFakes, ctrl *gomock.Controller) {
	wit := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	wit.EXPECT().GetQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, args workitemtracking.GetQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			if *args.Query == wiqPermsTestFolder {
				return nil, wiqPermsStatusError(404, "TF401243: the query does not exist")
			}
			return wiqPermsQueryTree(ctx, args)
		},
	).AnyTimes()
	f.client.WorkItemTrackingClient = wit
}

// The parent query was deleted outside Terraform: Read must drop the resource from
// state, using the token the ID carries and not a lookup of the path (which would fail).
func TestWorkItemQueryPermissions_readRemovesTheResourceWhenTheQueryIsGone(t *testing.T) {
	f := newWiqPermsFakes(t)
	wiqPermsDeletedParent(f, gomock.NewController(t))
	r := wiqPermsTestResource(t, f.client)
	state := wiqPermsStateOf(t, wiqPermsStoredModel())

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "the resource must be removed from state")
}

func TestWorkItemQueryPermissions_readRemovesTheResourceWhenTheQueryIsSoftDeleted(t *testing.T) {
	ctrl := gomock.NewController(t)
	f := newWiqPermsFakes(t)
	wit := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	folder := wiqPermsUUID(wiqPermsTestFolder)
	wit.EXPECT().GetQuery(gomock.Any(), gomock.Any()).
		Return(&workitemtracking.QueryHierarchyItem{Id: &folder, IsDeleted: converter.Bool(true)}, nil).AnyTimes()
	f.client.WorkItemTrackingClient = wit
	r := wiqPermsTestResource(t, f.client)
	state := wiqPermsStateOf(t, wiqPermsStoredModel())

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull())
}

func TestWorkItemQueryPermissions_readReturnsOtherLookupErrors(t *testing.T) {
	ctrl := gomock.NewController(t)
	f := newWiqPermsFakes(t)
	wit := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	wit.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(nil, wiqPermsStatusError(500, "boom")).AnyTimes()
	f.client.WorkItemTrackingClient = wit
	r := wiqPermsTestResource(t, f.client)
	state := wiqPermsStateOf(t, wiqPermsStoredModel())

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	assert.True(t, resp.Diagnostics.HasError(), "only a 404 means gone")
	assert.False(t, resp.State.Raw.IsNull())
}

func TestWorkItemQueryPermissions_deleteSucceedsWithoutAWriteWhenTheQueryIsGone(t *testing.T) {
	f := newWiqPermsFakes(t) // no SetAccessControlEntries expected: a write would fail the test
	wiqPermsDeletedParent(f, gomock.NewController(t))
	r := wiqPermsTestResource(t, f.client)
	state := wiqPermsStateOf(t, wiqPermsStoredModel())

	resp := resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestWorkItemQueryPermissions_deleteResetsTheManagedPermissions(t *testing.T) {
	f := newWiqPermsFakes(t)
	var posted security.AccessControlEntry
	var merge bool
	wiqPermsCaptureWrite(f, &posted, &merge)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(wiqPermsACL(wiqPermsBitRead|wiqPermsBitDelete, 0, nil, true), nil).AnyTimes()
	r := wiqPermsTestResource(t, f.client)
	state := wiqPermsStateOf(t, wiqPermsStoredModel())

	resp := resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, wiqPermsBitDelete, *posted.Allow, "only the managed Read bit is cleared")
	assert.False(t, merge)
}

func TestWorkItemQueryPermissions_readFillsTheComputedACLDetails(t *testing.T) {
	f := newWiqPermsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(wiqPermsBitRead | wiqPermsBitDelete),
		EffectiveDeny:  converter.Int(wiqPermsBitContribute),
		InheritedAllow: converter.Int(wiqPermsBitDelete),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(wiqPermsACL(wiqPermsBitRead, 0, ext, false), nil)
	r := wiqPermsTestResource(t, f.client)
	stored := wiqPermsStoredModel()
	stored.Permissions = types.MapValueMust(types.StringType, map[string]attr.Value{"Read": types.StringValue("Allow")})
	state := wiqPermsStateOf(t, stored)

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model workitemqueryPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.False(t, model.InheritPermissions.ValueBool())
	assert.Equal(t, types.StringValue("Allow"), model.Permissions.Elements()["Read"], "the configured letter case is kept, so no diff")
	assert.Equal(t, types.StringValue("deny"), model.EffectivePermissions.Elements()["Contribute"])
	assert.Equal(t, types.StringValue("allow"), model.EffectivePermissions.Elements()["Delete"])
	assert.Equal(t, types.StringValue("allow"), model.InheritedPermissions.Elements()["Delete"])
	assert.Equal(t, types.StringValue("notset"), model.InheritedPermissions.Elements()["Read"])
}

// A managed permission that is "notset" leaves no entry on the token at all; the
// resource must read as notset, not as a permission that vanished.
func TestWorkItemQueryPermissions_readReportsNotSetForAnACLWithoutAnEntry(t *testing.T) {
	f := newWiqPermsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(&[]security.AccessControlList{}, nil)
	r := wiqPermsTestResource(t, f.client)
	stored := wiqPermsStoredModel()
	stored.Permissions = types.MapValueMust(types.StringType, map[string]attr.Value{"Read": types.StringValue("notset")})
	state := wiqPermsStateOf(t, stored)

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model workitemqueryPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, types.StringValue("notset"), model.Permissions.Elements()["Read"])
	assert.True(t, model.InheritPermissions.IsNull())
}

func TestWorkItemQueryPermissions_readRemovesTheResourceWhenThePrincipalIsGone(t *testing.T) {
	ctrl := gomock.NewController(t)
	f := newWiqPermsFakes(t)
	ident := azdosdkmocks.NewMockIdentityClient(ctrl)
	ident.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{}, nil)
	f.client.IdentityClient = ident
	r := wiqPermsTestResource(t, f.client)
	state := wiqPermsStateOf(t, wiqPermsStoredModel())

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull())
}

func wiqPermsImport(t *testing.T, f *wiqPermsFakes, id string) (resource.ImportStateResponse, workitemqueryPermissionsModel) {
	t.Helper()
	sch := wiqPermsTestSchema(t).Schema
	resp := resource.ImportStateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}}
	wiqPermsTestResource(t, f.client).(resource.ResourceWithImportState).
		ImportState(context.Background(), resource.ImportStateRequest{ID: id}, &resp)
	var model workitemqueryPermissionsModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &model).HasError())
	}
	return resp, model
}

// Import adopts every bit the entry sets, from either ID form.
func TestWorkItemQueryPermissions_importAdoptsTheEntry(t *testing.T) {
	for _, tc := range []struct {
		name, id, wantPath string
	}{
		{"friendly form", wiqPermsTestProject + "/" + wiqPermsTestFolderName + "/" + wiqPermsTestGroup, wiqPermsTestFolderName},
		{"resource ID", wiqPermsTestToken() + "/" + wiqPermsTestGroup, wiqPermsTestFolderName},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newWiqPermsFakes(t)
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
				Return(wiqPermsACL(wiqPermsBitRead, wiqPermsBitDelete, nil, true), nil)

			resp, model := wiqPermsImport(t, f, tc.id)

			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, wiqPermsTestToken()+"/"+wiqPermsTestGroup, model.ID.ValueString())
			assert.Equal(t, wiqPermsTestProject, model.ProjectID.ValueString())
			assert.Equal(t, tc.wantPath, model.Path.ValueString())
			assert.Equal(t, wiqPermsTestGroup, model.Principal.ValueString())
			assert.True(t, model.Replace.ValueBool())
			assert.Equal(t, map[string]attr.Value{"Read": types.StringValue("allow"), "Delete": types.StringValue("deny")}, model.Permissions.Elements(),
				"bits the entry sets are adopted; Contribute is not set and is left out")
		})
	}
}

func TestWorkItemQueryPermissions_importOfTheQueryRootAndOfSharedQueries(t *testing.T) {
	f := newWiqPermsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(wiqPermsACL(wiqPermsBitRead, 0, nil, true), nil).Times(2)

	_, root := wiqPermsImport(t, f, wiqPermsTestProject+"/"+wiqPermsTestGroup)
	assert.Equal(t, "$/"+wiqPermsTestProject+"/"+wiqPermsTestGroup, root.ID.ValueString())
	assert.True(t, root.Path.IsNull(), "the project's query root has no path")

	_, shared := wiqPermsImport(t, f, "$/"+wiqPermsTestProject+"/"+wiqPermsTestShared+"/"+wiqPermsTestGroup)
	assert.Equal(t, "/", shared.Path.ValueString(), "a token that ends at Shared Queries is the path \"/\"")
}

func TestWorkItemQueryPermissions_importRejectsBadIDsAndUnknownPrincipals(t *testing.T) {
	f := newWiqPermsFakes(t)
	resp, _ := wiqPermsImport(t, f, "not-an-id")
	assert.True(t, resp.Diagnostics.HasError())

	ctrl := gomock.NewController(t)
	ident := azdosdkmocks.NewMockIdentityClient(ctrl)
	ident.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{}, nil)
	f.client.IdentityClient = ident
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Times(0)
	resp, _ = wiqPermsImport(t, f, wiqPermsTestProject+"/"+wiqPermsTestGroup)
	assert.True(t, resp.Diagnostics.HasError(), "a principal the service does not know cannot be imported")
}
