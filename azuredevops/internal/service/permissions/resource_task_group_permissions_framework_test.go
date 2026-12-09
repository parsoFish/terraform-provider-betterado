//go:build all || resource_task_group_permissions

package permissions

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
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

type taskGroupPermissionsModel struct {
	Timeouts    timeouts.Value `tfsdk:"timeouts"`
	ID          types.String   `tfsdk:"id"`
	ProjectID   types.String   `tfsdk:"project_id"`
	TaskGroupID types.String   `tfsdk:"task_group_id"`
	Principal   types.String   `tfsdk:"principal"`
	Permissions types.Map      `tfsdk:"permissions"`
	Replace     types.Bool     `tfsdk:"replace"`
}

const (
	taskGroupPermsDescriptor    = "Microsoft.TeamFoundation.Identity;S-1-9-1551374245-1"
	taskGroupPermsSubject       = "vssgp.Uy0xLTktMTU1MTM3NDI0NS0x"
	taskGroupPermsAdministerBit = 1
	taskGroupPermsEditBit       = 2
	taskGroupPermsDeleteBit     = 4
	taskGroupPermsPollInterval  = time.Millisecond
)

var (
	taskGroupPermsProjectID   = uuid.New().String()
	taskGroupPermsTaskGroupID = uuid.New().String()
)

func TestUnitTaskGroupPermissions_Token(t *testing.T) {
	assert.Equal(t, "p1/f1", taskGroupPermissionsToken("p1", "f1"))
}

func TestUnitTaskGroupPermissions_ParseImportID(t *testing.T) {
	project, file := taskGroupPermsProjectID, taskGroupPermsTaskGroupID

	p, f, principal, err := projectItemPermissionsParseImportID(taskGroupPermissionsKind, project+"/"+file+"/vssgp.abc")
	require.NoError(t, err)
	assert.Equal(t, project, p)
	assert.Equal(t, file, f)
	assert.Equal(t, "vssgp.abc", principal)

	for name, id := range map[string]string{
		"empty":             "",
		"two parts":         project + "/" + file,
		"project not uuid":  "nope/" + file + "/vssgp.abc",
		"file not uuid":     project + "/nope/vssgp.abc",
		"blank principal":   project + "/" + file + "/  ",
		"missing principal": project + "/" + file + "/",
	} {
		_, _, _, err := projectItemPermissionsParseImportID(taskGroupPermissionsKind, id)
		assert.Error(t, err, name)
	}
}

func TestUnitTaskGroupPermissions_Filter(t *testing.T) {
	current := map[string]string{"Administer": "allow", "Edit": "deny", "Delete": "notset"}

	assert.Equal(t, map[string]string{"Administer": "allow", "Delete": "notset"},
		projectItemPermissionsFilter(current, map[string]string{"Administer": "allow", "Delete": "notset", "Unknown": "allow"}),
		"only the tracked actions that the ACL reports are kept")
	assert.Equal(t, map[string]string{"Administer": "allow", "Edit": "deny"},
		projectItemPermissionsFilter(current, nil),
		"after an import every explicitly set action is kept and notset is dropped")
}

func TestUnitTaskGroupPermissions_Reached(t *testing.T) {
	current := map[string]string{"Administer": "allow", "Edit": "deny"}
	assert.True(t, projectItemPermissionsReached(map[string]string{"Administer": "allow", "Edit": "deny"}, current, false))
	assert.True(t, projectItemPermissionsReached(map[string]string{"Delete": "notset"}, current, false), "an absent action reads as notset")
	assert.False(t, projectItemPermissionsReached(map[string]string{"Administer": "deny"}, current, false))
	assert.False(t, projectItemPermissionsReached(map[string]string{"Delete": "allow"}, current, false))
}

func TestUnitTaskGroupPermissions_Reached_ReplaceNeedsEveryUnnamedActionNotSet(t *testing.T) {
	current := map[string]string{"Administer": "allow", "Edit": "deny", "Delete": "notset"}
	assert.True(t, projectItemPermissionsReached(map[string]string{"Administer": "allow", "Edit": "deny"}, current, true))
	assert.False(t, projectItemPermissionsReached(map[string]string{"Administer": "allow"}, current, true), "Edit is not named and is still set")
	assert.True(t, projectItemPermissionsReached(map[string]string{"Administer": "allow"}, current, false), "without replace unnamed actions are left alone")
}

func TestUnitTaskGroupPermissions_Filter_KeepsTheSpellingOfTheTrackedValue(t *testing.T) {
	current := map[string]string{"Administer": "allow", "Edit": "deny"}
	assert.Equal(t, map[string]string{"Administer": "Allow", "Edit": "deny"},
		projectItemPermissionsFilter(current, map[string]string{"Administer": "Allow", "Edit": "allow"}),
		"Allow is kept, and a value that really differs is the service's")
}

func TestUnitTaskGroupPermissions_Wait_RetriesAStaleRead(t *testing.T) {
	reads := 0
	err := projectItemPermissionsWait(context.Background(), map[string]string{"Administer": "allow"}, false, taskGroupPermsPollInterval, time.Minute,
		func() (map[string]string, error) {
			reads++
			if reads < 3 {
				return map[string]string{"Administer": "notset"}, nil
			}
			return map[string]string{"Administer": "allow"}, nil
		})
	require.NoError(t, err)
	assert.Equal(t, 3, reads)
}

func TestUnitTaskGroupPermissions_Wait_TimesOutWithAClearError(t *testing.T) {
	err := projectItemPermissionsWait(context.Background(), map[string]string{"Administer": "allow"}, false, taskGroupPermsPollInterval, 20*time.Millisecond,
		func() (map[string]string, error) { return map[string]string{"Administer": "notset"}, nil })
	require.Error(t, err)
	assert.Contains(t, err.Error(), "did not read back as written")
}

func TestUnitTaskGroupPermissions_Wait_ReturnsAReadError(t *testing.T) {
	boom := errors.New("boom")
	err := projectItemPermissionsWait(context.Background(), map[string]string{"Administer": "allow"}, false, taskGroupPermsPollInterval, time.Minute,
		func() (map[string]string, error) { return nil, boom })
	require.ErrorIs(t, err, boom)
}

func TestUnitTaskGroupPermissions_Wait_StopsWhenTheContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	err := projectItemPermissionsWait(ctx, map[string]string{"Administer": "allow"}, false, time.Hour, 2*time.Hour,
		func() (map[string]string, error) {
			cancel()
			return map[string]string{}, nil
		})
	require.ErrorIs(t, err, context.Canceled)
}

func taskGroupPermsSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewTaskGroupPermissionsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp
}

func TestUnitTaskGroupPermissions_SchemaRejectsWhatTheApiRejects(t *testing.T) {
	sch := taskGroupPermsSchema(t).Schema

	valid := func(value map[string]string) bool {
		mapValue, diags := types.MapValueFrom(context.Background(), types.StringType, value)
		require.False(t, diags.HasError())
		return taskGroupPermsMapValid(sch.Attributes["permissions"], mapValue)
	}
	assert.True(t, valid(map[string]string{"Administer": "allow", "Edit": "DENY", "Delete": "notset"}))
	assert.False(t, valid(map[string]string{"Administer": "maybe"}))
	assert.False(t, valid(map[string]string{}))

	validID := func(attr string, value string) bool {
		a, ok := sch.Attributes[attr].(rschema.StringAttribute)
		require.True(t, ok)
		for _, v := range a.Validators {
			resp := validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(attr), ConfigValue: types.StringValue(value)}, &resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	assert.True(t, validID("project_id", taskGroupPermsProjectID))
	assert.False(t, validID("project_id", "not-a-uuid"))
	assert.False(t, validID("task_group_id", "not-a-uuid"))
	assert.False(t, validID("principal", "   "))
}

func taskGroupPermsMapValid(attr rschema.Attribute, value types.Map) bool {
	mapAttr, ok := attr.(rschema.MapAttribute)
	if !ok {
		return false
	}
	for _, v := range mapAttr.Validators {
		resp := validator.MapResponse{}
		v.ValidateMap(context.Background(), validator.MapRequest{Path: path.Root("permissions"), ConfigValue: value}, &resp)
		if resp.Diagnostics.HasError() {
			return false
		}
	}
	return true
}

func taskGroupPermsNullObject(t *testing.T, sch resource.SchemaResponse) tftypes.Value {
	t.Helper()
	return tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil)
}

func taskGroupPermsFixtureResource(t *testing.T, mockSec *azdosdkmocks.MockSecurityClient, mockID *azdosdkmocks.MockIdentityClient) *scopedPermissionsResource {
	t.Helper()
	return &scopedPermissionsResource{
		spec:         taskGroupPermissionsSpec(),
		client:       &client.AggregatedClient{SecurityClient: mockSec, IdentityClient: mockID, Ctx: context.Background()},
		pollInterval: taskGroupPermsPollInterval,
		pollTimeout:  time.Minute,
	}
}

func taskGroupPermsPlan(t *testing.T, sch resource.SchemaResponse, perms map[string]string) tfsdk.Plan {
	t.Helper()
	mapValue, diags := types.MapValueFrom(context.Background(), types.StringType, perms)
	require.False(t, diags.HasError())
	plan := tfsdk.Plan{Schema: sch.Schema}
	require.False(t, plan.Set(context.Background(), taskGroupPermissionsModel{
		Timeouts:    aclPermissionsNullTimeouts(),
		ID:          types.StringUnknown(),
		ProjectID:   types.StringValue(taskGroupPermsProjectID),
		TaskGroupID: types.StringValue(taskGroupPermsTaskGroupID),
		Principal:   types.StringValue(taskGroupPermsSubject),
		Permissions: mapValue,
		Replace:     types.BoolValue(true),
	}).HasError())
	return plan
}

func taskGroupPermsExpectNamespace(mockSec *azdosdkmocks.MockSecurityClient, mockID *azdosdkmocks.MockIdentityClient) {
	mockID.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{{
		Descriptor:        converter.String(taskGroupPermsDescriptor),
		SubjectDescriptor: converter.String(taskGroupPermsSubject),
		IsActive:          converter.Bool(true),
	}}, nil).AnyTimes()
	mockSec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).Return(&[]security.SecurityNamespaceDescription{{
		Actions: &[]security.ActionDefinition{
			{Name: converter.String("Administer"), Bit: converter.Int(taskGroupPermsAdministerBit)},
			{Name: converter.String("Edit"), Bit: converter.Int(taskGroupPermsEditBit)},
			{Name: converter.String("Delete"), Bit: converter.Int(taskGroupPermsDeleteBit)},
		},
	}}, nil).AnyTimes()
}

func taskGroupPermsACL(allow, deny int) *[]security.AccessControlList {
	return &[]security.AccessControlList{{
		AcesDictionary: &map[string]security.AccessControlEntry{
			taskGroupPermsDescriptor: {Allow: converter.Int(allow), Deny: converter.Int(deny), Descriptor: converter.String(taskGroupPermsDescriptor)},
		},
	}}
}

// The ACL still reads as it was for a while after the write: Create must not trust the first
// read-back, and ends with the id built from the token of the task group.
func TestUnitTaskGroupPermissions_Create_WaitsForTheAclToReadBack(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockSec := azdosdkmocks.NewMockSecurityClient(ctrl)
	mockID := azdosdkmocks.NewMockIdentityClient(ctrl)
	taskGroupPermsExpectNamespace(mockSec, mockID)
	r := taskGroupPermsFixtureResource(t, mockSec, mockID)
	sch := taskGroupPermsSchema(t)

	var setToken string
	gomock.InOrder(
		// before the write: no ACL yet
		mockSec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil),
		mockSec.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args security.SetAccessControlEntriesArgs) (*[]security.AccessControlEntry, error) {
				// A task group's ACL lives in the MetaTask namespace under <project>/<task group>.
				assert.Equal(t, uuid.UUID(securityhelper.SecurityNamespaceIDValues.MetaTask), *args.SecurityNamespaceId)
				body, err := json.Marshal(args.Container)
				require.NoError(t, err)
				setToken = taskGroupPermsProjectID + "/" + taskGroupPermsTaskGroupID
				assert.Contains(t, string(body), `"token":"`+setToken+`"`)
				return &[]security.AccessControlEntry{}, nil
			},
		),
		// two stale reads, then the written state
		mockSec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil),
		mockSec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(taskGroupPermsACL(0, taskGroupPermsEditBit), nil),
		mockSec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(taskGroupPermsACL(taskGroupPermsAdministerBit, 0), nil),
	)

	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch.Schema}}
	r.Create(context.Background(), resource.CreateRequest{Plan: taskGroupPermsPlan(t, sch, map[string]string{"Administer": "allow"})}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, setToken+"/"+taskGroupPermsSubject, id.ValueString())
}

func TestUnitTaskGroupPermissions_Create_FailsWhenTheWriteIsRefused(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockSec := azdosdkmocks.NewMockSecurityClient(ctrl)
	mockID := azdosdkmocks.NewMockIdentityClient(ctrl)
	taskGroupPermsExpectNamespace(mockSec, mockID)
	r := taskGroupPermsFixtureResource(t, mockSec, mockID)
	sch := taskGroupPermsSchema(t)

	mockSec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil)
	mockSec.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))

	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch.Schema}}
	r.Create(context.Background(), resource.CreateRequest{Plan: taskGroupPermsPlan(t, sch, map[string]string{"Administer": "allow"})}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}

func taskGroupPermsState(t *testing.T, sch resource.SchemaResponse, perms types.Map) tfsdk.State {
	t.Helper()
	state := tfsdk.State{Schema: sch.Schema}
	require.False(t, state.Set(context.Background(), taskGroupPermissionsModel{
		Timeouts:    aclPermissionsNullTimeouts(),
		ID:          types.StringValue("x"),
		ProjectID:   types.StringValue(taskGroupPermsProjectID),
		TaskGroupID: types.StringValue(taskGroupPermsTaskGroupID),
		Principal:   types.StringValue(taskGroupPermsSubject),
		Permissions: perms,
		Replace:     types.BoolValue(true),
	}).HasError())
	return state
}

func TestUnitTaskGroupPermissions_Read_RemovesTheResourceWhenTheAclIsGone(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockSec := azdosdkmocks.NewMockSecurityClient(ctrl)
	mockID := azdosdkmocks.NewMockIdentityClient(ctrl)
	taskGroupPermsExpectNamespace(mockSec, mockID)
	r := taskGroupPermsFixtureResource(t, mockSec, mockID)
	sch := taskGroupPermsSchema(t)
	mockSec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil)

	perms, diags := types.MapValueFrom(context.Background(), types.StringType, map[string]string{"Administer": "allow"})
	require.False(t, diags.HasError())
	state := taskGroupPermsState(t, sch, perms)
	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a vanished ACL removes the resource from state")
}

func TestUnitTaskGroupPermissions_Read_ReturnsAnApiErrorAndKeepsTheState(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockSec := azdosdkmocks.NewMockSecurityClient(ctrl)
	mockID := azdosdkmocks.NewMockIdentityClient(ctrl)
	taskGroupPermsExpectNamespace(mockSec, mockID)
	r := taskGroupPermsFixtureResource(t, mockSec, mockID)
	sch := taskGroupPermsSchema(t)
	mockSec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable"))

	perms, _ := types.MapValueFrom(context.Background(), types.StringType, map[string]string{"Administer": "allow"})
	state := taskGroupPermsState(t, sch, perms)
	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "an error other than a missing ACL never removes the resource")
}

func TestUnitTaskGroupPermissions_Read_AfterImportReturnsEveryExplicitAction(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockSec := azdosdkmocks.NewMockSecurityClient(ctrl)
	mockID := azdosdkmocks.NewMockIdentityClient(ctrl)
	taskGroupPermsExpectNamespace(mockSec, mockID)
	r := taskGroupPermsFixtureResource(t, mockSec, mockID)
	sch := taskGroupPermsSchema(t)
	mockSec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(taskGroupPermsACL(taskGroupPermsAdministerBit, taskGroupPermsEditBit), nil)

	state := taskGroupPermsState(t, sch, types.MapNull(types.StringType))
	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got types.Map
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("permissions"), &got).HasError())
	asMap := map[string]string{}
	require.False(t, got.ElementsAs(context.Background(), &asMap, false).HasError())
	assert.Equal(t, map[string]string{"Administer": "allow", "Edit": "deny"}, asMap)
}

func TestUnitTaskGroupPermissions_ImportState(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockSec := azdosdkmocks.NewMockSecurityClient(ctrl)
	mockID := azdosdkmocks.NewMockIdentityClient(ctrl)
	taskGroupPermsExpectNamespace(mockSec, mockID)
	mockSec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(taskGroupPermsACL(taskGroupPermsAdministerBit, 0), nil)
	r := taskGroupPermsFixtureResource(t, mockSec, mockID)
	sch := taskGroupPermsSchema(t)

	resp := resource.ImportStateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: taskGroupPermsNullObject(t, sch)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: taskGroupPermsProjectID + "/" + taskGroupPermsTaskGroupID + "/" + taskGroupPermsSubject}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	// permissions stay null until Read fills them, so read the attributes one by one
	for attr, want := range map[string]string{
		"project_id":    taskGroupPermsProjectID,
		"task_group_id": taskGroupPermsTaskGroupID,
		"principal":     taskGroupPermsSubject,
		"id":            taskGroupPermsProjectID + "/" + taskGroupPermsTaskGroupID + "/" + taskGroupPermsSubject,
	} {
		var got types.String
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root(attr), &got).HasError(), attr)
		assert.Equal(t, want, got.ValueString(), attr)
	}

	bad := resource.ImportStateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: taskGroupPermsNullObject(t, sch)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "not-an-id"}, &bad)
	assert.True(t, bad.Diagnostics.HasError())
}
