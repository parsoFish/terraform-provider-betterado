//go:build all || resource_workitemquery || data_workitemquery

package workitemtracking

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	wiqTestProject = "11111111-1111-1111-1111-111111111111"
	wiqTestQuery   = "22222222-2222-2222-2222-222222222222"
	wiqTestFolder  = "33333333-3333-3333-3333-333333333333"
	wiqTestOther   = "44444444-4444-4444-4444-444444444444"
	wiqTestWiql    = "SELECT [System.Id] FROM WorkItems WHERE [System.TeamProject] = @project"
	wiqTestServer  = "select [System.Id] from WorkItems where [System.TeamProject] = @project"
)

type wiqHarness struct {
	r      *WorkItemQueryResource
	mock   *azdosdkmocks.MockWorkitemtrackingClient
	schema resource.SchemaResponse
}

func newWiqHarness(t *testing.T) wiqHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	r := &WorkItemQueryResource{
		client:         &client.AggregatedClient{WorkItemTrackingClient: mock, Ctx: context.Background()},
		settleInterval: time.Millisecond,
		settleTimeout:  200 * time.Millisecond,
	}
	h := wiqHarness{r: r, mock: mock}
	r.Schema(context.Background(), resource.SchemaRequest{}, &h.schema)
	return h
}

// wiqNullModel is a model whose every attribute is null.
func wiqNullModel() workItemQueryModel {
	strNull, boolNull := types.StringNull(), types.BoolNull()
	return workItemQueryModel{
		ID: strNull, ProjectID: strNull, Name: strNull, ParentID: strNull, Area: strNull, Wiql: strNull,
		IsPublic: boolNull, IsDeleted: boolNull, Path: strNull,
		Columns:         types.ListNull(types.StringType),
		SortColumns:     types.ListNull(types.ObjectType{AttrTypes: workItemQuerySortColumnAttrTypes}),
		QueryType:       strNull,
		RecursionOption: strNull, FilterOptions: strNull, Clauses: strNull, LinkClauses: strNull,
		SourceClauses: strNull, TargetClauses: strNull, IsInvalidSyntax: boolNull,
		CreatedBy: strNull, CreatedDate: strNull, LastModifiedBy: strNull, LastModifiedDate: strNull,
		LastExecutedBy: strNull, LastExecutedDate: strNull,
	}
}

// wiqUnknown makes every computed attribute unknown, as a plan does.
func wiqPlanModel(name, wiql string) workItemQueryModel {
	m := wiqNullModel()
	m.ProjectID = types.StringValue(wiqTestProject)
	m.Name = types.StringValue(name)
	m.Wiql = types.StringValue(wiql)
	m.Area = types.StringValue(workItemQueryMyArea)
	m.IsDeleted = types.BoolValue(false)
	m.ID = types.StringUnknown()
	m.IsPublic = types.BoolUnknown()
	m.Path = types.StringUnknown()
	m.Columns = types.ListUnknown(types.StringType)
	m.SortColumns = types.ListUnknown(types.ObjectType{AttrTypes: workItemQuerySortColumnAttrTypes})
	m.QueryType = types.StringUnknown()
	m.CreatedBy = types.StringUnknown()
	return m
}

func (h wiqHarness) tfPlan(t *testing.T, m workItemQueryModel) tfsdk.Plan {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return tfsdk.Plan{Schema: h.schema.Schema, Raw: st.Raw}
}

func (h wiqHarness) tfState(t *testing.T, m workItemQueryModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func (h wiqHarness) tfConfig(t *testing.T, m workItemQueryModel) tfsdk.Config {
	t.Helper()
	return tfsdk.Config{Schema: h.schema.Schema, Raw: h.tfState(t, m).Raw}
}

func wiqAPIQuery(name, wiql, queryPath string) *workitemtracking.QueryHierarchyItem {
	id := uuid.MustParse(wiqTestQuery)
	return &workitemtracking.QueryHierarchyItem{
		Id:       &id,
		Name:     converter.String(name),
		Wiql:     converter.String(wiql),
		Path:     converter.String(queryPath),
		IsPublic: converter.Bool(false),
		IsFolder: nil,
		Columns: &[]workitemtracking.WorkItemFieldReference{
			{ReferenceName: converter.String("System.Id")},
		},
		QueryType:   converter.ToPtr(workitemtracking.QueryTypeValues.Flat),
		CreatedBy:   &workitemtracking.IdentityReference{DisplayName: converter.String("Ada")},
		CreatedDate: &azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)},
		Links: map[string]interface{}{
			"parent": map[string]interface{}{"href": "https://example.invalid/_apis/wit/queries/" + wiqTestFolder},
		},
	}
}

func wiqHTTPError(code int) error {
	return azuredevops.WrappedError{StatusCode: converter.Int(code)}
}

func (h wiqHarness) create(t *testing.T, m workItemQueryModel) (*resource.CreateResponse, workItemQueryModel) {
	t.Helper()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: h.tfPlan(t, m), Config: h.tfConfig(t, wiqConfigOf(m))}, resp)
	var out workItemQueryModel
	if resp.State.Raw.IsFullyKnown() && !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

// wiqConfigOf is the configuration behind a plan model: computed attributes null.
func wiqConfigOf(m workItemQueryModel) workItemQueryModel {
	c := wiqNullModel()
	c.ProjectID, c.Name, c.Wiql, c.Area, c.ParentID = m.ProjectID, m.Name, m.Wiql, m.Area, m.ParentID
	return c
}

func TestUnitWorkItemQuery_Create_SendsNameWiqlAndParentOnly(t *testing.T) {
	h := newWiqHarness(t)
	var sent workitemtracking.CreateQueryArgs
	h.mock.EXPECT().CreateQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.CreateQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			sent = a
			return wiqAPIQuery("q", wiqTestServer, "My Queries/q"), nil
		},
	)
	h.mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(wiqAPIQuery("q", wiqTestServer, "My Queries/q"), nil)

	resp, got := h.create(t, wiqPlanModel("q", wiqTestWiql))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, workItemQueryMyArea, *sent.Query)
	assert.Equal(t, wiqTestProject, *sent.Project)
	assert.Nil(t, sent.ValidateWiqlOnly)
	assert.Equal(t, "q", *sent.PostedQuery.Name)
	assert.Equal(t, wiqTestWiql, *sent.PostedQuery.Wiql)
	assert.False(t, *sent.PostedQuery.IsFolder)
	assert.Nil(t, sent.PostedQuery.IsPublic, "the service derives is_public: it is not sent")
	assert.Nil(t, sent.PostedQuery.Columns, "the service derives columns from the WIQL: not sent")
	assert.Nil(t, sent.PostedQuery.SortColumns, "the service derives the sort order from the WIQL: not sent")

	assert.Equal(t, wiqTestQuery, got.ID.ValueString())
	assert.Equal(t, wiqTestWiql, got.Wiql.ValueString(), "the configured WIQL is kept when the service only changed its case")
	assert.Equal(t, "My Queries/q", got.Path.ValueString())
	assert.Equal(t, "flat", got.QueryType.ValueString())
	assert.Equal(t, "Ada", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", got.CreatedDate.ValueString())
	assert.True(t, got.Clauses.IsNull() && got.LinkClauses.IsNull(), "absent clause trees are null")
	assert.False(t, got.IsDeleted.ValueBool())
	assert.Equal(t, workItemQueryMyArea, got.Area.ValueString())
	assert.True(t, got.ParentID.IsNull())
}

func TestUnitWorkItemQuery_Create_WaitsForAStaleReadToCatchUp(t *testing.T) {
	h := newWiqHarness(t)
	h.mock.EXPECT().CreateQuery(gomock.Any(), gomock.Any()).Return(wiqAPIQuery("q", wiqTestServer, "My Queries/q"), nil)
	reads := 0
	h.mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, workitemtracking.GetQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			reads++
			switch {
			case reads == 1:
				return nil, wiqHTTPError(http.StatusNotFound) // not visible yet
			case reads == 2:
				return wiqAPIQuery("", "select 1", "My Queries/old"), nil // still the old query
			}
			return wiqAPIQuery("q", wiqTestServer, "My Queries/q"), nil
		},
	).AnyTimes()

	resp, got := h.create(t, wiqPlanModel("q", wiqTestWiql))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "q", got.Name.ValueString())
	assert.Equal(t, 3, reads, "the read was repeated until it reflected the write")
}

func TestUnitWorkItemQuery_Create_TimeoutKeepsTheQueryInStateAndFails(t *testing.T) {
	h := newWiqHarness(t)
	h.mock.EXPECT().CreateQuery(gomock.Any(), gomock.Any()).Return(wiqAPIQuery("q", wiqTestServer, "My Queries/q"), nil)
	h.mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(wiqAPIQuery("old", wiqTestServer, "My Queries/old"), nil).AnyTimes()

	resp, got := h.create(t, wiqPlanModel("q", wiqTestWiql))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not reflect the write")
	assert.Equal(t, wiqTestQuery, got.ID.ValueString(), "the created query is tracked so it can be destroyed")
}

func TestUnitWorkItemQuery_Create_CreateErrorAndMissingID(t *testing.T) {
	h := newWiqHarness(t)
	h.mock.EXPECT().CreateQuery(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := h.create(t, wiqPlanModel("q", wiqTestWiql))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")

	h = newWiqHarness(t)
	h.mock.EXPECT().CreateQuery(gomock.Any(), gomock.Any()).Return(&workitemtracking.QueryHierarchyItem{}, nil)
	resp, _ = h.create(t, wiqPlanModel("q", wiqTestWiql))
	require.True(t, resp.Diagnostics.HasError())
}

func TestUnitWorkItemQuery_Create_InFolderUsesParentID(t *testing.T) {
	h := newWiqHarness(t)
	m := wiqPlanModel("q", wiqTestWiql)
	m.Area = types.StringNull()
	m.ParentID = types.StringValue(wiqTestFolder)
	var parent string
	h.mock.EXPECT().CreateQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.CreateQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			parent = *a.Query
			return wiqAPIQuery("q", wiqTestServer, "My Queries/team/q"), nil
		},
	)
	h.mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(wiqAPIQuery("q", wiqTestServer, "My Queries/team/q"), nil)

	resp, got := h.create(t, m)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, wiqTestFolder, parent)
	assert.Equal(t, wiqTestFolder, got.ParentID.ValueString())
	assert.True(t, got.Area.IsNull())
}

func (h wiqHarness) read(t *testing.T, state workItemQueryModel) (*resource.ReadResponse, workItemQueryModel) {
	t.Helper()
	resp := &resource.ReadResponse{State: h.tfState(t, state)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.tfState(t, state)}, resp)
	var out workItemQueryModel
	if !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func wiqStateModel() workItemQueryModel {
	m := wiqNullModel()
	m.ID = types.StringValue(wiqTestQuery)
	m.ProjectID = types.StringValue(wiqTestProject)
	return m
}

func TestUnitWorkItemQuery_Read_AsksForEverythingIncludingDeleted(t *testing.T) {
	h := newWiqHarness(t)
	var args workitemtracking.GetQueryArgs
	h.mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.GetQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			args = a
			q := wiqAPIQuery("q", wiqTestServer, "My Queries/q")
			q.IsDeleted = converter.Bool(true)
			return q, nil
		},
	)
	resp, got := h.read(t, wiqStateModel())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, workitemtracking.QueryExpandValues.All, *args.Expand, "wiql, clauses and columns are only served when expanded")
	assert.True(t, *args.IncludeDeleted)
	assert.True(t, got.IsDeleted.ValueBool(), "a soft-deleted query is detected")
	assert.Equal(t, wiqTestServer, got.Wiql.ValueString(), "an imported query takes the service WIQL")
	assert.Equal(t, workItemQueryMyArea, got.Area.ValueString(), "an imported query directly under a root area reports area")
}

func TestUnitWorkItemQuery_Read_RefreshesParentFromPath(t *testing.T) {
	cases := map[string]struct {
		state      func(m *workItemQueryModel)
		path       string
		wantArea   string
		wantParent string
	}{
		"direct child of a root area, configured by area": {
			state: func(m *workItemQueryModel) { m.Area = types.StringValue(workItemQueryMyArea) },
			path:  "Shared Queries/q", wantArea: "Shared Queries",
		},
		"moved into a folder in the portal": {
			state: func(m *workItemQueryModel) { m.Area = types.StringValue(workItemQueryMyArea) },
			path:  "My Queries/team/q", wantParent: wiqTestFolder,
		},
		"configured by the id of a folder, moved to another folder": {
			state: func(m *workItemQueryModel) { m.ParentID = types.StringValue(wiqTestOther) },
			path:  "My Queries/team/q", wantParent: wiqTestFolder,
		},
		"configured by the id of a root area keeps parent_id": {
			state: func(m *workItemQueryModel) { m.ParentID = types.StringValue(wiqTestFolder) },
			path:  "My Queries/q", wantParent: wiqTestFolder,
		},
		"imported, in a folder": {
			state: func(*workItemQueryModel) {},
			path:  "My Queries/team/q", wantParent: wiqTestFolder,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			h := newWiqHarness(t)
			h.mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(wiqAPIQuery("q", wiqTestServer, c.path), nil)
			state := wiqStateModel()
			c.state(&state)
			resp, got := h.read(t, state)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, c.wantArea, got.Area.ValueString())
			assert.Equal(t, c.wantParent, got.ParentID.ValueString())
		})
	}
}

func TestUnitWorkItemQuery_Read_Failures(t *testing.T) {
	t.Run("404 removes the resource", func(t *testing.T) {
		h := newWiqHarness(t)
		h.mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(nil, wiqHTTPError(http.StatusNotFound))
		resp, _ := h.read(t, wiqStateModel())
		assert.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("another error is returned, not treated as gone", func(t *testing.T) {
		h := newWiqHarness(t)
		h.mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(nil, wiqHTTPError(http.StatusInternalServerError))
		resp, _ := h.read(t, wiqStateModel())
		assert.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
	t.Run("a folder is an error", func(t *testing.T) {
		h := newWiqHarness(t)
		q := wiqAPIQuery("f", "", "My Queries/f")
		q.IsFolder = converter.Bool(true)
		h.mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(q, nil)
		resp, _ := h.read(t, wiqStateModel())
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func (h wiqHarness) update(t *testing.T, state, plan workItemQueryModel) (*resource.UpdateResponse, workItemQueryModel) {
	t.Helper()
	resp := &resource.UpdateResponse{State: h.tfState(t, state)}
	h.r.Update(context.Background(), resource.UpdateRequest{
		Plan: h.tfPlan(t, plan), State: h.tfState(t, state), Config: h.tfConfig(t, wiqConfigOf(plan)),
	}, resp)
	var out workItemQueryModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	return resp, out
}

func wiqExistingState(name string) workItemQueryModel {
	m := wiqStateModel()
	m.Name = types.StringValue(name)
	m.Wiql = types.StringValue(wiqTestWiql)
	m.Area = types.StringValue(workItemQueryMyArea)
	m.IsPublic = types.BoolValue(false)
	m.IsDeleted = types.BoolValue(false)
	m.Path = types.StringValue("My Queries/" + name)
	return m
}

func wiqUpdatePlan(name, wiql string) workItemQueryModel {
	m := wiqPlanModel(name, wiql)
	m.ID = types.StringValue(wiqTestQuery)
	m.IsPublic = types.BoolValue(false)
	return m
}

func TestUnitWorkItemQuery_Update_RenamesAndWaitsForAStaleRead(t *testing.T) {
	h := newWiqHarness(t)
	var sent workitemtracking.UpdateQueryArgs
	h.mock.EXPECT().UpdateQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.UpdateQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			sent = a
			return wiqAPIQuery("new", wiqTestServer, "My Queries/new"), nil
		},
	)
	reads := 0
	h.mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, workitemtracking.GetQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			reads++
			if reads <= 2 {
				return wiqAPIQuery("old", wiqTestServer, "My Queries/old"), nil
			}
			return wiqAPIQuery("new", wiqTestServer, "My Queries/new"), nil
		},
	).AnyTimes()

	resp, got := h.update(t, wiqExistingState("old"), wiqUpdatePlan("new", wiqTestWiql))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "new", *sent.QueryUpdate.Name)
	assert.Nil(t, sent.QueryUpdate.IsDeleted, "a live query is not sent isDeleted")
	assert.Equal(t, "new", got.Name.ValueString(), "state carries the new name, not the stale read")
	assert.Equal(t, "My Queries/new", got.Path.ValueString())
	assert.Greater(t, reads, 2)
}

func TestUnitWorkItemQuery_Update_MovesInPlaceWhenTheParentChanges(t *testing.T) {
	h := newWiqHarness(t)
	var calls []string
	h.mock.EXPECT().UpdateQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, workitemtracking.UpdateQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			calls = append(calls, "update")
			return wiqAPIQuery("q", wiqTestServer, "My Queries/q"), nil
		},
	)
	var moved workitemtracking.CreateQueryArgs
	h.mock.EXPECT().CreateQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.CreateQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			calls = append(calls, "move")
			moved = a
			return wiqAPIQuery("q", wiqTestServer, "My Queries/team/q"), nil
		},
	)
	h.mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(wiqAPIQuery("q", wiqTestServer, "My Queries/team/q"), nil).AnyTimes()

	plan := wiqUpdatePlan("q", wiqTestWiql)
	plan.Area = types.StringNull()
	plan.ParentID = types.StringValue(wiqTestFolder)
	resp, got := h.update(t, wiqExistingState("q"), plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, []string{"update", "move"}, calls)
	assert.Equal(t, wiqTestFolder, *moved.Query, "the query is posted under the new parent")
	assert.Equal(t, wiqTestQuery, moved.PostedQuery.Id.String(), "by its id, which moves it instead of creating one")
	assert.Equal(t, wiqTestQuery, got.ID.ValueString())
	assert.Equal(t, wiqTestFolder, got.ParentID.ValueString())
	assert.True(t, got.Area.IsNull())
}

func TestUnitWorkItemQuery_Update_DoesNotMoveWhenTheParentIsUnchanged(t *testing.T) {
	h := newWiqHarness(t)
	h.mock.EXPECT().UpdateQuery(gomock.Any(), gomock.Any()).Return(wiqAPIQuery("q", wiqTestServer, "My Queries/q"), nil)
	h.mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(wiqAPIQuery("q", wiqTestServer, "My Queries/q"), nil).AnyTimes()
	// no CreateQuery expectation: a move would fail the test
	resp, _ := h.update(t, wiqExistingState("q"), wiqUpdatePlan("q", wiqTestWiql))
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestUnitWorkItemQuery_Update_WaitsForAStaleWiqlAndAcceptsServiceRewrites(t *testing.T) {
	h := newWiqHarness(t)
	changed := wiqTestWiql + " AND [System.State] = 'New'"
	h.mock.EXPECT().UpdateQuery(gomock.Any(), gomock.Any()).Return(wiqAPIQuery("q", wiqTestServer, "My Queries/q"), nil)
	reads := 0
	h.mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, workitemtracking.GetQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			reads++
			if reads <= 2 {
				return wiqAPIQuery("q", wiqTestServer, "My Queries/q"), nil // the previous WIQL
			}
			// A rewrite this code does not know: it is accepted, not waited on.
			return wiqAPIQuery("q", "select [System.Id] from WorkItems where [System.State] = 'New' and unusual", "My Queries/q"), nil
		},
	).AnyTimes()

	resp, got := h.update(t, wiqExistingState("q"), wiqUpdatePlan("q", changed))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 3, reads)
	assert.Contains(t, got.Wiql.ValueString(), "unusual", "state carries what the service reports")
}

func TestUnitWorkItemQuery_Update_RestoresASoftDeletedQuery(t *testing.T) {
	h := newWiqHarness(t)
	var sent workitemtracking.UpdateQueryArgs
	h.mock.EXPECT().UpdateQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a workitemtracking.UpdateQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			sent = a
			return wiqAPIQuery("q", wiqTestServer, "My Queries/q"), nil
		},
	)
	reads := 0
	h.mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, workitemtracking.GetQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
			reads++
			q := wiqAPIQuery("q", wiqTestServer, "My Queries/q")
			q.IsDeleted = converter.Bool(reads == 1) // still deleted on the first read
			return q, nil
		},
	).AnyTimes()

	state := wiqExistingState("q")
	state.IsDeleted = types.BoolValue(true)
	resp, got := h.update(t, state, wiqUpdatePlan("q", wiqTestWiql))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.NotNil(t, sent.QueryUpdate.IsDeleted)
	assert.False(t, *sent.QueryUpdate.IsDeleted)
	assert.False(t, got.IsDeleted.ValueBool())
}

func TestUnitWorkItemQuery_Update_IsPublicTheServiceDoesNotGiveIsAClearError(t *testing.T) {
	h := newWiqHarness(t)
	h.mock.EXPECT().UpdateQuery(gomock.Any(), gomock.Any()).Return(wiqAPIQuery("q", wiqTestServer, "My Queries/q"), nil)
	h.mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(wiqAPIQuery("q", wiqTestServer, "My Queries/q"), nil).AnyTimes()

	plan := wiqUpdatePlan("q", wiqTestWiql)
	plan.IsPublic = types.BoolValue(true)
	resp := &resource.UpdateResponse{State: h.tfState(t, wiqExistingState("q"))}
	cfg := wiqConfigOf(plan)
	cfg.IsPublic = types.BoolValue(true)
	h.r.Update(context.Background(), resource.UpdateRequest{
		Plan: h.tfPlan(t, plan), State: h.tfState(t, wiqExistingState("q")), Config: h.tfConfig(t, cfg),
	}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "derives it from the area")
}

func TestUnitWorkItemQuery_Delete(t *testing.T) {
	cases := map[string]struct {
		err     error
		wantErr bool
	}{
		"deleted":                   {},
		"already gone is not error": {err: wiqHTTPError(http.StatusNotFound)},
		"other error is returned":   {err: wiqHTTPError(http.StatusInternalServerError), wantErr: true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			h := newWiqHarness(t)
			h.mock.EXPECT().DeleteQuery(gomock.Any(), gomock.Any()).Return(c.err)
			resp := &resource.DeleteResponse{State: h.tfState(t, wiqExistingState("q"))}
			h.r.Delete(context.Background(), resource.DeleteRequest{State: h.tfState(t, wiqExistingState("q"))}, resp)
			assert.Equal(t, c.wantErr, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		})
	}
}

func TestUnitWorkItemQuery_ImportState(t *testing.T) {
	cases := map[string]struct {
		id      string
		wantErr bool
	}{
		"project and query":    {id: wiqTestProject + "/" + wiqTestQuery},
		"query id alone":       {id: wiqTestQuery, wantErr: true},
		"not a uuid":           {id: "proj/query", wantErr: true},
		"too many parts":       {id: wiqTestProject + "/" + wiqTestQuery + "/x", wantErr: true},
		"empty":                {id: "", wantErr: true},
		"project name instead": {id: "my-project/" + wiqTestQuery, wantErr: true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			h := newWiqHarness(t)
			resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: h.schema.Schema, Raw: h.tfState(t, wiqNullModel()).Raw}}
			h.r.ImportState(context.Background(), resource.ImportStateRequest{ID: c.id}, resp)
			assert.Equal(t, c.wantErr, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			if !c.wantErr {
				var project, id types.String
				require.False(t, resp.State.GetAttribute(context.Background(), path.Root("project_id"), &project).HasError())
				require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
				assert.Equal(t, wiqTestProject, project.ValueString())
				assert.Equal(t, wiqTestQuery, id.ValueString())
			}
		})
	}
}

func (h wiqHarness) modifyPlan(t *testing.T, state *workItemQueryModel, plan, config workItemQueryModel) *resource.ModifyPlanResponse {
	t.Helper()
	req := resource.ModifyPlanRequest{Plan: h.tfPlan(t, plan), Config: h.tfConfig(t, config)}
	if state != nil {
		req.State = h.tfState(t, *state)
	} else {
		req.State = tfsdk.State{Schema: h.schema.Schema} // no prior state: a create
	}
	resp := &resource.ModifyPlanResponse{Plan: req.Plan}
	h.r.ModifyPlan(context.Background(), req, resp)
	return resp
}

func TestUnitWorkItemQuery_ModifyPlan_ValidatesTheWiqlWithTheService(t *testing.T) {
	t.Run("a bad WIQL fails the plan", func(t *testing.T) {
		h := newWiqHarness(t)
		var args workitemtracking.CreateQueryArgs
		h.mock.EXPECT().CreateQuery(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a workitemtracking.CreateQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
				args = a
				return nil, azuredevops.WrappedError{StatusCode: converter.Int(http.StatusBadRequest), Message: converter.String("TF51005: The query references a field that does not exist.")}
			},
		)
		plan := wiqPlanModel("q", "select nonsense")
		resp := h.modifyPlan(t, nil, plan, wiqConfigOf(plan))
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Invalid WIQL", resp.Diagnostics.Errors()[0].Summary())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "TF51005")
		assert.True(t, *args.ValidateWiqlOnly)
		assert.Equal(t, workItemQueryMyArea, *args.Query)
	})
	t.Run("a good WIQL passes", func(t *testing.T) {
		h := newWiqHarness(t)
		h.mock.EXPECT().CreateQuery(gomock.Any(), gomock.Any()).Return(&workitemtracking.QueryHierarchyItem{}, nil)
		plan := wiqPlanModel("q", wiqTestWiql)
		resp := h.modifyPlan(t, nil, plan, wiqConfigOf(plan))
		assert.False(t, resp.Diagnostics.HasError())
		assert.Empty(t, resp.Diagnostics.Warnings())
	})
	t.Run("a service failure is a warning, not a verdict on the WIQL", func(t *testing.T) {
		h := newWiqHarness(t)
		h.mock.EXPECT().CreateQuery(gomock.Any(), gomock.Any()).Return(nil, wiqHTTPError(http.StatusServiceUnavailable))
		plan := wiqPlanModel("q", wiqTestWiql)
		resp := h.modifyPlan(t, nil, plan, wiqConfigOf(plan))
		assert.False(t, resp.Diagnostics.HasError())
		assert.Len(t, resp.Diagnostics.Warnings(), 1)
	})
	t.Run("an unchanged WIQL is not sent again", func(t *testing.T) {
		h := newWiqHarness(t) // no CreateQuery expectation
		state := wiqExistingState("q")
		plan := wiqUpdatePlan("q2", wiqTestWiql)
		resp := h.modifyPlan(t, &state, plan, wiqConfigOf(plan))
		assert.False(t, resp.Diagnostics.HasError())
	})
	t.Run("a changed WIQL is validated", func(t *testing.T) {
		h := newWiqHarness(t)
		h.mock.EXPECT().CreateQuery(gomock.Any(), gomock.Any()).Return(&workitemtracking.QueryHierarchyItem{}, nil)
		state := wiqExistingState("q")
		plan := wiqUpdatePlan("q", wiqTestWiql+" AND [System.State] = 'New'")
		resp := h.modifyPlan(t, &state, plan, wiqConfigOf(plan))
		assert.False(t, resp.Diagnostics.HasError())
	})
	t.Run("an unknown project is left to apply", func(t *testing.T) {
		h := newWiqHarness(t)
		plan := wiqPlanModel("q", wiqTestWiql)
		plan.ProjectID = types.StringUnknown()
		resp := h.modifyPlan(t, nil, plan, wiqConfigOf(plan))
		assert.False(t, resp.Diagnostics.HasError())
	})
	t.Run("an unknown parent is left to apply", func(t *testing.T) {
		h := newWiqHarness(t)
		plan := wiqPlanModel("q", wiqTestWiql)
		plan.Area = types.StringNull()
		plan.ParentID = types.StringUnknown()
		resp := h.modifyPlan(t, nil, plan, wiqConfigOf(plan))
		assert.False(t, resp.Diagnostics.HasError())
	})
	t.Run("destroy is not validated", func(t *testing.T) {
		h := newWiqHarness(t)
		req := resource.ModifyPlanRequest{
			Plan:   tfsdk.Plan{Schema: h.schema.Schema}, // null plan: a destroy
			State:  h.tfState(t, wiqExistingState("q")),
			Config: h.tfConfig(t, wiqNullModel()),
		}
		resp := &resource.ModifyPlanResponse{Plan: req.Plan}
		h.r.ModifyPlan(context.Background(), req, resp)
		assert.False(t, resp.Diagnostics.HasError())
	})
	t.Run("an unconfigured provider skips validation", func(t *testing.T) {
		h := newWiqHarness(t)
		h.r.client = nil
		plan := wiqPlanModel("q", wiqTestWiql)
		resp := h.modifyPlan(t, nil, plan, wiqConfigOf(plan))
		assert.False(t, resp.Diagnostics.HasError())
	})
}

func TestUnitWorkItemQuery_ModifyPlan_IsPublicMustMatchTheArea(t *testing.T) {
	cases := map[string]struct {
		area     string
		public   bool
		wantFail bool
	}{
		"private in My Queries":  {area: workItemQueryMyArea, public: false},
		"public in My Queries":   {area: workItemQueryMyArea, public: true, wantFail: true},
		"public in Shared":       {area: workItemQuerySharedArea, public: true},
		"private in Shared":      {area: workItemQuerySharedArea, public: false, wantFail: true},
		"unknown area is judged": {area: "", public: true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			h := newWiqHarness(t)
			h.mock.EXPECT().CreateQuery(gomock.Any(), gomock.Any()).Return(&workitemtracking.QueryHierarchyItem{}, nil).AnyTimes()
			plan := wiqPlanModel("q", wiqTestWiql)
			if c.area == "" {
				plan.Area = types.StringNull()
				plan.ParentID = types.StringValue(wiqTestFolder)
			} else {
				plan.Area = types.StringValue(c.area)
			}
			cfg := wiqConfigOf(plan)
			cfg.IsPublic = types.BoolValue(c.public)
			resp := h.modifyPlan(t, nil, plan, cfg)
			assert.Equal(t, c.wantFail, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		})
	}
}

func TestUnitWorkItemQuery_IsDeletedValidatorRejectsTrue(t *testing.T) {
	check := func(v types.Bool) bool {
		resp := &validator.BoolResponse{}
		workItemQueryOnlyFalse{}.ValidateBool(context.Background(),
			validator.BoolRequest{Path: path.Root("is_deleted"), ConfigValue: v}, resp)
		return resp.Diagnostics.HasError()
	}
	assert.True(t, check(types.BoolValue(true)))
	assert.False(t, check(types.BoolValue(false)))
	assert.False(t, check(types.BoolNull()))
	assert.False(t, check(types.BoolUnknown()))
}

func TestUnitWorkItemQuery_SchemaIsValid(t *testing.T) {
	h := newWiqHarness(t)
	assert.False(t, h.schema.Diagnostics.HasError())
	assert.False(t, h.schema.Schema.ValidateImplementation(context.Background()).HasError())
	for _, name := range []string{
		"query_type", "query_recursion_option", "filter_options", "clauses", "link_clauses",
		"source_clauses", "target_clauses", "is_invalid_syntax", "created_by", "created_date", "last_modified_by",
		"last_modified_date", "last_executed_by", "last_executed_date", "columns", "sort_columns", "path",
	} {
		a, ok := h.schema.Schema.Attributes[name]
		require.True(t, ok, name)
		assert.True(t, a.IsComputed() && !a.IsOptional() && !a.IsRequired(), "%s is read-only", name)
	}
	for _, name := range []string{"is_public", "is_deleted"} {
		a := h.schema.Schema.Attributes[name]
		assert.True(t, a.IsOptional() && a.IsComputed(), name)
	}
}

func TestUnitWorkItemQuery_WiqlEqualIgnoresServiceNormalisation(t *testing.T) {
	assert.True(t, workItemQueryWiqlEqual(wiqTestWiql, wiqTestServer))
	assert.True(t, workItemQueryWiqlEqual("SELECT  [System.Id]\nFROM WorkItems", "select [System.Id] from WorkItems"))
	assert.True(t, workItemQueryWiqlEqual(
		"SELECT [System.Id] FROM WorkItemLinks WHERE ([Source].[System.TeamProject] = @project) MODE (Recursive)",
		"select [System.Id] from WorkItemLinks where (Source.[System.TeamProject] = @project) mode (Recursive)",
	))
	assert.False(t, workItemQueryWiqlEqual(wiqTestWiql, wiqTestWiql+" AND [System.State] = 'New'"))
}

func TestUnitWorkItemQuery_ViewExposesDerivedAttributes(t *testing.T) {
	q := wiqAPIQuery("q", wiqTestServer, "My Queries/q")
	q.QueryType = converter.ToPtr(workitemtracking.QueryTypeValues.OneHop)
	q.QueryRecursionOption = converter.ToPtr(workitemtracking.QueryRecursionOptionValues.ParentFirst)
	q.FilterOptions = converter.ToPtr(workitemtracking.LinkQueryModeValues.LinksOneHopMustContain)
	q.Clauses = &workitemtracking.WorkItemQueryClause{Value: converter.String("Bug")}
	q.LinkClauses = &workitemtracking.WorkItemQueryClause{Value: converter.String("link")}
	q.SourceClauses = &workitemtracking.WorkItemQueryClause{Value: converter.String("src")}
	q.TargetClauses = &workitemtracking.WorkItemQueryClause{Value: converter.String("tgt")}
	q.IsInvalidSyntax = converter.Bool(true)
	q.LastModifiedBy = &workitemtracking.IdentityReference{DisplayName: converter.String("Bob")}
	q.LastExecutedBy = &workitemtracking.IdentityReference{DisplayName: converter.String("Cy")}
	q.LastExecutedDate = &azuredevops.Time{Time: time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)}
	q.SortColumns = &[]workitemtracking.WorkItemQuerySortColumn{
		{Field: &workitemtracking.WorkItemFieldReference{ReferenceName: converter.String("System.Title")}, Descending: converter.Bool(true)},
		{Field: &workitemtracking.WorkItemFieldReference{ReferenceName: converter.String("System.Id")}},
	}

	v, err := workItemQueryViewOf(q)
	require.NoError(t, err)
	assert.Equal(t, "oneHop", v.QueryType.ValueString())
	assert.Equal(t, "parentFirst", v.RecursionOption.ValueString())
	assert.Equal(t, "linksOneHopMustContain", v.FilterOptions.ValueString())
	assert.JSONEq(t, `{"value":"Bug"}`, v.Clauses.ValueString())
	assert.JSONEq(t, `{"value":"link"}`, v.LinkClauses.ValueString())
	assert.JSONEq(t, `{"value":"src"}`, v.SourceClauses.ValueString())
	assert.JSONEq(t, `{"value":"tgt"}`, v.TargetClauses.ValueString())
	assert.True(t, v.IsInvalidSyntax.ValueBool())
	assert.Equal(t, "Bob", v.LastModifiedBy.ValueString())
	assert.Equal(t, "Cy", v.LastExecutedBy.ValueString())
	assert.Equal(t, "2026-05-06T07:08:09Z", v.LastExecutedDate.ValueString())
	assert.Equal(t, []attr.Value{types.StringValue("System.Id")}, v.Columns.Elements())
	require.Len(t, v.SortColumns.Elements(), 2)
	first := v.SortColumns.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("System.Title"), first["field"])
	assert.Equal(t, types.BoolValue(true), first["descending"])
	second := v.SortColumns.Elements()[1].(types.Object).Attributes()
	assert.Equal(t, types.BoolValue(false), second["descending"], "an omitted descending is false")

	bare, err := workItemQueryViewOf(&workitemtracking.QueryHierarchyItem{})
	require.NoError(t, err)
	assert.True(t, bare.Clauses.IsNull() && bare.CreatedBy.IsNull() && bare.Columns.IsNull() && bare.SortColumns.IsNull())
	assert.False(t, bare.IsInvalidSyntax.ValueBool(), "the service omits false")
	assert.False(t, bare.IsDeleted.ValueBool())
}
