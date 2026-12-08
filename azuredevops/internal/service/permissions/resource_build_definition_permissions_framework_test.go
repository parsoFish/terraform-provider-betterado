//go:build all || permissions

package permissions

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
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

type buildDefinitionPermissionsModel struct {
	ID                   types.String   `tfsdk:"id"`
	ProjectID            types.String   `tfsdk:"project_id"`
	BuildDefinitionID    types.String   `tfsdk:"build_definition_id"`
	Principal            types.String   `tfsdk:"principal"`
	Permissions          types.Map      `tfsdk:"permissions"`
	Replace              types.Bool     `tfsdk:"replace"`
	InheritPermissions   types.Bool     `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map      `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map      `tfsdk:"inherited_permissions"`
	Timeouts             timeouts.Value `tfsdk:"timeouts"`
}

type buildDefinitionPermissionsDataModel struct {
	ID                   types.String `tfsdk:"id"`
	ProjectID            types.String `tfsdk:"project_id"`
	BuildDefinitionID    types.String `tfsdk:"build_definition_id"`
	Principal            types.String `tfsdk:"principal"`
	Permissions          types.Map    `tfsdk:"permissions"`
	InheritPermissions   types.Bool   `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map    `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map    `tfsdk:"inherited_permissions"`
}

const (
	buildDefinitionPermissionsTestProject    = "5f9d1a9e-1e7b-4a55-9d4a-0e6f3f6a1c11"
	buildDefinitionPermissionsTestDefinition = 42
	buildDefinitionPermissionsTestGroup      = "vssgp.Uy0xLTktMTU1MTM3NDI0NS0x"
	buildDefinitionPermissionsTestDescriptor = "Microsoft.TeamFoundation.Identity;S-1-9-1551374245-1"
	buildDefinitionPermissionsBitView        = 1
	buildDefinitionPermissionsBitEdit        = 2
	buildDefinitionPermissionsBitDelete      = 4
)

func init() {
	// Keep the sync-loop unit tests fast.
	aclPermissionsPollInterval = time.Millisecond
}

// buildDefinitionPermissionsFakes wires mocks for the namespace definition, the
// identity lookup and the build definition.
type buildDefinitionPermissionsFakes struct {
	security *azdosdkmocks.MockSecurityClient
	build    *azdosdkmocks.MockBuildClient
	client   *client.AggregatedClient
}

func newBuildDefinitionPermissionsFakes(t *testing.T) *buildDefinitionPermissionsFakes {
	t.Helper()
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	ident := azdosdkmocks.NewMockIdentityClient(ctrl)
	bld := azdosdkmocks.NewMockBuildClient(ctrl)

	sec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).
		Return(&[]security.SecurityNamespaceDescription{{Actions: &[]security.ActionDefinition{
			{Name: converter.String("ViewBuilds"), Bit: converter.Int(buildDefinitionPermissionsBitView)},
			{Name: converter.String("EditBuildQuality"), Bit: converter.Int(buildDefinitionPermissionsBitEdit)},
			{Name: converter.String("DeleteBuilds"), Bit: converter.Int(buildDefinitionPermissionsBitDelete)},
		}}}, nil).AnyTimes()
	ident.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).
		Return(&[]identity.Identity{{
			Descriptor:        converter.String(buildDefinitionPermissionsTestDescriptor),
			SubjectDescriptor: converter.String(buildDefinitionPermissionsTestGroup),
		}}, nil).AnyTimes()

	return &buildDefinitionPermissionsFakes{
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

// buildDefinitionPermissionsDefinition makes GetDefinition answer with a definition in the given folder.
func (f *buildDefinitionPermissionsFakes) definitionAt(folder string) {
	f.build.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).
		Return(&build.BuildDefinition{Path: converter.String(folder)}, nil).AnyTimes()
}

func (f *buildDefinitionPermissionsFakes) definitionFails(err error) {
	f.build.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).Return(nil, err).AnyTimes()
}

// buildDefinitionPermissionsACL builds the ACL the service returns for the test principal.
func buildDefinitionPermissionsACL(allow, deny int, ext *security.AceExtendedInformation, inherit bool) *[]security.AccessControlList {
	return &[]security.AccessControlList{{
		InheritPermissions: &inherit,
		AcesDictionary: &map[string]security.AccessControlEntry{
			buildDefinitionPermissionsTestDescriptor: {
				Descriptor:   converter.String(buildDefinitionPermissionsTestDescriptor),
				Allow:        &allow,
				Deny:         &deny,
				ExtendedInfo: ext,
			},
		},
	}}
}

func buildDefinitionPermissionsTestNamespace(t *testing.T, f *buildDefinitionPermissionsFakes) *securityhelper.SecurityNamespace {
	t.Helper()
	sn, err := newBuildDefinitionPermissionsNamespace(f.client, buildDefinitionPermissionsTestProject+"/42")
	require.NoError(t, err)
	return sn
}

func TestBuildDefinitionPermissions_tokenFollowsTheFolderOfTheDefinition(t *testing.T) {
	for _, tc := range []struct{ folder, want string }{
		{`\`, buildDefinitionPermissionsTestProject + "/42"},
		{`\dir1\dir2`, buildDefinitionPermissionsTestProject + "/dir1/dir2/42"},
	} {
		f := newBuildDefinitionPermissionsFakes(t)
		f.definitionAt(tc.folder)

		token, err := buildDefinitionPermissionsToken(context.Background(), f.client, buildDefinitionPermissionsTestProject, "42")

		require.NoError(t, err)
		assert.Equal(t, tc.want, token)
	}
}

func TestBuildDefinitionPermissions_tokenRejectsANonNumericDefinitionID(t *testing.T) {
	f := newBuildDefinitionPermissionsFakes(t)

	_, err := buildDefinitionPermissionsToken(context.Background(), f.client, buildDefinitionPermissionsTestProject, "abc")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "build_definition_id")
}

func TestBuildDefinitionPermissions_waitSurvivesAStaleRead(t *testing.T) {
	f := newBuildDefinitionPermissionsFakes(t)
	gomock.InOrder(
		// the write is not visible yet
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(buildDefinitionPermissionsACL(0, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(buildDefinitionPermissionsACL(buildDefinitionPermissionsBitView, buildDefinitionPermissionsBitEdit, nil, true), nil),
	)
	want := map[securityhelper.ActionName]securityhelper.PermissionType{
		"ViewBuilds":       securityhelper.PermissionTypeValues.Allow,
		"EditBuildQuality": securityhelper.PermissionTypeValues.Deny,
	}

	details, err := aclPermissionsWait(context.Background(), buildDefinitionPermissionsTestNamespace(t, f),
		buildDefinitionPermissionsTestGroup, want, false, time.Second, time.Millisecond, buildDefinitionPermissionsSpec().Wait)

	require.NoError(t, err)
	assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Explicit["ViewBuilds"])
}

func TestBuildDefinitionPermissions_waitFailsWhenTheServiceNeverConverges(t *testing.T) {
	f := newBuildDefinitionPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(buildDefinitionPermissionsACL(0, 0, nil, true), nil).AnyTimes()
	want := map[securityhelper.ActionName]securityhelper.PermissionType{
		"ViewBuilds": securityhelper.PermissionTypeValues.Allow,
	}

	_, err := aclPermissionsWait(context.Background(), buildDefinitionPermissionsTestNamespace(t, f),
		buildDefinitionPermissionsTestGroup, want, false, 30*time.Millisecond, time.Millisecond, buildDefinitionPermissionsSpec().Wait)

	require.Error(t, err, "a deadline that passes must not read as success")
	assert.Contains(t, err.Error(), "timed out")
	assert.Contains(t, err.Error(), "ViewBuilds")
}

func TestBuildDefinitionPermissions_waitHonoursACancelledContext(t *testing.T) {
	f := newBuildDefinitionPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(buildDefinitionPermissionsACL(0, 0, nil, true), nil).AnyTimes()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := aclPermissionsWait(ctx, buildDefinitionPermissionsTestNamespace(t, f), buildDefinitionPermissionsTestGroup,
		map[securityhelper.ActionName]securityhelper.PermissionType{"ViewBuilds": securityhelper.PermissionTypeValues.Allow},
		false, time.Minute, time.Millisecond, buildDefinitionPermissionsSpec().Wait)

	require.ErrorIs(t, err, context.Canceled)
}

func TestBuildDefinitionPermissions_waitFailsOnAReadError(t *testing.T) {
	f := newBuildDefinitionPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	_, err := aclPermissionsWait(context.Background(), buildDefinitionPermissionsTestNamespace(t, f), buildDefinitionPermissionsTestGroup,
		map[securityhelper.ActionName]securityhelper.PermissionType{"ViewBuilds": securityhelper.PermissionTypeValues.Allow},
		false, time.Second, time.Millisecond, buildDefinitionPermissionsSpec().Wait)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "boom")
}

func TestBuildDefinitionPermissions_waitForAReplaceSeesUnmanagedBitsDropped(t *testing.T) {
	f := newBuildDefinitionPermissionsFakes(t)
	gomock.InOrder(
		// the named permission is already set, the unmanaged DeleteBuilds has not been cleared yet
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(buildDefinitionPermissionsACL(buildDefinitionPermissionsBitView|buildDefinitionPermissionsBitDelete, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(buildDefinitionPermissionsACL(buildDefinitionPermissionsBitView, 0, nil, true), nil),
	)
	want := map[securityhelper.ActionName]securityhelper.PermissionType{"ViewBuilds": securityhelper.PermissionTypeValues.Allow}

	details, err := aclPermissionsWait(context.Background(), buildDefinitionPermissionsTestNamespace(t, f),
		buildDefinitionPermissionsTestGroup, want, true, time.Second, time.Millisecond, buildDefinitionPermissionsSpec().Wait)

	require.NoError(t, err)
	assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, details.Explicit["DeleteBuilds"])
}

// buildDefinitionPermissionsCaptureWrite records the ACE the next SetAccessControlEntries call posts.
func buildDefinitionPermissionsCaptureWrite(f *buildDefinitionPermissionsFakes, posted *security.AccessControlEntry, merge *bool) {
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

func TestBuildDefinitionPermissions_replaceDropsPermissionsTheConfigDoesNotName(t *testing.T) {
	for _, tc := range []struct {
		name          string
		replace       bool
		dropUnmanaged bool
		wantAllow     int
		wantMerge     bool
	}{
		// DeleteBuilds is set on the ACE and not named by the config.
		{"replace drops it", true, true, buildDefinitionPermissionsBitView, false},
		{"merge keeps it", false, true, buildDefinitionPermissionsBitView | buildDefinitionPermissionsBitDelete, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newBuildDefinitionPermissionsFakes(t)
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
				Return(buildDefinitionPermissionsACL(buildDefinitionPermissionsBitDelete, 0, nil, true), nil)
			var posted security.AccessControlEntry
			var merge bool
			buildDefinitionPermissionsCaptureWrite(f, &posted, &merge)

			err := buildDefinitionPermissionsTestNamespace(t, f).SetPrincipalPermissions(&[]securityhelper.SetPrincipalPermission{{
				Replace:       tc.replace,
				DropUnmanaged: tc.dropUnmanaged,
				PrincipalPermission: securityhelper.PrincipalPermission{
					SubjectDescriptor: buildDefinitionPermissionsTestGroup,
					Permissions:       map[securityhelper.ActionName]securityhelper.PermissionType{"ViewBuilds": securityhelper.PermissionTypeValues.Allow},
				},
			}})

			require.NoError(t, err)
			assert.Equal(t, tc.wantAllow, *posted.Allow)
			assert.Equal(t, tc.wantMerge, merge)
		})
	}
}

func buildDefinitionPermissionsTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewBuildDefinitionPermissionsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func buildDefinitionPermissionsTestResource(t *testing.T, c *client.AggregatedClient) resource.Resource {
	t.Helper()
	r := NewBuildDefinitionPermissionsResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{ProviderData: c}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return r
}

// buildDefinitionPermissionsTestState holds a resource in state with the given permissions.
func buildDefinitionPermissionsTestState(t *testing.T, perms map[string]string) tfsdk.State {
	t.Helper()
	sch := buildDefinitionPermissionsTestSchema(t).Schema
	permMap, diags := types.MapValueFrom(context.Background(), types.StringType, perms)
	require.False(t, diags.HasError())
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &buildDefinitionPermissionsModel{
		ID:                   types.StringValue(buildDefinitionPermissionsTestProject + "/42/" + buildDefinitionPermissionsTestGroup),
		ProjectID:            types.StringValue(buildDefinitionPermissionsTestProject),
		BuildDefinitionID:    types.StringValue("42"),
		Principal:            types.StringValue(buildDefinitionPermissionsTestGroup),
		Permissions:          permMap,
		Replace:              types.BoolValue(true),
		InheritPermissions:   types.BoolNull(),
		EffectivePermissions: types.MapNull(types.StringType),
		InheritedPermissions: types.MapNull(types.StringType),
		Timeouts:             aclPermissionsNullTimeouts(),
	}).HasError())
	return state
}

func TestBuildDefinitionPermissions_importAdoptsEveryPermissionTheACESets(t *testing.T) {
	f := newBuildDefinitionPermissionsFakes(t)
	f.definitionAt(`\dir1\dir2`)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(buildDefinitionPermissionsBitView),
		EffectiveDeny:  converter.Int(buildDefinitionPermissionsBitEdit),
		InheritedAllow: converter.Int(0),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(buildDefinitionPermissionsACL(buildDefinitionPermissionsBitView, buildDefinitionPermissionsBitEdit, ext, true), nil)
	r := buildDefinitionPermissionsTestResource(t, f.client)
	sch := buildDefinitionPermissionsTestSchema(t)

	resp := resource.ImportStateResponse{State: tfsdk.State{
		Schema: sch.Schema,
		Raw:    tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil),
	}}
	r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{
		ID: buildDefinitionPermissionsTestProject + "/dir1/dir2/42/" + buildDefinitionPermissionsTestGroup,
	}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model buildDefinitionPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, buildDefinitionPermissionsTestProject+"/dir1/dir2/42/"+buildDefinitionPermissionsTestGroup, model.ID.ValueString())
	assert.Equal(t, buildDefinitionPermissionsTestProject, model.ProjectID.ValueString())
	assert.Equal(t, "42", model.BuildDefinitionID.ValueString())
	assert.Equal(t, buildDefinitionPermissionsTestGroup, model.Principal.ValueString())
	assert.True(t, model.Replace.ValueBool())

	perms := map[string]string{}
	require.False(t, model.Permissions.ElementsAs(context.Background(), &perms, false).HasError())
	assert.Equal(t, map[string]string{"ViewBuilds": "allow", "EditBuildQuality": "deny"}, perms, "not set permissions are not adopted")
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Len(t, model.EffectivePermissions.Elements(), 3)
	assert.Len(t, model.InheritedPermissions.Elements(), 3)
}

func TestBuildDefinitionPermissions_importRejectsAMalformedID(t *testing.T) {
	r := buildDefinitionPermissionsTestResource(t, newBuildDefinitionPermissionsFakes(t).client)
	sch := buildDefinitionPermissionsTestSchema(t)
	for _, id := range []string{
		"nogroup",
		"/" + buildDefinitionPermissionsTestGroup,
		buildDefinitionPermissionsTestProject + "/42/",
		"42/" + buildDefinitionPermissionsTestGroup,
		"not-a-uuid/42/" + buildDefinitionPermissionsTestGroup,
		buildDefinitionPermissionsTestProject + "/dir/" + buildDefinitionPermissionsTestGroup,
	} {
		resp := resource.ImportStateResponse{State: tfsdk.State{
			Schema: sch.Schema,
			Raw:    tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil),
		}}
		r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: id}, &resp)
		assert.True(t, resp.Diagnostics.HasError(), "id %q", id)
	}
}

func TestBuildDefinitionPermissions_readKeepsTheCaseOfAConfiguredValue(t *testing.T) {
	details := &securityhelper.PrincipalACEDetails{
		ACLExists: true,
		Explicit: map[securityhelper.ActionName]securityhelper.PermissionType{
			"ViewBuilds": "allow", "EditBuildQuality": "deny", "DeleteBuilds": "notset",
		},
	}
	got := aclPermissionsManaged(details,
		map[string]string{"ViewBuilds": "Allow", "EditBuildQuality": "allow", "Gone": "deny"})

	assert.Equal(t, map[string]string{
		"ViewBuilds":       "Allow", // same value, configured case kept
		"EditBuildQuality": "deny",  // the service differs: drift is shown
	}, got)
}

func TestBuildDefinitionPermissions_readRemovesTheResourceWhenTheDefinitionIsGone(t *testing.T) {
	f := newBuildDefinitionPermissionsFakes(t)
	f.definitionFails(azuredevops.WrappedError{StatusCode: converter.Int(404)})
	r := buildDefinitionPermissionsTestResource(t, f.client)
	state := buildDefinitionPermissionsTestState(t, map[string]string{"ViewBuilds": "allow"})

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a build definition deleted outside Terraform removes the resource from state")
}

func TestBuildDefinitionPermissions_readReportsAnyOtherLookupFailure(t *testing.T) {
	f := newBuildDefinitionPermissionsFakes(t)
	f.definitionFails(azuredevops.WrappedError{StatusCode: converter.Int(500)})
	r := buildDefinitionPermissionsTestResource(t, f.client)
	state := buildDefinitionPermissionsTestState(t, map[string]string{"ViewBuilds": "allow"})

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	assert.True(t, resp.Diagnostics.HasError(), "only a 404 means gone")
	assert.False(t, resp.State.Raw.IsNull())
}

func TestBuildDefinitionPermissions_readKeepsCaseAndFillsTheComputedAttributes(t *testing.T) {
	f := newBuildDefinitionPermissionsFakes(t)
	f.definitionAt(`\`)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(buildDefinitionPermissionsBitView),
		EffectiveDeny:  converter.Int(0),
		InheritedAllow: converter.Int(0),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(buildDefinitionPermissionsACL(buildDefinitionPermissionsBitView, 0, ext, false), nil)
	r := buildDefinitionPermissionsTestResource(t, f.client)
	state := buildDefinitionPermissionsTestState(t, map[string]string{"ViewBuilds": "Allow"})

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model buildDefinitionPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, types.StringValue("Allow"), model.Permissions.Elements()["ViewBuilds"])
	assert.False(t, model.InheritPermissions.IsNull())
	assert.False(t, model.InheritPermissions.ValueBool())
	assert.Equal(t, types.StringValue("allow"), model.EffectivePermissions.Elements()["ViewBuilds"])
	assert.Equal(t, types.StringValue("notset"), model.InheritedPermissions.Elements()["ViewBuilds"])
}

func TestBuildDefinitionPermissions_deleteIsANoOpWhenTheDefinitionIsGone(t *testing.T) {
	f := newBuildDefinitionPermissionsFakes(t)
	f.definitionFails(azuredevops.WrappedError{StatusCode: converter.Int(404)})
	r := buildDefinitionPermissionsTestResource(t, f.client)
	state := buildDefinitionPermissionsTestState(t, map[string]string{"ViewBuilds": "allow"})

	resp := resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, &resp)

	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestBuildDefinitionPermissions_deleteClearsTheManagedPermissions(t *testing.T) {
	f := newBuildDefinitionPermissionsFakes(t)
	f.definitionAt(`\`)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(buildDefinitionPermissionsACL(buildDefinitionPermissionsBitView|buildDefinitionPermissionsBitDelete, 0, nil, true), nil)
	var posted security.AccessControlEntry
	var merge bool
	buildDefinitionPermissionsCaptureWrite(f, &posted, &merge)
	r := buildDefinitionPermissionsTestResource(t, f.client)
	state := buildDefinitionPermissionsTestState(t, map[string]string{"ViewBuilds": "allow"})

	resp := resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, buildDefinitionPermissionsBitDelete, *posted.Allow, "only the managed permission is cleared")
}

func TestBuildDefinitionPermissions_createWaitsForTheWriteAndFillsComputedValues(t *testing.T) {
	f := newBuildDefinitionPermissionsFakes(t)
	f.definitionAt(`\`)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(buildDefinitionPermissionsBitView),
		EffectiveDeny:  converter.Int(0),
		InheritedAllow: converter.Int(0),
		InheritedDeny:  converter.Int(0),
	}
	var posted security.AccessControlEntry
	var merge bool
	gomock.InOrder(
		// the ACE is read for the write (no ACL yet), then the read-back is stale once
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(buildDefinitionPermissionsACL(0, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(buildDefinitionPermissionsACL(buildDefinitionPermissionsBitView, 0, ext, true), nil),
	)
	buildDefinitionPermissionsCaptureWrite(f, &posted, &merge)
	r := buildDefinitionPermissionsTestResource(t, f.client)
	sch := buildDefinitionPermissionsTestSchema(t).Schema
	permMap := types.MapValueMust(types.StringType, map[string]attr.Value{"ViewBuilds": types.StringValue("Allow")})
	plan := tfsdk.Plan{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &buildDefinitionPermissionsModel{
		ID:                   types.StringUnknown(),
		ProjectID:            types.StringValue(buildDefinitionPermissionsTestProject),
		BuildDefinitionID:    types.StringValue("42"),
		Principal:            types.StringValue(buildDefinitionPermissionsTestGroup),
		Permissions:          permMap,
		Replace:              types.BoolValue(true),
		InheritPermissions:   types.BoolUnknown(),
		EffectivePermissions: types.MapUnknown(types.StringType),
		InheritedPermissions: types.MapUnknown(types.StringType),
		Timeouts:             aclPermissionsNullTimeouts(),
	}).HasError())

	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model buildDefinitionPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, buildDefinitionPermissionsTestProject+"/42/"+buildDefinitionPermissionsTestGroup, model.ID.ValueString())
	assert.Equal(t, types.StringValue("Allow"), model.Permissions.Elements()["ViewBuilds"], "the configured value is kept as written")
	assert.Equal(t, types.StringValue("allow"), model.EffectivePermissions.Elements()["ViewBuilds"], "computed values come from the converged read")
	assert.Equal(t, buildDefinitionPermissionsBitView, *posted.Allow)
	assert.False(t, merge, "replace = true posts merge = false")
}

func buildDefinitionPermissionsRunValidators(t *testing.T, vals []validator.Map, values map[string]attr.Value) bool {
	t.Helper()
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

func TestBuildDefinitionPermissions_permissionValuesAreCaseInsensitiveAndChecked(t *testing.T) {
	sch := buildDefinitionPermissionsTestSchema(t).Schema
	vals := sch.Attributes["permissions"].(interface{ MapValidators() []validator.Map }).MapValidators()
	require.NotEmpty(t, vals)

	assert.False(t, buildDefinitionPermissionsRunValidators(t, vals, map[string]attr.Value{
		"A": types.StringValue("Allow"), "B": types.StringValue("DENY"), "C": types.StringValue("NotSet"),
	}))
	assert.True(t, buildDefinitionPermissionsRunValidators(t, vals, map[string]attr.Value{"A": types.StringValue("maybe")}))
	assert.True(t, buildDefinitionPermissionsRunValidators(t, vals, map[string]attr.Value{"A": types.StringValue("")}))
}

func TestBuildDefinitionPermissionsDataSource_readsExplicitInheritedAndEffective(t *testing.T) {
	f := newBuildDefinitionPermissionsFakes(t)
	f.definitionAt(`\dir1`)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(buildDefinitionPermissionsBitView | buildDefinitionPermissionsBitDelete),
		EffectiveDeny:  converter.Int(0),
		InheritedAllow: converter.Int(buildDefinitionPermissionsBitDelete),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(buildDefinitionPermissionsACL(buildDefinitionPermissionsBitView, 0, ext, true), nil)

	ds := NewBuildDefinitionPermissionsDataSource()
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
	raw["project_id"] = tftypes.NewValue(tftypes.String, buildDefinitionPermissionsTestProject)
	raw["build_definition_id"] = tftypes.NewValue(tftypes.String, "42")
	raw["principal"] = tftypes.NewValue(tftypes.String, buildDefinitionPermissionsTestGroup)
	objType := sch.Type().TerraformType(context.Background())

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{
		Config: tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(objType, raw)},
	}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model buildDefinitionPermissionsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, buildDefinitionPermissionsTestProject+"/dir1/42/"+buildDefinitionPermissionsTestGroup, model.ID.ValueString())
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Equal(t, types.StringValue("allow"), model.Permissions.Elements()["ViewBuilds"])
	assert.Equal(t, types.StringValue("notset"), model.Permissions.Elements()["DeleteBuilds"])
	assert.Equal(t, types.StringValue("allow"), model.EffectivePermissions.Elements()["DeleteBuilds"])
	assert.Equal(t, types.StringValue("allow"), model.InheritedPermissions.Elements()["DeleteBuilds"])
}

func TestBuildDefinitionPermissionsDataSource_reportsAMissingDefinition(t *testing.T) {
	f := newBuildDefinitionPermissionsFakes(t)
	f.definitionFails(azuredevops.WrappedError{StatusCode: converter.Int(404)})

	ds := NewBuildDefinitionPermissionsDataSource()
	ds.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: f.client}, &datasource.ConfigureResponse{})
	var schResp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &schResp)
	sch := schResp.Schema
	raw := map[string]tftypes.Value{}
	for name, a := range sch.Attributes {
		raw[name] = tftypes.NewValue(a.GetType().TerraformType(context.Background()), nil)
	}
	raw["project_id"] = tftypes.NewValue(tftypes.String, buildDefinitionPermissionsTestProject)
	raw["build_definition_id"] = tftypes.NewValue(tftypes.String, "42")
	raw["principal"] = tftypes.NewValue(tftypes.String, buildDefinitionPermissionsTestGroup)
	objType := sch.Type().TerraformType(context.Background())

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{
		Config: tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(objType, raw)},
	}, &resp)

	assert.True(t, resp.Diagnostics.HasError())
}

func TestBuildDefinitionPermissions_tokenWaitSurvivesAFreshDefinitionNotYetServed(t *testing.T) {
	f := newBuildDefinitionPermissionsFakes(t)
	gomock.InOrder(
		f.build.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(404)}),
		f.build.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).Return(&build.BuildDefinition{Path: converter.String(`\`)}, nil),
	)

	token, err := waitForBuildDefinitionPermissionsToken(context.Background(), f.client, buildDefinitionPermissionsTestProject, "42", time.Second, time.Millisecond)

	require.NoError(t, err)
	assert.Equal(t, buildDefinitionPermissionsTestProject+"/42", token)
}

func TestBuildDefinitionPermissions_tokenWaitFailsWhenTheDefinitionNeverAppears(t *testing.T) {
	f := newBuildDefinitionPermissionsFakes(t)
	f.definitionFails(azuredevops.WrappedError{StatusCode: converter.Int(404)})

	_, err := waitForBuildDefinitionPermissionsToken(context.Background(), f.client, buildDefinitionPermissionsTestProject, "42", 30*time.Millisecond, time.Millisecond)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "still not found")
}

func TestBuildDefinitionPermissions_tokenWaitDoesNotRetryOtherFailures(t *testing.T) {
	f := newBuildDefinitionPermissionsFakes(t)
	f.build.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500)}).Times(1)

	_, err := waitForBuildDefinitionPermissionsToken(context.Background(), f.client, buildDefinitionPermissionsTestProject, "42", time.Second, time.Millisecond)

	require.Error(t, err)
}

func TestBuildDefinitionPermissions_idIsRecomputedBecauseTheTokenFollowsTheFolder(t *testing.T) {
	sch := buildDefinitionPermissionsTestSchema(t).Schema
	idAttr := sch.Attributes["id"].(interface{ StringPlanModifiers() []planmodifier.String })

	assert.Empty(t, idAttr.StringPlanModifiers(), "a kept id would go stale when the definition moves to another folder")
}
