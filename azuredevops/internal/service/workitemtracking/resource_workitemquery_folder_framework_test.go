//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var (
	wiqfTestProjectID = "22222222-2222-2222-2222-222222222222"
	wiqfTestFolderID  = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	wiqfTestParentID  = uuid.MustParse("33333333-3333-3333-3333-333333333333")
)

// ── helpers ───────────────────────────────────────────────────────────────────

func wiqfTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewWorkItemQueryFolderResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "Schema() diagnostics: %v", resp.Diagnostics)
	return resp.Schema
}

func wiqfTestEmptyChildren() types.List {
	return types.ListValueMust(wiqfChildObjectType, []attr.Value{})
}

// wiqfTestNullModel is a model with every attribute null.
func wiqfTestNullModel() workItemQueryFolderModel {
	return workItemQueryFolderModel{
		wiqfFolderFields: wiqfFolderFields{
			ID: types.StringNull(), Name: types.StringNull(), Path: types.StringNull(),
			IsPublic: types.BoolNull(), IsDeleted: types.BoolNull(), HasChildren: types.BoolNull(),
			Children: types.ListNull(wiqfChildObjectType), CreatedBy: types.StringNull(),
			CreatedDate: types.StringNull(), LastModifiedBy: types.StringNull(), LastModifiedDate: types.StringNull(),
		},
		ProjectID: types.StringNull(), ParentID: types.StringNull(), Area: types.StringNull(),
	}
}

// wiqfTestPlan is what Terraform hands Create for a folder under an area: computed values unknown.
func wiqfTestPlan(name, area string) workItemQueryFolderModel {
	m := wiqfTestNullModel()
	m.ProjectID = types.StringValue(wiqfTestProjectID)
	m.Name = types.StringValue(name)
	m.Area = types.StringValue(area)
	m.ID = types.StringUnknown()
	m.Path = types.StringUnknown()
	m.IsPublic = types.BoolUnknown()
	m.IsDeleted = types.BoolValue(false)
	m.HasChildren = types.BoolUnknown()
	m.Children = types.ListUnknown(wiqfChildObjectType)
	m.CreatedBy = types.StringUnknown()
	m.CreatedDate = types.StringUnknown()
	m.LastModifiedBy = types.StringUnknown()
	m.LastModifiedDate = types.StringUnknown()
	return m
}

// wiqfTestState is a refreshed state of an existing folder named name under area.
func wiqfTestState(name, area string) workItemQueryFolderModel {
	m := wiqfTestNullModel()
	m.ID = types.StringValue(wiqfTestFolderID.String())
	m.ProjectID = types.StringValue(wiqfTestProjectID)
	m.Name = types.StringValue(name)
	m.Area = types.StringValue(area)
	m.Path = types.StringValue(area + "/" + name)
	m.IsPublic = types.BoolValue(false)
	m.IsDeleted = types.BoolValue(false)
	m.HasChildren = types.BoolValue(true)
	m.Children = types.ListValueMust(wiqfChildObjectType, []attr.Value{
		types.ObjectValueMust(wiqfChildAttrTypes, map[string]attr.Value{
			"id":        types.StringValue("44444444-4444-4444-4444-444444444444"),
			"name":      types.StringValue("child"),
			"is_folder": types.BoolValue(false),
		}),
	})
	m.CreatedBy = types.StringValue("creator")
	m.CreatedDate = types.StringValue("2026-01-02T03:04:05Z")
	m.LastModifiedBy = types.StringValue("creator")
	m.LastModifiedDate = types.StringValue("2026-01-02T03:04:05Z")
	return m
}

func wiqfTestRaw(t *testing.T, m workItemQueryFolderModel) tftypes.Value {
	t.Helper()
	sch := wiqfTestSchema(t)
	plan := tfsdk.Plan{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

func wiqfTestResource(t *testing.T) (*WorkItemQueryFolderResource, *azdosdkmocks.MockWorkitemtrackingClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	return &WorkItemQueryFolderResource{client: &client.AggregatedClient{WorkItemTrackingClient: mock, Ctx: context.Background()}}, mock
}

func wiqfTestNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("not found")}
}

// wiqfTestItem is a folder as the API returns it.
func wiqfTestItem(name, itemPath string) *workitemtracking.QueryHierarchyItem {
	created := azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	return &workitemtracking.QueryHierarchyItem{
		Id:               &wiqfTestFolderID,
		Name:             converter.String(name),
		Path:             converter.String(itemPath),
		IsFolder:         converter.Bool(true),
		IsPublic:         converter.Bool(false),
		CreatedBy:        &workitemtracking.IdentityReference{DisplayName: converter.String("creator")},
		CreatedDate:      &created,
		LastModifiedBy:   &workitemtracking.IdentityReference{DisplayName: converter.String("modifier")},
		LastModifiedDate: &created,
	}
}

func wiqfTestCreate(t *testing.T, r *WorkItemQueryFolderResource, plan workItemQueryFolderModel) (resource.CreateResponse, workItemQueryFolderModel) {
	t.Helper()
	sch := wiqfTestSchema(t)
	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: sch, Raw: wiqfTestRaw(t, plan)}}, &resp)
	var got workItemQueryFolderModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func wiqfTestUpdate(t *testing.T, r *WorkItemQueryFolderResource, state, plan workItemQueryFolderModel) (resource.UpdateResponse, workItemQueryFolderModel) {
	t.Helper()
	sch := wiqfTestSchema(t)
	resp := resource.UpdateResponse{State: tfsdk.State{Schema: sch, Raw: wiqfTestRaw(t, state)}}
	r.Update(context.Background(), resource.UpdateRequest{
		State: tfsdk.State{Schema: sch, Raw: wiqfTestRaw(t, state)},
		Plan:  tfsdk.Plan{Schema: sch, Raw: wiqfTestRaw(t, plan)},
	}, &resp)
	var got workItemQueryFolderModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func wiqfTestRead(t *testing.T, r *WorkItemQueryFolderResource, state workItemQueryFolderModel) (resource.ReadResponse, workItemQueryFolderModel) {
	t.Helper()
	sch := wiqfTestSchema(t)
	resp := resource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: wiqfTestRaw(t, state)}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: sch, Raw: wiqfTestRaw(t, state)}}, &resp)
	var got workItemQueryFolderModel
	if !resp.Diagnostics.HasError() && !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

// ── schema ────────────────────────────────────────────────────────────────────

func TestWorkItemQueryFolder_Schema_ComputedAttributes(t *testing.T) {
	s := wiqfTestSchema(t)
	for _, name := range []string{"path", "is_public", "has_children", "children", "created_by", "created_date", "last_modified_by", "last_modified_date"} {
		a, ok := s.Attributes[name]
		require.True(t, ok, "attribute %q must exist", name)
		assert.True(t, a.IsComputed(), "%q must be Computed", name)
		assert.False(t, a.IsOptional(), "%q is read-only", name)
		assert.False(t, a.IsRequired(), "%q is read-only", name)
	}
	isDeleted := s.Attributes["is_deleted"]
	assert.True(t, isDeleted.IsOptional())
	assert.True(t, isDeleted.IsComputed())
}

func wiqfTestRequiresReplace(t *testing.T, attrName string, state, plan types.String) bool {
	t.Helper()
	a, ok := wiqfTestSchema(t).Attributes[attrName].(schema.StringAttribute)
	require.True(t, ok)
	req := planmodifier.StringRequest{Path: path.Root(attrName), StateValue: state, PlanValue: plan, ConfigValue: plan}
	resp := &planmodifier.StringResponse{PlanValue: plan}
	for _, m := range a.PlanModifiers {
		m.PlanModifyString(context.Background(), req, resp)
		req.PlanValue = resp.PlanValue
	}
	return resp.RequiresReplace
}

// A rename or move must never destroy the folder and the queries inside it.
func TestWorkItemQueryFolder_Schema_NameAndParentUpdateInPlace(t *testing.T) {
	for _, name := range []string{"name", "parent_id", "area"} {
		assert.False(t, wiqfTestRequiresReplace(t, name, types.StringValue("a"), types.StringValue("b")), "%s change must update in place", name)
	}
	assert.True(t, wiqfTestRequiresReplace(t, "project_id", types.StringValue("a"), types.StringValue("b")), "project_id change forces replacement")
}

func TestWorkItemQueryFolder_Schema_Validators(t *testing.T) {
	run := func(attrName, value string) bool {
		a, ok := wiqfTestSchema(t).Attributes[attrName].(schema.StringAttribute)
		require.True(t, ok)
		resp := &validator.StringResponse{}
		for _, v := range a.Validators {
			v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(attrName), ConfigValue: types.StringValue(value)}, resp)
		}
		return resp.Diagnostics.HasError()
	}
	assert.False(t, run("area", "Shared Queries"))
	assert.False(t, run("area", "My Queries"))
	assert.True(t, run("area", "Other Queries"))
	assert.False(t, run("parent_id", wiqfTestParentID.String()))
	assert.True(t, run("parent_id", "not-a-uuid"))
	assert.True(t, run("name", "   "))
	assert.False(t, run("name", "Team"))
}

// ── path helpers ──────────────────────────────────────────────────────────────

func TestWiqfParentPath(t *testing.T) {
	assert.Equal(t, "My Queries", wiqfParentPath("My Queries/Team"))
	assert.Equal(t, "Shared Queries/Team", wiqfParentPath("Shared Queries/Team/Sub"))
	assert.Equal(t, "", wiqfParentPath("My Queries"))
	assert.True(t, wiqfIsRootArea("Shared Queries"))
	assert.True(t, wiqfIsRootArea("My Queries"))
	assert.False(t, wiqfIsRootArea("Shared Queries/Team"))
}

// ── Create ────────────────────────────────────────────────────────────────────

// The create response is the state: no GetQuery is expected, so a stale read cannot be trusted.
func TestWorkItemQueryFolder_Create_StateFromWriteResponse(t *testing.T) {
	r, mock := wiqfTestResource(t)
	mock.EXPECT().CreateQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.CreateQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			assert.Equal(t, wiqfTestProjectID, *args.Project)
			assert.Equal(t, "My Queries", *args.Query)
			assert.Equal(t, "Team", *args.PostedQuery.Name)
			assert.True(t, *args.PostedQuery.IsFolder)
			assert.Nil(t, args.PostedQuery.IsPublic, "is_public is read-only and never sent")
			return wiqfTestItem("Team", "My Queries/Team"), nil
		},
	)

	resp, got := wiqfTestCreate(t, r, wiqfTestPlan("Team", "My Queries"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, wiqfTestFolderID.String(), got.ID.ValueString())
	assert.Equal(t, "My Queries/Team", got.Path.ValueString())
	assert.False(t, got.IsPublic.ValueBool())
	assert.False(t, got.IsDeleted.ValueBool())
	assert.False(t, got.HasChildren.ValueBool())
	assert.Empty(t, got.Children.Elements())
	assert.Equal(t, "creator", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", got.CreatedDate.ValueString())
	assert.Equal(t, "modifier", got.LastModifiedBy.ValueString())
	assert.Equal(t, "My Queries", got.Area.ValueString())
	assert.True(t, got.ParentID.IsNull())
}

func TestWorkItemQueryFolder_Create_UnderParentFolder(t *testing.T) {
	r, mock := wiqfTestResource(t)
	mock.EXPECT().CreateQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.CreateQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			assert.Equal(t, wiqfTestParentID.String(), *args.Query)
			return wiqfTestItem("Sub", "My Queries/Team/Sub"), nil
		},
	)
	plan := wiqfTestPlan("Sub", "")
	plan.Area = types.StringNull()
	plan.ParentID = types.StringValue(wiqfTestParentID.String())

	resp, got := wiqfTestCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, wiqfTestParentID.String(), got.ParentID.ValueString())
	assert.True(t, got.Area.IsNull())
}

func TestWorkItemQueryFolder_Create_RefusesDeletedOnCreate(t *testing.T) {
	r, _ := wiqfTestResource(t) // no API call is expected
	plan := wiqfTestPlan("Team", "My Queries")
	plan.IsDeleted = types.BoolValue(true)
	resp, _ := wiqfTestCreate(t, r, plan)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestWorkItemQueryFolder_Create_APIError(t *testing.T) {
	r, mock := wiqfTestResource(t)
	mock.EXPECT().CreateQuery(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := wiqfTestCreate(t, r, wiqfTestPlan("Team", "My Queries"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

// ── Read ──────────────────────────────────────────────────────────────────────

func TestWorkItemQueryFolder_Read_NotFoundRemovesResource(t *testing.T) {
	r, mock := wiqfTestResource(t)
	mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(nil, wiqfTestNotFound())
	resp, _ := wiqfTestRead(t, r, wiqfTestState("Team", "My Queries"))
	assert.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a 404 means deleted outside Terraform")
}

func TestWorkItemQueryFolder_Read_OtherErrorIsReturned(t *testing.T) {
	r, mock := wiqfTestResource(t)
	mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server")})
	resp, _ := wiqfTestRead(t, r, wiqfTestState("Team", "My Queries"))
	assert.True(t, resp.Diagnostics.HasError())
}

func TestWorkItemQueryFolder_Read_RefusesAQuery(t *testing.T) {
	r, mock := wiqfTestResource(t)
	item := wiqfTestItem("Q", "My Queries/Q")
	item.IsFolder = converter.Bool(false)
	mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(item, nil)
	resp, _ := wiqfTestRead(t, r, wiqfTestState("Team", "My Queries"))
	assert.True(t, resp.Diagnostics.HasError())
}

func TestWorkItemQueryFolder_Read_UnderRootAreaFillsAreaAndChildren(t *testing.T) {
	r, mock := wiqfTestResource(t)
	childID := uuid.MustParse("44444444-4444-4444-4444-444444444444")
	item := wiqfTestItem("Team", "Shared Queries/Team")
	item.IsPublic = converter.Bool(true)
	item.HasChildren = converter.Bool(true)
	item.Children = &[]workitemtracking.QueryHierarchyItem{
		{Id: &childID, Name: converter.String("q1"), IsFolder: converter.Bool(false)},
		{Id: &wiqfTestParentID, Name: converter.String("sub"), IsFolder: converter.Bool(true)},
	}
	mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			assert.Equal(t, wiqfTestFolderID.String(), *args.Query)
			require.NotNil(t, args.IncludeDeleted)
			assert.True(t, *args.IncludeDeleted, "a folder deleted outside Terraform must be seen, not removed")
			require.NotNil(t, args.Depth)
			assert.Equal(t, 1, *args.Depth)
			return item, nil
		},
	)

	// An imported folder: only id and project_id are known.
	state := wiqfTestNullModel()
	state.ID = types.StringValue(wiqfTestFolderID.String())
	state.ProjectID = types.StringValue(wiqfTestProjectID)

	resp, got := wiqfTestRead(t, r, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "Shared Queries", got.Area.ValueString())
	assert.True(t, got.ParentID.IsNull())
	assert.Equal(t, "Shared Queries/Team", got.Path.ValueString())
	assert.True(t, got.IsPublic.ValueBool())
	assert.False(t, got.IsDeleted.ValueBool(), "an absent isDeleted is false")
	assert.True(t, got.HasChildren.ValueBool())
	require.Len(t, got.Children.Elements(), 2)
	first := got.Children.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, "q1", first["name"].(types.String).ValueString())
	assert.False(t, first["is_folder"].(types.Bool).ValueBool())
}

func TestWorkItemQueryFolder_Read_NestedFolderResolvesParentID(t *testing.T) {
	r, mock := wiqfTestResource(t)
	mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(wiqfTestItem("Sub", "My Queries/Team/Sub"), nil)
	mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			assert.Equal(t, "My Queries/Team", *args.Query)
			return &workitemtracking.QueryHierarchyItem{Id: &wiqfTestParentID, Name: converter.String("Team")}, nil
		},
	)

	state := wiqfTestState("Sub", "My Queries")
	resp, got := wiqfTestRead(t, r, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, wiqfTestParentID.String(), got.ParentID.ValueString(), "a folder moved out of its root area shows as drift")
	assert.True(t, got.Area.IsNull())
}

// A configuration that names the parent by id keeps doing so when that parent is a root area.
func TestWorkItemQueryFolder_Read_ParentByIDStaysByID(t *testing.T) {
	r, mock := wiqfTestResource(t)
	rootID := uuid.MustParse("55555555-5555-5555-5555-555555555555")
	mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(wiqfTestItem("Team", "Shared Queries/Team"), nil)
	mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			assert.Equal(t, "Shared Queries", *args.Query)
			return &workitemtracking.QueryHierarchyItem{Id: &rootID}, nil
		},
	)

	state := wiqfTestState("Team", "")
	state.Area = types.StringNull()
	state.ParentID = types.StringValue(rootID.String())
	resp, got := wiqfTestRead(t, r, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, rootID.String(), got.ParentID.ValueString())
	assert.True(t, got.Area.IsNull())
}

func TestWorkItemQueryFolder_Read_DeletedFolderIsReported(t *testing.T) {
	r, mock := wiqfTestResource(t)
	item := wiqfTestItem("Team", "My Queries/Team")
	item.IsDeleted = converter.Bool(true)
	mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(item, nil)
	resp, got := wiqfTestRead(t, r, wiqfTestState("Team", "My Queries"))
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, got.IsDeleted.ValueBool())
}

func TestWorkItemQueryFolder_Read_ParentLookupErrorIsReturned(t *testing.T) {
	r, mock := wiqfTestResource(t)
	mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(wiqfTestItem("Sub", "My Queries/Team/Sub"), nil)
	mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(nil, errors.New("parent lookup failed"))
	resp, _ := wiqfTestRead(t, r, wiqfTestState("Sub", "My Queries"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "parent lookup failed")
}

// ── Update ────────────────────────────────────────────────────────────────────

// The rename response is the state. The mock holds no GetQuery expectation, and a stale read
// would have returned the old name.
func TestWorkItemQueryFolder_Update_RenameInPlaceFromWriteResponse(t *testing.T) {
	r, mock := wiqfTestResource(t)
	mock.EXPECT().UpdateQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.UpdateQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			assert.Equal(t, wiqfTestFolderID.String(), *args.Query)
			assert.Equal(t, "Renamed", *args.QueryUpdate.Name)
			assert.Nil(t, args.QueryUpdate.IsDeleted)
			assert.Nil(t, args.UndeleteDescendants)
			return wiqfTestItem("Renamed", "My Queries/Renamed"), nil
		},
	)

	state := wiqfTestState("Team", "My Queries")
	plan := state
	plan.Name = types.StringValue("Renamed")
	plan.Path = types.StringUnknown()
	plan.LastModifiedBy = types.StringUnknown()
	plan.LastModifiedDate = types.StringUnknown()

	resp, got := wiqfTestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, wiqfTestFolderID.String(), got.ID.ValueString())
	assert.Equal(t, "Renamed", got.Name.ValueString())
	assert.Equal(t, "My Queries/Renamed", got.Path.ValueString())
	assert.Equal(t, "modifier", got.LastModifiedBy.ValueString())
	assert.True(t, got.HasChildren.ValueBool(), "a write response carries no children: the refreshed value is kept")
	assert.Len(t, got.Children.Elements(), 1)
}

func TestWorkItemQueryFolder_Update_MoveToParentFolder(t *testing.T) {
	r, mock := wiqfTestResource(t)
	mock.EXPECT().CreateQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.CreateQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			assert.Equal(t, wiqfTestParentID.String(), *args.Query, "the move is addressed to the new parent")
			require.NotNil(t, args.PostedQuery.Id)
			assert.Equal(t, wiqfTestFolderID, *args.PostedQuery.Id, "the folder keeps its id")
			assert.Nil(t, args.PostedQuery.Name)
			return wiqfTestItem("Team", "My Queries/Other/Team"), nil
		},
	)

	state := wiqfTestState("Team", "My Queries")
	plan := state
	plan.Area = types.StringNull()
	plan.ParentID = types.StringValue(wiqfTestParentID.String())
	plan.Path = types.StringUnknown()

	resp, got := wiqfTestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, wiqfTestFolderID.String(), got.ID.ValueString())
	assert.Equal(t, "My Queries/Other/Team", got.Path.ValueString())
	assert.Equal(t, wiqfTestParentID.String(), got.ParentID.ValueString())
	assert.True(t, got.Area.IsNull())
}

func TestWorkItemQueryFolder_Update_RenameAndMoveInOneApply(t *testing.T) {
	r, mock := wiqfTestResource(t)
	gomock.InOrder(
		mock.EXPECT().UpdateQuery(gomock.Any(), gomock.Any()).Return(wiqfTestItem("Renamed", "My Queries/Renamed"), nil),
		mock.EXPECT().CreateQuery(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args workitemtracking.CreateQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
				assert.Equal(t, "Shared Queries", *args.Query)
				return wiqfTestItem("Renamed", "Shared Queries/Renamed"), nil
			},
		),
	)
	state := wiqfTestState("Team", "My Queries")
	plan := state
	plan.Name = types.StringValue("Renamed")
	plan.Area = types.StringValue("Shared Queries")
	plan.Path = types.StringUnknown()
	plan.IsPublic = types.BoolUnknown()

	resp, got := wiqfTestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "Shared Queries/Renamed", got.Path.ValueString(), "the final write response wins")
}

func TestWorkItemQueryFolder_Update_RestoresDeletedFolderWithDescendants(t *testing.T) {
	r, mock := wiqfTestResource(t)
	mock.EXPECT().UpdateQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.UpdateQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			require.NotNil(t, args.QueryUpdate.IsDeleted)
			assert.False(t, *args.QueryUpdate.IsDeleted)
			require.NotNil(t, args.UndeleteDescendants)
			assert.True(t, *args.UndeleteDescendants)
			item := wiqfTestItem("Team", "My Queries/Team")
			item.IsDeleted = converter.Bool(false)
			return item, nil
		},
	)
	state := wiqfTestState("Team", "My Queries")
	state.IsDeleted = types.BoolValue(true) // what a refresh reports after an out-of-band delete
	plan := state
	plan.IsDeleted = types.BoolValue(false) // the configuration says false (the default)

	resp, got := wiqfTestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, got.IsDeleted.ValueBool())
}

func TestWorkItemQueryFolder_Update_SoftDeletesWhenAsked(t *testing.T) {
	r, mock := wiqfTestResource(t)
	mock.EXPECT().DeleteQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.DeleteQueryArgs) error {
			assert.Equal(t, wiqfTestFolderID.String(), *args.Query)
			return nil
		},
	)
	state := wiqfTestState("Team", "My Queries")
	plan := state
	plan.IsDeleted = types.BoolValue(true)

	resp, got := wiqfTestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.IsDeleted.ValueBool())
	assert.Equal(t, "My Queries/Team", got.Path.ValueString(), "nothing else changed")
}

func TestWorkItemQueryFolder_Update_ErrorsAreReturned(t *testing.T) {
	t.Run("rename", func(t *testing.T) {
		r, mock := wiqfTestResource(t)
		mock.EXPECT().UpdateQuery(gomock.Any(), gomock.Any()).Return(nil, errors.New("rename failed"))
		state := wiqfTestState("Team", "My Queries")
		plan := state
		plan.Name = types.StringValue("Renamed")
		resp, _ := wiqfTestUpdate(t, r, state, plan)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "rename failed")
	})
	t.Run("move", func(t *testing.T) {
		r, mock := wiqfTestResource(t)
		mock.EXPECT().CreateQuery(gomock.Any(), gomock.Any()).Return(nil, errors.New("move failed"))
		state := wiqfTestState("Team", "My Queries")
		plan := state
		plan.Area = types.StringValue("Shared Queries")
		resp, _ := wiqfTestUpdate(t, r, state, plan)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "move failed")
	})
}

// ── Delete ────────────────────────────────────────────────────────────────────

func wiqfTestDelete(t *testing.T, r *WorkItemQueryFolderResource) resource.DeleteResponse {
	t.Helper()
	sch := wiqfTestSchema(t)
	state := wiqfTestState("Team", "My Queries")
	resp := resource.DeleteResponse{State: tfsdk.State{Schema: sch, Raw: wiqfTestRaw(t, state)}}
	r.Delete(context.Background(), resource.DeleteRequest{State: tfsdk.State{Schema: sch, Raw: wiqfTestRaw(t, state)}}, &resp)
	return resp
}

func TestWorkItemQueryFolder_Delete_AlreadyGoneIsNotAnError(t *testing.T) {
	r, mock := wiqfTestResource(t)
	mock.EXPECT().DeleteQuery(gomock.Any(), gomock.Any()).Return(wiqfTestNotFound())
	assert.False(t, wiqfTestDelete(t, r).Diagnostics.HasError())
}

func TestWorkItemQueryFolder_Delete_OtherErrorIsReturned(t *testing.T) {
	r, mock := wiqfTestResource(t)
	mock.EXPECT().DeleteQuery(gomock.Any(), gomock.Any()).Return(azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server")})
	assert.True(t, wiqfTestDelete(t, r).Diagnostics.HasError())
}

func TestWorkItemQueryFolder_Delete_Succeeds(t *testing.T) {
	r, mock := wiqfTestResource(t)
	mock.EXPECT().DeleteQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.DeleteQueryArgs) error {
			assert.Equal(t, wiqfTestProjectID, *args.Project)
			assert.Equal(t, wiqfTestFolderID.String(), *args.Query)
			return nil
		},
	)
	assert.False(t, wiqfTestDelete(t, r).Diagnostics.HasError())
}

// ── ImportState ───────────────────────────────────────────────────────────────

func wiqfTestImport(t *testing.T, id string) (resource.ImportStateResponse, workItemQueryFolderModel) {
	t.Helper()
	r, _ := wiqfTestResource(t)
	sch := wiqfTestSchema(t)
	resp := resource.ImportStateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, &resp)
	var got workItemQueryFolderModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestWorkItemQueryFolder_ImportState(t *testing.T) {
	t.Run("project_id/folder_id", func(t *testing.T) {
		resp, got := wiqfTestImport(t, wiqfTestProjectID+"/"+wiqfTestFolderID.String())
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, wiqfTestProjectID, got.ProjectID.ValueString())
		assert.Equal(t, wiqfTestFolderID.String(), got.ID.ValueString())
	})
	for _, bad := range []string{"", wiqfTestFolderID.String(), "a/b", wiqfTestProjectID + "/", wiqfTestProjectID + "/" + wiqfTestFolderID.String() + "/x", "name/" + wiqfTestFolderID.String()} {
		t.Run("rejects "+bad, func(t *testing.T) {
			resp, _ := wiqfTestImport(t, bad)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

// ── config validators ─────────────────────────────────────────────────────────

func TestWorkItemQueryFolder_ConfigValidators_ExactlyOneParent(t *testing.T) {
	validate := func(m workItemQueryFolderModel) bool {
		sch := wiqfTestSchema(t)
		req := resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: sch, Raw: wiqfTestRaw(t, m)}}
		bad := false
		for _, v := range NewWorkItemQueryFolderResource().(*WorkItemQueryFolderResource).ConfigValidators(context.Background()) {
			resp := &resource.ValidateConfigResponse{}
			v.ValidateResource(context.Background(), req, resp)
			bad = bad || resp.Diagnostics.HasError()
		}
		return bad
	}
	both := wiqfTestPlan("T", "My Queries")
	both.ParentID = types.StringValue(wiqfTestParentID.String())
	neither := wiqfTestPlan("T", "My Queries")
	neither.Area = types.StringNull()
	assert.False(t, validate(wiqfTestPlan("T", "My Queries")))
	assert.True(t, validate(both))
	assert.True(t, validate(neither))
}

// ── data source ───────────────────────────────────────────────────────────────

func wiqfTestDataSource(t *testing.T) (*WorkItemQueryFolderDataSource, *azdosdkmocks.MockWorkitemtrackingClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	return &WorkItemQueryFolderDataSource{client: &client.AggregatedClient{WorkItemTrackingClient: mock, Ctx: context.Background()}}, mock
}

func wiqfTestDataRead(t *testing.T, d *WorkItemQueryFolderDataSource, id, itemPath string) (datasource.ReadResponse, workItemQueryFolderDataModel) {
	t.Helper()
	var sresp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError())
	sch := sresp.Schema
	cfg := workItemQueryFolderDataModel{
		wiqfFolderFields: wiqfFolderFields{
			ID: types.StringNull(), Name: types.StringNull(), Path: types.StringNull(),
			IsPublic: types.BoolNull(), IsDeleted: types.BoolNull(), HasChildren: types.BoolNull(),
			Children: types.ListNull(wiqfChildObjectType), CreatedBy: types.StringNull(),
			CreatedDate: types.StringNull(), LastModifiedBy: types.StringNull(), LastModifiedDate: types.StringNull(),
		},
		ProjectID: types.StringValue(wiqfTestProjectID),
	}
	if id != "" {
		cfg.ID = types.StringValue(id)
	}
	if itemPath != "" {
		cfg.Path = types.StringValue(itemPath)
	}
	raw := tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)
	config := tfsdk.Config{Schema: sch, Raw: raw}
	tmp := tfsdk.State{Schema: sch, Raw: raw}
	require.False(t, tmp.Set(context.Background(), &cfg).HasError())
	config.Raw = tmp.Raw

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, &resp)
	var got workItemQueryFolderDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestWorkItemQueryFolderDataSource_ReadByPath(t *testing.T) {
	d, mock := wiqfTestDataSource(t)
	item := wiqfTestItem("Team", "Shared Queries/Team")
	item.HasChildren = converter.Bool(true)
	item.Children = &[]workitemtracking.QueryHierarchyItem{{Id: &wiqfTestParentID, Name: converter.String("q"), IsFolder: converter.Bool(false)}}
	mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			assert.Equal(t, "Shared Queries/Team", *args.Query)
			require.NotNil(t, args.Depth)
			assert.Equal(t, 1, *args.Depth)
			return item, nil
		},
	)

	resp, got := wiqfTestDataRead(t, d, "", "Shared Queries/Team")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, wiqfTestFolderID.String(), got.ID.ValueString())
	assert.Equal(t, "Team", got.Name.ValueString())
	assert.Equal(t, "Shared Queries/Team", got.Path.ValueString())
	assert.True(t, got.HasChildren.ValueBool())
	assert.Len(t, got.Children.Elements(), 1)
	assert.Equal(t, "creator", got.CreatedBy.ValueString())
	assert.False(t, got.IsDeleted.ValueBool())
}

func TestWorkItemQueryFolderDataSource_ReadByID(t *testing.T) {
	d, mock := wiqfTestDataSource(t)
	mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			assert.Equal(t, wiqfTestFolderID.String(), *args.Query)
			return wiqfTestItem("Team", "My Queries/Team"), nil
		},
	)
	resp, got := wiqfTestDataRead(t, d, wiqfTestFolderID.String(), "")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "My Queries/Team", got.Path.ValueString())
	assert.False(t, got.HasChildren.ValueBool())
	assert.Empty(t, got.Children.Elements())
}

func TestWorkItemQueryFolderDataSource_Errors(t *testing.T) {
	t.Run("not found is an error, not an empty result", func(t *testing.T) {
		d, mock := wiqfTestDataSource(t)
		mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(nil, wiqfTestNotFound())
		resp, _ := wiqfTestDataRead(t, d, "", "My Queries/missing")
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("a query is not a folder", func(t *testing.T) {
		d, mock := wiqfTestDataSource(t)
		item := wiqfTestItem("Q", "My Queries/Q")
		item.IsFolder = converter.Bool(false)
		mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(item, nil)
		resp, _ := wiqfTestDataRead(t, d, "", "My Queries/Q")
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestWorkItemQueryFolderDataSource_ConfigValidatorsRequireExactlyOne(t *testing.T) {
	d := NewWorkItemQueryFolderDataSource().(*WorkItemQueryFolderDataSource)
	assert.Len(t, d.ConfigValidators(context.Background()), 1)
}
