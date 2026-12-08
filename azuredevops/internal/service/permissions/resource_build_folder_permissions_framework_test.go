//go:build all || permissions

package permissions

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

type buildFolderPermissionsModel struct {
	ID                   types.String   `tfsdk:"id"`
	ProjectID            types.String   `tfsdk:"project_id"`
	Path                 types.String   `tfsdk:"path"`
	Principal            types.String   `tfsdk:"principal"`
	Permissions          types.Map      `tfsdk:"permissions"`
	Replace              types.Bool     `tfsdk:"replace"`
	InheritPermissions   types.Bool     `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map      `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map      `tfsdk:"inherited_permissions"`
	Timeouts             timeouts.Value `tfsdk:"timeouts"`
}

type buildFolderPermissionsDataModel struct {
	ID                   types.String `tfsdk:"id"`
	ProjectID            types.String `tfsdk:"project_id"`
	Path                 types.String `tfsdk:"path"`
	Principal            types.String `tfsdk:"principal"`
	Permissions          types.Map    `tfsdk:"permissions"`
	InheritPermissions   types.Bool   `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map    `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map    `tfsdk:"inherited_permissions"`
}

const (
	buildFolderPermissionsTestProject    = "11111111-2222-3333-4444-555555555555"
	buildFolderPermissionsTestDescriptor = "Microsoft.TeamFoundation.Identity;S-1-9-1551374245-1"
	buildFolderPermissionsTestGroup      = "vssgp.Uy0xLTktMTIzNDU2"
	buildFolderPermissionsBitView        = 1
	buildFolderPermissionsBitQueue       = 2
	buildFolderPermissionsBitDelete      = 4
)

func init() {
	// Keep the sync-loop unit tests fast.
	aclPermissionsPollInterval = time.Millisecond
}

type buildFolderPermissionsFakes struct {
	security *azdosdkmocks.MockSecurityClient
	build    *azdosdkmocks.MockBuildClient
	client   *client.AggregatedClient
}

// newBuildFolderPermissionsFakes wires mocks for the namespace definition, the
// identity lookup and the build folder lookup; the ACL answers are scripted per test.
func newBuildFolderPermissionsFakes(t *testing.T) *buildFolderPermissionsFakes {
	t.Helper()
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	ident := azdosdkmocks.NewMockIdentityClient(ctrl)
	bld := azdosdkmocks.NewMockBuildClient(ctrl)

	sec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).
		Return(&[]security.SecurityNamespaceDescription{{Actions: &[]security.ActionDefinition{
			{Name: converter.String("ViewBuilds"), Bit: converter.Int(buildFolderPermissionsBitView)},
			{Name: converter.String("QueueBuilds"), Bit: converter.Int(buildFolderPermissionsBitQueue)},
			{Name: converter.String("DeleteBuilds"), Bit: converter.Int(buildFolderPermissionsBitDelete)},
		}}}, nil).AnyTimes()
	ident.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).
		Return(&[]identity.Identity{{
			Descriptor:        converter.String(buildFolderPermissionsTestDescriptor),
			SubjectDescriptor: converter.String(buildFolderPermissionsTestGroup),
		}}, nil).AnyTimes()

	return &buildFolderPermissionsFakes{
		security: sec,
		build:    bld,
		client: &client.AggregatedClient{
			Ctx:            context.Background(),
			SecurityClient: sec,
			IdentityClient: ident,
			BuildClient:    bld,
		},
	}
}

// buildFolderPermissionsFolders is what GetFolders returns for the given folder paths.
func buildFolderPermissionsFolders(paths ...string) *[]build.Folder {
	folders := make([]build.Folder, 0, len(paths))
	for _, p := range paths {
		folders = append(folders, build.Folder{Path: converter.String(p)})
	}
	return &folders
}

// buildFolderPermissionsACL builds the ACL the service returns for the test principal.
func buildFolderPermissionsACL(allow, deny int, ext *security.AceExtendedInformation, inherit bool) *[]security.AccessControlList {
	return &[]security.AccessControlList{{
		InheritPermissions: &inherit,
		AcesDictionary: &map[string]security.AccessControlEntry{
			buildFolderPermissionsTestDescriptor: {
				Descriptor:   converter.String(buildFolderPermissionsTestDescriptor),
				Allow:        &allow,
				Deny:         &deny,
				ExtendedInfo: ext,
			},
		},
	}}
}

func buildFolderPermissionsTestNamespace(t *testing.T, f *buildFolderPermissionsFakes) *securityhelper.SecurityNamespace {
	t.Helper()
	sn, err := newBuildFolderPermissionsNamespaceForToken(f.client, buildFolderPermissionsTestProject+"/dir1")
	require.NoError(t, err)
	return sn
}

func TestBuildFolderPermissions_tokens(t *testing.T) {
	assert.Equal(t, buildFolderPermissionsTestProject, buildFolderPermissionsToken(buildFolderPermissionsTestProject, `\`))
	assert.Equal(t, buildFolderPermissionsTestProject+"/dir1", buildFolderPermissionsToken(buildFolderPermissionsTestProject, `\dir1`))
	assert.Equal(t, buildFolderPermissionsTestProject+"/a/b", buildFolderPermissionsToken(buildFolderPermissionsTestProject, `\a\b\`))

	project, folder, err := buildFolderPermissionsPathFromToken(buildFolderPermissionsTestProject)
	require.NoError(t, err)
	assert.Equal(t, buildFolderPermissionsTestProject, project)
	assert.Equal(t, `\`, folder)

	_, folder, err = buildFolderPermissionsPathFromToken(buildFolderPermissionsTestProject + "/a/b")
	require.NoError(t, err)
	assert.Equal(t, `\a\b`, folder)

	_, _, err = buildFolderPermissionsPathFromToken("not-a-uuid/a")
	assert.Error(t, err)
}

func TestBuildFolderPermissions_parseID(t *testing.T) {
	token, principal, err := parseBuildFolderPermissionsID(buildFolderPermissionsTestProject + "/a/b/" + buildFolderPermissionsTestGroup)
	require.NoError(t, err)
	assert.Equal(t, buildFolderPermissionsTestProject+"/a/b", token)
	assert.Equal(t, buildFolderPermissionsTestGroup, principal)

	for _, id := range []string{"", "nogroup", "/x", "token/"} {
		_, _, err := parseBuildFolderPermissionsID(id)
		assert.Error(t, err, "id %q", id)
	}
}

func TestBuildFolderPermissions_folderLookup(t *testing.T) {
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
	for _, tc := range []struct {
		name      string
		folders   *[]build.Folder
		err       error
		path      string
		wantToken string
		wantGone  bool
		wantErr   bool
	}{
		{name: "the folder", folders: buildFolderPermissionsFolders(`\dir1`), path: `\dir1`, wantToken: buildFolderPermissionsTestProject + "/dir1"},
		{name: "the folder, not its children", folders: buildFolderPermissionsFolders(`\dir1\child`, `\dir1`), path: `\dir1`, wantToken: buildFolderPermissionsTestProject + "/dir1"},
		{name: "letter case and separators do not matter", folders: buildFolderPermissionsFolders(`\Dir1`), path: `dir1\`, wantToken: buildFolderPermissionsTestProject + "/Dir1"},
		{name: "the root", folders: buildFolderPermissionsFolders(`\`, `\dir1`), path: `\`, wantToken: buildFolderPermissionsTestProject},
		{name: "no folder", folders: buildFolderPermissionsFolders(), path: `\dir1`, wantGone: true},
		{name: "only the children", folders: buildFolderPermissionsFolders(`\dir1\child`), path: `\dir1`, wantGone: true},
		{name: "404", err: notFound, path: `\dir1`, wantGone: true},
		{name: "another error is not 'gone'", err: errors.New("boom"), path: `\dir1`, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newBuildFolderPermissionsFakes(t)
			f.build.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(tc.folders, tc.err)

			token, err := resolveBuildFolderPermissionsToken(context.Background(), f.client, buildFolderPermissionsTestProject, tc.path)

			switch {
			case tc.wantGone:
				assert.ErrorIs(t, err, errBuildFolderPermissionsFolderGone)
			case tc.wantErr:
				require.Error(t, err)
				assert.NotErrorIs(t, err, errBuildFolderPermissionsFolderGone)
			default:
				require.NoError(t, err)
				assert.Equal(t, tc.wantToken, token)
			}
		})
	}
}

func TestBuildFolderPermissions_waitSurvivesAStaleRead(t *testing.T) {
	f := newBuildFolderPermissionsFakes(t)
	gomock.InOrder(
		// the write is not visible yet
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(buildFolderPermissionsACL(0, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(buildFolderPermissionsACL(buildFolderPermissionsBitView, buildFolderPermissionsBitDelete, nil, true), nil),
	)
	want := map[securityhelper.ActionName]securityhelper.PermissionType{
		"ViewBuilds":   securityhelper.PermissionTypeValues.Allow,
		"DeleteBuilds": securityhelper.PermissionTypeValues.Deny,
	}

	details, err := aclPermissionsWait(context.Background(), buildFolderPermissionsTestNamespace(t, f),
		buildFolderPermissionsTestGroup, want, false, time.Second, time.Millisecond, buildFolderPermissionsSpec().Wait)

	require.NoError(t, err)
	assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Explicit["ViewBuilds"])
}

func TestBuildFolderPermissions_waitFailsWhenTheServiceNeverConverges(t *testing.T) {
	f := newBuildFolderPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(buildFolderPermissionsACL(0, 0, nil, true), nil).AnyTimes()
	want := map[securityhelper.ActionName]securityhelper.PermissionType{
		"ViewBuilds": securityhelper.PermissionTypeValues.Allow,
	}

	_, err := aclPermissionsWait(context.Background(), buildFolderPermissionsTestNamespace(t, f),
		buildFolderPermissionsTestGroup, want, false, 30*time.Millisecond, time.Millisecond, buildFolderPermissionsSpec().Wait)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "timed out")
	assert.Contains(t, err.Error(), "ViewBuilds")
}

func TestBuildFolderPermissions_waitHonoursACancelledContext(t *testing.T) {
	f := newBuildFolderPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(buildFolderPermissionsACL(0, 0, nil, true), nil).AnyTimes()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := aclPermissionsWait(ctx, buildFolderPermissionsTestNamespace(t, f), buildFolderPermissionsTestGroup,
		map[securityhelper.ActionName]securityhelper.PermissionType{"ViewBuilds": securityhelper.PermissionTypeValues.Allow},
		false, time.Minute, time.Millisecond, buildFolderPermissionsSpec().Wait)

	require.ErrorIs(t, err, context.Canceled)
}

func TestBuildFolderPermissions_waitForAReplaceSeesUnmanagedBitsDropped(t *testing.T) {
	f := newBuildFolderPermissionsFakes(t)
	gomock.InOrder(
		// the named permission is already set, the unmanaged DeleteBuilds has not been cleared yet
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(buildFolderPermissionsACL(buildFolderPermissionsBitView|buildFolderPermissionsBitDelete, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(buildFolderPermissionsACL(buildFolderPermissionsBitView, 0, nil, true), nil),
	)
	want := map[securityhelper.ActionName]securityhelper.PermissionType{"ViewBuilds": securityhelper.PermissionTypeValues.Allow}

	details, err := aclPermissionsWait(context.Background(), buildFolderPermissionsTestNamespace(t, f),
		buildFolderPermissionsTestGroup, want, true, time.Second, time.Millisecond, buildFolderPermissionsSpec().Wait)

	require.NoError(t, err)
	assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, details.Explicit["DeleteBuilds"])
}

// buildFolderPermissionsCaptureWrite records the ACE the next SetAccessControlEntries call posts.
func buildFolderPermissionsCaptureWrite(f *buildFolderPermissionsFakes, posted *security.AccessControlEntry, merge *bool) {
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

func TestBuildFolderPermissions_replaceDropsPermissionsTheConfigDoesNotName(t *testing.T) {
	for _, tc := range []struct {
		name          string
		replace       bool
		dropUnmanaged bool
		wantAllow     int
		wantMerge     bool
	}{
		// DeleteBuilds is set on the ACE and not named by the config.
		{"replace drops it", true, true, buildFolderPermissionsBitView, false},
		{"replace without drop keeps it", true, false, buildFolderPermissionsBitView | buildFolderPermissionsBitDelete, false},
		{"merge keeps it", false, true, buildFolderPermissionsBitView | buildFolderPermissionsBitDelete, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newBuildFolderPermissionsFakes(t)
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
				Return(buildFolderPermissionsACL(buildFolderPermissionsBitDelete, 0, nil, true), nil)
			var posted security.AccessControlEntry
			var merge bool
			buildFolderPermissionsCaptureWrite(f, &posted, &merge)

			err := buildFolderPermissionsTestNamespace(t, f).SetPrincipalPermissions(&[]securityhelper.SetPrincipalPermission{{
				Replace:       tc.replace,
				DropUnmanaged: tc.dropUnmanaged,
				PrincipalPermission: securityhelper.PrincipalPermission{
					SubjectDescriptor: buildFolderPermissionsTestGroup,
					Permissions:       map[securityhelper.ActionName]securityhelper.PermissionType{"ViewBuilds": securityhelper.PermissionTypeValues.Allow},
				},
			}})

			require.NoError(t, err)
			assert.Equal(t, tc.wantAllow, *posted.Allow)
			assert.Equal(t, tc.wantMerge, merge)
		})
	}
}

func buildFolderPermissionsTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewBuildFolderPermissionsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func buildFolderPermissionsTestResource(t *testing.T, c *client.AggregatedClient) resource.Resource {
	t.Helper()
	r := NewBuildFolderPermissionsResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{ProviderData: c}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return r
}

// buildFolderPermissionsTestState is a state holding the permissions of the test group on \dir1.
func buildFolderPermissionsTestState(t *testing.T, perms map[string]string) tfsdk.State {
	t.Helper()
	sch := buildFolderPermissionsTestSchema(t).Schema
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	permMap, diags := types.MapValueFrom(context.Background(), types.StringType, perms)
	require.False(t, diags.HasError())
	model := buildFolderPermissionsModel{
		ID:                   types.StringValue(buildFolderPermissionsTestProject + "/dir1/" + buildFolderPermissionsTestGroup),
		ProjectID:            types.StringValue(buildFolderPermissionsTestProject),
		Path:                 types.StringValue(`\dir1`),
		Principal:            types.StringValue(buildFolderPermissionsTestGroup),
		Permissions:          permMap,
		Replace:              types.BoolValue(true),
		InheritPermissions:   types.BoolNull(),
		EffectivePermissions: types.MapNull(types.StringType),
		InheritedPermissions: types.MapNull(types.StringType),
		Timeouts:             aclPermissionsNullTimeouts(),
	}
	require.False(t, state.Set(context.Background(), &model).HasError())
	return state
}

func TestBuildFolderPermissions_readRemovesTheResourceWhenTheFolderIsGone(t *testing.T) {
	f := newBuildFolderPermissionsFakes(t)
	// the service lists nothing for a deleted folder; the ACL is never asked for
	f.build.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(buildFolderPermissionsFolders(), nil)
	r := buildFolderPermissionsTestResource(t, f.client)
	state := buildFolderPermissionsTestState(t, map[string]string{"ViewBuilds": "allow"})

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a folder deleted outside Terraform removes the resource from state")
}

func TestBuildFolderPermissions_readReportsAFailedFolderLookup(t *testing.T) {
	f := newBuildFolderPermissionsFakes(t)
	f.build.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable"))
	r := buildFolderPermissionsTestResource(t, f.client)
	state := buildFolderPermissionsTestState(t, map[string]string{"ViewBuilds": "allow"})

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.True(t, resp.Diagnostics.HasError(), "an error that is not a missing folder is never swallowed")
	assert.False(t, resp.State.Raw.IsNull())
}

func TestBuildFolderPermissions_readRemovesTheResourceWhenTheACLIsGone(t *testing.T) {
	f := newBuildFolderPermissionsFakes(t)
	f.build.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(buildFolderPermissionsFolders(`\dir1`), nil)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil)
	r := buildFolderPermissionsTestResource(t, f.client)
	state := buildFolderPermissionsTestState(t, map[string]string{"ViewBuilds": "allow"})

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull())
}

func TestBuildFolderPermissions_deleteSucceedsWhenTheFolderIsGone(t *testing.T) {
	f := newBuildFolderPermissionsFakes(t)
	// no ACL read, no ACE write is expected: the mocks fail the test on any
	f.build.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(buildFolderPermissionsFolders(), nil)
	r := buildFolderPermissionsTestResource(t, f.client)
	state := buildFolderPermissionsTestState(t, map[string]string{"ViewBuilds": "allow"})

	resp := resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestBuildFolderPermissions_deleteClearsTheManagedPermissions(t *testing.T) {
	f := newBuildFolderPermissionsFakes(t)
	f.build.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(buildFolderPermissionsFolders(`\dir1`), nil)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(buildFolderPermissionsACL(buildFolderPermissionsBitView|buildFolderPermissionsBitDelete, buildFolderPermissionsBitQueue, nil, true), nil)
	var posted security.AccessControlEntry
	var merge bool
	buildFolderPermissionsCaptureWrite(f, &posted, &merge)
	r := buildFolderPermissionsTestResource(t, f.client)
	state := buildFolderPermissionsTestState(t, map[string]string{"ViewBuilds": "allow", "QueueBuilds": "deny"})

	resp := resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, buildFolderPermissionsBitDelete, *posted.Allow, "only the managed permissions are cleared")
	assert.Zero(t, *posted.Deny)
	assert.False(t, merge)
}

func TestBuildFolderPermissions_applyWaitsForAStaleReadAndFillsTheModel(t *testing.T) {
	f := newBuildFolderPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(buildFolderPermissionsBitView),
		EffectiveDeny:  converter.Int(0),
		InheritedAllow: converter.Int(0),
		InheritedDeny:  converter.Int(0),
	}
	f.build.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(buildFolderPermissionsFolders(`\dir1`), nil)
	gomock.InOrder(
		// the ACL read for the write, then a stale poll, then the converged poll
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(&[]security.AccessControlList{}, nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(buildFolderPermissionsACL(0, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(buildFolderPermissionsACL(buildFolderPermissionsBitView, 0, ext, true), nil),
	)
	var posted security.AccessControlEntry
	var merge bool
	buildFolderPermissionsCaptureWrite(f, &posted, &merge)
	r := &aclPermissionsResource{spec: buildFolderPermissionsSpec(), client: f.client}
	permMap, diags := types.MapValueFrom(context.Background(), types.StringType, map[string]string{"ViewBuilds": "Allow"})
	require.False(t, diags.HasError())
	model := buildFolderPermissionsModel{
		ProjectID:   types.StringValue(buildFolderPermissionsTestProject),
		Path:        types.StringValue(`\dir1`),
		Principal:   types.StringValue(buildFolderPermissionsTestGroup),
		Permissions: permMap,
		Replace:     types.BoolValue(true),
	}

	err := aclPermissionsTestApply(t, r, &model, time.Second)

	require.NoError(t, err)
	assert.Equal(t, buildFolderPermissionsTestProject+"/dir1/"+buildFolderPermissionsTestGroup, model.ID.ValueString())
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Equal(t, types.StringValue("allow"), model.EffectivePermissions.Elements()["ViewBuilds"])
	assert.Equal(t, types.StringValue("notset"), model.InheritedPermissions.Elements()["ViewBuilds"])
	assert.False(t, merge)
}

func TestBuildFolderPermissions_applyFailsWhenTheFolderDoesNotExist(t *testing.T) {
	f := newBuildFolderPermissionsFakes(t)
	f.build.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(buildFolderPermissionsFolders(), nil)
	r := &aclPermissionsResource{spec: buildFolderPermissionsSpec(), client: f.client}
	model := buildFolderPermissionsModel{
		ProjectID:   types.StringValue(buildFolderPermissionsTestProject),
		Path:        types.StringValue(`\dir1`),
		Principal:   types.StringValue(buildFolderPermissionsTestGroup),
		Permissions: types.MapValueMust(types.StringType, map[string]attr.Value{"ViewBuilds": types.StringValue("allow")}),
		Replace:     types.BoolValue(true),
	}

	err := aclPermissionsTestApply(t, r, &model, time.Second)

	require.ErrorIs(t, err, errBuildFolderPermissionsFolderGone)
}

func TestBuildFolderPermissions_importAdoptsEveryPermissionTheACESets(t *testing.T) {
	f := newBuildFolderPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(buildFolderPermissionsBitView),
		EffectiveDeny:  converter.Int(buildFolderPermissionsBitQueue),
		InheritedAllow: converter.Int(0),
		InheritedDeny:  converter.Int(0),
	}
	f.build.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(buildFolderPermissionsFolders(`\a\b`), nil)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(buildFolderPermissionsACL(buildFolderPermissionsBitView, buildFolderPermissionsBitQueue, ext, true), nil)
	r := buildFolderPermissionsTestResource(t, f.client)
	sch := buildFolderPermissionsTestSchema(t)

	resp := resource.ImportStateResponse{State: tfsdk.State{
		Schema: sch.Schema,
		Raw:    tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil),
	}}
	r.(resource.ResourceWithImportState).ImportState(context.Background(),
		resource.ImportStateRequest{ID: buildFolderPermissionsTestProject + "/a/b/" + buildFolderPermissionsTestGroup}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model buildFolderPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, buildFolderPermissionsTestProject, model.ProjectID.ValueString())
	assert.Equal(t, `\a\b`, model.Path.ValueString())
	assert.Equal(t, buildFolderPermissionsTestGroup, model.Principal.ValueString())
	assert.Equal(t, buildFolderPermissionsTestProject+"/a/b/"+buildFolderPermissionsTestGroup, model.ID.ValueString())
	assert.True(t, model.Replace.ValueBool())

	perms := map[string]string{}
	require.False(t, model.Permissions.ElementsAs(context.Background(), &perms, false).HasError())
	assert.Equal(t, map[string]string{"ViewBuilds": "allow", "QueueBuilds": "deny"}, perms, "not set permissions are not adopted")
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Len(t, model.EffectivePermissions.Elements(), 3)
	assert.Len(t, model.InheritedPermissions.Elements(), 3)
}

func TestBuildFolderPermissions_importRejectsAMalformedIDOrAMissingFolder(t *testing.T) {
	f := newBuildFolderPermissionsFakes(t)
	f.build.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(buildFolderPermissionsFolders(), nil)
	r := buildFolderPermissionsTestResource(t, f.client)
	sch := buildFolderPermissionsTestSchema(t)
	for _, id := range []string{"nogroup", "not-a-uuid/a/" + buildFolderPermissionsTestGroup, buildFolderPermissionsTestProject + "/gone/" + buildFolderPermissionsTestGroup} {
		resp := resource.ImportStateResponse{State: tfsdk.State{
			Schema: sch.Schema,
			Raw:    tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil),
		}}
		r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: id}, &resp)
		assert.True(t, resp.Diagnostics.HasError(), "id %q", id)
	}
}

func TestBuildFolderPermissions_readKeepsTheCaseOfAConfiguredValue(t *testing.T) {
	details := &securityhelper.PrincipalACEDetails{
		ACLExists: true,
		Explicit: map[securityhelper.ActionName]securityhelper.PermissionType{
			"ViewBuilds": "allow", "QueueBuilds": "deny", "DeleteBuilds": "notset",
		},
	}
	got := aclPermissionsManaged(details,
		map[string]string{"ViewBuilds": "Allow", "QueueBuilds": "allow", "Gone": "deny"})

	assert.Equal(t, map[string]string{
		"ViewBuilds":  "Allow", // same value, configured case kept
		"QueueBuilds": "deny",  // the service differs: drift is shown
	}, got)
}

func TestBuildFolderPermissions_permissionValuesAreCaseInsensitiveAndChecked(t *testing.T) {
	sch := buildFolderPermissionsTestSchema(t).Schema
	vals := sch.Attributes["permissions"].(interface{ MapValidators() []validator.Map }).MapValidators()
	require.NotEmpty(t, vals)

	run := func(values map[string]attr.Value) bool {
		m := types.MapValueMust(types.StringType, values)
		failed := false
		for _, v := range vals {
			resp := validator.MapResponse{}
			v.ValidateMap(context.Background(), validator.MapRequest{
				Path: path.Root("permissions"), PathExpression: path.MatchRoot("permissions"), ConfigValue: m,
			}, &resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}

	assert.False(t, run(map[string]attr.Value{"A": types.StringValue("Allow"), "B": types.StringValue("DENY"), "C": types.StringValue("NotSet")}))
	assert.True(t, run(map[string]attr.Value{"A": types.StringValue("maybe")}))
	assert.True(t, run(map[string]attr.Value{"A": types.StringValue("")}))
}

func TestBuildFolderPermissionsDataSource_readsExplicitInheritedAndEffective(t *testing.T) {
	f := newBuildFolderPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(buildFolderPermissionsBitView | buildFolderPermissionsBitDelete),
		EffectiveDeny:  converter.Int(0),
		InheritedAllow: converter.Int(buildFolderPermissionsBitDelete),
		InheritedDeny:  converter.Int(0),
	}
	f.build.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(buildFolderPermissionsFolders(`\dir1`), nil)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(buildFolderPermissionsACL(buildFolderPermissionsBitView, 0, ext, true), nil)

	ds := NewBuildFolderPermissionsDataSource()
	var cfgResp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: f.client}, &cfgResp)
	require.False(t, cfgResp.Diagnostics.HasError())
	var schResp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &schResp)
	sch := schResp.Schema
	raw := map[string]tftypes.Value{}
	for name, a := range sch.Attributes {
		raw[name] = tftypes.NewValue(a.GetType().TerraformType(context.Background()), nil)
	}
	raw["project_id"] = tftypes.NewValue(tftypes.String, buildFolderPermissionsTestProject)
	raw["path"] = tftypes.NewValue(tftypes.String, `\dir1`)
	raw["principal"] = tftypes.NewValue(tftypes.String, buildFolderPermissionsTestGroup)
	objType := sch.Type().TerraformType(context.Background())

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{
		Config: tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(objType, raw)},
	}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model buildFolderPermissionsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, buildFolderPermissionsTestProject+"/dir1/"+buildFolderPermissionsTestGroup, model.ID.ValueString())
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Equal(t, types.StringValue("allow"), model.Permissions.Elements()["ViewBuilds"])
	assert.Equal(t, types.StringValue("notset"), model.Permissions.Elements()["DeleteBuilds"])
	assert.Equal(t, types.StringValue("allow"), model.EffectivePermissions.Elements()["DeleteBuilds"])
	assert.Equal(t, types.StringValue("allow"), model.InheritedPermissions.Elements()["DeleteBuilds"])
}

func TestBuildFolderPermissionsDataSource_failsForAMissingFolder(t *testing.T) {
	f := newBuildFolderPermissionsFakes(t)
	f.build.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(buildFolderPermissionsFolders(), nil)

	ds := NewBuildFolderPermissionsDataSource()
	var cfgResp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: f.client}, &cfgResp)
	var schResp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &schResp)
	sch := schResp.Schema
	raw := map[string]tftypes.Value{}
	for name, a := range sch.Attributes {
		raw[name] = tftypes.NewValue(a.GetType().TerraformType(context.Background()), nil)
	}
	raw["project_id"] = tftypes.NewValue(tftypes.String, buildFolderPermissionsTestProject)
	raw["path"] = tftypes.NewValue(tftypes.String, `\gone`)
	raw["principal"] = tftypes.NewValue(tftypes.String, buildFolderPermissionsTestGroup)
	objType := sch.Type().TerraformType(context.Background())

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{
		Config: tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(objType, raw)},
	}, &resp)

	require.True(t, resp.Diagnostics.HasError())
}
