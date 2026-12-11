//go:build all || permissions

package permissions

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"

	"github.com/hashicorp/terraform-plugin-framework/attr"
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

type libraryPermissionsModel struct {
	ID                   types.String   `tfsdk:"id"`
	ProjectID            types.String   `tfsdk:"project_id"`
	Principal            types.String   `tfsdk:"principal"`
	Permissions          types.Map      `tfsdk:"permissions"`
	Replace              types.Bool     `tfsdk:"replace"`
	InheritPermissions   types.Bool     `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map      `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map      `tfsdk:"inherited_permissions"`
	Timeouts             timeouts.Value `tfsdk:"timeouts"`
}

const (
	libraryPermissionsTestProject    = "11111111-2222-3333-4444-555555555555"
	libraryPermissionsTestDescriptor = "Microsoft.TeamFoundation.Identity;S-1-9-1551374245-1"
	libraryPermissionsTestGroup      = "vssgp.Uy0xLTktMTIzNDU2"
	libraryPermissionsBitView        = 1
	libraryPermissionsBitUse         = 2
	libraryPermissionsBitOwner       = 4
)

func init() {
	// Keep the sync-loop unit tests fast.
	aclPermissionsPollInterval = time.Millisecond
}

type libraryPermissionsFakes struct {
	security *azdosdkmocks.MockSecurityClient
	client   *client.AggregatedClient
}

// newLibraryPermissionsFakes wires mocks for the namespace definition and the identity
// lookup; the ACL answers are scripted per test.
func newLibraryPermissionsFakes(t *testing.T) *libraryPermissionsFakes {
	t.Helper()
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	ident := azdosdkmocks.NewMockIdentityClient(ctrl)

	sec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).
		Return(&[]security.SecurityNamespaceDescription{{Actions: &[]security.ActionDefinition{
			{Name: converter.String("View"), Bit: converter.Int(libraryPermissionsBitView)},
			{Name: converter.String("Use"), Bit: converter.Int(libraryPermissionsBitUse)},
			{Name: converter.String("Owner"), Bit: converter.Int(libraryPermissionsBitOwner)},
		}}}, nil).AnyTimes()
	ident.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).
		Return(&[]identity.Identity{{
			Descriptor:        converter.String(libraryPermissionsTestDescriptor),
			SubjectDescriptor: converter.String(libraryPermissionsTestGroup),
		}}, nil).AnyTimes()

	return &libraryPermissionsFakes{
		security: sec,
		client: &client.AggregatedClient{
			SecurityClient: sec,
			IdentityClient: ident,
		},
	}
}

// libraryPermissionsACL builds the ACL the service returns for the test principal.
func libraryPermissionsACL(allow, deny int, ext *security.AceExtendedInformation, inherit bool) *[]security.AccessControlList {
	return &[]security.AccessControlList{{
		InheritPermissions: &inherit,
		AcesDictionary: &map[string]security.AccessControlEntry{
			libraryPermissionsTestDescriptor: {
				Descriptor:   converter.String(libraryPermissionsTestDescriptor),
				Allow:        &allow,
				Deny:         &deny,
				ExtendedInfo: ext,
			},
		},
	}}
}

func TestLibraryPermissions_tokenAndID(t *testing.T) {
	assert.Equal(t, "Library/"+libraryPermissionsTestProject, libraryPermissionsToken(libraryPermissionsTestProject))

	token, principal, err := parseLibraryPermissionsID("Library/" + libraryPermissionsTestProject + "/" + libraryPermissionsTestGroup)
	require.NoError(t, err)
	assert.Equal(t, "Library/"+libraryPermissionsTestProject, token)
	assert.Equal(t, libraryPermissionsTestGroup, principal)

	for _, id := range []string{"", "nogroup", "/x", "token/"} {
		_, _, err := parseLibraryPermissionsID(id)
		assert.Error(t, err, "id %q", id)
	}

	project, err := libraryPermissionsProjectFromToken("Library/" + libraryPermissionsTestProject)
	require.NoError(t, err)
	assert.Equal(t, libraryPermissionsTestProject, project)
	for _, token := range []string{"Library/not-a-uuid", libraryPermissionsTestProject, "Build/" + libraryPermissionsTestProject} {
		_, err := libraryPermissionsProjectFromToken(token)
		assert.Error(t, err, "token %q", token)
	}
}

// libraryPermissionsCaptureWrite records the ACE the next SetAccessControlEntries call posts.
func libraryPermissionsCaptureWrite(f *libraryPermissionsFakes, posted *security.AccessControlEntry, merge *bool) {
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

func libraryPermissionsTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewLibraryPermissionsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func libraryPermissionsTestResource(t *testing.T, c *client.AggregatedClient) resource.Resource {
	t.Helper()
	r := NewLibraryPermissionsResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{ProviderData: c}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return r
}

func TestLibraryPermissions_applyWaitsForAStaleReadAndFillsTheModel(t *testing.T) {
	f := newLibraryPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(libraryPermissionsBitView),
		EffectiveDeny:  converter.Int(0),
		InheritedAllow: converter.Int(0),
		InheritedDeny:  converter.Int(0),
	}
	gomock.InOrder(
		// the ACL read for the write, then a stale poll, then the converged poll
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(&[]security.AccessControlList{}, nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(libraryPermissionsACL(0, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(libraryPermissionsACL(libraryPermissionsBitView, 0, ext, true), nil).AnyTimes(),
	)
	var posted security.AccessControlEntry
	var merge bool
	libraryPermissionsCaptureWrite(f, &posted, &merge)
	r := &aclPermissionsResource{spec: libraryPermissionsSpec(), client: f.client}
	model := libraryPermissionsModel{
		ProjectID:   types.StringValue(libraryPermissionsTestProject),
		Principal:   types.StringValue(libraryPermissionsTestGroup),
		Permissions: types.MapValueMust(types.StringType, map[string]attr.Value{"View": types.StringValue("Allow")}),
		Replace:     types.BoolValue(true),
	}

	err := aclPermissionsTestApply(t, r, &model, time.Second)

	require.NoError(t, err)
	assert.Equal(t, "Library/"+libraryPermissionsTestProject+"/"+libraryPermissionsTestGroup, model.ID.ValueString())
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Equal(t, types.StringValue("allow"), model.EffectivePermissions.Elements()["View"])
	assert.Equal(t, types.StringValue("notset"), model.InheritedPermissions.Elements()["View"])
	assert.False(t, merge)
}

func TestLibraryPermissions_applyFailsWhenTheServiceNeverShowsTheWrite(t *testing.T) {
	f := newLibraryPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(libraryPermissionsACL(0, 0, nil, true), nil).AnyTimes()
	var posted security.AccessControlEntry
	var merge bool
	libraryPermissionsCaptureWrite(f, &posted, &merge)
	r := &aclPermissionsResource{spec: libraryPermissionsSpec(), client: f.client}
	model := libraryPermissionsModel{
		ProjectID:   types.StringValue(libraryPermissionsTestProject),
		Principal:   types.StringValue(libraryPermissionsTestGroup),
		Permissions: types.MapValueMust(types.StringType, map[string]attr.Value{"View": types.StringValue("allow")}),
		Replace:     types.BoolValue(true),
	}

	err := aclPermissionsTestApply(t, r, &model, 30*time.Millisecond)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "timed out")
}

func libraryPermissionsEmptyImportResponse(t *testing.T) resource.ImportStateResponse {
	t.Helper()
	sch := libraryPermissionsTestSchema(t)
	return resource.ImportStateResponse{State: tfsdk.State{
		Schema: sch.Schema,
		Raw:    tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil),
	}}
}

func TestLibraryPermissions_importRejectsAMalformedIDOrAMissingACL(t *testing.T) {
	f := newLibraryPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil).AnyTimes()
	r := libraryPermissionsTestResource(t, f.client)
	for _, id := range []string{
		"nogroup",
		"Library/not-a-uuid/" + libraryPermissionsTestGroup,
		"Build/" + libraryPermissionsTestProject + "/" + libraryPermissionsTestGroup,
		"Library/" + libraryPermissionsTestProject + "/" + libraryPermissionsTestGroup, // no ACL
	} {
		resp := libraryPermissionsEmptyImportResponse(t)
		r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: id}, &resp)
		assert.True(t, resp.Diagnostics.HasError(), "id %q", id)
	}
}

// The resource's own write path: replace (the default) clears what the config does not
// name, replace = false keeps it.
func TestLibraryPermissions_applyHonoursReplace(t *testing.T) {
	for _, tc := range []struct {
		name      string
		replace   bool
		wantAllow int
		wantMerge bool
	}{
		{"replace", true, libraryPermissionsBitView, false},
		{"merge", false, libraryPermissionsBitView | libraryPermissionsBitOwner, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLibraryPermissionsFakes(t)
			// the ACE holds the unmanaged Owner; every later read shows what was written
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
				Return(libraryPermissionsACL(libraryPermissionsBitOwner, 0, nil, true), nil)
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
				Return(libraryPermissionsACL(tc.wantAllow, 0, nil, true), nil).AnyTimes()
			var posted security.AccessControlEntry
			var merge bool
			libraryPermissionsCaptureWrite(f, &posted, &merge)
			r := &aclPermissionsResource{spec: libraryPermissionsSpec(), client: f.client}
			model := libraryPermissionsModel{
				ProjectID:   types.StringValue(libraryPermissionsTestProject),
				Principal:   types.StringValue(libraryPermissionsTestGroup),
				Permissions: types.MapValueMust(types.StringType, map[string]attr.Value{"View": types.StringValue("allow")}),
				Replace:     types.BoolValue(tc.replace),
			}

			require.NoError(t, aclPermissionsTestApply(t, r, &model, time.Second))

			assert.Equal(t, tc.wantAllow, *posted.Allow)
			assert.Equal(t, tc.wantMerge, merge)
		})
	}
}
