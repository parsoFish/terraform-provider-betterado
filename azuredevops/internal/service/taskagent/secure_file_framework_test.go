//go:build all || secure_file

package taskagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinepermissions"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/securefiles"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var (
	secureFileTestProject = "44444444-4444-4444-4444-444444444444"
	secureFileTestID      = uuid.MustParse("55555555-5555-5555-5555-555555555555")
	secureFileTestContent = "Y2VydA==" // "cert"
)

// secureFileFake is a securefiles.Client whose behaviour each test supplies.
type secureFileFake struct {
	upload func(*securefiles.UploadSecureFileArgs) (*taskagent.SecureFile, error)
	get    func() (*taskagent.SecureFile, error)
	byName func(*securefiles.GetSecureFilesByNameArgs) (*[]taskagent.SecureFile, error)
	update func(*securefiles.UpdateSecureFileArgs) (*taskagent.SecureFile, error)
	remove func(*securefiles.DeleteSecureFileArgs) error
}

func (f *secureFileFake) UploadSecureFile(_ context.Context, a *securefiles.UploadSecureFileArgs) (*taskagent.SecureFile, error) {
	return f.upload(a)
}

func (f *secureFileFake) GetSecureFile(_ context.Context, _ *securefiles.GetSecureFileArgs) (*taskagent.SecureFile, error) {
	return f.get()
}

func (f *secureFileFake) GetSecureFilesByName(_ context.Context, a *securefiles.GetSecureFilesByNameArgs) (*[]taskagent.SecureFile, error) {
	return f.byName(a)
}

func (f *secureFileFake) UpdateSecureFile(_ context.Context, a *securefiles.UpdateSecureFileArgs) (*taskagent.SecureFile, error) {
	return f.update(a)
}

func (f *secureFileFake) DeleteSecureFile(_ context.Context, a *securefiles.DeleteSecureFileArgs) error {
	return f.remove(a)
}

func secureFileAPI(name string, props map[string]string) *taskagent.SecureFile {
	id := secureFileTestID
	stamp := azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	f := &taskagent.SecureFile{
		Id: &id, Name: converter.String(name),
		CreatedBy: &webapi.IdentityRef{DisplayName: converter.String("Ada")}, CreatedOn: &stamp,
		ModifiedBy: &webapi.IdentityRef{DisplayName: converter.String("Bob")}, ModifiedOn: &stamp,
	}
	if props != nil {
		f.Properties = &props
	}
	return f
}

func secureFileSDKNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("not found")}
}

func secureFileResourceSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewSecureFileResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func secureFileRaw(t *testing.T, m secureFileModel) tftypes.Value {
	t.Helper()
	s := secureFileResourceSchema(t).Schema
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

func secureFileProps(kv map[string]string) types.Map {
	elems := map[string]types.String{}
	for k, v := range kv {
		elems[k] = types.StringValue(v)
	}
	m, d := types.MapValueFrom(context.Background(), types.StringType, elems)
	if d.HasError() {
		panic(d.Errors())
	}
	return m
}

// secureFileUnknownPlan is a create plan: the computed attributes are unknown.
func secureFileUnknownPlan() secureFileModel {
	return secureFileModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue(secureFileTestProject),
		Name: types.StringValue("cert.pfx"), ContentBase64: types.StringValue(secureFileTestContent),
		Properties: types.MapUnknown(types.StringType), AllowAccess: types.BoolUnknown(),
		CreatedBy: types.StringUnknown(), CreatedOn: types.StringUnknown(),
		ModifiedBy: types.StringUnknown(), ModifiedOn: types.StringUnknown(),
	}
}

func secureFileExistingState() secureFileModel {
	return secureFileModel{
		ID: types.StringValue(secureFileTestID.String()), ProjectID: types.StringValue(secureFileTestProject),
		Name: types.StringValue("cert.pfx"), ContentBase64: types.StringValue(secureFileTestContent),
		Properties: secureFileProps(map[string]string{"a": "1"}), AllowAccess: types.BoolValue(false),
		CreatedBy: types.StringValue("Ada"), CreatedOn: types.StringValue("2026-01-02T03:04:05Z"),
		ModifiedBy: types.StringValue("Bob"), ModifiedOn: types.StringValue("2026-01-02T03:04:05Z"),
	}
}

func newSecureFileResource(t *testing.T, fake *secureFileFake) (*SecureFileResource, *azdosdkmocks.MockPipelinepermissionsClient) {
	t.Helper()
	fastAuth, fastSettle := secureFileAuthorizationPollInterval, secureFileSettlePollInterval
	secureFileAuthorizationPollInterval, secureFileSettlePollInterval = time.Millisecond, time.Millisecond
	t.Cleanup(func() { secureFileAuthorizationPollInterval, secureFileSettlePollInterval = fastAuth, fastSettle })
	perms := azdosdkmocks.NewMockPipelinepermissionsClient(gomock.NewController(t))
	return &SecureFileResource{client: &client.AggregatedClient{
		SecureFilesClient: fake, PipelinePermissionsClient: perms,
	}}, perms
}

func runSecureFileCreate(t *testing.T, r *SecureFileResource, plan secureFileModel) (*resource.CreateResponse, secureFileModel) {
	t.Helper()
	s := secureFileResourceSchema(t).Schema
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: secureFileRaw(t, plan)}}, resp)
	var state secureFileModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &state).HasError())
	}
	return resp, state
}

func runSecureFileUpdate(t *testing.T, r *SecureFileResource, plan, prior secureFileModel) (*resource.UpdateResponse, secureFileModel) {
	t.Helper()
	s := secureFileResourceSchema(t).Schema
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: secureFileRaw(t, prior)}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: secureFileRaw(t, plan)},
		State: tfsdk.State{Schema: s, Raw: secureFileRaw(t, prior)},
	}, resp)
	var state secureFileModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &state).HasError())
	}
	return resp, state
}

func secureFilePermsAPI(allPipelines bool) *pipelinepermissions.ResourcePipelinePermissions {
	return &pipelinepermissions.ResourcePipelinePermissions{
		AllPipelines: &pipelinepermissions.Permission{Authorized: &allPipelines},
	}
}

// ── schema ────────────────────────────────────────────────────────────────────

func TestSecureFileResource_Schema(t *testing.T) {
	s := secureFileResourceSchema(t).Schema
	assert.True(t, s.Attributes["content_base64"].IsSensitive())
	assert.True(t, s.Attributes["content_base64"].IsRequired())
	assert.True(t, s.Attributes["properties"].IsOptional() && s.Attributes["properties"].IsComputed())
	assert.True(t, s.Attributes["allow_access"].IsOptional() && s.Attributes["allow_access"].IsComputed())
	for _, name := range []string{"id", "created_by", "created_on", "modified_by", "modified_on"} {
		assert.True(t, s.Attributes[name].IsComputed() && !s.Attributes[name].IsOptional(), name)
	}
	assert.False(t, s.Attributes["modified_on"].IsOptional())
}

func TestSecureFileContentValidator(t *testing.T) {
	for name, tc := range map[string]struct {
		in      types.String
		wantErr bool
	}{
		"valid":   {types.StringValue("Y2VydA=="), false},
		"unknown": {types.StringUnknown(), false},
		"null":    {types.StringNull(), false},
		"not b64": {types.StringValue("***not base64***"), true},
		"empty":   {types.StringValue(""), true},
	} {
		t.Run(name, func(t *testing.T) {
			var resp validator.StringResponse
			secureFileContentValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: tc.in}, &resp)
			assert.Equal(t, tc.wantErr, resp.Diagnostics.HasError())
		})
	}
}

func TestSecureFileContentReplaceModifier(t *testing.T) {
	s := secureFileResourceSchema(t).Schema
	state := tfsdk.State{Schema: s, Raw: secureFileRaw(t, secureFileExistingState())}
	empty := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	for name, tc := range map[string]struct {
		state    tfsdk.State
		stateVal types.String
		planVal  types.String
		wantRepl bool
	}{
		"changed content replaces":              {state, types.StringValue("a"), types.StringValue("b"), true},
		"same content keeps":                    {state, types.StringValue("a"), types.StringValue("a"), false},
		"imported file (no content) adopts":     {state, types.StringNull(), types.StringValue("b"), false},
		"creation does not request replacement": {empty, types.StringNull(), types.StringValue("b"), false},
	} {
		t.Run(name, func(t *testing.T) {
			var resp planmodifier.StringResponse
			secureFileContentReplaceModifier{}.PlanModifyString(context.Background(),
				planmodifier.StringRequest{State: tc.state, StateValue: tc.stateVal, PlanValue: tc.planVal}, &resp)
			assert.Equal(t, tc.wantRepl, resp.RequiresReplace)
		})
	}
}

// ── Create ────────────────────────────────────────────────────────────────────

func TestSecureFileResource_Create_UploadsContentAndTracksAuthorization(t *testing.T) {
	var uploaded *securefiles.UploadSecureFileArgs
	fake := &secureFileFake{
		upload: func(a *securefiles.UploadSecureFileArgs) (*taskagent.SecureFile, error) {
			uploaded = a
			return secureFileAPI("cert.pfx", nil), nil
		},
		get: func() (*taskagent.SecureFile, error) { return secureFileAPI("cert.pfx", nil), nil },
	}
	r, perms := newSecureFileResource(t, fake)
	perms.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(secureFilePermsAPI(false), nil)

	resp, state := runSecureFileCreate(t, r, secureFileUnknownPlan())

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []byte("cert"), uploaded.Content, "the decoded content is uploaded")
	assert.Equal(t, "cert.pfx", *uploaded.Name)
	assert.Nil(t, uploaded.AuthorizePipelines, "an omitted allow_access is not sent")
	assert.Equal(t, secureFileTestID.String(), state.ID.ValueString())
	assert.False(t, state.AllowAccess.ValueBool())
	assert.Equal(t, "Ada", state.CreatedBy.ValueString())
	assert.Equal(t, "Bob", state.ModifiedBy.ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", state.CreatedOn.ValueString())
	assert.Equal(t, 0, len(state.Properties.Elements()), "no properties: an empty map, not unknown")
	assert.False(t, state.Properties.IsUnknown())
}

func TestSecureFileResource_Create_PropertiesAndAccess_AreWrittenAndWaitedFor(t *testing.T) {
	var patched *securefiles.UpdateSecureFileArgs
	var uploaded *securefiles.UploadSecureFileArgs
	gets := 0
	fake := &secureFileFake{
		upload: func(a *securefiles.UploadSecureFileArgs) (*taskagent.SecureFile, error) {
			uploaded = a
			return secureFileAPI("cert.pfx", nil), nil
		},
		update: func(a *securefiles.UpdateSecureFileArgs) (*taskagent.SecureFile, error) {
			patched = a
			return secureFileAPI("cert.pfx", map[string]string{"k": "v"}), nil
		},
		// The read is stale twice, then reflects the properties.
		get: func() (*taskagent.SecureFile, error) {
			gets++
			if gets <= 2 {
				return secureFileAPI("cert.pfx", nil), nil
			}
			return secureFileAPI("cert.pfx", map[string]string{"k": "v"}), nil
		},
	}
	r, perms := newSecureFileResource(t, fake)
	gomock.InOrder(
		perms.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(secureFilePermsAPI(false), nil),
		perms.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(secureFilePermsAPI(true), nil),
	)

	plan := secureFileUnknownPlan()
	plan.AllowAccess = types.BoolValue(true)
	plan.Properties = secureFileProps(map[string]string{"k": "v"})
	resp, state := runSecureFileCreate(t, r, plan)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, *uploaded.AuthorizePipelines)
	assert.Equal(t, map[string]string{"k": "v"}, *patched.SecureFile.Properties)
	assert.Equal(t, 3, gets, "create waits for a read that shows the properties")
	assert.True(t, state.AllowAccess.ValueBool())
	assert.Equal(t, "v", state.Properties.Elements()["k"].(types.String).ValueString())
}

func TestSecureFileResource_Create_InvalidBase64_FailsBeforeAnyCall(t *testing.T) {
	r, _ := newSecureFileResource(t, &secureFileFake{}) // a nil func would panic on any call
	plan := secureFileUnknownPlan()
	plan.ContentBase64 = types.StringValue("***")
	resp, _ := runSecureFileCreate(t, r, plan)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestSecureFileResource_Create_UploadError_IsReturned(t *testing.T) {
	r, _ := newSecureFileResource(t, &secureFileFake{
		upload: func(*securefiles.UploadSecureFileArgs) (*taskagent.SecureFile, error) { return nil, errors.New("boom") },
	})
	resp, _ := runSecureFileCreate(t, r, secureFileUnknownPlan())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestSecureFileResource_Create_FailureAfterUpload_RemovesTheFile(t *testing.T) {
	removed := false
	r, perms := newSecureFileResource(t, &secureFileFake{
		upload: func(*securefiles.UploadSecureFileArgs) (*taskagent.SecureFile, error) {
			return secureFileAPI("cert.pfx", nil), nil
		},
		get:    func() (*taskagent.SecureFile, error) { return secureFileAPI("cert.pfx", nil), nil },
		remove: func(*securefiles.DeleteSecureFileArgs) error { removed = true; return nil },
	})
	perms.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(nil, errors.New("perms down"))
	resp, _ := runSecureFileCreate(t, r, secureFileUnknownPlan())
	assert.True(t, resp.Diagnostics.HasError())
	assert.True(t, removed, "a half-created file must not be left behind")
}

// A cancelled apply still removes the half-created file: the cleanup does not run on the
// request's cancellation.
type secureFileCleanupFake struct {
	*secureFileFake
	cleanupCtxErr error
	removed       bool
}

func (f *secureFileCleanupFake) DeleteSecureFile(ctx context.Context, _ *securefiles.DeleteSecureFileArgs) error {
	f.cleanupCtxErr, f.removed = ctx.Err(), true
	return nil
}

func TestSecureFileResource_RollbackCreate_RunsOnACancelledRequest(t *testing.T) {
	fake := &secureFileCleanupFake{secureFileFake: &secureFileFake{}}
	r, _ := newSecureFileResource(t, &secureFileFake{})
	r.client.SecureFilesClient = fake
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	resp := &resource.CreateResponse{}
	r.rollbackCreate(ctx, secureFileTestProject, secureFileTestID, resp)

	assert.True(t, fake.removed)
	assert.NoError(t, fake.cleanupCtxErr)
	assert.False(t, resp.Diagnostics.HasError())
}

// ── Read / Import ─────────────────────────────────────────────────────────────

func TestSecureFileResource_Read_RefreshesFromTheService(t *testing.T) {
	r, perms := newSecureFileResource(t, &secureFileFake{
		get: func() (*taskagent.SecureFile, error) {
			return secureFileAPI("renamed", map[string]string{"x": "y"}), nil
		},
	})
	perms.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(secureFilePermsAPI(true), nil)
	s := secureFileResourceSchema(t).Schema
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: secureFileRaw(t, secureFileExistingState())}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: secureFileRaw(t, secureFileExistingState())}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state secureFileModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "renamed", state.Name.ValueString())
	assert.True(t, state.AllowAccess.ValueBool())
	assert.Equal(t, secureFileTestContent, state.ContentBase64.ValueString(), "the content is kept: the service never returns it")
}

func TestSecureFileResource_Read_NotFound_RemovesResource(t *testing.T) {
	r, _ := newSecureFileResource(t, &secureFileFake{get: func() (*taskagent.SecureFile, error) { return nil, secureFileSDKNotFound() }})
	s := secureFileResourceSchema(t).Schema
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: secureFileRaw(t, secureFileExistingState())}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: secureFileRaw(t, secureFileExistingState())}}, resp)
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a 404 means deleted outside Terraform")
}

func TestSecureFileResource_Read_OtherError_IsNotSwallowed(t *testing.T) {
	r, _ := newSecureFileResource(t, &secureFileFake{get: func() (*taskagent.SecureFile, error) {
		return nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server")}
	}})
	s := secureFileResourceSchema(t).Schema
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: secureFileRaw(t, secureFileExistingState())}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: secureFileRaw(t, secureFileExistingState())}}, resp)
	assert.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "an error must not drop the resource from state")
}

func TestSecureFileResource_Import_ReadsEverythingButTheContent(t *testing.T) {
	r, perms := newSecureFileResource(t, &secureFileFake{
		get: func() (*taskagent.SecureFile, error) {
			return secureFileAPI("cert.pfx", map[string]string{"a": "1"}), nil
		},
	})
	perms.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(secureFilePermsAPI(false), nil)
	s := secureFileResourceSchema(t).Schema
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: secureFileTestProject + "/" + secureFileTestID.String()}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state secureFileModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, secureFileTestProject, state.ProjectID.ValueString())
	assert.Equal(t, "cert.pfx", state.Name.ValueString())
	assert.True(t, state.ContentBase64.IsNull())
}

func TestSecureFileResource_Import_BadIDs(t *testing.T) {
	r, _ := newSecureFileResource(t, &secureFileFake{})
	s := secureFileResourceSchema(t).Schema
	for _, id := range []string{"no-slash", "proj/not-a-guid", "/" + secureFileTestID.String()} {
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		assert.True(t, resp.Diagnostics.HasError(), id)
	}
}

// ── Update ────────────────────────────────────────────────────────────────────

func TestSecureFileResource_Update_RenameAndProperties_StateComesFromACaughtUpRead(t *testing.T) {
	var patched *securefiles.UpdateSecureFileArgs
	gets := 0
	fake := &secureFileFake{
		update: func(a *securefiles.UpdateSecureFileArgs) (*taskagent.SecureFile, error) {
			patched = a
			return secureFileAPI("new-name", map[string]string{"b": "2"}), nil
		},
		// A read straight after the patch still returns the old name (stale read).
		get: func() (*taskagent.SecureFile, error) {
			gets++
			if gets == 1 {
				return secureFileAPI("cert.pfx", map[string]string{"a": "1"}), nil
			}
			return secureFileAPI("new-name", map[string]string{"b": "2"}), nil
		},
	}
	r, _ := newSecureFileResource(t, fake) // no permissions call: allow_access is unchanged

	prior := secureFileExistingState()
	plan := prior
	plan.Name = types.StringValue("new-name")
	plan.Properties = secureFileProps(map[string]string{"b": "2"})
	plan.ModifiedBy, plan.ModifiedOn = types.StringUnknown(), types.StringUnknown()
	resp, state := runSecureFileUpdate(t, r, plan, prior)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "new-name", *patched.SecureFile.Name)
	assert.Equal(t, map[string]string{"b": "2"}, *patched.SecureFile.Properties)
	assert.Equal(t, 2, gets, "the stale read is retried")
	assert.Equal(t, "new-name", state.Name.ValueString())
	assert.Equal(t, "Bob", state.ModifiedBy.ValueString())
	assert.False(t, state.ModifiedOn.IsUnknown())
	assert.Equal(t, "Ada", state.CreatedBy.ValueString())
}

func TestSecureFileResource_Update_NeverSettling_TimesOutWithAnError(t *testing.T) {
	r, _ := newSecureFileResource(t, &secureFileFake{
		update: func(*securefiles.UpdateSecureFileArgs) (*taskagent.SecureFile, error) {
			return secureFileAPI("new", nil), nil
		},
		get: func() (*taskagent.SecureFile, error) { return secureFileAPI("old", nil), nil },
	})
	prior := secureFileExistingState()
	plan := prior
	plan.Name = types.StringValue("new")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	s := secureFileResourceSchema(t).Schema
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: secureFileRaw(t, prior)}}
	r.Update(ctx, resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: secureFileRaw(t, plan)},
		State: tfsdk.State{Schema: s, Raw: secureFileRaw(t, prior)},
	}, resp)
	assert.True(t, resp.Diagnostics.HasError(), "a read that never reflects the write is an error, not a stale state")
}

func TestSecureFileResource_Update_AccessOnly_WritesAuthorizationNotTheFile(t *testing.T) {
	// No update func: patching the file would panic.
	r, perms := newSecureFileResource(t, &secureFileFake{})
	var sent *pipelinepermissions.UpdatePipelinePermisionsForResourceArgs
	perms.EXPECT().UpdatePipelinePermisionsForResource(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a pipelinepermissions.UpdatePipelinePermisionsForResourceArgs) (*pipelinepermissions.ResourcePipelinePermissions, error) {
			sent = &a
			return secureFilePermsAPI(true), nil
		},
	)
	perms.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(secureFilePermsAPI(false), nil)
	perms.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(secureFilePermsAPI(true), nil)

	prior := secureFileExistingState()
	plan := prior
	plan.AllowAccess = types.BoolValue(true)
	plan.ModifiedBy, plan.ModifiedOn = types.StringUnknown(), types.StringUnknown()
	resp, state := runSecureFileUpdate(t, r, plan, prior)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "securefile", *sent.ResourceType)
	assert.Equal(t, secureFileTestID.String(), *sent.ResourceId)
	assert.True(t, *sent.ResourceAuthorization.AllPipelines.Authorized)
	assert.True(t, state.AllowAccess.ValueBool())
	assert.False(t, state.ModifiedOn.IsUnknown(), "computed values must be known after Update")
}

func TestSecureFileResource_Update_AdoptsContentAfterImport(t *testing.T) {
	r, _ := newSecureFileResource(t, &secureFileFake{}) // nothing is sent
	prior := secureFileExistingState()
	prior.ContentBase64 = types.StringNull()
	plan := prior
	plan.ContentBase64 = types.StringValue(secureFileTestContent)
	resp, state := runSecureFileUpdate(t, r, plan, prior)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, secureFileTestContent, state.ContentBase64.ValueString())
}

// ── Delete ────────────────────────────────────────────────────────────────────

func TestSecureFileResource_Delete(t *testing.T) {
	for name, tc := range map[string]struct {
		err     error
		wantErr bool
	}{
		"deleted":              {nil, false},
		"already gone":         {secureFileSDKNotFound(), false},
		"other failure raised": {errors.New("denied"), true},
	} {
		t.Run(name, func(t *testing.T) {
			var got *securefiles.DeleteSecureFileArgs
			r, _ := newSecureFileResource(t, &secureFileFake{remove: func(a *securefiles.DeleteSecureFileArgs) error { got = a; return tc.err }})
			s := secureFileResourceSchema(t).Schema
			resp := &resource.DeleteResponse{}
			r.Delete(context.Background(), resource.DeleteRequest{State: tfsdk.State{Schema: s, Raw: secureFileRaw(t, secureFileExistingState())}}, resp)
			assert.Equal(t, tc.wantErr, resp.Diagnostics.HasError())
			assert.Equal(t, secureFileTestID, *got.SecureFileID)
			assert.Equal(t, secureFileTestProject, *got.Project)
		})
	}
}

// ── Data source ───────────────────────────────────────────────────────────────

func secureFileDataSchema(t *testing.T) datasource.SchemaResponse {
	t.Helper()
	var resp datasource.SchemaResponse
	NewSecureFileDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func runSecureFileDataRead(t *testing.T, d *SecureFileDataSource, cfg secureFileDataModel) (*datasource.ReadResponse, secureFileDataModel) {
	t.Helper()
	s := secureFileDataSchema(t).Schema
	raw := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, raw.Set(context.Background(), &cfg).HasError())
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: raw.Raw}}, resp)
	var out secureFileDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func secureFileDataConfig(id, name types.String) secureFileDataModel {
	return secureFileDataModel{
		ID: id, ProjectID: types.StringValue(secureFileTestProject), Name: name,
		Properties: types.MapNull(types.StringType), AllowAccess: types.BoolNull(),
		CreatedBy: types.StringNull(), CreatedOn: types.StringNull(), ModifiedBy: types.StringNull(), ModifiedOn: types.StringNull(),
	}
}

func newSecureFileDataSource(t *testing.T, fake *secureFileFake) (*SecureFileDataSource, *azdosdkmocks.MockPipelinepermissionsClient) {
	t.Helper()
	perms := azdosdkmocks.NewMockPipelinepermissionsClient(gomock.NewController(t))
	return &SecureFileDataSource{client: &client.AggregatedClient{
		SecureFilesClient: fake, PipelinePermissionsClient: perms,
	}}, perms
}

func TestSecureFileDataSource_Read_ByName(t *testing.T) {
	var asked *securefiles.GetSecureFilesByNameArgs
	d, perms := newSecureFileDataSource(t, &secureFileFake{byName: func(a *securefiles.GetSecureFilesByNameArgs) (*[]taskagent.SecureFile, error) {
		asked = a
		return &[]taskagent.SecureFile{*secureFileAPI("cert.pfx", map[string]string{"k": "v"})}, nil
	}})
	perms.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(secureFilePermsAPI(true), nil)

	resp, out := runSecureFileDataRead(t, d, secureFileDataConfig(types.StringNull(), types.StringValue("cert.pfx")))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "cert.pfx", *asked.Name)
	assert.Equal(t, secureFileTestID.String(), out.ID.ValueString())
	assert.True(t, out.AllowAccess.ValueBool())
	assert.Equal(t, "Ada", out.CreatedBy.ValueString())
	assert.Equal(t, "Bob", out.ModifiedBy.ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", out.ModifiedOn.ValueString())
	assert.Equal(t, 1, len(out.Properties.Elements()))
}

func TestSecureFileDataSource_Read_ByID(t *testing.T) {
	d, perms := newSecureFileDataSource(t, &secureFileFake{get: func() (*taskagent.SecureFile, error) { return secureFileAPI("cert.pfx", nil), nil }})
	perms.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(secureFilePermsAPI(false), nil)
	resp, out := runSecureFileDataRead(t, d, secureFileDataConfig(types.StringValue(secureFileTestID.String()), types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "cert.pfx", out.Name.ValueString())
	assert.False(t, out.AllowAccess.ValueBool())
}

func TestSecureFileDataSource_Read_Errors(t *testing.T) {
	two := &[]taskagent.SecureFile{*secureFileAPI("a", nil), *secureFileAPI("a", nil)}
	for name, tc := range map[string]struct {
		fake *secureFileFake
		cfg  secureFileDataModel
	}{
		"no file of that name": {
			&secureFileFake{byName: func(*securefiles.GetSecureFilesByNameArgs) (*[]taskagent.SecureFile, error) {
				return &[]taskagent.SecureFile{}, nil
			}},
			secureFileDataConfig(types.StringNull(), types.StringValue("x")),
		},
		"ambiguous name": {
			&secureFileFake{byName: func(*securefiles.GetSecureFilesByNameArgs) (*[]taskagent.SecureFile, error) { return two, nil }},
			secureFileDataConfig(types.StringNull(), types.StringValue("a")),
		},
		"id not found": {
			&secureFileFake{get: func() (*taskagent.SecureFile, error) { return nil, secureFileSDKNotFound() }},
			secureFileDataConfig(types.StringValue(secureFileTestID.String()), types.StringNull()),
		},
		"id not a guid": {
			&secureFileFake{},
			secureFileDataConfig(types.StringValue("nope"), types.StringNull()),
		},
		"lookup failure": {
			&secureFileFake{byName: func(*securefiles.GetSecureFilesByNameArgs) (*[]taskagent.SecureFile, error) {
				return nil, errors.New("down")
			}},
			secureFileDataConfig(types.StringNull(), types.StringValue("x")),
		},
	} {
		t.Run(name, func(t *testing.T) {
			d, _ := newSecureFileDataSource(t, tc.fake)
			resp, _ := runSecureFileDataRead(t, d, tc.cfg)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}
