//go:build all || permissions

package permissions

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

type areaPermissionsModel struct {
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

const (
	areaPermissionsTestDescriptor = "Microsoft.TeamFoundation.Identity;S-1-9-1551374245-1"
	areaPermissionsTestGroup      = "vssgp.Uy0xLTktMTU1MTM3NDI0NS0x"
	areaPermissionsTestProject    = "11111111-2222-3333-4444-555555555555"
	areaPermissionsTestRootNode   = "aaaaaaaa-0000-0000-0000-000000000001"
	areaPermissionsTestChildNode  = "bbbbbbbb-0000-0000-0000-000000000002"
	areaPermissionsBitRead        = 1
	areaPermissionsBitWrite       = 2
	areaPermissionsBitDelete      = 4
)

func init() {
	// Keep the sync-loop unit tests fast.
	aclPermissionsPollInterval = time.Millisecond
}

type areaPermissionsFakes struct {
	security *azdosdkmocks.MockSecurityClient
	wit      *azdosdkmocks.MockWorkitemtrackingClient
	client   *client.AggregatedClient
}

// newAreaPermissionsFakes wires mocks for the namespace definition, the identity
// lookup and the classification nodes the token is derived from.
func newAreaPermissionsFakes(t *testing.T) *areaPermissionsFakes {
	t.Helper()
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	ident := azdosdkmocks.NewMockIdentityClient(ctrl)
	wit := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)

	sec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).
		Return(&[]security.SecurityNamespaceDescription{{Actions: &[]security.ActionDefinition{
			{Name: converter.String("GENERIC_READ"), Bit: converter.Int(areaPermissionsBitRead)},
			{Name: converter.String("GENERIC_WRITE"), Bit: converter.Int(areaPermissionsBitWrite)},
			{Name: converter.String("DELETE"), Bit: converter.Int(areaPermissionsBitDelete)},
		}}}, nil).AnyTimes()
	ident.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).
		Return(&[]identity.Identity{{
			Descriptor:        converter.String(areaPermissionsTestDescriptor),
			SubjectDescriptor: converter.String(areaPermissionsTestGroup),
		}}, nil).AnyTimes()
	root := areaPermissionsTestUUID(areaPermissionsTestRootNode)
	wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).
		Return(&workitemtracking.WorkItemClassificationNode{Identifier: &root, HasChildren: converter.Bool(true)}, nil).AnyTimes()

	return &areaPermissionsFakes{
		security: sec,
		wit:      wit,
		client: &client.AggregatedClient{
			SecurityClient:         sec,
			IdentityClient:         ident,
			WorkItemTrackingClient: wit,
		},
	}
}

// areaPermissionsACL builds the ACL the service returns for the test principal.
func areaPermissionsACL(allow, deny int, ext *security.AceExtendedInformation, inherit bool) *[]security.AccessControlList {
	return &[]security.AccessControlList{{
		InheritPermissions: &inherit,
		AcesDictionary: &map[string]security.AccessControlEntry{
			areaPermissionsTestDescriptor: {
				Descriptor:   converter.String(areaPermissionsTestDescriptor),
				Allow:        &allow,
				Deny:         &deny,
				ExtendedInfo: ext,
			},
		},
	}}
}

func areaPermissionsStatusError(status int, message string) error {
	return azuredevops.WrappedError{StatusCode: &status, Message: converter.String(message)}
}

func areaPermissionsTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewAreaPermissionsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func areaPermissionsTestResource(t *testing.T, c *client.AggregatedClient) resource.Resource {
	t.Helper()
	r := NewAreaPermissionsResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{ProviderData: c}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return r
}

func areaPermissionsStateOf(t *testing.T, model areaPermissionsModel) tfsdk.State {
	t.Helper()
	sch := areaPermissionsTestSchema(t).Schema
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &model).HasError())
	return state
}

func areaPermissionsStoredModel() areaPermissionsModel {
	return areaPermissionsModel{
		ID:                   types.StringValue("vstfs:///Classification/Node/" + areaPermissionsTestRootNode + "/" + areaPermissionsTestGroup),
		ProjectID:            types.StringValue(areaPermissionsTestProject),
		Path:                 types.StringValue("Team"),
		Principal:            types.StringValue(areaPermissionsTestGroup),
		Replace:              types.BoolValue(true),
		Permissions:          types.MapValueMust(types.StringType, map[string]attr.Value{"GENERIC_READ": types.StringValue("allow")}),
		Timeouts:             aclPermissionsNullTimeouts(),
		InheritPermissions:   types.BoolValue(true),
		EffectivePermissions: types.MapNull(types.StringType),
		InheritedPermissions: types.MapNull(types.StringType),
	}
}

// A parent area deleted outside Terraform: the token lookup answers 404, which
// must remove the resource from state (Read) or finish quietly (Delete).
func TestAreaPermissions_readRemovesTheResourceWhenTheAreaIsGone(t *testing.T) {
	ctrl := gomock.NewController(t)
	wit := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	root := areaPermissionsTestUUID(areaPermissionsTestRootNode)
	gomock.InOrder(
		wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).
			Return(&workitemtracking.WorkItemClassificationNode{Identifier: &root, HasChildren: converter.Bool(true)}, nil),
		wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).
			Return(nil, areaPermissionsStatusError(404, "node deleted")),
	)
	f := newAreaPermissionsFakes(t)
	f.client.WorkItemTrackingClient = wit
	r := areaPermissionsTestResource(t, f.client)
	state := areaPermissionsStateOf(t, areaPermissionsStoredModel())

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "the resource must be removed from state")
}

// The last child of the project's root area is deleted: the root then has no
// children and the token lookup fails without an HTTP status.
func TestAreaPermissions_readAndDeleteTreatAChildlessRootAsAGoneArea(t *testing.T) {
	ctrl := gomock.NewController(t)
	wit := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	root := areaPermissionsTestUUID(areaPermissionsTestRootNode)
	wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).
		Return(&workitemtracking.WorkItemClassificationNode{Identifier: &root}, nil).AnyTimes()
	f := newAreaPermissionsFakes(t)
	f.client.WorkItemTrackingClient = wit
	r := areaPermissionsTestResource(t, f.client)
	state := areaPermissionsStateOf(t, areaPermissionsStoredModel())

	readResp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &readResp)
	require.False(t, readResp.Diagnostics.HasError(), "%v", readResp.Diagnostics)
	assert.True(t, readResp.State.Raw.IsNull())

	deleteResp := resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, &deleteResp)
	require.False(t, deleteResp.Diagnostics.HasError(), "%v", deleteResp.Diagnostics)
}

func TestAreaPermissions_readReturnsOtherLookupErrors(t *testing.T) {
	ctrl := gomock.NewController(t)
	wit := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).
		Return(nil, areaPermissionsStatusError(500, "boom")).AnyTimes()
	f := newAreaPermissionsFakes(t)
	f.client.WorkItemTrackingClient = wit
	r := areaPermissionsTestResource(t, f.client)
	state := areaPermissionsStateOf(t, areaPermissionsStoredModel())

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	assert.True(t, resp.Diagnostics.HasError(), "only a 404 means gone")
	assert.False(t, resp.State.Raw.IsNull())
}

func TestAreaPermissions_deleteSucceedsWhenTheAreaIsGone(t *testing.T) {
	ctrl := gomock.NewController(t)
	wit := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	root := areaPermissionsTestUUID(areaPermissionsTestRootNode)
	gomock.InOrder(
		wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).
			Return(&workitemtracking.WorkItemClassificationNode{Identifier: &root, HasChildren: converter.Bool(true)}, nil),
		wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).
			Return(nil, areaPermissionsStatusError(404, "node deleted")),
	)
	f := newAreaPermissionsFakes(t) // no SetAccessControlEntries expected: a write would fail the test
	f.client.WorkItemTrackingClient = wit
	r := areaPermissionsTestResource(t, f.client)
	state := areaPermissionsStateOf(t, areaPermissionsStoredModel())

	resp := resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestAreaPermissions_readFillsTheComputedACLDetails(t *testing.T) {
	f := newAreaPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(areaPermissionsBitRead | areaPermissionsBitDelete),
		EffectiveDeny:  converter.Int(areaPermissionsBitWrite),
		InheritedAllow: converter.Int(areaPermissionsBitDelete),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(areaPermissionsACL(areaPermissionsBitRead, 0, ext, false), nil).AnyTimes()
	r := areaPermissionsTestResource(t, f.client)
	stored := areaPermissionsStoredModel()
	stored.Path = types.StringValue("")
	stored.Permissions = types.MapValueMust(types.StringType, map[string]attr.Value{"GENERIC_READ": types.StringValue("Allow")})
	state := areaPermissionsStateOf(t, stored)

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model areaPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.False(t, model.InheritPermissions.ValueBool())
	assert.Equal(t, types.StringValue("Allow"), model.Permissions.Elements()["GENERIC_READ"], "the configured letter case is kept")
	assert.Equal(t, types.StringValue("deny"), model.EffectivePermissions.Elements()["GENERIC_WRITE"])
	assert.Equal(t, types.StringValue("allow"), model.EffectivePermissions.Elements()["DELETE"])
	assert.Equal(t, types.StringValue("allow"), model.InheritedPermissions.Elements()["DELETE"])
	assert.Equal(t, types.StringValue("notset"), model.InheritedPermissions.Elements()["GENERIC_READ"])
}

func TestAreaPermissions_readKeepsAnAllNotSetResourceWithoutAnACL(t *testing.T) {
	f := newAreaPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(&[]security.AccessControlList{}, nil).Times(2).AnyTimes()
	r := areaPermissionsTestResource(t, f.client)

	notset := areaPermissionsStoredModel()
	notset.Permissions = types.MapValueMust(types.StringType, map[string]attr.Value{"GENERIC_READ": types.StringValue("notset")})
	state := areaPermissionsStateOf(t, notset)
	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, resp.State.Raw.IsNull(), "an ACL cannot be missing for permissions that are all not set")

	set := areaPermissionsStateOf(t, areaPermissionsStoredModel())
	resp = resource.ReadResponse{State: set}
	r.Read(context.Background(), resource.ReadRequest{State: set}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "an allow with no ACL is gone")
}

func areaPermissionsImport(t *testing.T, r resource.Resource, id string) resource.ImportStateResponse {
	t.Helper()
	sch := areaPermissionsTestSchema(t)
	resp := resource.ImportStateResponse{State: tfsdk.State{
		Schema: sch.Schema,
		Raw:    tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil),
	}}
	r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: id}, &resp)
	return resp
}

func TestAreaPermissions_importIDsSplitFromBothEnds(t *testing.T) {
	for _, tc := range []struct {
		id, project, path, principal string
	}{
		{areaPermissionsTestProject + "/grp", areaPermissionsTestProject, "", "grp"},
		{areaPermissionsTestProject + "/Team/Sub/grp", areaPermissionsTestProject, "Team/Sub", "grp"},
	} {
		project, path, principal, err := parseClassificationPermissionsImportID("area", tc.id)
		require.NoError(t, err, tc.id)
		assert.Equal(t, tc.project, project)
		assert.Equal(t, tc.path, path)
		assert.Equal(t, tc.principal, principal)
	}
}

func TestAreaPermissions_importRejectsAMalformedID(t *testing.T) {
	r := areaPermissionsTestResource(t, newAreaPermissionsFakes(t).client)
	for _, id := range []string{"", "nogroup", "not-a-uuid/" + areaPermissionsTestGroup, areaPermissionsTestProject + "/ "} {
		resp := areaPermissionsImport(t, r, id)
		assert.True(t, resp.Diagnostics.HasError(), "id %q", id)
	}
}

func TestAreaPermissions_importOfAnAreaWithoutAnACLFails(t *testing.T) {
	f := newAreaPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil).AnyTimes()
	r := areaPermissionsTestResource(t, f.client)

	resp := areaPermissionsImport(t, r, areaPermissionsTestProject+"/"+areaPermissionsTestGroup)

	assert.True(t, resp.Diagnostics.HasError())
}

func areaPermissionsTestUUID(s string) uuid.UUID {
	return uuid.MustParse(s)
}
