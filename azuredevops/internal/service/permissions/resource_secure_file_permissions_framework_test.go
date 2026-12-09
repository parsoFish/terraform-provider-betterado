//go:build all || resource_secure_file_permissions

package permissions

import (
	"context"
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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

type secureFilePermissionsModel struct {
	Timeouts     timeouts.Value `tfsdk:"timeouts"`
	ID           types.String   `tfsdk:"id"`
	ProjectID    types.String   `tfsdk:"project_id"`
	SecureFileID types.String   `tfsdk:"secure_file_id"`
	Principal    types.String   `tfsdk:"principal"`
	Permissions  types.Map      `tfsdk:"permissions"`
	Replace      types.Bool     `tfsdk:"replace"`
}

const (
	secureFilePermsDescriptor   = "Microsoft.TeamFoundation.Identity;S-1-9-1551374245-1"
	secureFilePermsSubject      = "vssgp.Uy0xLTktMTU1MTM3NDI0NS0x"
	secureFilePermsViewBit      = 1
	secureFilePermsUseBit       = 16
	secureFilePermsOwnerBit     = 32
	secureFilePermsPollInterval = time.Millisecond
)

var (
	secureFilePermsProjectID    = uuid.New().String()
	secureFilePermsSecureFileID = uuid.New().String()
)

func TestUnitSecureFilePermissions_Token(t *testing.T) {
	assert.Equal(t, "Library/p1/SecureFile/f1", secureFilePermissionsToken("p1", "f1"))
}

func TestUnitSecureFilePermissions_ParseImportID(t *testing.T) {
	project, file := secureFilePermsProjectID, secureFilePermsSecureFileID

	p, f, principal, err := projectItemPermissionsParseImportID(secureFilePermissionsKind, project+"/"+file+"/vssgp.abc")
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
		_, _, _, err := projectItemPermissionsParseImportID(secureFilePermissionsKind, id)
		assert.Error(t, err, name)
	}
}

func TestUnitSecureFilePermissions_Filter(t *testing.T) {
	current := map[string]string{"View": "allow", "Use": "deny", "Owner": "notset"}

	assert.Equal(t, map[string]string{"View": "allow", "Owner": "notset"},
		projectItemPermissionsFilter(current, map[string]string{"View": "allow", "Owner": "notset", "Create": "allow"}),
		"only the tracked actions that the ACL reports are kept")
	assert.Equal(t, map[string]string{"View": "allow", "Use": "deny"},
		projectItemPermissionsFilter(current, nil),
		"after an import every explicitly set action is kept and notset is dropped")
}

func TestUnitSecureFilePermissions_Reached(t *testing.T) {
	current := map[string]string{"View": "allow", "Use": "deny"}
	assert.True(t, projectItemPermissionsReached(map[string]string{"View": "allow", "Use": "deny"}, current, false))
	assert.True(t, projectItemPermissionsReached(map[string]string{"Owner": "notset"}, current, false), "an absent action reads as notset")
	assert.False(t, projectItemPermissionsReached(map[string]string{"View": "deny"}, current, false))
	assert.False(t, projectItemPermissionsReached(map[string]string{"Owner": "allow"}, current, false))
}

func TestUnitSecureFilePermissions_Reached_ReplaceNeedsEveryUnnamedActionNotSet(t *testing.T) {
	current := map[string]string{"View": "allow", "Use": "deny", "Owner": "notset"}
	assert.True(t, projectItemPermissionsReached(map[string]string{"View": "allow", "Use": "deny"}, current, true))
	assert.False(t, projectItemPermissionsReached(map[string]string{"View": "allow"}, current, true), "Use is not named and is still set")
	assert.True(t, projectItemPermissionsReached(map[string]string{"View": "allow"}, current, false), "without replace unnamed actions are left alone")
}

func TestUnitSecureFilePermissions_Filter_KeepsTheSpellingOfTheTrackedValue(t *testing.T) {
	current := map[string]string{"View": "allow", "Use": "deny"}
	assert.Equal(t, map[string]string{"View": "Allow", "Use": "deny"},
		projectItemPermissionsFilter(current, map[string]string{"View": "Allow", "Use": "allow"}),
		"Allow is kept, and a value that really differs is the service's")
}

func TestUnitSecureFilePermissions_Wait_RetriesAStaleRead(t *testing.T) {
	reads := 0
	err := projectItemPermissionsWait(context.Background(), map[string]string{"View": "allow"}, false, secureFilePermsPollInterval, time.Minute,
		func() (map[string]string, error) {
			reads++
			if reads < 3 {
				return map[string]string{"View": "notset"}, nil
			}
			return map[string]string{"View": "allow"}, nil
		})
	require.NoError(t, err)
	assert.Equal(t, 3, reads)
}

func TestUnitSecureFilePermissions_Wait_TimesOutWithAClearError(t *testing.T) {
	err := projectItemPermissionsWait(context.Background(), map[string]string{"View": "allow"}, false, secureFilePermsPollInterval, 20*time.Millisecond,
		func() (map[string]string, error) { return map[string]string{"View": "notset"}, nil })
	require.Error(t, err)
	assert.Contains(t, err.Error(), "did not read back as written")
}

func TestUnitSecureFilePermissions_Wait_ReturnsAReadError(t *testing.T) {
	boom := errors.New("boom")
	err := projectItemPermissionsWait(context.Background(), map[string]string{"View": "allow"}, false, secureFilePermsPollInterval, time.Minute,
		func() (map[string]string, error) { return nil, boom })
	require.ErrorIs(t, err, boom)
}

func TestUnitSecureFilePermissions_Wait_StopsWhenTheContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	err := projectItemPermissionsWait(ctx, map[string]string{"View": "allow"}, false, time.Hour, 2*time.Hour,
		func() (map[string]string, error) {
			cancel()
			return map[string]string{}, nil
		})
	require.ErrorIs(t, err, context.Canceled)
}

func secureFilePermsSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewSecureFilePermissionsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp
}

func TestUnitSecureFilePermissions_SchemaRejectsWhatTheApiRejects(t *testing.T) {
	sch := secureFilePermsSchema(t).Schema

	valid := func(value map[string]string) bool {
		mapValue, diags := types.MapValueFrom(context.Background(), types.StringType, value)
		require.False(t, diags.HasError())
		return secureFilePermsMapValid(sch.Attributes["permissions"], mapValue)
	}
	assert.True(t, valid(map[string]string{"View": "allow", "Use": "DENY", "Owner": "notset"}))
	assert.False(t, valid(map[string]string{"View": "maybe"}))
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
	assert.True(t, validID("project_id", secureFilePermsProjectID))
	assert.False(t, validID("project_id", "not-a-uuid"))
	assert.False(t, validID("secure_file_id", "not-a-uuid"))
	assert.False(t, validID("principal", "   "))
}

func secureFilePermsMapValid(attr rschema.Attribute, value types.Map) bool {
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

func tfsdkNullObject(t *testing.T, sch resource.SchemaResponse) tftypes.Value {
	t.Helper()
	return tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil)
}

func secureFilePermsFixtureResource(t *testing.T, mockSec *azdosdkmocks.MockSecurityClient, mockID *azdosdkmocks.MockIdentityClient) *scopedPermissionsResource {
	t.Helper()
	return &scopedPermissionsResource{
		spec:         secureFilePermissionsSpec(),
		client:       &client.AggregatedClient{SecurityClient: mockSec, IdentityClient: mockID, Ctx: context.Background()},
		pollInterval: secureFilePermsPollInterval,
		pollTimeout:  time.Minute,
	}
}

func secureFilePermsPlan(t *testing.T, sch resource.SchemaResponse, perms map[string]string) tfsdk.Plan {
	t.Helper()
	mapValue, diags := types.MapValueFrom(context.Background(), types.StringType, perms)
	require.False(t, diags.HasError())
	plan := tfsdk.Plan{Schema: sch.Schema}
	require.False(t, plan.Set(context.Background(), secureFilePermissionsModel{
		Timeouts:     aclPermissionsNullTimeouts(),
		ID:           types.StringUnknown(),
		ProjectID:    types.StringValue(secureFilePermsProjectID),
		SecureFileID: types.StringValue(secureFilePermsSecureFileID),
		Principal:    types.StringValue(secureFilePermsSubject),
		Permissions:  mapValue,
		Replace:      types.BoolValue(true),
	}).HasError())
	return plan
}

func secureFilePermsExpectNamespace(mockSec *azdosdkmocks.MockSecurityClient, mockID *azdosdkmocks.MockIdentityClient) {
	mockID.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{{
		Descriptor:        converter.String(secureFilePermsDescriptor),
		SubjectDescriptor: converter.String(secureFilePermsSubject),
		IsActive:          converter.Bool(true),
	}}, nil).AnyTimes()
	mockSec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).Return(&[]security.SecurityNamespaceDescription{{
		Actions: &[]security.ActionDefinition{
			{Name: converter.String("View"), Bit: converter.Int(secureFilePermsViewBit)},
			{Name: converter.String("Use"), Bit: converter.Int(secureFilePermsUseBit)},
			{Name: converter.String("Owner"), Bit: converter.Int(secureFilePermsOwnerBit)},
		},
	}}, nil).AnyTimes()
}

func secureFilePermsACL(allow, deny int) *[]security.AccessControlList {
	return &[]security.AccessControlList{{
		AcesDictionary: &map[string]security.AccessControlEntry{
			secureFilePermsDescriptor: {Allow: converter.Int(allow), Deny: converter.Int(deny), Descriptor: converter.String(secureFilePermsDescriptor)},
		},
	}}
}

// The ACL still reads as it was for a while after the write: Create must not trust the first
// read-back, and ends with the id built from the token of the secure file.
func TestUnitSecureFilePermissions_Create_WaitsForTheAclToReadBack(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockSec := azdosdkmocks.NewMockSecurityClient(ctrl)
	mockID := azdosdkmocks.NewMockIdentityClient(ctrl)
	secureFilePermsExpectNamespace(mockSec, mockID)
	r := secureFilePermsFixtureResource(t, mockSec, mockID)
	sch := secureFilePermsSchema(t)

	var setToken string
	gomock.InOrder(
		// before the write: no ACL yet
		mockSec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil),
		mockSec.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args security.SetAccessControlEntriesArgs) (*[]security.AccessControlEntry, error) {
				setToken = secureFilePermissionsToken(secureFilePermsProjectID, secureFilePermsSecureFileID)
				return &[]security.AccessControlEntry{}, nil
			},
		),
		// two stale reads, then the written state
		mockSec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil),
		mockSec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(secureFilePermsACL(0, secureFilePermsUseBit), nil),
		mockSec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(secureFilePermsACL(secureFilePermsViewBit, 0), nil),
	)

	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch.Schema}}
	r.Create(context.Background(), resource.CreateRequest{Plan: secureFilePermsPlan(t, sch, map[string]string{"View": "allow"})}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, setToken+"/"+secureFilePermsSubject, id.ValueString())
}

func TestUnitSecureFilePermissions_Create_FailsWhenTheWriteIsRefused(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockSec := azdosdkmocks.NewMockSecurityClient(ctrl)
	mockID := azdosdkmocks.NewMockIdentityClient(ctrl)
	secureFilePermsExpectNamespace(mockSec, mockID)
	r := secureFilePermsFixtureResource(t, mockSec, mockID)
	sch := secureFilePermsSchema(t)

	mockSec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil)
	mockSec.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))

	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch.Schema}}
	r.Create(context.Background(), resource.CreateRequest{Plan: secureFilePermsPlan(t, sch, map[string]string{"View": "allow"})}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}

func secureFilePermsState(t *testing.T, sch resource.SchemaResponse, perms types.Map) tfsdk.State {
	t.Helper()
	state := tfsdk.State{Schema: sch.Schema}
	require.False(t, state.Set(context.Background(), secureFilePermissionsModel{
		Timeouts:     aclPermissionsNullTimeouts(),
		ID:           types.StringValue("x"),
		ProjectID:    types.StringValue(secureFilePermsProjectID),
		SecureFileID: types.StringValue(secureFilePermsSecureFileID),
		Principal:    types.StringValue(secureFilePermsSubject),
		Permissions:  perms,
		Replace:      types.BoolValue(true),
	}).HasError())
	return state
}

func TestUnitSecureFilePermissions_Read_RemovesTheResourceWhenTheAclIsGone(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockSec := azdosdkmocks.NewMockSecurityClient(ctrl)
	mockID := azdosdkmocks.NewMockIdentityClient(ctrl)
	secureFilePermsExpectNamespace(mockSec, mockID)
	r := secureFilePermsFixtureResource(t, mockSec, mockID)
	sch := secureFilePermsSchema(t)
	mockSec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil)

	perms, diags := types.MapValueFrom(context.Background(), types.StringType, map[string]string{"View": "allow"})
	require.False(t, diags.HasError())
	state := secureFilePermsState(t, sch, perms)
	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a vanished ACL removes the resource from state")
}

func TestUnitSecureFilePermissions_Read_ReturnsAnApiErrorAndKeepsTheState(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockSec := azdosdkmocks.NewMockSecurityClient(ctrl)
	mockID := azdosdkmocks.NewMockIdentityClient(ctrl)
	secureFilePermsExpectNamespace(mockSec, mockID)
	r := secureFilePermsFixtureResource(t, mockSec, mockID)
	sch := secureFilePermsSchema(t)
	mockSec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable"))

	perms, _ := types.MapValueFrom(context.Background(), types.StringType, map[string]string{"View": "allow"})
	state := secureFilePermsState(t, sch, perms)
	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "an error other than a missing ACL never removes the resource")
}

func TestUnitSecureFilePermissions_Read_AfterImportReturnsEveryExplicitAction(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockSec := azdosdkmocks.NewMockSecurityClient(ctrl)
	mockID := azdosdkmocks.NewMockIdentityClient(ctrl)
	secureFilePermsExpectNamespace(mockSec, mockID)
	r := secureFilePermsFixtureResource(t, mockSec, mockID)
	sch := secureFilePermsSchema(t)
	mockSec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(secureFilePermsACL(secureFilePermsViewBit, secureFilePermsUseBit), nil)

	state := secureFilePermsState(t, sch, types.MapNull(types.StringType))
	resp := resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got types.Map
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("permissions"), &got).HasError())
	asMap := map[string]string{}
	require.False(t, got.ElementsAs(context.Background(), &asMap, false).HasError())
	assert.Equal(t, map[string]string{"View": "allow", "Use": "deny"}, asMap)
}

func TestUnitSecureFilePermissions_ImportState(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockSec := azdosdkmocks.NewMockSecurityClient(ctrl)
	mockID := azdosdkmocks.NewMockIdentityClient(ctrl)
	secureFilePermsExpectNamespace(mockSec, mockID)
	mockSec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(secureFilePermsACL(secureFilePermsViewBit, 0), nil)
	r := secureFilePermsFixtureResource(t, mockSec, mockID)
	sch := secureFilePermsSchema(t)

	resp := resource.ImportStateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tfsdkNullObject(t, sch)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: secureFilePermsProjectID + "/" + secureFilePermsSecureFileID + "/" + secureFilePermsSubject}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	// permissions stay null until Read fills them, so read the attributes one by one
	for attr, want := range map[string]string{
		"project_id":     secureFilePermsProjectID,
		"secure_file_id": secureFilePermsSecureFileID,
		"principal":      secureFilePermsSubject,
		"id":             "Library/" + secureFilePermsProjectID + "/SecureFile/" + secureFilePermsSecureFileID + "/" + secureFilePermsSubject,
	} {
		var got types.String
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root(attr), &got).HasError(), attr)
		assert.Equal(t, want, got.ValueString(), attr)
	}

	bad := resource.ImportStateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tfsdkNullObject(t, sch)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "not-an-id"}, &bad)
	assert.True(t, bad.Diagnostics.HasError())
}
