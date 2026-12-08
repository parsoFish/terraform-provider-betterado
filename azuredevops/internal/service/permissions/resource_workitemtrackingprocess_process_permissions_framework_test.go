//go:build all || permissions

package permissions

import (
	"context"
	"net/http"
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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

type workitemtrackingprocessPermissionsModel struct {
	ID                   types.String   `tfsdk:"id"`
	ProcessID            types.String   `tfsdk:"process_id"`
	Principal            types.String   `tfsdk:"principal"`
	Permissions          types.Map      `tfsdk:"permissions"`
	Replace              types.Bool     `tfsdk:"replace"`
	InheritPermissions   types.Bool     `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map      `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map      `tfsdk:"inherited_permissions"`
	Timeouts             timeouts.Value `tfsdk:"timeouts"`
}

type workitemtrackingprocessPermissionsDataModel struct {
	ID                   types.String `tfsdk:"id"`
	ProcessID            types.String `tfsdk:"process_id"`
	Principal            types.String `tfsdk:"principal"`
	Permissions          types.Map    `tfsdk:"permissions"`
	InheritPermissions   types.Bool   `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map    `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map    `tfsdk:"inherited_permissions"`
}

const (
	witProcessPermissionsTestDescriptor = "Microsoft.TeamFoundation.Identity;S-1-9-1551374245-2"
	witProcessPermissionsTestGroup      = "vssgp.Uy0xLTktMTU1MTM3NDI0NS0y"
	witProcessPermissionsTestProcess    = "1a2b3c4d-0000-4000-8000-000000000001"
	witProcessPermissionsTestParent     = "1a2b3c4d-0000-4000-8000-000000000002"
	witProcessPermissionsBitEdit        = 1
	witProcessPermissionsBitDelete      = 2
	witProcessPermissionsBitCreate      = 4
)

func init() {
	// Keep the sync-loop unit tests fast.
	aclPermissionsPollInterval = time.Millisecond
}

type witProcessPermissionsFakes struct {
	security *azdosdkmocks.MockSecurityClient
	process  *azdosdkmocks.MockWorkitemtrackingprocessClient
	client   *client.AggregatedClient
}

// newWitProcessPermissionsFakes wires mocks for the namespace definition, the identity
// lookup and the process lookup (a process that inherits from parent when parent is set).
func newWitProcessPermissionsFakes(t *testing.T, parent *uuid.UUID) *witProcessPermissionsFakes {
	t.Helper()
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	ident := azdosdkmocks.NewMockIdentityClient(ctrl)
	proc := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)

	sec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).
		Return(&[]security.SecurityNamespaceDescription{{Actions: &[]security.ActionDefinition{
			{Name: converter.String("Edit"), Bit: converter.Int(witProcessPermissionsBitEdit)},
			{Name: converter.String("Delete"), Bit: converter.Int(witProcessPermissionsBitDelete)},
			{Name: converter.String("Create"), Bit: converter.Int(witProcessPermissionsBitCreate)},
		}}}, nil).AnyTimes()
	ident.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).
		Return(&[]identity.Identity{{
			Descriptor:        converter.String(witProcessPermissionsTestDescriptor),
			SubjectDescriptor: converter.String(witProcessPermissionsTestGroup),
		}}, nil).AnyTimes()
	proc.EXPECT().GetProcessByItsId(gomock.Any(), gomock.Any()).
		Return(&workitemtrackingprocess.ProcessInfo{ParentProcessTypeId: parent}, nil).AnyTimes()

	return &witProcessPermissionsFakes{
		security: sec,
		process:  proc,
		client: &client.AggregatedClient{
			Ctx:                           context.Background(),
			SecurityClient:                sec,
			IdentityClient:                ident,
			WorkItemTrackingProcessClient: proc,
		},
	}
}

func witProcessPermissionsACL(allow, deny int, ext *security.AceExtendedInformation, inherit bool) *[]security.AccessControlList {
	return &[]security.AccessControlList{{
		InheritPermissions: &inherit,
		AcesDictionary: &map[string]security.AccessControlEntry{
			witProcessPermissionsTestDescriptor: {
				Descriptor:   converter.String(witProcessPermissionsTestDescriptor),
				Allow:        &allow,
				Deny:         &deny,
				ExtendedInfo: ext,
			},
		},
	}}
}

func witProcessPermissionsTestNamespace(t *testing.T, f *witProcessPermissionsFakes) *securityhelper.SecurityNamespace {
	t.Helper()
	sn, err := newWitProcessPermissionsNamespace(context.Background(), f.client, witProcessPermissionsTestProcess)
	require.NoError(t, err)
	return sn
}

func witProcessPermissionsNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
}

func witProcessPermissionsParent() *uuid.UUID {
	id := uuid.MustParse(witProcessPermissionsTestParent)
	return &id
}

func TestWitProcessPermissions_tokenOfASystemAndAnInheritedProcess(t *testing.T) {
	sys := witProcessPermissionsTestNamespace(t, newWitProcessPermissionsFakes(t, nil))
	assert.Equal(t, "$PROCESS:"+witProcessPermissionsTestProcess+":", sys.GetToken())

	inh := witProcessPermissionsTestNamespace(t, newWitProcessPermissionsFakes(t, witProcessPermissionsParent()))
	assert.Equal(t, "$PROCESS:"+witProcessPermissionsTestParent+":"+witProcessPermissionsTestProcess+":", inh.GetToken())
}

func TestWitProcessPermissions_parseIDRoundTripsBothTokenShapes(t *testing.T) {
	for _, token := range []string{
		"$PROCESS:" + witProcessPermissionsTestProcess + ":",
		"$PROCESS:" + witProcessPermissionsTestParent + ":" + witProcessPermissionsTestProcess + ":",
	} {
		gotToken, principal, processID, err := parseWitProcessPermissionsID(token + "/" + witProcessPermissionsTestGroup)
		require.NoError(t, err)
		assert.Equal(t, token, gotToken)
		assert.Equal(t, witProcessPermissionsTestGroup, principal)
		assert.Equal(t, witProcessPermissionsTestProcess, processID)
	}
}

func TestWitProcessPermissions_parseIDRejectsMalformedIDs(t *testing.T) {
	for _, id := range []string{
		"",
		"nogroup",
		"/" + witProcessPermissionsTestGroup,
		"$PROCESS:" + witProcessPermissionsTestProcess + ":/",
		"$PROCESS:not-a-uuid:/" + witProcessPermissionsTestGroup,
		"repoV2/" + witProcessPermissionsTestProcess + "/" + witProcessPermissionsTestGroup,
		"$PROCESS:" + witProcessPermissionsTestProcess + "/" + witProcessPermissionsTestGroup,
	} {
		_, _, _, err := parseWitProcessPermissionsID(id)
		assert.Error(t, err, "id %q", id)
	}
}

func TestWitProcessPermissions_waitSurvivesAStaleRead(t *testing.T) {
	f := newWitProcessPermissionsFakes(t, nil)
	gomock.InOrder(
		// the write is not visible yet
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(witProcessPermissionsACL(0, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(witProcessPermissionsACL(witProcessPermissionsBitEdit, witProcessPermissionsBitDelete, nil, true), nil),
	)
	want := map[securityhelper.ActionName]securityhelper.PermissionType{
		"Edit":   securityhelper.PermissionTypeValues.Allow,
		"Delete": securityhelper.PermissionTypeValues.Deny,
	}

	details, err := aclPermissionsWait(context.Background(), witProcessPermissionsTestNamespace(t, f),
		witProcessPermissionsTestGroup, want, false, time.Second, time.Millisecond, witProcessPermissionsSpec().Wait)

	require.NoError(t, err)
	assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Explicit["Edit"])
}

func TestWitProcessPermissions_waitFailsWhenTheServiceNeverConverges(t *testing.T) {
	f := newWitProcessPermissionsFakes(t, nil)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(witProcessPermissionsACL(0, 0, nil, true), nil).AnyTimes()
	want := map[securityhelper.ActionName]securityhelper.PermissionType{"Edit": securityhelper.PermissionTypeValues.Allow}

	_, err := aclPermissionsWait(context.Background(), witProcessPermissionsTestNamespace(t, f),
		witProcessPermissionsTestGroup, want, false, 30*time.Millisecond, time.Millisecond, witProcessPermissionsSpec().Wait)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "timed out")
	assert.Contains(t, err.Error(), "Edit")
}

func TestWitProcessPermissions_waitHonoursACancelledContext(t *testing.T) {
	f := newWitProcessPermissionsFakes(t, nil)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(witProcessPermissionsACL(0, 0, nil, true), nil).AnyTimes()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := aclPermissionsWait(ctx, witProcessPermissionsTestNamespace(t, f), witProcessPermissionsTestGroup,
		map[securityhelper.ActionName]securityhelper.PermissionType{"Edit": securityhelper.PermissionTypeValues.Allow},
		false, time.Minute, time.Millisecond, witProcessPermissionsSpec().Wait)

	require.ErrorIs(t, err, context.Canceled)
}

func TestWitProcessPermissions_waitForAReplaceSeesUnmanagedBitsDropped(t *testing.T) {
	f := newWitProcessPermissionsFakes(t, nil)
	gomock.InOrder(
		// the named permission is already set, the unmanaged Create has not been cleared yet
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(witProcessPermissionsACL(witProcessPermissionsBitEdit|witProcessPermissionsBitCreate, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(witProcessPermissionsACL(witProcessPermissionsBitEdit, 0, nil, true), nil),
	)
	want := map[securityhelper.ActionName]securityhelper.PermissionType{"Edit": securityhelper.PermissionTypeValues.Allow}

	details, err := aclPermissionsWait(context.Background(), witProcessPermissionsTestNamespace(t, f),
		witProcessPermissionsTestGroup, want, true, time.Second, time.Millisecond, witProcessPermissionsSpec().Wait)

	require.NoError(t, err)
	assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, details.Explicit["Create"])
}

func witProcessPermissionsCaptureWrite(f *witProcessPermissionsFakes, posted *security.AccessControlEntry, merge *bool) {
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

func witProcessPermissionsTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewWorkItemTrackingProcessPermissionsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func witProcessPermissionsTestResource(t *testing.T, c *client.AggregatedClient) resource.Resource {
	t.Helper()
	r := NewWorkItemTrackingProcessPermissionsResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{ProviderData: c}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return r
}

// witProcessPermissionsPlan builds the plan the framework would hand to Create or Update.
func witProcessPermissionsPlan(t *testing.T, replace bool, perms map[string]string) tfsdk.Plan {
	t.Helper()
	sch := witProcessPermissionsTestSchema(t).Schema
	model := workitemtrackingprocessPermissionsModel{
		ID:                   types.StringUnknown(),
		ProcessID:            types.StringValue(witProcessPermissionsTestProcess),
		Principal:            types.StringValue(witProcessPermissionsTestGroup),
		Replace:              types.BoolValue(replace),
		InheritPermissions:   types.BoolUnknown(),
		EffectivePermissions: types.MapUnknown(types.StringType),
		InheritedPermissions: types.MapUnknown(types.StringType),
		Timeouts:             aclPermissionsNullTimeouts(),
	}
	m, diags := types.MapValueFrom(context.Background(), types.StringType, perms)
	require.False(t, diags.HasError())
	model.Permissions = m
	plan := tfsdk.Plan{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &model).HasError())
	return plan
}

func witProcessPermissionsState(t *testing.T, perms map[string]string) tfsdk.State {
	t.Helper()
	sch := witProcessPermissionsTestSchema(t).Schema
	m, diags := types.MapValueFrom(context.Background(), types.StringType, perms)
	require.False(t, diags.HasError())
	model := workitemtrackingprocessPermissionsModel{
		ID:                   types.StringValue("$PROCESS:" + witProcessPermissionsTestProcess + ":/" + witProcessPermissionsTestGroup),
		ProcessID:            types.StringValue(witProcessPermissionsTestProcess),
		Principal:            types.StringValue(witProcessPermissionsTestGroup),
		Permissions:          m,
		Replace:              types.BoolValue(true),
		InheritPermissions:   types.BoolValue(true),
		EffectivePermissions: types.MapNull(types.StringType),
		InheritedPermissions: types.MapNull(types.StringType),
		Timeouts:             aclPermissionsNullTimeouts(),
	}
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &model).HasError())
	return state
}

func TestWitProcessPermissions_createReplaceDropsPermissionsTheConfigDoesNotName(t *testing.T) {
	for _, tc := range []struct {
		name      string
		replace   bool
		wantAllow int
		wantMerge bool
	}{
		// Create is set on the ACE and not named by the config.
		{"replace drops it", true, witProcessPermissionsBitEdit, false},
		{"merge keeps it", false, witProcessPermissionsBitEdit | witProcessPermissionsBitCreate, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newWitProcessPermissionsFakes(t, nil)
			var posted security.AccessControlEntry
			var merge bool
			witProcessPermissionsCaptureWrite(f, &posted, &merge)
			gomock.InOrder(
				// the ACL read the write is built from
				f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
					Return(witProcessPermissionsACL(witProcessPermissionsBitCreate, 0, nil, true), nil),
				// the first poll still shows the old ACE (stale), the second the written one
				f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
					Return(witProcessPermissionsACL(witProcessPermissionsBitCreate, 0, nil, true), nil),
				f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
					DoAndReturn(func(context.Context, security.QueryAccessControlListsArgs) (*[]security.AccessControlList, error) {
						return witProcessPermissionsACL(*posted.Allow, 0, nil, true), nil
					}),
			)
			r := witProcessPermissionsTestResource(t, f.client)
			sch := witProcessPermissionsTestSchema(t).Schema
			resp := resource.CreateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}}

			r.Create(context.Background(), resource.CreateRequest{Plan: witProcessPermissionsPlan(t, tc.replace, map[string]string{"Edit": "Allow"})}, &resp)

			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, tc.wantAllow, *posted.Allow)
			assert.Equal(t, tc.wantMerge, merge)
			var model workitemtrackingprocessPermissionsModel
			require.False(t, resp.State.Get(context.Background(), &model).HasError())
			assert.Equal(t, "$PROCESS:"+witProcessPermissionsTestProcess+":/"+witProcessPermissionsTestGroup, model.ID.ValueString())
			assert.True(t, model.InheritPermissions.ValueBool())
		})
	}
}

func TestWitProcessPermissions_createFailsWhenTheServiceNeverShowsTheWrite(t *testing.T) {
	f := newWitProcessPermissionsFakes(t, nil)
	var posted security.AccessControlEntry
	var merge bool
	witProcessPermissionsCaptureWrite(f, &posted, &merge)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(witProcessPermissionsACL(0, 0, nil, true), nil).AnyTimes()
	r := witProcessPermissionsTestResource(t, f.client).(*aclPermissionsResource)
	model := workitemtrackingprocessPermissionsModel{
		ProcessID: types.StringValue(witProcessPermissionsTestProcess),
		Principal: types.StringValue(witProcessPermissionsTestGroup),
		Replace:   types.BoolValue(true),
	}
	model.Permissions = types.MapValueMust(types.StringType, map[string]attr.Value{"Edit": types.StringValue("allow")})

	err := aclPermissionsTestApply(t, r, &model, 30*time.Millisecond)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "timed out")
}

func TestWitProcessPermissions_readRemovesTheResourceWhenTheProcessIsGone(t *testing.T) {
	ctrl := gomock.NewController(t)
	proc := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	proc.EXPECT().GetProcessByItsId(gomock.Any(), gomock.Any()).Return(nil, witProcessPermissionsNotFound())
	c := &client.AggregatedClient{
		Ctx:                           context.Background(),
		SecurityClient:                azdosdkmocks.NewMockSecurityClient(ctrl),
		IdentityClient:                azdosdkmocks.NewMockIdentityClient(ctrl),
		WorkItemTrackingProcessClient: proc,
	}
	r := witProcessPermissionsTestResource(t, c)
	state := witProcessPermissionsState(t, map[string]string{"Edit": "allow"})
	resp := resource.ReadResponse{State: state}

	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "the resource must be removed from state")
}

func TestWitProcessPermissions_readReturnsOtherProcessLookupErrors(t *testing.T) {
	ctrl := gomock.NewController(t)
	proc := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	proc.EXPECT().GetProcessByItsId(gomock.Any(), gomock.Any()).
		Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(http.StatusInternalServerError)})
	c := &client.AggregatedClient{
		Ctx:                           context.Background(),
		SecurityClient:                azdosdkmocks.NewMockSecurityClient(ctrl),
		IdentityClient:                azdosdkmocks.NewMockIdentityClient(ctrl),
		WorkItemTrackingProcessClient: proc,
	}
	r := witProcessPermissionsTestResource(t, c)
	state := witProcessPermissionsState(t, map[string]string{"Edit": "allow"})
	resp := resource.ReadResponse{State: state}

	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.True(t, resp.Diagnostics.HasError(), "a 500 is not 'deleted outside Terraform'")
	assert.False(t, resp.State.Raw.IsNull())
}

func TestWitProcessPermissions_readRemovesTheResourceWhenTheACLIsGone(t *testing.T) {
	f := newWitProcessPermissionsFakes(t, nil)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil)
	r := witProcessPermissionsTestResource(t, f.client)
	state := witProcessPermissionsState(t, map[string]string{"Edit": "allow"})
	resp := resource.ReadResponse{State: state}

	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull())
}

func TestWitProcessPermissions_readKeepsTheCaseOfAConfiguredValueAndFillsTheComputedOnes(t *testing.T) {
	f := newWitProcessPermissionsFakes(t, nil)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(witProcessPermissionsBitEdit | witProcessPermissionsBitCreate),
		EffectiveDeny:  converter.Int(witProcessPermissionsBitDelete),
		InheritedAllow: converter.Int(witProcessPermissionsBitCreate),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(witProcessPermissionsACL(witProcessPermissionsBitEdit, witProcessPermissionsBitDelete, ext, false), nil)
	r := witProcessPermissionsTestResource(t, f.client)
	state := witProcessPermissionsState(t, map[string]string{"Edit": "Allow", "Delete": "allow"})
	resp := resource.ReadResponse{State: state}

	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model workitemtrackingprocessPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	got := map[string]string{}
	require.False(t, model.Permissions.ElementsAs(context.Background(), &got, false).HasError())
	assert.Equal(t, map[string]string{
		"Edit":   "Allow", // same value, configured case kept
		"Delete": "deny",  // the service differs: drift is shown
	}, got)
	assert.False(t, model.InheritPermissions.ValueBool())
	assert.Equal(t, types.StringValue("deny"), model.EffectivePermissions.Elements()["Delete"])
	assert.Equal(t, types.StringValue("allow"), model.EffectivePermissions.Elements()["Create"])
	assert.Equal(t, types.StringValue("allow"), model.InheritedPermissions.Elements()["Create"])
	assert.Equal(t, types.StringValue("notset"), model.InheritedPermissions.Elements()["Edit"])
}

func TestWitProcessPermissions_deleteOfAGoneProcessSucceedsWithoutWriting(t *testing.T) {
	ctrl := gomock.NewController(t)
	proc := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	proc.EXPECT().GetProcessByItsId(gomock.Any(), gomock.Any()).Return(nil, witProcessPermissionsNotFound())
	// no expectation on the security client: any call fails the test
	c := &client.AggregatedClient{
		Ctx:                           context.Background(),
		SecurityClient:                azdosdkmocks.NewMockSecurityClient(ctrl),
		IdentityClient:                azdosdkmocks.NewMockIdentityClient(ctrl),
		WorkItemTrackingProcessClient: proc,
	}
	r := witProcessPermissionsTestResource(t, c)
	resp := resource.DeleteResponse{}

	r.Delete(context.Background(), resource.DeleteRequest{State: witProcessPermissionsState(t, map[string]string{"Edit": "allow"})}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestWitProcessPermissions_deleteClearsTheNamedPermissions(t *testing.T) {
	f := newWitProcessPermissionsFakes(t, nil)
	var posted security.AccessControlEntry
	var merge bool
	witProcessPermissionsCaptureWrite(f, &posted, &merge)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(witProcessPermissionsACL(witProcessPermissionsBitEdit|witProcessPermissionsBitCreate, 0, nil, true), nil)
	r := witProcessPermissionsTestResource(t, f.client)
	resp := resource.DeleteResponse{}

	r.Delete(context.Background(), resource.DeleteRequest{State: witProcessPermissionsState(t, map[string]string{"Edit": "allow"})}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, witProcessPermissionsBitCreate, *posted.Allow, "only the named permission is cleared")
}

func witProcessPermissionsImport(t *testing.T, r resource.Resource, id string) resource.ImportStateResponse {
	t.Helper()
	sch := witProcessPermissionsTestSchema(t).Schema
	resp := resource.ImportStateResponse{State: tfsdk.State{
		Schema: sch,
		Raw:    tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil),
	}}
	r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: id}, &resp)
	return resp
}

func TestWitProcessPermissions_importAdoptsEveryPermissionTheACESets(t *testing.T) {
	f := newWitProcessPermissionsFakes(t, witProcessPermissionsParent())
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(witProcessPermissionsBitEdit),
		EffectiveDeny:  converter.Int(witProcessPermissionsBitDelete),
		InheritedAllow: converter.Int(0),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(witProcessPermissionsACL(witProcessPermissionsBitEdit, witProcessPermissionsBitDelete, ext, true), nil)
	r := witProcessPermissionsTestResource(t, f.client)
	token := "$PROCESS:" + witProcessPermissionsTestParent + ":" + witProcessPermissionsTestProcess + ":"

	resp := witProcessPermissionsImport(t, r, token+"/"+witProcessPermissionsTestGroup)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model workitemtrackingprocessPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, witProcessPermissionsTestProcess, model.ProcessID.ValueString())
	assert.Equal(t, witProcessPermissionsTestGroup, model.Principal.ValueString())
	assert.True(t, model.Replace.ValueBool())
	perms := map[string]string{}
	require.False(t, model.Permissions.ElementsAs(context.Background(), &perms, false).HasError())
	assert.Equal(t, map[string]string{"Edit": "allow", "Delete": "deny"}, perms, "not set permissions are not adopted")
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Len(t, model.EffectivePermissions.Elements(), 3)
	assert.Len(t, model.InheritedPermissions.Elements(), 3)
}

func TestWitProcessPermissions_importRejectsAMalformedIDOrATokenOfAnotherShape(t *testing.T) {
	// The process inherits from a parent, so a token without the parent is not its token.
	r := witProcessPermissionsTestResource(t, newWitProcessPermissionsFakes(t, witProcessPermissionsParent()).client)
	for _, id := range []string{
		"nogroup",
		"repoV2/x/" + witProcessPermissionsTestGroup,
		"$PROCESS:" + witProcessPermissionsTestProcess + ":/" + witProcessPermissionsTestGroup,
	} {
		resp := witProcessPermissionsImport(t, r, id)
		assert.True(t, resp.Diagnostics.HasError(), "id %q", id)
	}
}

func TestWitProcessPermissions_importOfAMissingProcessIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	proc := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	proc.EXPECT().GetProcessByItsId(gomock.Any(), gomock.Any()).Return(nil, witProcessPermissionsNotFound())
	c := &client.AggregatedClient{
		Ctx:                           context.Background(),
		SecurityClient:                azdosdkmocks.NewMockSecurityClient(ctrl),
		IdentityClient:                azdosdkmocks.NewMockIdentityClient(ctrl),
		WorkItemTrackingProcessClient: proc,
	}
	resp := witProcessPermissionsImport(t, witProcessPermissionsTestResource(t, c),
		"$PROCESS:"+witProcessPermissionsTestProcess+":/"+witProcessPermissionsTestGroup)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestWitProcessPermissions_permissionValuesAreCaseInsensitiveAndChecked(t *testing.T) {
	sch := witProcessPermissionsTestSchema(t).Schema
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

func TestWitProcessPermissionsDataSource_readsExplicitInheritedAndEffective(t *testing.T) {
	f := newWitProcessPermissionsFakes(t, witProcessPermissionsParent())
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(witProcessPermissionsBitEdit | witProcessPermissionsBitCreate),
		EffectiveDeny:  converter.Int(0),
		InheritedAllow: converter.Int(witProcessPermissionsBitCreate),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(witProcessPermissionsACL(witProcessPermissionsBitEdit, 0, ext, true), nil)

	ds := NewWorkItemTrackingProcessPermissionsDataSource()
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
	raw["process_id"] = tftypes.NewValue(tftypes.String, witProcessPermissionsTestProcess)
	raw["principal"] = tftypes.NewValue(tftypes.String, witProcessPermissionsTestGroup)
	objType := sch.Type().TerraformType(context.Background())

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{
		Config: tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(objType, raw)},
	}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model workitemtrackingprocessPermissionsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "$PROCESS:"+witProcessPermissionsTestParent+":"+witProcessPermissionsTestProcess+":/"+witProcessPermissionsTestGroup, model.ID.ValueString())
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Equal(t, types.StringValue("allow"), model.Permissions.Elements()["Edit"])
	assert.Equal(t, types.StringValue("notset"), model.Permissions.Elements()["Create"])
	assert.Equal(t, types.StringValue("allow"), model.EffectivePermissions.Elements()["Create"])
	assert.Equal(t, types.StringValue("allow"), model.InheritedPermissions.Elements()["Create"])
}

func TestWitProcessPermissionsDataSource_aMissingProcessIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	proc := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	proc.EXPECT().GetProcessByItsId(gomock.Any(), gomock.Any()).Return(nil, witProcessPermissionsNotFound())
	c := &client.AggregatedClient{
		Ctx:                           context.Background(),
		SecurityClient:                azdosdkmocks.NewMockSecurityClient(ctrl),
		IdentityClient:                azdosdkmocks.NewMockIdentityClient(ctrl),
		WorkItemTrackingProcessClient: proc,
	}
	ds := NewWorkItemTrackingProcessPermissionsDataSource()
	ds.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: c}, &datasource.ConfigureResponse{})
	var schResp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &schResp)
	sch := schResp.Schema
	raw := map[string]tftypes.Value{}
	for name, a := range sch.Attributes {
		raw[name] = tftypes.NewValue(a.GetType().TerraformType(context.Background()), nil)
	}
	raw["process_id"] = tftypes.NewValue(tftypes.String, witProcessPermissionsTestProcess)
	raw["principal"] = tftypes.NewValue(tftypes.String, witProcessPermissionsTestGroup)
	objType := sch.Type().TerraformType(context.Background())

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{
		Config: tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(objType, raw)},
	}, &resp)

	assert.True(t, resp.Diagnostics.HasError())
}
