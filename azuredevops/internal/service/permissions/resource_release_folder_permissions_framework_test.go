//go:build all || resource_release_folder_permissions

package permissions

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

type releaseFolderPermissionsModel struct {
	Timeouts    timeouts.Value `tfsdk:"timeouts"`
	ID          types.String   `tfsdk:"id"`
	ProjectID   types.String   `tfsdk:"project_id"`
	Path        types.String   `tfsdk:"path"`
	Principal   types.String   `tfsdk:"principal"`
	Permissions types.Map      `tfsdk:"permissions"`
	Replace     types.Bool     `tfsdk:"replace"`
}

const (
	releaseFolderPermsTestPrincipal  = "vssgp.Uy0xLTk"
	releaseFolderPermsTestDescriptor = "Microsoft.TeamFoundation.Identity;S-1-9"
	releaseFolderPermsViewBit        = 1
	releaseFolderPermsManageBit      = 2
)

var releaseFolderPermsTestProject = uuid.NewString()

type releaseFolderPermsFixture struct {
	security *azdosdkmocks.MockSecurityClient
	identity *azdosdkmocks.MockIdentityClient
	release  *azdosdkmocks.MockReleaseClient
	res      *scopedPermissionsResource
}

func newReleaseFolderPermsFixture(t *testing.T) *releaseFolderPermsFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	f := &releaseFolderPermsFixture{
		security: azdosdkmocks.NewMockSecurityClient(ctrl),
		identity: azdosdkmocks.NewMockIdentityClient(ctrl),
		release:  azdosdkmocks.NewMockReleaseClient(ctrl),
	}
	f.res = NewReleaseFolderPermissionsResource().(*scopedPermissionsResource)
	f.res.pollInterval = time.Millisecond
	f.res.pollTimeout = 50 * time.Millisecond
	f.res.client = &client.AggregatedClient{
		SecurityClient: f.security,
		IdentityClient: f.identity,
		ReleaseClient:  f.release,
		Ctx:            context.Background(),
	}
	subject, descriptor := releaseFolderPermsTestPrincipal, releaseFolderPermsTestDescriptor
	f.identity.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).
		Return(&[]identity.Identity{{Descriptor: &descriptor, SubjectDescriptor: &subject}}, nil).AnyTimes()
	view, manage := releaseFolderPermsViewBit, releaseFolderPermsManageBit
	f.security.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).
		Return(&[]security.SecurityNamespaceDescription{{Actions: &[]security.ActionDefinition{
			{Name: releaseFolderPermsStr("ViewReleases"), Bit: &view},
			{Name: releaseFolderPermsStr("ManageReleases"), Bit: &manage},
		}}}, nil).AnyTimes()
	return f
}

func releaseFolderPermsStr(s string) *string { return &s }

// releaseFolderPermsACL is the ACL of a token holding one ACE of the test principal.
func releaseFolderPermsACL(allow, deny int) *[]security.AccessControlList {
	descriptor := releaseFolderPermsTestDescriptor
	return &[]security.AccessControlList{{AcesDictionary: &map[string]security.AccessControlEntry{
		descriptor: {Allow: &allow, Deny: &deny, Descriptor: &descriptor},
	}}}
}

func releaseFolderPermsFolders(paths ...string) *[]releaseapi.Folder {
	folders := make([]releaseapi.Folder, 0, len(paths))
	for _, p := range paths {
		folders = append(folders, releaseapi.Folder{Path: releaseFolderPermsStr(p)})
	}
	return &folders
}

func releaseFolderPermsModel(t *testing.T, folderPath string, perms map[string]string) releaseFolderPermissionsModel {
	t.Helper()
	permMap, diags := types.MapValueFrom(context.Background(), types.StringType, perms)
	require.False(t, diags.HasError(), "%v", diags)
	return releaseFolderPermissionsModel{
		Timeouts:    aclPermissionsNullTimeouts(),
		ID:          types.StringUnknown(),
		ProjectID:   types.StringValue(releaseFolderPermsTestProject),
		Path:        types.StringValue(folderPath),
		Principal:   types.StringValue(releaseFolderPermsTestPrincipal),
		Permissions: permMap,
		Replace:     types.BoolValue(true),
	}
}

func releaseFolderPermsSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewReleaseFolderPermissionsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp
}

func releaseFolderPermsTfValue(t *testing.T, model releaseFolderPermissionsModel) tftypes.Value {
	t.Helper()
	schemaResp := releaseFolderPermsSchema(t)
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &model).HasError())
	return state.Raw
}

func TestReleaseFolderPermissionsResource_Metadata(t *testing.T) {
	var resp resource.MetadataResponse
	NewReleaseFolderPermissionsResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_release_folder_permissions", resp.TypeName)
}

func TestReleaseFolderPermissionsResource_Configure(t *testing.T) {
	r := NewReleaseFolderPermissionsResource().(resource.ResourceWithConfigure)
	var nilResp resource.ConfigureResponse
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: nil}, &nilResp)
	assert.False(t, nilResp.Diagnostics.HasError())
	var wrong resource.ConfigureResponse
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: "x"}, &wrong)
	assert.True(t, wrong.Diagnostics.HasError())
}

func TestReleaseFolderPermissionsToken(t *testing.T) {
	project := releaseFolderPermsTestProject
	for folderPath, want := range map[string]string{
		`\`:               project,
		`\Team`:           project + "/Team",
		`\Team\Payments`:  project + "/Team/Payments",
		`\Team Space\Sub`: project + "/Team Space/Sub",
	} {
		assert.Equal(t, want, releaseFolderPermissionsToken(project, folderPath), "folder %q", folderPath)
	}
}

func TestReleaseFolderPermissionsParseID(t *testing.T) {
	project := releaseFolderPermsTestProject
	for _, tc := range []struct {
		id                    string
		wantPath, wantSubject string
		wantErr               bool
	}{
		{id: project + "/vssgp.abc", wantPath: `\`, wantSubject: "vssgp.abc"},
		{id: project + "/Team/vssgp.abc", wantPath: `\Team`, wantSubject: "vssgp.abc"},
		{id: project + "/Team/Payments/vssgp.abc", wantPath: `\Team\Payments`, wantSubject: "vssgp.abc"},
		{id: "vssgp.abc", wantErr: true},
		{id: "not-a-uuid/Team/vssgp.abc", wantErr: true},
		{id: project + "//vssgp.abc", wantErr: true},
		{id: "", wantErr: true},
	} {
		gotProject, gotPath, gotSubject, err := releaseFolderPermissionsParseID(tc.id)
		if tc.wantErr {
			assert.Error(t, err, "id %q", tc.id)
			continue
		}
		require.NoError(t, err, "id %q", tc.id)
		assert.Equal(t, project, gotProject)
		assert.Equal(t, tc.wantPath, gotPath)
		assert.Equal(t, tc.wantSubject, gotSubject)
	}
}

func TestReleaseFolderPermissionsResource_SchemaValidators(t *testing.T) {
	schemaResp := releaseFolderPermsSchema(t)
	ctx := context.Background()

	validatePath := func(attrName, value string) bool {
		attr := schemaResp.Schema.Attributes[attrName]
		resp := validator.StringResponse{}
		for _, v := range attr.(interface{ StringValidators() []validator.String }).StringValidators() {
			v.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)
		}
		return !resp.Diagnostics.HasError()
	}
	for value, accepted := range map[string]bool{
		`\`: true, `\Team`: true, `\Team\Payments`: true,
		"": false, "Team": false, `\Team\`: false, "/Team": false, `\Team/Sub`: false, `\\Team`: false,
	} {
		assert.Equal(t, accepted, validatePath("path", value), "path %q", value)
	}
	assert.True(t, validatePath("project_id", releaseFolderPermsTestProject))
	assert.False(t, validatePath("project_id", "betterado-standing-demo"))
	assert.False(t, validatePath("principal", "   "))

	perms := schemaResp.Schema.Attributes["permissions"]
	validatePerms := func(values map[string]string) bool {
		m, diags := types.MapValueFrom(ctx, types.StringType, values)
		require.False(t, diags.HasError())
		resp := validator.MapResponse{}
		for _, v := range perms.(interface{ MapValidators() []validator.Map }).MapValidators() {
			v.ValidateMap(ctx, validator.MapRequest{ConfigValue: m}, &resp)
		}
		return !resp.Diagnostics.HasError()
	}
	assert.True(t, validatePerms(map[string]string{"ViewReleases": "allow", "ManageReleases": "deny", "EditReleaseEnvironment": "notset"}))
	assert.False(t, validatePerms(map[string]string{"ViewReleases": "Allow"}), "values are lower case, as read back")
	assert.False(t, validatePerms(map[string]string{"ViewReleases": "maybe"}))
	assert.False(t, validatePerms(map[string]string{}), "an empty map sets nothing")
}

func TestReleaseFolderPermissionsResource_CreateWaitsForStaleReadsAndSetsState(t *testing.T) {
	f := newReleaseFolderPermsFixture(t)
	folderPath := `\Team\Payments`
	token := releaseFolderPermsTestProject + "/Team/Payments"
	f.release.EXPECT().GetFolders(gomock.Any(), releaseapi.GetFoldersArgs{Project: &releaseFolderPermsTestProject, Path: &folderPath}).
		Return(releaseFolderPermsFolders(`\Team\Payments`), nil)

	var written map[string]any
	gomock.InOrder(
		// the ACL read before the write: nothing set on the token yet
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil),
		f.security.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args security.SetAccessControlEntriesArgs) (*[]security.AccessControlEntry, error) {
				raw, err := json.Marshal(args.Container)
				require.NoError(t, err)
				require.NoError(t, json.Unmarshal(raw, &written))
				return &[]security.AccessControlEntry{}, nil
			},
		),
		// two stale reads, then the written ACL
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(releaseFolderPermsACL(0, releaseFolderPermsManageBit), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(releaseFolderPermsACL(releaseFolderPermsViewBit, releaseFolderPermsManageBit), nil),
	)

	model := releaseFolderPermsModel(t, folderPath, map[string]string{"ViewReleases": "allow", "ManageReleases": "deny"})
	schemaResp := releaseFolderPermsSchema(t)
	resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}}
	f.res.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: releaseFolderPermsTfValue(t, model)}}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, token, written["token"])
	aces, ok := written["accessControlEntries"].([]any)
	require.True(t, ok)
	require.Len(t, aces, 1)
	ace := aces[0].(map[string]any)
	assert.EqualValues(t, releaseFolderPermsViewBit, ace["allow"])
	assert.EqualValues(t, releaseFolderPermsManageBit, ace["deny"])

	var out releaseFolderPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	assert.Equal(t, token+"/"+releaseFolderPermsTestPrincipal, out.ID.ValueString())
	assert.Equal(t, folderPath, out.Path.ValueString())
}

func TestReleaseFolderPermissionsResource_CreateTimesOutWhenTheACLNeverReflectsTheWrite(t *testing.T) {
	f := newReleaseFolderPermsFixture(t)
	f.release.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(releaseFolderPermsFolders(`\Team`), nil)
	// a fresh ACL on every read: the write path edits the ACE it is given in place
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, security.QueryAccessControlListsArgs) (*[]security.AccessControlList, error) {
			return releaseFolderPermsACL(0, 0), nil
		},
	).AnyTimes()
	f.security.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlEntry{}, nil)

	model := releaseFolderPermsModel(t, `\Team`, map[string]string{"ViewReleases": "allow"})
	schemaResp := releaseFolderPermsSchema(t)
	resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}}
	f.res.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: releaseFolderPermsTfValue(t, model)}}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestReleaseFolderPermissionsResource_CreateRejectsAMissingFolder(t *testing.T) {
	f := newReleaseFolderPermsFixture(t)
	f.release.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(releaseFolderPermsFolders(), nil)

	model := releaseFolderPermsModel(t, `\Missing`, map[string]string{"ViewReleases": "allow"})
	schemaResp := releaseFolderPermsSchema(t)
	resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}}
	f.res.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: releaseFolderPermsTfValue(t, model)}}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "does not exist")
}

func TestReleaseFolderPermissionsResource_CreateOnTheRootFolderNeedsNoFolderLookup(t *testing.T) {
	f := newReleaseFolderPermsFixture(t)
	var token string
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args security.QueryAccessControlListsArgs) (*[]security.AccessControlList, error) {
			token = *args.Token
			return releaseFolderPermsACL(releaseFolderPermsViewBit, 0), nil
		},
	).AnyTimes()
	f.security.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlEntry{}, nil)

	model := releaseFolderPermsModel(t, `\`, map[string]string{"ViewReleases": "allow"})
	schemaResp := releaseFolderPermsSchema(t)
	resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}}
	f.res.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: releaseFolderPermsTfValue(t, model)}}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.Equal(t, releaseFolderPermsTestProject, token, "the root folder's token is the project id")
}

func releaseFolderPermsRead(t *testing.T, f *releaseFolderPermsFixture, model releaseFolderPermissionsModel) (resource.ReadResponse, releaseFolderPermissionsModel) {
	t.Helper()
	schemaResp := releaseFolderPermsSchema(t)
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: releaseFolderPermsTfValue(t, model)}
	resp := resource.ReadResponse{State: state}
	f.res.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	var out releaseFolderPermissionsModel
	if !resp.Diagnostics.HasError() && !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func TestReleaseFolderPermissionsResource_ReadReportsDeclaredPermissionsOnly(t *testing.T) {
	f := newReleaseFolderPermsFixture(t)
	f.release.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(releaseFolderPermsFolders(`\Team`), nil)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(releaseFolderPermsACL(releaseFolderPermsViewBit, releaseFolderPermsManageBit), nil)

	resp, out := releaseFolderPermsRead(t, f, releaseFolderPermsModel(t, `\Team`, map[string]string{"ViewReleases": "allow"}))
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	got := map[string]string{}
	require.False(t, out.Permissions.ElementsAs(context.Background(), &got, false).HasError())
	assert.Equal(t, map[string]string{"ViewReleases": "allow"}, got, "ManageReleases is denied but not declared")
}

func TestReleaseFolderPermissionsResource_ReadAfterImportReportsEveryExplicitPermission(t *testing.T) {
	f := newReleaseFolderPermsFixture(t)
	f.release.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(releaseFolderPermsFolders(`\Team`), nil)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(releaseFolderPermsACL(releaseFolderPermsViewBit, 0), nil)

	imported := releaseFolderPermsModel(t, `\Team`, nil)
	imported.Permissions = types.MapNull(types.StringType)
	imported.Replace = types.BoolValue(true) // an import sets replace like every other type
	resp, out := releaseFolderPermsRead(t, f, imported)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	got := map[string]string{}
	require.False(t, out.Permissions.ElementsAs(context.Background(), &got, false).HasError())
	assert.Equal(t, map[string]string{"ViewReleases": "allow"}, got, "a permission that is not set is not reported")
	assert.True(t, out.Replace.ValueBool(), "replace is true after an import")
}

func TestReleaseFolderPermissionsResource_ReadRemovesTheResourceWhenTheFolderIsGone(t *testing.T) {
	f := newReleaseFolderPermsFixture(t)
	f.release.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(releaseFolderPermsFolders(), nil)

	resp, _ := releaseFolderPermsRead(t, f, releaseFolderPermsModel(t, `\Gone`, map[string]string{"ViewReleases": "allow"}))
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "the resource is removed from state")
}

func TestReleaseFolderPermissionsResource_ReadReportsDeclaredPermissionsNotSetWhenThePrincipalHasNoACE(t *testing.T) {
	f := newReleaseFolderPermsFixture(t)
	f.release.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(releaseFolderPermsFolders(`\Team`), nil)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil)

	resp, out := releaseFolderPermsRead(t, f, releaseFolderPermsModel(t, `\Team`, map[string]string{"ViewReleases": "allow"}))
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	got := map[string]string{}
	require.False(t, out.Permissions.ElementsAs(context.Background(), &got, false).HasError())
	assert.Equal(t, map[string]string{"ViewReleases": "notset"}, got, "drift is reported, not hidden")
}

func TestReleaseFolderPermissionsResource_ReadReturnsServiceErrors(t *testing.T) {
	t.Run("folder lookup", func(t *testing.T) {
		f := newReleaseFolderPermsFixture(t)
		f.release.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(nil, errors.New("folder boom"))
		resp, _ := releaseFolderPermsRead(t, f, releaseFolderPermsModel(t, `\Team`, map[string]string{"ViewReleases": "allow"}))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "folder boom")
	})
	t.Run("acl query", func(t *testing.T) {
		f := newReleaseFolderPermsFixture(t)
		f.release.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(releaseFolderPermsFolders(`\Team`), nil)
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(nil, errors.New("acl boom"))
		resp, _ := releaseFolderPermsRead(t, f, releaseFolderPermsModel(t, `\Team`, map[string]string{"ViewReleases": "allow"}))
		require.True(t, resp.Diagnostics.HasError(), "a service error is never treated as the resource being gone")
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "acl boom")
	})
}

func TestReleaseFolderPermissionsResource_DeleteClearsTheDeclaredPermissions(t *testing.T) {
	f := newReleaseFolderPermsFixture(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(releaseFolderPermsACL(releaseFolderPermsViewBit, releaseFolderPermsManageBit), nil).AnyTimes()
	var written map[string]any
	f.security.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args security.SetAccessControlEntriesArgs) (*[]security.AccessControlEntry, error) {
			raw, err := json.Marshal(args.Container)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(raw, &written))
			return &[]security.AccessControlEntry{}, nil
		},
	)

	model := releaseFolderPermsModel(t, `\Team`, map[string]string{"ViewReleases": "allow", "ManageReleases": "deny"})
	schemaResp := releaseFolderPermsSchema(t)
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: releaseFolderPermsTfValue(t, model)}
	resp := resource.DeleteResponse{State: state}
	f.res.Delete(context.Background(), resource.DeleteRequest{State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	ace := written["accessControlEntries"].([]any)[0].(map[string]any)
	assert.EqualValues(t, 0, ace["allow"], "both declared bits are cleared")
	assert.EqualValues(t, 0, ace["deny"])
}

func TestReleaseFolderPermissionsResource_ImportStateParsesTheID(t *testing.T) {
	f := newReleaseFolderPermsFixture(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(releaseFolderPermsACL(releaseFolderPermsViewBit, 0), nil)
	var r resource.ResourceWithImportState = f.res
	schemaResp := releaseFolderPermsSchema(t)
	newResp := func() resource.ImportStateResponse {
		return resource.ImportStateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}}
	}

	resp := newResp()
	id := releaseFolderPermsTestProject + "/Team/Payments/" + releaseFolderPermsTestPrincipal
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	var out releaseFolderPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	assert.Equal(t, id, out.ID.ValueString())
	assert.Equal(t, releaseFolderPermsTestProject, out.ProjectID.ValueString())
	assert.Equal(t, `\Team\Payments`, out.Path.ValueString())
	assert.Equal(t, releaseFolderPermsTestPrincipal, out.Principal.ValueString())

	bad := newResp()
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "nonsense"}, &bad)
	assert.True(t, bad.Diagnostics.HasError())
}
