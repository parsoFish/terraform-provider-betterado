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
			Return(variableGroupPermissionsACL(variableGroupPermissionsBitView, 0, ext, true), nil).AnyTimes(),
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

func TestVariableGroupPermissions_importRejectsAMalformedIDOrAMissingACL(t *testing.T) {
	f := newVariableGroupPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil).AnyTimes()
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
