//go:build all || resource_build_folder_framework

package build

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const (
	buildFolderTestProject = "00000000-0000-0000-0000-0000000000aa"
	buildFolderTestPath    = `\Team\Builds`
)

func buildFolderTestIdentity(name string) *webapi.IdentityRef {
	id := "id-" + name
	return &webapi.IdentityRef{
		Id:          &id,
		DisplayName: &name,
		UniqueName:  &name,
		Descriptor:  &id,
	}
}

func buildFolderTestTime(minute int) *azuredevops.Time {
	return &azuredevops.Time{Time: time.Date(2026, 12, 1, 10, minute, 0, 0, time.UTC)}
}

// buildFolderTestFolder is a folder as the service serves it.
func buildFolderTestFolder(path, description string, changedMinute int, changedBy string) build.Folder {
	return build.Folder{
		Path:            &path,
		Description:     &description,
		CreatedBy:       buildFolderTestIdentity("creator"),
		CreatedOn:       buildFolderTestTime(1),
		LastChangedBy:   buildFolderTestIdentity(changedBy),
		LastChangedDate: buildFolderTestTime(changedMinute),
	}
}

func buildFolderTestResource(t *testing.T) (*BuildFolderResource, *azdosdkmocks.MockBuildClient) {
	t.Helper()
	buildFolderSettleInterval = time.Millisecond
	buildFolderSettleTimeout = 200 * time.Millisecond
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockBuildClient(ctrl)
	return &BuildFolderResource{client: &client.AggregatedClient{BuildClient: mock, Ctx: context.Background()}}, mock
}

func buildFolderTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewBuildFolderResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema: %v", resp.Diagnostics)
	return resp
}

func buildFolderTestState(t *testing.T, model buildFolderModel) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	sch := buildFolderTestSchema(t).Schema
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}
	require.False(t, state.Set(ctx, &model).HasError())
	return state
}

func buildFolderTestPlan(t *testing.T, model buildFolderModel) tfsdk.Plan {
	t.Helper()
	ctx := context.Background()
	sch := buildFolderTestSchema(t).Schema
	plan := tfsdk.Plan{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}
	require.False(t, plan.Set(ctx, &model).HasError())
	return plan
}

// buildFolderUnknownAudit is the audit part of a planned model: unknown until applied.
func buildFolderUnknownAudit() buildFolderAudit {
	return buildFolderAudit{
		CreatedBy:       types.ObjectUnknown(buildFolderIdentityAttrTypes),
		CreatedOn:       types.StringUnknown(),
		LastChangedBy:   types.ObjectUnknown(buildFolderIdentityAttrTypes),
		LastChangedDate: types.StringUnknown(),
	}
}

func buildFolderTestEmptyState(t *testing.T) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	sch := buildFolderTestSchema(t).Schema
	return tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}
}

func buildFolderStateModel(t *testing.T, state tfsdk.State) buildFolderModel {
	t.Helper()
	var m buildFolderModel
	require.False(t, state.Get(context.Background(), &m).HasError())
	return m
}

func buildFolderIdentityName(t *testing.T, obj types.Object) string {
	t.Helper()
	require.False(t, obj.IsNull() || obj.IsUnknown(), "identity must be known")
	return obj.Attributes()["display_name"].(types.String).ValueString()
}

func TestBuildFolderFramework_Schema_auditAttributesComputed(t *testing.T) {
	sch := buildFolderTestSchema(t).Schema
	for _, name := range []string{"created_by", "created_on", "last_changed_by", "last_changed_date"} {
		a, ok := sch.Attributes[name]
		require.True(t, ok, "schema must declare %q", name)
		assert.True(t, a.IsComputed(), "%s must be computed", name)
		assert.False(t, a.IsOptional() || a.IsRequired(), "%s must be read-only", name)
	}
}

func TestBuildFolderFramework_ID_isProjectAndPath(t *testing.T) {
	assert.Equal(t, buildFolderTestProject+`/\Team\Builds`, buildFolderID(buildFolderTestProject, buildFolderTestPath))
}

// The folder route returns the folder and everything below it; Read must pick the
// folder asked for, not the first element, and expose its audit fields.
func TestBuildFolderFramework_Read_picksTheFolderAndSetsCompositeID(t *testing.T) {
	ctx := context.Background()
	r, mock := buildFolderTestResource(t)
	child := buildFolderTestFolder(buildFolderTestPath+`\Child`, "child", 9, "someone")
	self := buildFolderTestFolder(buildFolderTestPath, "the folder", 5, "editor")
	mock.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(&[]build.Folder{child, self}, nil)

	// State as the previous release stored it: the ID is the bare project ID.
	prior := buildFolderModel{
		ID:              types.StringValue(buildFolderTestProject),
		ProjectID:       types.StringValue(buildFolderTestProject),
		Path:            types.StringValue(buildFolderTestPath),
		Description:     types.StringValue("old"),
		CreatedBy:       types.ObjectNull(buildFolderIdentityAttrTypes),
		CreatedOn:       types.StringNull(),
		LastChangedBy:   types.ObjectNull(buildFolderIdentityAttrTypes),
		LastChangedDate: types.StringNull(),
	}
	state := buildFolderTestState(t, prior)
	resp := resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	got := buildFolderStateModel(t, resp.State)
	assert.Equal(t, buildFolderID(buildFolderTestProject, buildFolderTestPath), got.ID.ValueString())
	assert.Equal(t, "the folder", got.Description.ValueString())
	assert.Equal(t, "creator", buildFolderIdentityName(t, got.CreatedBy))
	assert.Equal(t, "editor", buildFolderIdentityName(t, got.LastChangedBy))
	assert.Equal(t, "2026-12-01T10:01:00Z", got.CreatedOn.ValueString())
	assert.Equal(t, "2026-12-01T10:05:00Z", got.LastChangedDate.ValueString())
}

func TestBuildFolderFramework_Read_removesFolderDeletedOutsideTerraform(t *testing.T) {
	ctx := context.Background()
	t.Run("not found", func(t *testing.T) {
		r, mock := buildFolderTestResource(t)
		code := http.StatusNotFound
		mock.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		state := buildFolderTestState(t, buildFolderTestModel())
		resp := resource.ReadResponse{State: state}
		r.Read(ctx, resource.ReadRequest{State: state}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull(), "state must be removed")
	})
	t.Run("only other folders", func(t *testing.T) {
		r, mock := buildFolderTestResource(t)
		other := buildFolderTestFolder(buildFolderTestPath+`\Child`, "child", 9, "someone")
		mock.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(&[]build.Folder{other}, nil)
		state := buildFolderTestState(t, buildFolderTestModel())
		resp := resource.ReadResponse{State: state}
		r.Read(ctx, resource.ReadRequest{State: state}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull(), "state must be removed")
	})
	t.Run("other error is returned", func(t *testing.T) {
		r, mock := buildFolderTestResource(t)
		mock.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		state := buildFolderTestState(t, buildFolderTestModel())
		resp := resource.ReadResponse{State: state}
		r.Read(ctx, resource.ReadRequest{State: state}, &resp)
		assert.True(t, resp.Diagnostics.HasError(), "a non-404 error must surface")
	})
}

func buildFolderTestModel() buildFolderModel {
	return buildFolderModel{
		ID:              types.StringValue(buildFolderID(buildFolderTestProject, buildFolderTestPath)),
		ProjectID:       types.StringValue(buildFolderTestProject),
		Path:            types.StringValue(buildFolderTestPath),
		Description:     types.StringValue("desc"),
		CreatedBy:       types.ObjectNull(buildFolderIdentityAttrTypes),
		CreatedOn:       types.StringNull(),
		LastChangedBy:   types.ObjectNull(buildFolderIdentityAttrTypes),
		LastChangedDate: types.StringNull(),
	}
}

func buildFolderPlannedModel(description string) buildFolderModel {
	m := buildFolderTestModel().withAudit(buildFolderUnknownAudit())
	m.ID = types.StringUnknown()
	m.Description = types.StringValue(description)
	return m
}

func TestBuildFolderFramework_Create_buildsStateFromTheWriteResponse(t *testing.T) {
	ctx := context.Background()
	r, mock := buildFolderTestResource(t)
	created := buildFolderTestFolder(buildFolderTestPath, "desc", 1, "creator")
	// No GetFolders expectation: a read after the write is not needed.
	mock.EXPECT().CreateFolder(gomock.Any(), gomock.Any()).Return(&created, nil)

	resp := resource.CreateResponse{State: buildFolderTestEmptyState(t)}
	r.Create(ctx, resource.CreateRequest{Plan: buildFolderTestPlan(t, buildFolderPlannedModel("desc"))}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	got := buildFolderStateModel(t, resp.State)
	assert.Equal(t, buildFolderID(buildFolderTestProject, buildFolderTestPath), got.ID.ValueString())
	assert.Equal(t, "creator", buildFolderIdentityName(t, got.CreatedBy))
	assert.Equal(t, "2026-12-01T10:01:00Z", got.CreatedOn.ValueString())
	assert.Equal(t, "creator", buildFolderIdentityName(t, got.LastChangedBy))
}

// The service reports the last-changed fields only once a folder has been changed
// after it was created; a fresh folder has them null and the write response is
// trusted as it is (no poll).
func TestBuildFolderFramework_Create_neverChangedFolderHasNullLastChanged(t *testing.T) {
	ctx := context.Background()
	r, mock := buildFolderTestResource(t)
	created := buildFolderTestFolder(buildFolderTestPath, "desc", 1, "creator")
	created.LastChangedBy = nil
	created.LastChangedDate = nil
	mock.EXPECT().CreateFolder(gomock.Any(), gomock.Any()).Return(&created, nil)

	resp := resource.CreateResponse{State: buildFolderTestEmptyState(t)}
	r.Create(ctx, resource.CreateRequest{Plan: buildFolderTestPlan(t, buildFolderPlannedModel("desc"))}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	got := buildFolderStateModel(t, resp.State)
	assert.Equal(t, "creator", buildFolderIdentityName(t, got.CreatedBy))
	assert.True(t, got.LastChangedBy.IsNull())
	assert.True(t, got.LastChangedDate.IsNull())
}

// The create answer without audit fields is not trusted: the folder is polled until
// the service serves it complete (the first read can still answer "no such folder").
func TestBuildFolderFramework_Create_staleReadAfterWrite(t *testing.T) {
	ctx := context.Background()
	r, mock := buildFolderTestResource(t)
	bare := build.Folder{Path: converterString(buildFolderTestPath)}
	complete := buildFolderTestFolder(buildFolderTestPath, "desc", 1, "creator")
	mock.EXPECT().CreateFolder(gomock.Any(), gomock.Any()).Return(&bare, nil)
	gomock.InOrder(
		mock.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(&[]build.Folder{}, nil),
		mock.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(&[]build.Folder{complete}, nil),
	)

	resp := resource.CreateResponse{State: buildFolderTestEmptyState(t)}
	r.Create(ctx, resource.CreateRequest{Plan: buildFolderTestPlan(t, buildFolderPlannedModel("desc"))}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	got := buildFolderStateModel(t, resp.State)
	assert.Equal(t, "creator", buildFolderIdentityName(t, got.CreatedBy))
	assert.Equal(t, "2026-12-01T10:01:00Z", got.LastChangedDate.ValueString())
}

func TestBuildFolderFramework_Create_timesOutWithAClearError(t *testing.T) {
	ctx := context.Background()
	r, mock := buildFolderTestResource(t)
	bare := build.Folder{Path: converterString(buildFolderTestPath)}
	mock.EXPECT().CreateFolder(gomock.Any(), gomock.Any()).Return(&bare, nil)
	mock.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(&[]build.Folder{}, nil).AnyTimes()

	resp := resource.CreateResponse{State: buildFolderTestEmptyState(t)}
	r.Create(ctx, resource.CreateRequest{Plan: buildFolderTestPlan(t, buildFolderPlannedModel("desc"))}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not reflect the write")
}

// Update: the previous folder is renamed and re-described; the service first answers
// with the old description. The stored state holds what was planned, a new ID for
// the new path, the unchanged creation fields and the fresh last-changed fields.
func TestBuildFolderFramework_Update_staleReadAfterWrite(t *testing.T) {
	ctx := context.Background()
	r, mock := buildFolderTestResource(t)
	newPath := `\Team\Renamed`
	stale := buildFolderTestFolder(buildFolderTestPath, "desc", 2, "creator")
	fresh := buildFolderTestFolder(newPath, "new desc", 7, "editor")
	mock.EXPECT().UpdateFolder(gomock.Any(), gomock.Any()).Return(&stale, nil)
	gomock.InOrder(
		mock.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(&[]build.Folder{stale}, nil),
		mock.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(&[]build.Folder{fresh}, nil),
	)

	prior := buildFolderTestModel()
	prior.CreatedBy, _ = buildFolderIdentity(buildFolderTestIdentity("creator"))
	prior.CreatedOn = types.StringValue("2026-12-01T10:01:00Z")
	prior.LastChangedBy, _ = buildFolderIdentity(buildFolderTestIdentity("creator"))
	prior.LastChangedDate = types.StringValue("2026-12-01T10:02:00Z")

	planned := buildFolderPlannedModel("new desc")
	planned.Path = types.StringValue(newPath)
	planned.CreatedBy = prior.CreatedBy
	planned.CreatedOn = prior.CreatedOn

	state := buildFolderTestState(t, prior)
	resp := resource.UpdateResponse{State: state}
	r.Update(ctx, resource.UpdateRequest{Plan: buildFolderTestPlan(t, planned), State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	got := buildFolderStateModel(t, resp.State)
	assert.Equal(t, newPath, got.Path.ValueString())
	assert.Equal(t, "new desc", got.Description.ValueString())
	assert.Equal(t, buildFolderID(buildFolderTestProject, newPath), got.ID.ValueString())
	assert.Equal(t, "creator", buildFolderIdentityName(t, got.CreatedBy))
	assert.Equal(t, "editor", buildFolderIdentityName(t, got.LastChangedBy))
	assert.Equal(t, "2026-12-01T10:07:00Z", got.LastChangedDate.ValueString())
}

func TestBuildFolderFramework_ImportState_setsCompositeID(t *testing.T) {
	ctx := context.Background()
	r, _ := buildFolderTestResource(t)
	resp := resource.ImportStateResponse{State: buildFolderTestEmptyState(t)}
	r.ImportState(ctx, resource.ImportStateRequest{ID: buildFolderTestProject + buildFolderTestPath}, &resp)
	// buildFolderTestPath starts with a backslash; the import ID separates with '/'.
	require.True(t, resp.Diagnostics.HasError(), "an ID without '/' is rejected")

	resp = resource.ImportStateResponse{State: buildFolderTestEmptyState(t)}
	r.ImportState(ctx, resource.ImportStateRequest{ID: buildFolderTestProject + "/" + buildFolderTestPath}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := buildFolderStateModel(t, resp.State)
	assert.Equal(t, buildFolderTestProject, got.ProjectID.ValueString())
	assert.Equal(t, buildFolderTestPath, got.Path.ValueString())
	assert.Equal(t, buildFolderID(buildFolderTestProject, buildFolderTestPath), got.ID.ValueString())
}

func converterString(s string) *string { return &s }
