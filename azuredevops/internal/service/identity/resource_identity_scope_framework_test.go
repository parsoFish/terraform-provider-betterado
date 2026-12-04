//go:build all || identity

package identity

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var (
	identityScopeTestID     = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	identityScopeTestParent = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	identityScopeTestLocal  = uuid.MustParse("33333333-3333-3333-3333-333333333333")
	identityScopeTestHost   = uuid.MustParse("44444444-4444-4444-4444-444444444444")
)

func identityScopeSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewIdentityScopeResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "Schema() diagnostics: %v", resp.Diagnostics)
	return resp.Schema
}

func identityScopeRawOf(t *testing.T, m identityScopeModel) tftypes.Value {
	t.Helper()
	s := identityScopeSchema(t)
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

func identityScopeNullRaw(t *testing.T) tftypes.Value {
	return tftypes.NewValue(identityScopeSchema(t).Type().TerraformType(context.Background()), nil)
}

func identityScopeNewResource(t *testing.T) (*identityScopeResource, *azdosdkmocks.MockIdentityClient) {
	t.Helper()
	fast, slow := identityScopePollInterval, identityScopePollTimeout
	identityScopePollInterval = time.Millisecond
	t.Cleanup(func() { identityScopePollInterval, identityScopePollTimeout = fast, slow })
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockIdentityClient(ctrl)
	return &identityScopeResource{client: &client.AggregatedClient{IdentityClient: mock, Ctx: context.Background()}}, mock
}

func identityScopeAPI(name string) *identity.IdentityScope {
	st := identity.GroupScopeTypeValues.Generic
	return &identity.IdentityScope{
		Id: &identityScopeTestID, Name: converter.String(name), ScopeType: &st,
		ParentId: &identityScopeTestParent, LocalScopeId: &identityScopeTestLocal,
		SecuringHostId: &identityScopeTestHost, Administrators: converter.String("Microsoft.TeamFoundation.Identity;S-1"),
		SubjectDescriptor: converter.String("scp.abc"),
	}
}

func identityScopeNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("not found")}
}

// identityScopePlan is a create plan: configured inputs set, computed unknown.
func identityScopePlan(name string) identityScopeModel {
	m := identityScopeNullModel()
	m.ID = types.StringUnknown()
	m.Name = types.StringValue(name)
	m.ScopeType = types.StringUnknown()
	m.ParentID = types.StringUnknown()
	m.Administrators = types.StringUnknown()
	m.LocalScopeID = types.StringUnknown()
	m.SecuringHostID = types.StringUnknown()
	m.SubjectDescriptor = types.StringUnknown()
	m.IsActive = types.BoolUnknown()
	m.IsGlobal = types.BoolUnknown()
	return m
}

func identityScopeStateModel(name string) identityScopeModel {
	return identityScopeFromAPI(identityScopeNullModel(), identityScopeAPI(name), "")
}

// ── schema ────────────────────────────────────────────────────────────────────

func TestIdentityScopeResource_Schema(t *testing.T) {
	s := identityScopeSchema(t)
	for _, name := range []string{"name"} {
		assert.True(t, s.Attributes[name].IsRequired(), name)
	}
	for _, name := range []string{"scope_type", "parent_id"} {
		a := s.Attributes[name]
		assert.True(t, a.IsOptional() && a.IsComputed(), "%s must be Optional+Computed", name)
	}
	for _, name := range []string{"admin_group_name", "admin_group_description", "creator_id"} {
		a := s.Attributes[name]
		assert.True(t, a.IsOptional() && !a.IsComputed(), "%s must be Optional, not Computed (create-only)", name)
	}
	for _, name := range []string{"id", "administrators", "local_scope_id", "securing_host_id", "subject_descriptor", "is_active", "is_global"} {
		a := s.Attributes[name]
		assert.True(t, a.IsComputed() && !a.IsOptional() && !a.IsRequired(), "%s must be Computed only", name)
	}
}

func TestIdentityScopeValidators(t *testing.T) {
	ctx := context.Background()
	typ := identityScopeTypeValidator()
	for in, ok := range map[string]bool{"generic": true, "serviceHost": true, "teamProject": true, "Generic": false, "other": false, "": false} {
		resp := identityScopeValidate(ctx, typ, in)
		assert.Equal(t, ok, !resp, "scope_type %q", in)
	}
	id := identityScopeUUIDValidator()
	for in, ok := range map[string]bool{identityScopeTestID.String(): true, "not-a-uuid": false, "": false} {
		assert.Equal(t, ok, !identityScopeValidate(ctx, id, in), "uuid %q", in)
	}
	blank := identityScopeNonBlankValidator()
	for in, ok := range map[string]bool{"x": true, "  ": false, "": false} {
		assert.Equal(t, ok, !identityScopeValidate(ctx, blank, in), "blank %q", in)
	}
}

// ── create ────────────────────────────────────────────────────────────────────

func TestIdentityScopeResource_Create_SendsEveryInputAndBuildsStateFromResponse(t *testing.T) {
	r, mock := identityScopeNewResource(t)
	creator := uuid.MustParse("55555555-5555-5555-5555-555555555555")
	var gotID *uuid.UUID
	var gotInfo *identity.CreateScopeInfo
	// No GetScopeById expectation: state must come from the create response.
	mock.EXPECT().CreateScope(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a identity.CreateScopeArgs) (*identity.IdentityScope, error) {
			gotID, gotInfo = a.ScopeId, a.Info
			return identityScopeAPI("scope-a"), nil
		},
	).Times(1)

	m := identityScopePlan("scope-a")
	m.ScopeType = types.StringValue("generic")
	m.ParentID = types.StringValue(identityScopeTestParent.String())
	m.AdminGroupName = types.StringValue("Scope Admins")
	m.AdminGroupDescription = types.StringValue("Administers the scope")
	m.CreatorID = types.StringValue(creator.String())
	s := identityScopeSchema(t)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: identityScopeNullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: identityScopeRawOf(t, m)}}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.NotNil(t, gotID)
	require.NotNil(t, gotInfo)
	assert.Equal(t, "scope-a", *gotInfo.ScopeName)
	assert.Equal(t, identity.GroupScopeTypeValues.Generic, *gotInfo.ScopeType)
	assert.Equal(t, identityScopeTestParent, *gotInfo.ParentScopeId)
	assert.Equal(t, creator, *gotInfo.CreatorId)
	assert.Equal(t, "Scope Admins", *gotInfo.AdminGroupName)
	assert.Equal(t, "Administers the scope", *gotInfo.AdminGroupDescription)

	var state identityScopeModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, identityScopeTestID.String(), state.ID.ValueString())
	assert.Equal(t, identityScopeTestLocal.String(), state.LocalScopeID.ValueString())
	assert.Equal(t, identityScopeTestHost.String(), state.SecuringHostID.ValueString())
	assert.Equal(t, "scp.abc", state.SubjectDescriptor.ValueString())
	assert.Equal(t, "Microsoft.TeamFoundation.Identity;S-1", state.Administrators.ValueString())
	assert.False(t, state.IsActive.IsUnknown())
	assert.False(t, state.IsGlobal.ValueBool())
	// Create-only inputs stay as configured.
	assert.Equal(t, "Scope Admins", state.AdminGroupName.ValueString())
	assert.Equal(t, creator.String(), state.CreatorID.ValueString())
}

func TestIdentityScopeResource_Create_EmptyResponseFallsBackToGeneratedID(t *testing.T) {
	r, mock := identityScopeNewResource(t)
	var sent uuid.UUID
	mock.EXPECT().CreateScope(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a identity.CreateScopeArgs) (*identity.IdentityScope, error) {
			sent = *a.ScopeId
			return &identity.IdentityScope{}, nil
		},
	)
	s := identityScopeSchema(t)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: identityScopeNullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: identityScopeRawOf(t, identityScopePlan("n"))}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state identityScopeModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, sent.String(), state.ID.ValueString())
	assert.False(t, state.ParentID.IsUnknown(), "no unknown value may reach state")
}

func TestIdentityScopeResource_Create_Error(t *testing.T) {
	r, mock := identityScopeNewResource(t)
	mock.EXPECT().CreateScope(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	s := identityScopeSchema(t)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: identityScopeNullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: identityScopeRawOf(t, identityScopePlan("n"))}}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	assert.True(t, resp.State.Raw.IsNull())
}

func TestIdentityScopeCreateInfo_RejectsInvalidUUID(t *testing.T) {
	m := identityScopePlan("n")
	m.ParentID = types.StringValue("nope")
	_, err := identityScopeCreateInfo(m)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "parent_id")
}

// ── read ──────────────────────────────────────────────────────────────────────

func identityScopeReadResp(t *testing.T, r *identityScopeResource, prior identityScopeModel) *resource.ReadResponse {
	t.Helper()
	s := identityScopeSchema(t)
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: identityScopeRawOf(t, prior)}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: identityScopeRawOf(t, prior)}}, resp)
	return resp
}

func TestIdentityScopeResource_Read_NotFoundRemovesFromState(t *testing.T) {
	r, mock := identityScopeNewResource(t)
	mock.EXPECT().GetScopeById(gomock.Any(), gomock.Any()).Return(nil, identityScopeNotFound())
	resp := identityScopeReadResp(t, r, identityScopeStateModel("n"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull())
}

func TestIdentityScopeResource_Read_OtherErrorIsReturned(t *testing.T) {
	r, mock := identityScopeNewResource(t)
	mock.EXPECT().GetScopeById(gomock.Any(), gomock.Any()).Return(nil,
		azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server error")})
	resp := identityScopeReadResp(t, r, identityScopeStateModel("n"))
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "a non-404 error must not drop the resource")
}

func TestIdentityScopeResource_Read_KeepsCreateOnlyInputs(t *testing.T) {
	r, mock := identityScopeNewResource(t)
	mock.EXPECT().GetScopeById(gomock.Any(), gomock.Any()).Return(identityScopeAPI("renamed-outside"), nil)
	prior := identityScopeStateModel("n")
	prior.AdminGroupName = types.StringValue("Admins")
	resp := identityScopeReadResp(t, r, prior)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state identityScopeModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "renamed-outside", state.Name.ValueString())
	assert.Equal(t, "Admins", state.AdminGroupName.ValueString())
}

// ── update ────────────────────────────────────────────────────────────────────

func identityScopeUpdateResp(t *testing.T, r *identityScopeResource, prior, plan identityScopeModel) *resource.UpdateResponse {
	t.Helper()
	s := identityScopeSchema(t)
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: identityScopeRawOf(t, prior)}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: identityScopeRawOf(t, plan)},
		State: tfsdk.State{Schema: s, Raw: identityScopeRawOf(t, prior)},
	}, resp)
	return resp
}

func TestIdentityScopeResource_Update_RenamePollsPastStaleReads(t *testing.T) {
	r, mock := identityScopeNewResource(t)
	var patchPath, patchOp string
	var patchValue interface{}
	mock.EXPECT().UpdateScope(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a identity.UpdateScopeArgs) error {
			op := (*a.PatchDocument)[0]
			patchPath, patchOp, patchValue = *op.Path, string(*op.Op), op.Value
			return nil
		},
	).Times(1)
	gomock.InOrder(
		mock.EXPECT().GetScopeById(gomock.Any(), gomock.Any()).Return(identityScopeAPI("old"), nil).Times(2),
		mock.EXPECT().GetScopeById(gomock.Any(), gomock.Any()).Return(identityScopeAPI("new"), nil).Times(1),
	)

	prior := identityScopeStateModel("old")
	plan := prior
	plan.Name = types.StringValue("new")
	resp := identityScopeUpdateResp(t, r, prior, plan)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "/name", patchPath)
	assert.Equal(t, "replace", patchOp)
	assert.Equal(t, "new", patchValue)
	var state identityScopeModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "new", state.Name.ValueString())
}

func TestIdentityScopeResource_Update_RenameThatNeverShowsIsAnError(t *testing.T) {
	r, mock := identityScopeNewResource(t)
	identityScopePollTimeout = 20 * time.Millisecond
	mock.EXPECT().UpdateScope(gomock.Any(), gomock.Any()).Return(nil)
	mock.EXPECT().GetScopeById(gomock.Any(), gomock.Any()).Return(identityScopeAPI("old"), nil).AnyTimes()

	prior := identityScopeStateModel("old")
	plan := prior
	plan.Name = types.StringValue("new")
	resp := identityScopeUpdateResp(t, r, prior, plan)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), `expected "new"`)
}

func TestIdentityScopeResource_Update_PatchError(t *testing.T) {
	r, mock := identityScopeNewResource(t)
	mock.EXPECT().UpdateScope(gomock.Any(), gomock.Any()).Return(errors.New("denied"))
	prior := identityScopeStateModel("old")
	plan := prior
	plan.Name = types.StringValue("new")
	resp := identityScopeUpdateResp(t, r, prior, plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}

// ── delete / import ───────────────────────────────────────────────────────────

func identityScopeDeleteResp(t *testing.T, r *identityScopeResource) *resource.DeleteResponse {
	t.Helper()
	s := identityScopeSchema(t)
	resp := &resource.DeleteResponse{State: tfsdk.State{Schema: s, Raw: identityScopeRawOf(t, identityScopeStateModel("n"))}}
	r.Delete(context.Background(), resource.DeleteRequest{State: tfsdk.State{Schema: s, Raw: identityScopeRawOf(t, identityScopeStateModel("n"))}}, resp)
	return resp
}

func TestIdentityScopeResource_Delete(t *testing.T) {
	r, mock := identityScopeNewResource(t)
	var got uuid.UUID
	mock.EXPECT().DeleteScope(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a identity.DeleteScopeArgs) error { got = *a.ScopeId; return nil },
	)
	resp := identityScopeDeleteResp(t, r)
	require.False(t, resp.Diagnostics.HasError())
	assert.Equal(t, identityScopeTestID, got)
}

func TestIdentityScopeResource_Delete_AlreadyGoneIsFine(t *testing.T) {
	r, mock := identityScopeNewResource(t)
	mock.EXPECT().DeleteScope(gomock.Any(), gomock.Any()).Return(identityScopeNotFound())
	assert.False(t, identityScopeDeleteResp(t, r).Diagnostics.HasError())
}

func TestIdentityScopeResource_Delete_Error(t *testing.T) {
	r, mock := identityScopeNewResource(t)
	mock.EXPECT().DeleteScope(gomock.Any(), gomock.Any()).Return(errors.New("nope"))
	assert.True(t, identityScopeDeleteResp(t, r).Diagnostics.HasError())
}

func TestIdentityScopeResource_ImportState(t *testing.T) {
	r, _ := identityScopeNewResource(t)
	s := identityScopeSchema(t)
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: identityScopeNullRaw(t)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: identityScopeTestID.String()}, resp)
	require.False(t, resp.Diagnostics.HasError())
	var id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, identityScopeTestID.String(), id.ValueString())

	bad := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: identityScopeNullRaw(t)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "not-a-uuid"}, bad)
	assert.True(t, bad.Diagnostics.HasError())
}

// ── data source ───────────────────────────────────────────────────────────────

func identityScopeReadData(t *testing.T, mock *azdosdkmocks.MockIdentityClient, cfg map[string]string) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	ds := &identityScopeDataSource{client: &client.AggregatedClient{IdentityClient: mock, Ctx: ctx}}
	sResp := &datasource.SchemaResponse{}
	ds.Schema(ctx, datasource.SchemaRequest{}, sResp)
	require.False(t, sResp.Diagnostics.HasError())
	typ := sResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for name, at := range typ.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range cfg {
		vals[k] = tftypes.NewValue(tftypes.String, v)
	}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}}, resp)
	return resp
}

func TestIdentityScopeDataSource_ReadByID(t *testing.T) {
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	mock.EXPECT().GetScopeById(gomock.Any(), gomock.Any()).Return(identityScopeAPI("found"), nil)
	resp := identityScopeReadData(t, mock, map[string]string{"id": identityScopeTestID.String()})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state identityScopeDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "found", state.Name.ValueString())
	assert.Equal(t, identityScopeTestParent.String(), state.ParentID.ValueString())
	assert.Equal(t, "generic", state.ScopeType.ValueString())
	assert.Equal(t, identityScopeTestLocal.String(), state.LocalScopeID.ValueString())
	assert.Equal(t, identityScopeTestHost.String(), state.SecuringHostID.ValueString())
	assert.Equal(t, "scp.abc", state.SubjectDescriptor.ValueString())
	assert.Equal(t, "Microsoft.TeamFoundation.Identity;S-1", state.Administrators.ValueString())
	assert.False(t, state.IsActive.IsNull())
}

func TestIdentityScopeDataSource_ReadByNameKeepsConfiguredName(t *testing.T) {
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	var asked string
	mock.EXPECT().GetScopeByName(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a identity.GetScopeByNameArgs) (*identity.IdentityScope, error) {
			asked = *a.ScopeName
			return identityScopeAPI("Canonical-Name"), nil
		},
	)
	resp := identityScopeReadData(t, mock, map[string]string{"name": "canonical-name"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state identityScopeDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "canonical-name", asked)
	assert.Equal(t, "canonical-name", state.Name.ValueString())
	assert.Equal(t, identityScopeTestID.String(), state.ID.ValueString())
}

func TestIdentityScopeDataSource_NotFoundAndErrors(t *testing.T) {
	mock := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
	mock.EXPECT().GetScopeByName(gomock.Any(), gomock.Any()).Return(nil, identityScopeNotFound())
	resp := identityScopeReadData(t, mock, map[string]string{"name": "missing"})
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Identity scope not found", resp.Diagnostics.Errors()[0].Summary())

	mock.EXPECT().GetScopeById(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp = identityScopeReadData(t, mock, map[string]string{"id": identityScopeTestID.String()})
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Reading identity scope failed", resp.Diagnostics.Errors()[0].Summary())

	resp = identityScopeReadData(t, mock, map[string]string{"id": "bad"})
	require.True(t, resp.Diagnostics.HasError())
}

// identityScopeValidate runs a string validator and reports whether it raised an error.
func identityScopeValidate(ctx context.Context, v validator.String, in string) bool {
	resp := &validator.StringResponse{}
	v.ValidateString(ctx, validator.StringRequest{Path: path.Root("x"), ConfigValue: types.StringValue(in)}, resp)
	return resp.Diagnostics.HasError()
}

func TestIdentityScopeFromAPI_AbsentScopeTypeIsGeneric(t *testing.T) {
	scope := identityScopeAPI("n")
	scope.ScopeType = nil
	got := identityScopeFromAPI(identityScopePlan("n"), scope, "")
	assert.Equal(t, "generic", got.ScopeType.ValueString())

	team := identity.GroupScopeTypeValues.TeamProject
	scope.ScopeType = &team
	got = identityScopeFromAPI(identityScopePlan("n"), scope, "")
	assert.Equal(t, "teamProject", got.ScopeType.ValueString())
}
