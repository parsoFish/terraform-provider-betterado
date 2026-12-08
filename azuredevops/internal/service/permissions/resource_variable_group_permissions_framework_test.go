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
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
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

type variableGroupPermissionsModel struct {
	ID                   types.String   `tfsdk:"id"`
	ProjectID            types.String   `tfsdk:"project_id"`
	VariableGroupID      types.String   `tfsdk:"variable_group_id"`
	Principal            types.String   `tfsdk:"principal"`
	Permissions          types.Map      `tfsdk:"permissions"`
	Replace              types.Bool     `tfsdk:"replace"`
	InheritPermissions   types.Bool     `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map      `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map      `tfsdk:"inherited_permissions"`
	Timeouts             timeouts.Value `tfsdk:"timeouts"`
}

type variableGroupPermissionsDataModel struct {
	ID                   types.String `tfsdk:"id"`
	ProjectID            types.String `tfsdk:"project_id"`
	VariableGroupID      types.String `tfsdk:"variable_group_id"`
	Principal            types.String `tfsdk:"principal"`
	Permissions          types.Map    `tfsdk:"permissions"`
	InheritPermissions   types.Bool   `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map    `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map    `tfsdk:"inherited_permissions"`
}

const (
	variableGroupPermissionsTestProject    = "11111111-2222-3333-4444-555555555555"
	variableGroupPermissionsTestDescriptor = "Microsoft.TeamFoundation.Identity;S-1-9-1551374245-1"
	variableGroupPermissionsTestGroup      = "vssgp.Uy0xLTktMTIzNDU2"
	variableGroupPermissionsTestVG         = "42"
	variableGroupPermissionsTestToken      = "Library/" + variableGroupPermissionsTestProject + "/VariableGroup/" + variableGroupPermissionsTestVG
	variableGroupPermissionsBitView        = 1
	variableGroupPermissionsBitUse         = 2
	variableGroupPermissionsBitOwner       = 4
)

func init() {
	// Keep the sync-loop unit tests fast.
	aclPermissionsPollInterval = time.Millisecond
}

type variableGroupPermissionsFakes struct {
	security *azdosdkmocks.MockSecurityClient
	client   *client.AggregatedClient
}

// newVariableGroupPermissionsFakes wires mocks for the namespace definition and the identity
// lookup; the ACL answers are scripted per test.
func newVariableGroupPermissionsFakes(t *testing.T) *variableGroupPermissionsFakes {
	t.Helper()
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	ident := azdosdkmocks.NewMockIdentityClient(ctrl)

	sec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).
		Return(&[]security.SecurityNamespaceDescription{{Actions: &[]security.ActionDefinition{
			{Name: converter.String("View"), Bit: converter.Int(variableGroupPermissionsBitView)},
			{Name: converter.String("Use"), Bit: converter.Int(variableGroupPermissionsBitUse)},
			{Name: converter.String("Owner"), Bit: converter.Int(variableGroupPermissionsBitOwner)},
		}}}, nil).AnyTimes()
	ident.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).
		Return(&[]identity.Identity{{
			Descriptor:        converter.String(variableGroupPermissionsTestDescriptor),
			SubjectDescriptor: converter.String(variableGroupPermissionsTestGroup),
		}}, nil).AnyTimes()

	return &variableGroupPermissionsFakes{
		security: sec,
		client: &client.AggregatedClient{
			Ctx:            context.Background(),
			SecurityClient: sec,
			IdentityClient: ident,
		},
	}
}

// variableGroupPermissionsACL builds the ACL the service returns for the test principal.
func variableGroupPermissionsACL(allow, deny int, ext *security.AceExtendedInformation, inherit bool) *[]security.AccessControlList {
	return &[]security.AccessControlList{{
		InheritPermissions: &inherit,
		AcesDictionary: &map[string]security.AccessControlEntry{
			variableGroupPermissionsTestDescriptor: {
				Descriptor:   converter.String(variableGroupPermissionsTestDescriptor),
				Allow:        &allow,
				Deny:         &deny,
				ExtendedInfo: ext,
			},
		},
	}}
}

func variableGroupPermissionsTestNamespace(t *testing.T, f *variableGroupPermissionsFakes) *securityhelper.SecurityNamespace {
	t.Helper()
	sn, err := newVariableGroupPermissionsNamespace(f.client, variableGroupPermissionsTestProject, variableGroupPermissionsTestVG)
	require.NoError(t, err)
	return sn
}

func TestVariableGroupPermissions_tokenAndID(t *testing.T) {
	assert.Equal(t, variableGroupPermissionsTestToken,
		variableGroupPermissionsToken(variableGroupPermissionsTestProject, variableGroupPermissionsTestVG))

	token, principal, err := parseVariableGroupPermissionsID(variableGroupPermissionsTestToken + "/" + variableGroupPermissionsTestGroup)
	require.NoError(t, err)
	assert.Equal(t, variableGroupPermissionsTestToken, token)
	assert.Equal(t, variableGroupPermissionsTestGroup, principal)

	for _, id := range []string{"", "nogroup", "/x", "token/"} {
		_, _, err := parseVariableGroupPermissionsID(id)
		assert.Error(t, err, "id %q", id)
	}

	project, vg, err := variableGroupPermissionsFromToken(variableGroupPermissionsTestToken)
	require.NoError(t, err)
	assert.Equal(t, variableGroupPermissionsTestProject, project)
	assert.Equal(t, variableGroupPermissionsTestVG, vg)
	for _, token := range []string{
		"Library/not-a-uuid/VariableGroup/42",
		variableGroupPermissionsTestProject + "/VariableGroup/42",
		"Build/" + variableGroupPermissionsTestProject + "/VariableGroup/42",
		"Library/" + variableGroupPermissionsTestProject,                          // a library token, not a variable group
		"Library/" + variableGroupPermissionsTestProject + "/VariableGroup/",      // no variable group
		"Library/" + variableGroupPermissionsTestProject + "/VariableGroup/42/43", // too deep
	} {
		_, _, err := variableGroupPermissionsFromToken(token)
		assert.Error(t, err, "token %q", token)
	}
}

func TestVariableGroupPermissions_waitSurvivesAStaleRead(t *testing.T) {
	f := newVariableGroupPermissionsFakes(t)
	gomock.InOrder(
		// the write is not visible yet
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(variableGroupPermissionsACL(0, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(variableGroupPermissionsACL(variableGroupPermissionsBitView, variableGroupPermissionsBitOwner, nil, true), nil),
	)
	want := map[securityhelper.ActionName]securityhelper.PermissionType{
		"View":  securityhelper.PermissionTypeValues.Allow,
		"Owner": securityhelper.PermissionTypeValues.Deny,
	}

	details, err := aclPermissionsWait(context.Background(), variableGroupPermissionsTestNamespace(t, f),
		variableGroupPermissionsTestGroup, want, false, time.Second, time.Millisecond, variableGroupPermissionsSpec().Wait)

	require.NoError(t, err)
	assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Explicit["View"])
}

// The old loop fell through silently after its deadline and reported success.
func TestVariableGroupPermissions_waitFailsWhenTheServiceNeverConverges(t *testing.T) {
	f := newVariableGroupPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(variableGroupPermissionsACL(0, 0, nil, true), nil).AnyTimes()
	want := map[securityhelper.ActionName]securityhelper.PermissionType{
		"View": securityhelper.PermissionTypeValues.Allow,
	}

	_, err := aclPermissionsWait(context.Background(), variableGroupPermissionsTestNamespace(t, f),
		variableGroupPermissionsTestGroup, want, false, 30*time.Millisecond, time.Millisecond, variableGroupPermissionsSpec().Wait)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "timed out")
	assert.Contains(t, err.Error(), "View")
}

func TestVariableGroupPermissions_waitHonoursACancelledContext(t *testing.T) {
	f := newVariableGroupPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(variableGroupPermissionsACL(0, 0, nil, true), nil).AnyTimes()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := aclPermissionsWait(ctx, variableGroupPermissionsTestNamespace(t, f), variableGroupPermissionsTestGroup,
		map[securityhelper.ActionName]securityhelper.PermissionType{"View": securityhelper.PermissionTypeValues.Allow},
		false, time.Minute, time.Millisecond, variableGroupPermissionsSpec().Wait)

	require.ErrorIs(t, err, context.Canceled)
}

func TestVariableGroupPermissions_waitForAReplaceSeesUnmanagedBitsDropped(t *testing.T) {
	f := newVariableGroupPermissionsFakes(t)
	gomock.InOrder(
		// the named permission is already set, the unmanaged Owner has not been cleared yet
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(variableGroupPermissionsACL(variableGroupPermissionsBitView|variableGroupPermissionsBitOwner, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(variableGroupPermissionsACL(variableGroupPermissionsBitView, 0, nil, true), nil),
	)
	want := map[securityhelper.ActionName]securityhelper.PermissionType{"View": securityhelper.PermissionTypeValues.Allow}

	details, err := aclPermissionsWait(context.Background(), variableGroupPermissionsTestNamespace(t, f),
		variableGroupPermissionsTestGroup, want, true, time.Second, time.Millisecond, variableGroupPermissionsSpec().Wait)

	require.NoError(t, err)
	assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, details.Explicit["Owner"])
}

// Writing only "notset" can leave no ACL at all; that is converged, not a timeout.
func TestVariableGroupPermissions_waitAcceptsAnAbsentACLForNotSetOnly(t *testing.T) {
	f := newVariableGroupPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(&[]security.AccessControlList{}, nil).AnyTimes()

	_, err := aclPermissionsWait(context.Background(), variableGroupPermissionsTestNamespace(t, f), variableGroupPermissionsTestGroup,
		map[securityhelper.ActionName]securityhelper.PermissionType{"View": securityhelper.PermissionTypeValues.NotSet},
		true, 30*time.Millisecond, time.Millisecond, variableGroupPermissionsSpec().Wait)
	require.NoError(t, err)

	_, err = aclPermissionsWait(context.Background(), variableGroupPermissionsTestNamespace(t, f), variableGroupPermissionsTestGroup,
		map[securityhelper.ActionName]securityhelper.PermissionType{"View": securityhelper.PermissionTypeValues.Allow},
		true, 30*time.Millisecond, time.Millisecond, variableGroupPermissionsSpec().Wait)
	require.Error(t, err, "an allowed permission needs an ACL")
}

// variableGroupPermissionsCaptureWrite records the ACE the next SetAccessControlEntries call posts.
func variableGroupPermissionsCaptureWrite(f *variableGroupPermissionsFakes, posted *security.AccessControlEntry, merge *bool) {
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

// replace = true used to keep the bits the configuration does not name, because the
// ACE was seeded from the existing one; it now drops them, and merge keeps them.
func TestVariableGroupPermissions_replaceDropsPermissionsTheConfigDoesNotName(t *testing.T) {
	for _, tc := range []struct {
		name          string
		replace       bool
		dropUnmanaged bool
		wantAllow     int
		wantMerge     bool
	}{
		// Owner is set on the ACE and not named by the config.
		{"replace drops it", true, true, variableGroupPermissionsBitView, false},
		{"replace without drop keeps it", true, false, variableGroupPermissionsBitView | variableGroupPermissionsBitOwner, false},
		{"merge keeps it", false, true, variableGroupPermissionsBitView | variableGroupPermissionsBitOwner, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newVariableGroupPermissionsFakes(t)
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
				Return(variableGroupPermissionsACL(variableGroupPermissionsBitOwner, 0, nil, true), nil)
			var posted security.AccessControlEntry
			var merge bool
			variableGroupPermissionsCaptureWrite(f, &posted, &merge)

			err := variableGroupPermissionsTestNamespace(t, f).SetPrincipalPermissions(&[]securityhelper.SetPrincipalPermission{{
				Replace:       tc.replace,
				DropUnmanaged: tc.dropUnmanaged,
				PrincipalPermission: securityhelper.PrincipalPermission{
					SubjectDescriptor: variableGroupPermissionsTestGroup,
					Permissions:       map[securityhelper.ActionName]securityhelper.PermissionType{"View": securityhelper.PermissionTypeValues.Allow},
				},
			}})

			require.NoError(t, err)
			assert.Equal(t, tc.wantAllow, *posted.Allow)
			assert.Equal(t, tc.wantMerge, merge)
		})
	}
}

func variableGroupPermissionsTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewVariableGroupPermissionsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func variableGroupPermissionsTestResource(t *testing.T, c *client.AggregatedClient) resource.Resource {
	t.Helper()
	r := NewVariableGroupPermissionsResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{ProviderData: c}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return r
}

// variableGroupPermissionsTestState is a state holding the permissions of the test group on the library.
func variableGroupPermissionsTestState(t *testing.T, perms map[string]string) tfsdk.State {
	t.Helper()
	sch := variableGroupPermissionsTestSchema(t).Schema
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	permMap, diags := types.MapValueFrom(context.Background(), types.StringType, perms)
	require.False(t, diags.HasError())
	model := variableGroupPermissionsModel{
		ID:                   types.StringValue(variableGroupPermissionsTestToken + "/" + variableGroupPermissionsTestGroup),
		ProjectID:            types.StringValue(variableGroupPermissionsTestProject),
		VariableGroupID:      types.StringValue(variableGroupPermissionsTestVG),
		Principal:            types.StringValue(variableGroupPermissionsTestGroup),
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

func TestVariableGroupPermissions_readRemovesTheResourceWhenTheACLIsGone(t *testing.T) {
	f := newVariableGroupPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil)
	r := variableGroupPermissionsTestResource(t, f.client)
	state := variableGroupPermissionsTestState(t, map[string]string{"View": "allow"})

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull())
}

func TestVariableGroupPermissions_readKeepsAResourceThatOnlyManagesNotSet(t *testing.T) {
	f := newVariableGroupPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil)
	r := variableGroupPermissionsTestResource(t, f.client)
	state := variableGroupPermissionsTestState(t, map[string]string{"View": "notset"})

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, resp.State.Raw.IsNull())
}

func TestVariableGroupPermissions_readReportsAFailedACLLookup(t *testing.T) {
	f := newVariableGroupPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable"))
	r := variableGroupPermissionsTestResource(t, f.client)
	state := variableGroupPermissionsTestState(t, map[string]string{"View": "allow"})

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.True(t, resp.Diagnostics.HasError(), "an error that is not a missing ACL is never swallowed")
	assert.False(t, resp.State.Raw.IsNull())
}

func TestVariableGroupPermissions_readFillsTheComputedAttributes(t *testing.T) {
	f := newVariableGroupPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(variableGroupPermissionsBitView | variableGroupPermissionsBitUse),
		EffectiveDeny:  converter.Int(0),
		InheritedAllow: converter.Int(variableGroupPermissionsBitUse),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(variableGroupPermissionsACL(variableGroupPermissionsBitView, 0, ext, false), nil)
	r := variableGroupPermissionsTestResource(t, f.client)
	state := variableGroupPermissionsTestState(t, map[string]string{"View": "Allow", "Owner": "deny"})

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model variableGroupPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.False(t, model.InheritPermissions.IsNull())
	assert.False(t, model.InheritPermissions.ValueBool())
	assert.Equal(t, types.StringValue("allow"), model.EffectivePermissions.Elements()["Use"])
	assert.Equal(t, types.StringValue("notset"), model.InheritedPermissions.Elements()["View"])
	assert.Equal(t, types.StringValue("allow"), model.InheritedPermissions.Elements()["Use"])
	got := map[string]string{}
	require.False(t, model.Permissions.ElementsAs(context.Background(), &got, false).HasError())
	assert.Equal(t, map[string]string{"View": "Allow", "Owner": "notset"}, got, "configured case kept, drift shown")
}

func TestVariableGroupPermissions_deleteClearsTheManagedPermissions(t *testing.T) {
	f := newVariableGroupPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(variableGroupPermissionsACL(variableGroupPermissionsBitView|variableGroupPermissionsBitOwner, variableGroupPermissionsBitUse, nil, true), nil)
	var posted security.AccessControlEntry
	var merge bool
	variableGroupPermissionsCaptureWrite(f, &posted, &merge)
	r := variableGroupPermissionsTestResource(t, f.client)
	state := variableGroupPermissionsTestState(t, map[string]string{"View": "allow", "Use": "deny"})

	resp := resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, variableGroupPermissionsBitOwner, *posted.Allow, "only the managed permissions are cleared")
	assert.Zero(t, *posted.Deny)
	assert.False(t, merge)
}

func TestVariableGroupPermissions_applyWaitsForAStaleReadAndFillsTheModel(t *testing.T) {
	f := newVariableGroupPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(variableGroupPermissionsBitView),
		EffectiveDeny:  converter.Int(0),
		InheritedAllow: converter.Int(0),
		InheritedDeny:  converter.Int(0),
	}
	gomock.InOrder(
		// the ACL read for the write, then a stale poll, then the converged poll
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(&[]security.AccessControlList{}, nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(variableGroupPermissionsACL(0, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(variableGroupPermissionsACL(variableGroupPermissionsBitView, 0, ext, true), nil),
	)
	var posted security.AccessControlEntry
	var merge bool
	variableGroupPermissionsCaptureWrite(f, &posted, &merge)
	r := &aclPermissionsResource{spec: variableGroupPermissionsSpec(), client: f.client}
	model := variableGroupPermissionsModel{
		ProjectID:       types.StringValue(variableGroupPermissionsTestProject),
		VariableGroupID: types.StringValue(variableGroupPermissionsTestVG),
		Principal:       types.StringValue(variableGroupPermissionsTestGroup),
		Permissions:     types.MapValueMust(types.StringType, map[string]attr.Value{"View": types.StringValue("Allow")}),
		Replace:         types.BoolValue(true),
	}

	err := aclPermissionsTestApply(t, r, &model, time.Second)

	require.NoError(t, err)
	assert.Equal(t, variableGroupPermissionsTestToken+"/"+variableGroupPermissionsTestGroup, model.ID.ValueString())
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Equal(t, types.StringValue("allow"), model.EffectivePermissions.Elements()["View"])
	assert.Equal(t, types.StringValue("notset"), model.InheritedPermissions.Elements()["View"])
	assert.False(t, merge)
}

func TestVariableGroupPermissions_applyFailsWhenTheServiceNeverShowsTheWrite(t *testing.T) {
	f := newVariableGroupPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(variableGroupPermissionsACL(0, 0, nil, true), nil).AnyTimes()
	var posted security.AccessControlEntry
	var merge bool
	variableGroupPermissionsCaptureWrite(f, &posted, &merge)
	r := &aclPermissionsResource{spec: variableGroupPermissionsSpec(), client: f.client}
	model := variableGroupPermissionsModel{
		ProjectID:       types.StringValue(variableGroupPermissionsTestProject),
		VariableGroupID: types.StringValue(variableGroupPermissionsTestVG),
		Principal:       types.StringValue(variableGroupPermissionsTestGroup),
		Permissions:     types.MapValueMust(types.StringType, map[string]attr.Value{"View": types.StringValue("allow")}),
		Replace:         types.BoolValue(true),
	}

	err := aclPermissionsTestApply(t, r, &model, 30*time.Millisecond)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "timed out")
}

func variableGroupPermissionsEmptyImportResponse(t *testing.T) resource.ImportStateResponse {
	t.Helper()
	sch := variableGroupPermissionsTestSchema(t)
	return resource.ImportStateResponse{State: tfsdk.State{
		Schema: sch.Schema,
		Raw:    tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil),
	}}
}

func TestVariableGroupPermissions_importAdoptsEveryPermissionTheACESets(t *testing.T) {
	f := newVariableGroupPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(variableGroupPermissionsBitView),
		EffectiveDeny:  converter.Int(variableGroupPermissionsBitUse),
		InheritedAllow: converter.Int(0),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(variableGroupPermissionsACL(variableGroupPermissionsBitView, variableGroupPermissionsBitUse, ext, true), nil)
	r := variableGroupPermissionsTestResource(t, f.client)

	resp := variableGroupPermissionsEmptyImportResponse(t)
	r.(resource.ResourceWithImportState).ImportState(context.Background(),
		resource.ImportStateRequest{ID: variableGroupPermissionsTestToken + "/" + variableGroupPermissionsTestGroup}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model variableGroupPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, variableGroupPermissionsTestProject, model.ProjectID.ValueString())
	assert.Equal(t, variableGroupPermissionsTestVG, model.VariableGroupID.ValueString())
	assert.Equal(t, variableGroupPermissionsTestGroup, model.Principal.ValueString())
	assert.Equal(t, variableGroupPermissionsTestToken+"/"+variableGroupPermissionsTestGroup, model.ID.ValueString())
	assert.True(t, model.Replace.ValueBool())

	perms := map[string]string{}
	require.False(t, model.Permissions.ElementsAs(context.Background(), &perms, false).HasError())
	assert.Equal(t, map[string]string{"View": "allow", "Use": "deny"}, perms, "not set permissions are not adopted")
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Len(t, model.EffectivePermissions.Elements(), 3)
	assert.Len(t, model.InheritedPermissions.Elements(), 3)
}

func TestVariableGroupPermissions_importRejectsAMalformedIDOrAMissingACL(t *testing.T) {
	f := newVariableGroupPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil)
	r := variableGroupPermissionsTestResource(t, f.client)
	for _, id := range []string{
		"nogroup",
		"Library/not-a-uuid/VariableGroup/42/" + variableGroupPermissionsTestGroup,
		"Library/" + variableGroupPermissionsTestProject + "/" + variableGroupPermissionsTestGroup, // a library token
		"Build/" + variableGroupPermissionsTestProject + "/" + variableGroupPermissionsTestGroup,
		variableGroupPermissionsTestToken + "/" + variableGroupPermissionsTestGroup, // no ACL
	} {
		resp := variableGroupPermissionsEmptyImportResponse(t)
		r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: id}, &resp)
		assert.True(t, resp.Diagnostics.HasError(), "id %q", id)
	}
}

func TestVariableGroupPermissions_readKeepsTheCaseOfAConfiguredValue(t *testing.T) {
	details := &securityhelper.PrincipalACEDetails{
		ACLExists: true,
		Explicit: map[securityhelper.ActionName]securityhelper.PermissionType{
			"View": "allow", "Use": "deny", "Owner": "notset",
		},
	}
	got := aclPermissionsManaged(details,
		map[string]string{"View": "Allow", "Use": "allow", "Gone": "deny"})

	assert.Equal(t, map[string]string{
		"View": "Allow", // same value, configured case kept
		"Use":  "deny",  // the service differs: drift is shown
	}, got)
}

func TestVariableGroupPermissions_permissionValuesAreCaseInsensitiveAndChecked(t *testing.T) {
	sch := variableGroupPermissionsTestSchema(t).Schema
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

func variableGroupPermissionsTestDataRead(t *testing.T, c *client.AggregatedClient) datasource.ReadResponse {
	t.Helper()
	ds := NewVariableGroupPermissionsDataSource()
	var cfgResp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: c}, &cfgResp)
	require.False(t, cfgResp.Diagnostics.HasError())
	var schResp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &schResp)
	sch := schResp.Schema
	raw := map[string]tftypes.Value{}
	for name, a := range sch.Attributes {
		raw[name] = tftypes.NewValue(a.GetType().TerraformType(context.Background()), nil)
	}
	raw["project_id"] = tftypes.NewValue(tftypes.String, variableGroupPermissionsTestProject)
	raw["variable_group_id"] = tftypes.NewValue(tftypes.String, variableGroupPermissionsTestVG)
	raw["principal"] = tftypes.NewValue(tftypes.String, variableGroupPermissionsTestGroup)
	objType := sch.Type().TerraformType(context.Background())

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{
		Config: tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(objType, raw)},
	}, &resp)
	return resp
}

func TestVariableGroupPermissionsDataSource_readsExplicitInheritedAndEffective(t *testing.T) {
	f := newVariableGroupPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(variableGroupPermissionsBitView | variableGroupPermissionsBitOwner),
		EffectiveDeny:  converter.Int(0),
		InheritedAllow: converter.Int(variableGroupPermissionsBitOwner),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(variableGroupPermissionsACL(variableGroupPermissionsBitView, 0, ext, true), nil)

	resp := variableGroupPermissionsTestDataRead(t, f.client)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model variableGroupPermissionsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, variableGroupPermissionsTestToken+"/"+variableGroupPermissionsTestGroup, model.ID.ValueString())
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Equal(t, types.StringValue("allow"), model.Permissions.Elements()["View"])
	assert.Equal(t, types.StringValue("notset"), model.Permissions.Elements()["Owner"])
	assert.Equal(t, types.StringValue("allow"), model.EffectivePermissions.Elements()["Owner"])
	assert.Equal(t, types.StringValue("allow"), model.InheritedPermissions.Elements()["Owner"])
}

func TestVariableGroupPermissionsDataSource_aTokenWithoutACLIsAllNotSet(t *testing.T) {
	f := newVariableGroupPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil)

	resp := variableGroupPermissionsTestDataRead(t, f.client)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model variableGroupPermissionsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.True(t, model.InheritPermissions.IsNull())
	assert.True(t, model.EffectivePermissions.IsNull())
	assert.Equal(t, types.StringValue("notset"), model.Permissions.Elements()["View"])
}

func TestVariableGroupPermissionsDataSource_reportsAFailedLookup(t *testing.T) {
	f := newVariableGroupPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable"))

	resp := variableGroupPermissionsTestDataRead(t, f.client)

	require.True(t, resp.Diagnostics.HasError())
}

// The resource's own write path: replace (the default) clears what the config does not
// name, replace = false keeps it.
func TestVariableGroupPermissions_applyHonoursReplace(t *testing.T) {
	for _, tc := range []struct {
		name      string
		replace   bool
		wantAllow int
		wantMerge bool
	}{
		{"replace", true, variableGroupPermissionsBitView, false},
		{"merge", false, variableGroupPermissionsBitView | variableGroupPermissionsBitOwner, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newVariableGroupPermissionsFakes(t)
			// the ACE holds the unmanaged Owner; every later read shows what was written
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
				Return(variableGroupPermissionsACL(variableGroupPermissionsBitOwner, 0, nil, true), nil)
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
				Return(variableGroupPermissionsACL(tc.wantAllow, 0, nil, true), nil).AnyTimes()
			var posted security.AccessControlEntry
			var merge bool
			variableGroupPermissionsCaptureWrite(f, &posted, &merge)
			r := &aclPermissionsResource{spec: variableGroupPermissionsSpec(), client: f.client}
			model := variableGroupPermissionsModel{
				ProjectID:       types.StringValue(variableGroupPermissionsTestProject),
				VariableGroupID: types.StringValue(variableGroupPermissionsTestVG),
				Principal:       types.StringValue(variableGroupPermissionsTestGroup),
				Permissions:     types.MapValueMust(types.StringType, map[string]attr.Value{"View": types.StringValue("allow")}),
				Replace:         types.BoolValue(tc.replace),
			}

			require.NoError(t, aclPermissionsTestApply(t, r, &model, time.Second))

			assert.Equal(t, tc.wantAllow, *posted.Allow)
			assert.Equal(t, tc.wantMerge, merge)
		})
	}
}
