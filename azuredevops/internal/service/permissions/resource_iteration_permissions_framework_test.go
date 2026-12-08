//go:build all || permissions

package permissions

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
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

type iterationPermissionsModel struct {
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

type iterationPermissionsDataModel struct {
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
	iterationPermissionsTestDescriptor = "Microsoft.TeamFoundation.Identity;S-1-9-1551374245-1"
	iterationPermissionsTestGroup      = "vssgp.Uy0xLTktMTU1MTM3NDI0NS0x"
	iterationPermissionsTestProject    = "11111111-2222-3333-4444-555555555555"
	iterationPermissionsTestRootNode   = "aaaaaaaa-0000-0000-0000-000000000001"
	iterationPermissionsTestChildNode  = "bbbbbbbb-0000-0000-0000-000000000002"
	iterationPermissionsBitRead        = 1
	iterationPermissionsBitWrite       = 2
	iterationPermissionsBitDelete      = 4
)

func init() {
	// Keep the sync-loop unit tests fast.
	aclPermissionsPollInterval = time.Millisecond
}

type iterationPermissionsFakes struct {
	security *azdosdkmocks.MockSecurityClient
	wit      *azdosdkmocks.MockWorkitemtrackingClient
	client   *client.AggregatedClient
}

// newIterationPermissionsFakes wires mocks for the namespace definition, the identity
// lookup and the classification nodes the token is derived from.
func newIterationPermissionsFakes(t *testing.T) *iterationPermissionsFakes {
	t.Helper()
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	ident := azdosdkmocks.NewMockIdentityClient(ctrl)
	wit := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)

	sec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).
		Return(&[]security.SecurityNamespaceDescription{{Actions: &[]security.ActionDefinition{
			{Name: converter.String("GENERIC_READ"), Bit: converter.Int(iterationPermissionsBitRead)},
			{Name: converter.String("GENERIC_WRITE"), Bit: converter.Int(iterationPermissionsBitWrite)},
			{Name: converter.String("DELETE"), Bit: converter.Int(iterationPermissionsBitDelete)},
		}}}, nil).AnyTimes()
	ident.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).
		Return(&[]identity.Identity{{
			Descriptor:        converter.String(iterationPermissionsTestDescriptor),
			SubjectDescriptor: converter.String(iterationPermissionsTestGroup),
		}}, nil).AnyTimes()
	root := iterationPermissionsTestUUID(iterationPermissionsTestRootNode)
	wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).
		Return(&workitemtracking.WorkItemClassificationNode{Identifier: &root, HasChildren: converter.Bool(true)}, nil).AnyTimes()

	return &iterationPermissionsFakes{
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

// iterationPermissionsACL builds the ACL the service returns for the test principal.
func iterationPermissionsACL(allow, deny int, ext *security.AceExtendedInformation, inherit bool) *[]security.AccessControlList {
	return &[]security.AccessControlList{{
		InheritPermissions: &inherit,
		AcesDictionary: &map[string]security.AccessControlEntry{
			iterationPermissionsTestDescriptor: {
				Descriptor:   converter.String(iterationPermissionsTestDescriptor),
				Allow:        &allow,
				Deny:         &deny,
				ExtendedInfo: ext,
			},
		},
	}}
}

func iterationPermissionsTestNamespace(t *testing.T, f *iterationPermissionsFakes) *securityhelper.SecurityNamespace {
	t.Helper()
	sn, err := iterationPermissionsSpec().Namespace(context.Background(), f.client, map[string]string{"project_id": iterationPermissionsTestProject, "path": ""})
	require.NoError(t, err)
	return sn
}

func iterationPermissionsStatusError(status int, message string) error {
	return azuredevops.WrappedError{StatusCode: &status, Message: converter.String(message)}
}

func TestIterationPermissions_waitSurvivesAStaleRead(t *testing.T) {
	f := newIterationPermissionsFakes(t)
	gomock.InOrder(
		// the write is not visible yet
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(iterationPermissionsACL(0, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(iterationPermissionsACL(iterationPermissionsBitRead, iterationPermissionsBitWrite, nil, true), nil),
	)
	want := map[securityhelper.ActionName]securityhelper.PermissionType{
		"GENERIC_READ":  securityhelper.PermissionTypeValues.Allow,
		"GENERIC_WRITE": securityhelper.PermissionTypeValues.Deny,
	}

	details, err := aclPermissionsWait(context.Background(), iterationPermissionsTestNamespace(t, f),
		iterationPermissionsTestGroup, want, false, time.Second, time.Millisecond, iterationPermissionsSpec().Wait)

	require.NoError(t, err)
	assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Explicit["GENERIC_READ"])
}

func TestIterationPermissions_waitFailsWhenTheServiceNeverConverges(t *testing.T) {
	f := newIterationPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(iterationPermissionsACL(0, 0, nil, true), nil).AnyTimes()
	want := map[securityhelper.ActionName]securityhelper.PermissionType{
		"GENERIC_READ": securityhelper.PermissionTypeValues.Allow,
	}

	_, err := aclPermissionsWait(context.Background(), iterationPermissionsTestNamespace(t, f),
		iterationPermissionsTestGroup, want, false, 30*time.Millisecond, time.Millisecond, iterationPermissionsSpec().Wait)

	require.Error(t, err, "a deadline that passes must fail, not report success")
	assert.Contains(t, err.Error(), "timed out")
	assert.Contains(t, err.Error(), "GENERIC_READ")
}

func TestIterationPermissions_waitHonoursACancelledContext(t *testing.T) {
	f := newIterationPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(iterationPermissionsACL(0, 0, nil, true), nil).AnyTimes()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := aclPermissionsWait(ctx, iterationPermissionsTestNamespace(t, f), iterationPermissionsTestGroup,
		map[securityhelper.ActionName]securityhelper.PermissionType{"GENERIC_READ": securityhelper.PermissionTypeValues.Allow},
		false, time.Minute, time.Millisecond, iterationPermissionsSpec().Wait)

	require.ErrorIs(t, err, context.Canceled)
}

func TestIterationPermissions_waitForAReplaceSeesUnmanagedBitsDropped(t *testing.T) {
	f := newIterationPermissionsFakes(t)
	gomock.InOrder(
		// the named permission is set, the unmanaged DELETE has not been cleared yet
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(iterationPermissionsACL(iterationPermissionsBitRead|iterationPermissionsBitDelete, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(iterationPermissionsACL(iterationPermissionsBitRead, 0, nil, true), nil),
	)
	want := map[securityhelper.ActionName]securityhelper.PermissionType{"GENERIC_READ": securityhelper.PermissionTypeValues.Allow}

	details, err := aclPermissionsWait(context.Background(), iterationPermissionsTestNamespace(t, f),
		iterationPermissionsTestGroup, want, true, time.Second, time.Millisecond, iterationPermissionsSpec().Wait)

	require.NoError(t, err)
	assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, details.Explicit["DELETE"])
}

// iterationPermissionsCaptureWrite records the ACE the next SetAccessControlEntries call posts.
func iterationPermissionsCaptureWrite(f *iterationPermissionsFakes, posted *security.AccessControlEntry, merge *bool) {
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

func iterationPermissionsPlannedModel(t *testing.T, replace bool, perms map[string]string) iterationPermissionsModel {
	t.Helper()
	values := map[string]attr.Value{}
	for k, v := range perms {
		values[k] = types.StringValue(v)
	}
	return iterationPermissionsModel{
		ID:          types.StringUnknown(),
		ProjectID:   types.StringValue(iterationPermissionsTestProject),
		Path:        types.StringValue(""),
		Principal:   types.StringValue(iterationPermissionsTestGroup),
		Replace:     types.BoolValue(replace),
		Permissions: types.MapValueMust(types.StringType, values),
		Timeouts:    aclPermissionsNullTimeouts(),
	}
}

// replace = true must clear what the ACE holds beyond the configured permissions,
// replace = false must keep it.
func TestIterationPermissions_replaceDropsPermissionsTheConfigDoesNotName(t *testing.T) {
	for _, tc := range []struct {
		name      string
		replace   bool
		wantAllow int
		wantMerge bool
	}{
		// DELETE is allowed on the ACE and not named by the config.
		{"replace drops it", true, iterationPermissionsBitRead, false},
		{"merge keeps it", false, iterationPermissionsBitRead | iterationPermissionsBitDelete, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newIterationPermissionsFakes(t)
			var posted security.AccessControlEntry
			var merge bool
			iterationPermissionsCaptureWrite(f, &posted, &merge)
			existing := iterationPermissionsACL(iterationPermissionsBitDelete, 0, nil, true)
			after := iterationPermissionsACL(tc.wantAllow, 0, nil, true)
			gomock.InOrder(
				// the pre-write lookup, then the sync poll
				f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(existing, nil),
				f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(after, nil),
			)
			r := &aclPermissionsResource{spec: iterationPermissionsSpec(), client: f.client}
			model := iterationPermissionsPlannedModel(t, tc.replace, map[string]string{"GENERIC_READ": "Allow"})

			err := aclPermissionsTestApply(t, r, &model, time.Second)

			require.NoError(t, err)
			assert.Equal(t, tc.wantAllow, *posted.Allow)
			assert.Equal(t, tc.wantMerge, merge)
			assert.Equal(t, "vstfs:///Classification/Node/"+iterationPermissionsTestRootNode+"/"+iterationPermissionsTestGroup, model.ID.ValueString())
			assert.True(t, model.InheritPermissions.ValueBool())
		})
	}
}

func iterationPermissionsTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewIterationPermissionsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func iterationPermissionsTestResource(t *testing.T, c *client.AggregatedClient) resource.Resource {
	t.Helper()
	r := NewIterationPermissionsResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{ProviderData: c}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return r
}

func iterationPermissionsStateOf(t *testing.T, model iterationPermissionsModel) tfsdk.State {
	t.Helper()
	sch := iterationPermissionsTestSchema(t).Schema
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &model).HasError())
	return state
}

func iterationPermissionsStoredModel() iterationPermissionsModel {
	return iterationPermissionsModel{
		ID:                   types.StringValue("vstfs:///Classification/Node/" + iterationPermissionsTestRootNode + "/" + iterationPermissionsTestGroup),
		ProjectID:            types.StringValue(iterationPermissionsTestProject),
		Path:                 types.StringValue("Team"),
		Principal:            types.StringValue(iterationPermissionsTestGroup),
		Replace:              types.BoolValue(true),
		Permissions:          types.MapValueMust(types.StringType, map[string]attr.Value{"GENERIC_READ": types.StringValue("allow")}),
		Timeouts:             aclPermissionsNullTimeouts(),
		InheritPermissions:   types.BoolValue(true),
		EffectivePermissions: types.MapNull(types.StringType),
		InheritedPermissions: types.MapNull(types.StringType),
	}
}

// A parent iteration deleted outside Terraform: the token lookup answers 404, which
// must remove the resource from state (Read) or finish quietly (Delete).
func TestIterationPermissions_readRemovesTheResourceWhenTheIterationIsGone(t *testing.T) {
	ctrl := gomock.NewController(t)
	wit := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	root := iterationPermissionsTestUUID(iterationPermissionsTestRootNode)
	gomock.InOrder(
		wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).
			Return(&workitemtracking.WorkItemClassificationNode{Identifier: &root, HasChildren: converter.Bool(true)}, nil),
		wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).
			Return(nil, iterationPermissionsStatusError(404, "node deleted")),
	)
	f := newIterationPermissionsFakes(t)
	f.client.WorkItemTrackingClient = wit
	r := iterationPermissionsTestResource(t, f.client)
	state := iterationPermissionsStateOf(t, iterationPermissionsStoredModel())

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "the resource must be removed from state")
}

// The last child of the project's root iteration is deleted: the root then has no
// children and the token lookup fails without an HTTP status.
func TestIterationPermissions_readAndDeleteTreatAChildlessRootAsAGoneIteration(t *testing.T) {
	ctrl := gomock.NewController(t)
	wit := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	root := iterationPermissionsTestUUID(iterationPermissionsTestRootNode)
	wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).
		Return(&workitemtracking.WorkItemClassificationNode{Identifier: &root}, nil).AnyTimes()
	f := newIterationPermissionsFakes(t)
	f.client.WorkItemTrackingClient = wit
	r := iterationPermissionsTestResource(t, f.client)
	state := iterationPermissionsStateOf(t, iterationPermissionsStoredModel())

	readResp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &readResp)
	require.False(t, readResp.Diagnostics.HasError(), "%v", readResp.Diagnostics)
	assert.True(t, readResp.State.Raw.IsNull())

	deleteResp := resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, &deleteResp)
	require.False(t, deleteResp.Diagnostics.HasError(), "%v", deleteResp.Diagnostics)
}

func TestIterationPermissions_readReturnsOtherLookupErrors(t *testing.T) {
	ctrl := gomock.NewController(t)
	wit := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).
		Return(nil, iterationPermissionsStatusError(500, "boom")).AnyTimes()
	f := newIterationPermissionsFakes(t)
	f.client.WorkItemTrackingClient = wit
	r := iterationPermissionsTestResource(t, f.client)
	state := iterationPermissionsStateOf(t, iterationPermissionsStoredModel())

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	assert.True(t, resp.Diagnostics.HasError(), "only a 404 means gone")
	assert.False(t, resp.State.Raw.IsNull())
}

func TestIterationPermissions_deleteSucceedsWhenTheIterationIsGone(t *testing.T) {
	ctrl := gomock.NewController(t)
	wit := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	root := iterationPermissionsTestUUID(iterationPermissionsTestRootNode)
	gomock.InOrder(
		wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).
			Return(&workitemtracking.WorkItemClassificationNode{Identifier: &root, HasChildren: converter.Bool(true)}, nil),
		wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).
			Return(nil, iterationPermissionsStatusError(404, "node deleted")),
	)
	f := newIterationPermissionsFakes(t) // no SetAccessControlEntries expected: a write would fail the test
	f.client.WorkItemTrackingClient = wit
	r := iterationPermissionsTestResource(t, f.client)
	state := iterationPermissionsStateOf(t, iterationPermissionsStoredModel())

	resp := resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestIterationPermissions_readFillsTheComputedACLDetails(t *testing.T) {
	f := newIterationPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(iterationPermissionsBitRead | iterationPermissionsBitDelete),
		EffectiveDeny:  converter.Int(iterationPermissionsBitWrite),
		InheritedAllow: converter.Int(iterationPermissionsBitDelete),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(iterationPermissionsACL(iterationPermissionsBitRead, 0, ext, false), nil)
	r := iterationPermissionsTestResource(t, f.client)
	stored := iterationPermissionsStoredModel()
	stored.Path = types.StringValue("")
	stored.Permissions = types.MapValueMust(types.StringType, map[string]attr.Value{"GENERIC_READ": types.StringValue("Allow")})
	state := iterationPermissionsStateOf(t, stored)

	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model iterationPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.False(t, model.InheritPermissions.ValueBool())
	assert.Equal(t, types.StringValue("Allow"), model.Permissions.Elements()["GENERIC_READ"], "the configured letter case is kept")
	assert.Equal(t, types.StringValue("deny"), model.EffectivePermissions.Elements()["GENERIC_WRITE"])
	assert.Equal(t, types.StringValue("allow"), model.EffectivePermissions.Elements()["DELETE"])
	assert.Equal(t, types.StringValue("allow"), model.InheritedPermissions.Elements()["DELETE"])
	assert.Equal(t, types.StringValue("notset"), model.InheritedPermissions.Elements()["GENERIC_READ"])
}

func TestIterationPermissions_readKeepsAnAllNotSetResourceWithoutAnACL(t *testing.T) {
	f := newIterationPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(&[]security.AccessControlList{}, nil).Times(2)
	r := iterationPermissionsTestResource(t, f.client)

	notset := iterationPermissionsStoredModel()
	notset.Permissions = types.MapValueMust(types.StringType, map[string]attr.Value{"GENERIC_READ": types.StringValue("notset")})
	state := iterationPermissionsStateOf(t, notset)
	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, resp.State.Raw.IsNull(), "an ACL cannot be missing for permissions that are all not set")

	set := iterationPermissionsStateOf(t, iterationPermissionsStoredModel())
	resp = resource.ReadResponse{State: set}
	r.Read(context.Background(), resource.ReadRequest{State: set}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "an allow with no ACL is gone")
}

func iterationPermissionsImport(t *testing.T, r resource.Resource, id string) resource.ImportStateResponse {
	t.Helper()
	sch := iterationPermissionsTestSchema(t)
	resp := resource.ImportStateResponse{State: tfsdk.State{
		Schema: sch.Schema,
		Raw:    tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil),
	}}
	r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: id}, &resp)
	return resp
}

func TestIterationPermissions_importAdoptsEveryPermissionTheACESets(t *testing.T) {
	f := newIterationPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(iterationPermissionsBitRead),
		EffectiveDeny:  converter.Int(iterationPermissionsBitWrite),
		InheritedAllow: converter.Int(0),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(iterationPermissionsACL(iterationPermissionsBitRead, iterationPermissionsBitWrite, ext, true), nil)
	r := iterationPermissionsTestResource(t, f.client)

	resp := iterationPermissionsImport(t, r, iterationPermissionsTestProject+"/"+iterationPermissionsTestGroup)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model iterationPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, iterationPermissionsTestProject, model.ProjectID.ValueString())
	assert.Equal(t, "", model.Path.ValueString())
	assert.Equal(t, iterationPermissionsTestGroup, model.Principal.ValueString())
	assert.Equal(t, "vstfs:///Classification/Node/"+iterationPermissionsTestRootNode+"/"+iterationPermissionsTestGroup, model.ID.ValueString())
	assert.True(t, model.Replace.ValueBool())

	perms := map[string]string{}
	require.False(t, model.Permissions.ElementsAs(context.Background(), &perms, false).HasError())
	assert.Equal(t, map[string]string{"GENERIC_READ": "allow", "GENERIC_WRITE": "deny"}, perms, "not set permissions are not adopted")
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Len(t, model.EffectivePermissions.Elements(), 3)
}

func TestIterationPermissions_importIDsSplitFromBothEnds(t *testing.T) {
	for _, tc := range []struct {
		id, project, path, principal string
	}{
		{iterationPermissionsTestProject + "/grp", iterationPermissionsTestProject, "", "grp"},
		{iterationPermissionsTestProject + "/Team/Sub/grp", iterationPermissionsTestProject, "Team/Sub", "grp"},
	} {
		project, path, principal, err := parseClassificationPermissionsImportID("iteration", tc.id)
		require.NoError(t, err, tc.id)
		assert.Equal(t, tc.project, project)
		assert.Equal(t, tc.path, path)
		assert.Equal(t, tc.principal, principal)
	}
}

func TestIterationPermissions_importRejectsAMalformedID(t *testing.T) {
	r := iterationPermissionsTestResource(t, newIterationPermissionsFakes(t).client)
	for _, id := range []string{"", "nogroup", "not-a-uuid/" + iterationPermissionsTestGroup, iterationPermissionsTestProject + "/ "} {
		resp := iterationPermissionsImport(t, r, id)
		assert.True(t, resp.Diagnostics.HasError(), "id %q", id)
	}
}

func TestIterationPermissions_importOfAnIterationWithoutAnACLFails(t *testing.T) {
	f := newIterationPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil)
	r := iterationPermissionsTestResource(t, f.client)

	resp := iterationPermissionsImport(t, r, iterationPermissionsTestProject+"/"+iterationPermissionsTestGroup)

	assert.True(t, resp.Diagnostics.HasError())
}

func TestIterationPermissions_readKeepsTheCaseOfAConfiguredValue(t *testing.T) {
	details := &securityhelper.PrincipalACEDetails{
		ACLExists: true,
		Explicit: map[securityhelper.ActionName]securityhelper.PermissionType{
			"GENERIC_READ": "allow", "GENERIC_WRITE": "deny", "DELETE": "notset",
		},
	}
	got := aclPermissionsManaged(details,
		map[string]string{"GENERIC_READ": "Allow", "GENERIC_WRITE": "allow", "Gone": "deny"})

	assert.Equal(t, map[string]string{
		"GENERIC_READ":  "Allow", // same value, configured case kept
		"GENERIC_WRITE": "deny",  // the service differs: drift is shown
	}, got)
}

func TestIterationPermissions_permissionValuesAreCaseInsensitiveAndChecked(t *testing.T) {
	sch := iterationPermissionsTestSchema(t).Schema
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

func TestIterationPermissionsDataSource_readsExplicitInheritedAndEffective(t *testing.T) {
	f := newIterationPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(iterationPermissionsBitRead | iterationPermissionsBitDelete),
		EffectiveDeny:  converter.Int(0),
		InheritedAllow: converter.Int(iterationPermissionsBitDelete),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(iterationPermissionsACL(iterationPermissionsBitRead, 0, ext, true), nil)

	ds := NewIterationPermissionsDataSource()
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
	raw["project_id"] = tftypes.NewValue(tftypes.String, iterationPermissionsTestProject)
	raw["principal"] = tftypes.NewValue(tftypes.String, iterationPermissionsTestGroup)
	objType := sch.Type().TerraformType(context.Background())

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{
		Config: tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(objType, raw)},
	}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model iterationPermissionsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, fmt.Sprintf("vstfs:///Classification/Node/%s/%s", iterationPermissionsTestRootNode, iterationPermissionsTestGroup), model.ID.ValueString())
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Equal(t, types.StringValue("allow"), model.Permissions.Elements()["GENERIC_READ"])
	assert.Equal(t, types.StringValue("notset"), model.Permissions.Elements()["DELETE"])
	assert.Equal(t, types.StringValue("allow"), model.EffectivePermissions.Elements()["DELETE"])
	assert.Equal(t, types.StringValue("allow"), model.InheritedPermissions.Elements()["DELETE"])
}

func iterationPermissionsTestUUID(s string) uuid.UUID {
	return uuid.MustParse(s)
}
