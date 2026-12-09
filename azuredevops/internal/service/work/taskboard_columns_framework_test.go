//go:build all || work

package work

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	taskboardColumnsTestProject = "22222222-2222-2222-2222-222222222222"
	taskboardColumnsTestTeam    = "33333333-3333-3333-3333-333333333333"
	taskboardColumnsTestToDo    = "aaaaaaaa-0000-0000-0000-000000000001"
	taskboardColumnsTestDone    = "aaaaaaaa-0000-0000-0000-000000000002"
)

// taskboardColumnsTestMapping is one planned work item type state.
type taskboardColumnsTestMapping struct{ workItemType, state string }

// taskboardColumnsTestColumn is one planned column.
type taskboardColumnsTestColumn struct {
	id       string // empty: unknown, as on a create
	name     string
	order    *int64 // nil: unknown
	mappings []taskboardColumnsTestMapping
}

func taskboardColumnsTestSchema(t *testing.T) (resource.SchemaResponse, tftypes.Type) {
	t.Helper()
	ctx := context.Background()
	var resp resource.SchemaResponse
	NewTaskboardColumnsResource().Schema(ctx, resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema: %v", resp.Diagnostics)
	return resp, resp.Schema.Type().TerraformType(ctx)
}

// taskboardColumnsTestNewResource returns a resource over a mocked work client
// and makes the stale-read poll fast.
func taskboardColumnsTestNewResource(t *testing.T) (*TaskboardColumnsResource, *azdosdkmocks.MockWorkClient) {
	t.Helper()
	interval, timeout := taskboardColumnsPollInterval, taskboardColumnsPollTimeout
	taskboardColumnsPollInterval, taskboardColumnsPollTimeout = time.Millisecond, 2*time.Second
	t.Cleanup(func() { taskboardColumnsPollInterval, taskboardColumnsPollTimeout = interval, timeout })

	ctrl := gomock.NewController(t)
	work := azdosdkmocks.NewMockWorkClient(ctrl)
	return &TaskboardColumnsResource{client: &client.AggregatedClient{WorkClient: work, Ctx: context.Background()}}, work
}

func taskboardColumnsTestList(t *testing.T, cols ...taskboardColumnsTestColumn) types.List {
	t.Helper()
	elems := []attr.Value{}
	for _, c := range cols {
		mappings := []attr.Value{}
		for _, m := range c.mappings {
			obj, diags := types.ObjectValue(taskboardColumnMappingAttrTypes, map[string]attr.Value{
				"work_item_type": types.StringValue(m.workItemType), "state": types.StringValue(m.state),
			})
			require.False(t, diags.HasError(), "%v", diags)
			mappings = append(mappings, obj)
		}
		set, diags := types.SetValue(types.ObjectType{AttrTypes: taskboardColumnMappingAttrTypes}, mappings)
		require.False(t, diags.HasError(), "%v", diags)
		id, order := types.StringUnknown(), types.Int64Unknown()
		if c.id != "" {
			id = types.StringValue(c.id)
		}
		if c.order != nil {
			order = types.Int64Value(*c.order)
		}
		obj, diags := types.ObjectValue(taskboardColumnAttrTypes, map[string]attr.Value{
			"id": id, "name": types.StringValue(c.name), "order": order, "mappings": set,
		})
		require.False(t, diags.HasError(), "%v", diags)
		elems = append(elems, obj)
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: taskboardColumnAttrTypes}, elems)
	require.False(t, diags.HasError(), "%v", diags)
	return list
}

func taskboardColumnsTestPlanModel(columns types.List) taskboardColumnsModel {
	return taskboardColumnsModel{
		ID:                types.StringUnknown(),
		ProjectID:         types.StringValue(taskboardColumnsTestProject),
		TeamID:            types.StringValue(taskboardColumnsTestTeam),
		Columns:           columns,
		IsCustomized:      types.BoolUnknown(),
		IsValid:           types.BoolUnknown(),
		ValidationMessage: types.StringUnknown(),
	}
}

func taskboardColumnsTestRaw(t *testing.T, m taskboardColumnsModel) tftypes.Value {
	t.Helper()
	resp, typ := taskboardColumnsTestSchema(t)
	plan := tfsdk.Plan{Schema: resp.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

func taskboardColumnsTestStateModel(t *testing.T, raw tftypes.Value) taskboardColumnsModel {
	t.Helper()
	resp, _ := taskboardColumnsTestSchema(t)
	state := tfsdk.State{Schema: resp.Schema, Raw: raw}
	var m taskboardColumnsModel
	require.False(t, state.Get(context.Background(), &m).HasError())
	return m
}

func taskboardColumnsTestPlan(t *testing.T, cols ...taskboardColumnsTestColumn) tfsdk.Plan {
	t.Helper()
	resp, _ := taskboardColumnsTestSchema(t)
	return tfsdk.Plan{Schema: resp.Schema, Raw: taskboardColumnsTestRaw(t, taskboardColumnsTestPlanModel(taskboardColumnsTestList(t, cols...)))}
}

// taskboardColumnsTestAPI is a set of columns as the service returns it.
func taskboardColumnsTestAPI(customized bool, cols ...azwork.TaskboardColumn) *azwork.TaskboardColumns {
	valid := true
	return &azwork.TaskboardColumns{Columns: &cols, IsCustomized: &customized, IsValid: &valid}
}

func taskboardColumnsTestAPIColumn(id, name string, order int, mappings ...taskboardColumnsTestMapping) azwork.TaskboardColumn {
	ms := []azwork.ITaskboardColumnMapping{}
	for _, m := range mappings {
		wit, state := m.workItemType, m.state
		ms = append(ms, azwork.ITaskboardColumnMapping{WorkItemType: &wit, State: &state})
	}
	col := azwork.TaskboardColumn{Name: &name, Order: &order, Mappings: &ms}
	if id != "" {
		u := uuid.MustParse(id)
		col.Id = &u
	}
	return col
}

func taskboardColumnsTestOrder(v int64) *int64 { return &v }

var (
	taskboardColumnsTestTaskNew    = taskboardColumnsTestMapping{"Task", "New"}
	taskboardColumnsTestTaskClosed = taskboardColumnsTestMapping{"Task", "Closed"}
)

func taskboardColumnsTestTwoColumns() []taskboardColumnsTestColumn {
	return []taskboardColumnsTestColumn{
		{name: "To Do", mappings: []taskboardColumnsTestMapping{taskboardColumnsTestTaskNew}},
		{name: "Done", mappings: []taskboardColumnsTestMapping{taskboardColumnsTestTaskClosed}},
	}
}

func taskboardColumnsTestTwoAPIColumns() []azwork.TaskboardColumn {
	return []azwork.TaskboardColumn{
		taskboardColumnsTestAPIColumn(taskboardColumnsTestToDo, "To Do", 0, taskboardColumnsTestTaskNew),
		taskboardColumnsTestAPIColumn(taskboardColumnsTestDone, "Done", 1, taskboardColumnsTestTaskClosed),
	}
}

// taskboardColumnsTestCreate creates through the framework server, which hands the
// resource the private state that records the columns the taskboard had.
func taskboardColumnsTestCreate(t *testing.T, ctx context.Context, r *TaskboardColumnsResource, plan tfsdk.Plan) resource.CreateResponse {
	t.Helper()
	resp, _ := taskboardColumnsTestSchema(t)
	h := newWorkAdoptionHarness(t, "betterado_taskboard_columns", r.client, func() resource.Resource { return r })
	raw, _, diags := h.create(ctx, plan.Raw)
	return resource.CreateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: raw}, Diagnostics: diags}
}

func taskboardColumnsTestWrapped(status int, message string) error {
	return azuredevops.WrappedError{StatusCode: &status, Message: &message}
}

// ── Create / Update ───────────────────────────────────────────────────────────

func TestTaskboardColumnsResource_Create_SendsPutAndBuildsStateFromTheResponse(t *testing.T) {
	r, work := taskboardColumnsTestNewResource(t)
	work.EXPECT().GetColumns(gomock.Any(), gomock.Any()).Return(taskboardColumnsTestAPI(false, taskboardColumnsTestTwoAPIColumns()...), nil).Times(1) // the read that records the columns the team has
	ctx := context.Background()

	work.EXPECT().UpdateColumns(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.UpdateColumnsArgs) (*azwork.TaskboardColumns, error) {
			assert.Equal(t, taskboardColumnsTestProject, *args.Project)
			assert.Equal(t, taskboardColumnsTestTeam, *args.Team)
			body := *args.UpdateColumns
			require.Len(t, body, 2)
			assert.Equal(t, "To Do", *body[0].Name)
			assert.Nil(t, body[0].Id, "a new column is sent without an id")
			assert.Nil(t, body[0].Order, "an order the user did not set is not sent")
			require.Len(t, *body[0].Mappings, 1)
			assert.Equal(t, "Task", *(*body[0].Mappings)[0].WorkItemType)
			assert.Equal(t, "New", *(*body[0].Mappings)[0].State)
			return taskboardColumnsTestAPI(true, taskboardColumnsTestTwoAPIColumns()...), nil
		},
	)

	cresp := taskboardColumnsTestCreate(t, ctx, r, taskboardColumnsTestPlan(t, taskboardColumnsTestTwoColumns()...))
	require.False(t, cresp.Diagnostics.HasError(), "%v", cresp.Diagnostics)

	got := taskboardColumnsTestStateModel(t, cresp.State.Raw)
	assert.Equal(t, taskboardColumnsTestProject+"/"+taskboardColumnsTestTeam, got.ID.ValueString())
	assert.Equal(t, types.BoolValue(true), got.IsCustomized)
	assert.Equal(t, types.BoolValue(true), got.IsValid)
	assert.True(t, got.ValidationMessage.IsNull())
	want := taskboardColumnsTestList(
		t,
		taskboardColumnsTestColumn{id: taskboardColumnsTestToDo, name: "To Do", order: taskboardColumnsTestOrder(0), mappings: []taskboardColumnsTestMapping{taskboardColumnsTestTaskNew}},
		taskboardColumnsTestColumn{id: taskboardColumnsTestDone, name: "Done", order: taskboardColumnsTestOrder(1), mappings: []taskboardColumnsTestMapping{taskboardColumnsTestTaskClosed}},
	)
	assert.True(t, got.Columns.Equal(want), "columns %v", got.Columns)
}

// An update sends the ids of the columns whose names are unchanged, so the
// service keeps them, and sends an order the user set.
func TestTaskboardColumnsResource_Update_KeepsIdsOfUnchangedNamesAndSendsOrder(t *testing.T) {
	r, work := taskboardColumnsTestNewResource(t)
	ctx := context.Background()
	resp, _ := taskboardColumnsTestSchema(t)

	work.EXPECT().UpdateColumns(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.UpdateColumnsArgs) (*azwork.TaskboardColumns, error) {
			body := *args.UpdateColumns
			require.Len(t, body, 2)
			require.NotNil(t, body[0].Id)
			assert.Equal(t, taskboardColumnsTestToDo, body[0].Id.String(), "an unchanged name keeps its id")
			require.NotNil(t, body[0].Order)
			assert.Equal(t, 0, *body[0].Order)
			assert.Nil(t, body[1].Id, "a renamed column is sent without an id")
			return taskboardColumnsTestAPI(
				true,
				taskboardColumnsTestAPIColumn(taskboardColumnsTestToDo, "To Do", 0, taskboardColumnsTestTaskNew),
				taskboardColumnsTestAPIColumn("aaaaaaaa-0000-0000-0000-000000000003", "Finished", 1, taskboardColumnsTestTaskClosed),
			), nil
		},
	)

	planCols := []taskboardColumnsTestColumn{
		{name: "To Do", order: taskboardColumnsTestOrder(0), mappings: []taskboardColumnsTestMapping{taskboardColumnsTestTaskNew}},
		{name: "Finished", mappings: []taskboardColumnsTestMapping{taskboardColumnsTestTaskClosed}},
	}
	stateModel := taskboardColumnsTestPlanModel(taskboardColumnsTestList(
		t,
		taskboardColumnsTestColumn{id: taskboardColumnsTestToDo, name: "To Do", order: taskboardColumnsTestOrder(0), mappings: []taskboardColumnsTestMapping{taskboardColumnsTestTaskNew}},
		taskboardColumnsTestColumn{id: taskboardColumnsTestDone, name: "Done", order: taskboardColumnsTestOrder(1), mappings: []taskboardColumnsTestMapping{taskboardColumnsTestTaskClosed}},
	))
	state := tfsdk.State{Schema: resp.Schema, Raw: taskboardColumnsTestRaw(t, stateModel)}
	uresp := resource.UpdateResponse{State: state}
	r.Update(ctx, resource.UpdateRequest{Plan: taskboardColumnsTestPlan(t, planCols...), State: state}, &uresp)
	require.False(t, uresp.Diagnostics.HasError(), "%v", uresp.Diagnostics)

	got := taskboardColumnsTestStateModel(t, uresp.State.Raw)
	var cols []taskboardColumnModel
	require.False(t, got.Columns.ElementsAs(ctx, &cols, false).HasError())
	require.Len(t, cols, 2)
	assert.Equal(t, "Finished", cols[1].Name.ValueString())
	assert.Equal(t, "aaaaaaaa-0000-0000-0000-000000000003", cols[1].ID.ValueString())
}

// A write that the next read does not show yet must not become state until the
// read shows it: the service is eventually consistent after a write.
func TestTaskboardColumnsResource_Update_PollsPastAStaleRead(t *testing.T) {
	r, work := taskboardColumnsTestNewResource(t)
	ctx := context.Background()
	resp, _ := taskboardColumnsTestSchema(t)

	stale := taskboardColumnsTestAPI(
		true,
		taskboardColumnsTestAPIColumn(taskboardColumnsTestToDo, "Old", 0, taskboardColumnsTestTaskNew),
		taskboardColumnsTestAPIColumn(taskboardColumnsTestDone, "Done", 1, taskboardColumnsTestTaskClosed),
	)
	fresh := taskboardColumnsTestAPI(true, taskboardColumnsTestTwoAPIColumns()...)
	work.EXPECT().UpdateColumns(gomock.Any(), gomock.Any()).Return(stale, nil)
	gomock.InOrder(
		work.EXPECT().GetColumns(gomock.Any(), gomock.Any()).Return(stale, nil),
		work.EXPECT().GetColumns(gomock.Any(), gomock.Any()).Return(fresh, nil),
	)

	state := tfsdk.State{Schema: resp.Schema, Raw: taskboardColumnsTestRaw(t, taskboardColumnsTestPlanModel(taskboardColumnsTestList(t)))}
	uresp := resource.UpdateResponse{State: state}
	r.Update(ctx, resource.UpdateRequest{Plan: taskboardColumnsTestPlan(t, taskboardColumnsTestTwoColumns()...), State: state}, &uresp)
	require.False(t, uresp.Diagnostics.HasError(), "%v", uresp.Diagnostics)

	got := taskboardColumnsTestStateModel(t, uresp.State.Raw)
	var cols []taskboardColumnModel
	require.False(t, got.Columns.ElementsAs(ctx, &cols, false).HasError())
	require.Len(t, cols, 2)
	assert.Equal(t, "To Do", cols[0].Name.ValueString(), "the stale name must not become state")
}

func TestTaskboardColumnsResource_Create_TimesOutWhenTheReadNeverShowsTheWrite(t *testing.T) {
	r, work := taskboardColumnsTestNewResource(t)
	taskboardColumnsPollTimeout = 30 * time.Millisecond
	ctx := context.Background()

	stale := taskboardColumnsTestAPI(false)
	work.EXPECT().UpdateColumns(gomock.Any(), gomock.Any()).Return(stale, nil)
	work.EXPECT().GetColumns(gomock.Any(), gomock.Any()).Return(stale, nil).AnyTimes() // the first read records the columns the team has

	cresp := taskboardColumnsTestCreate(t, ctx, r, taskboardColumnsTestPlan(t, taskboardColumnsTestTwoColumns()...))
	require.True(t, cresp.Diagnostics.HasError())
	assert.Contains(t, cresp.Diagnostics.Errors()[0].Detail(), "did not show the written values")
	assert.False(t, cresp.State.Raw.IsNull(), "the write happened: the state is recorded so the resource is tainted, not leaked")
}

func TestTaskboardColumnsResource_Create_ReadErrorWhilePollingIsReported(t *testing.T) {
	r, work := taskboardColumnsTestNewResource(t)

	work.EXPECT().UpdateColumns(gomock.Any(), gomock.Any()).Return(taskboardColumnsTestAPI(false), nil)
	gomock.InOrder(
		work.EXPECT().GetColumns(gomock.Any(), gomock.Any()).Return(taskboardColumnsTestAPI(false, taskboardColumnsTestTwoAPIColumns()...), nil), // records the columns the team has
		work.EXPECT().GetColumns(gomock.Any(), gomock.Any()).Return(nil, errors.New("network down")),
	)

	cresp := taskboardColumnsTestCreate(t, context.Background(), r, taskboardColumnsTestPlan(t, taskboardColumnsTestTwoColumns()...))
	require.True(t, cresp.Diagnostics.HasError())
	assert.Contains(t, cresp.Diagnostics.Errors()[0].Detail(), "network down")
}

func TestTaskboardColumnsResource_Create_WriteErrorIsReported(t *testing.T) {
	r, work := taskboardColumnsTestNewResource(t)
	work.EXPECT().GetColumns(gomock.Any(), gomock.Any()).Return(taskboardColumnsTestAPI(false, taskboardColumnsTestTwoAPIColumns()...), nil).Times(1) // the read that records the columns the team has

	work.EXPECT().UpdateColumns(gomock.Any(), gomock.Any()).Return(nil, taskboardColumnsTestWrapped(http.StatusBadRequest, "Taskbacklog work item type 'Bug' states are not mapped"))

	cresp := taskboardColumnsTestCreate(t, context.Background(), r, taskboardColumnsTestPlan(t, taskboardColumnsTestTwoColumns()...))
	require.True(t, cresp.Diagnostics.HasError())
	assert.Contains(t, cresp.Diagnostics.Errors()[0].Detail(), "states are not mapped")
	assert.True(t, cresp.State.Raw.IsNull(), "nothing was written: no state")
}

func TestTaskboardColumnsResource_Create_ColumnWithoutMappingsSendsAnEmptyList(t *testing.T) {
	r, work := taskboardColumnsTestNewResource(t)
	work.EXPECT().GetColumns(gomock.Any(), gomock.Any()).Return(taskboardColumnsTestAPI(false, taskboardColumnsTestTwoAPIColumns()...), nil).Times(1) // the read that records the columns the team has

	work.EXPECT().UpdateColumns(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.UpdateColumnsArgs) (*azwork.TaskboardColumns, error) {
			for _, c := range *args.UpdateColumns {
				require.NotNil(t, c.Mappings)
				assert.Empty(t, *c.Mappings)
			}
			return taskboardColumnsTestAPI(
				true,
				taskboardColumnsTestAPIColumn(taskboardColumnsTestToDo, "A", 0),
				taskboardColumnsTestAPIColumn(taskboardColumnsTestDone, "B", 1),
			), nil
		},
	)
	cresp := taskboardColumnsTestCreate(t, context.Background(), r, taskboardColumnsTestPlan(t,
		taskboardColumnsTestColumn{name: "A"}, taskboardColumnsTestColumn{name: "B"}))
	require.False(t, cresp.Diagnostics.HasError(), "%v", cresp.Diagnostics)
}

// ── Read / Delete / Import ────────────────────────────────────────────────────

func taskboardColumnsTestState(t *testing.T) tfsdk.State {
	t.Helper()
	resp, _ := taskboardColumnsTestSchema(t)
	m := taskboardColumnsTestPlanModel(taskboardColumnsTestList(t, taskboardColumnsTestTwoColumns()...))
	m.ID = types.StringValue(taskboardColumnsID(taskboardColumnsTestProject, taskboardColumnsTestTeam))
	return tfsdk.State{Schema: resp.Schema, Raw: taskboardColumnsTestRaw(t, m)}
}

func TestTaskboardColumnsResource_Read(t *testing.T) {
	ctx := context.Background()
	t.Run("the columns become state", func(t *testing.T) {
		r, work := taskboardColumnsTestNewResource(t)
		work.EXPECT().GetColumns(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args azwork.GetColumnsArgs) (*azwork.TaskboardColumns, error) {
				assert.Equal(t, taskboardColumnsTestProject, *args.Project)
				assert.Equal(t, taskboardColumnsTestTeam, *args.Team)
				return taskboardColumnsTestAPI(true, taskboardColumnsTestTwoAPIColumns()...), nil
			},
		)
		resp := resource.ReadResponse{State: taskboardColumnsTestState(t)}
		r.Read(ctx, resource.ReadRequest{State: taskboardColumnsTestState(t)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		got := taskboardColumnsTestStateModel(t, resp.State.Raw)
		assert.Equal(t, types.BoolValue(true), got.IsCustomized)
		assert.Equal(t, 2, len(got.Columns.Elements()))
	})
	t.Run("columns changed outside Terraform are reported as they are", func(t *testing.T) {
		r, work := taskboardColumnsTestNewResource(t)
		work.EXPECT().GetColumns(gomock.Any(), gomock.Any()).Return(taskboardColumnsTestAPI(false), nil)
		resp := resource.ReadResponse{State: taskboardColumnsTestState(t)}
		r.Read(ctx, resource.ReadRequest{State: taskboardColumnsTestState(t)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		got := taskboardColumnsTestStateModel(t, resp.State.Raw)
		assert.Equal(t, types.BoolValue(false), got.IsCustomized)
		assert.Empty(t, got.Columns.Elements())
	})
	t.Run("a 404 removes the resource", func(t *testing.T) {
		r, work := taskboardColumnsTestNewResource(t)
		work.EXPECT().GetColumns(gomock.Any(), gomock.Any()).Return(nil, taskboardColumnsTestWrapped(http.StatusNotFound, "team not found"))
		resp := resource.ReadResponse{State: taskboardColumnsTestState(t)}
		r.Read(ctx, resource.ReadRequest{State: taskboardColumnsTestState(t)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull(), "the resource is removed from state")
	})
	t.Run("an empty answer removes the resource", func(t *testing.T) {
		r, work := taskboardColumnsTestNewResource(t)
		work.EXPECT().GetColumns(gomock.Any(), gomock.Any()).Return(nil, nil)
		resp := resource.ReadResponse{State: taskboardColumnsTestState(t)}
		r.Read(ctx, resource.ReadRequest{State: taskboardColumnsTestState(t)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("another error is returned and the state kept", func(t *testing.T) {
		r, work := taskboardColumnsTestNewResource(t)
		work.EXPECT().GetColumns(gomock.Any(), gomock.Any()).Return(nil, taskboardColumnsTestWrapped(http.StatusInternalServerError, "boom"))
		resp := resource.ReadResponse{State: taskboardColumnsTestState(t)}
		r.Read(ctx, resource.ReadRequest{State: taskboardColumnsTestState(t)}, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull(), "an error is not 'gone'")
	})
}

// Delete must not call the service: it refuses fewer than two columns and has no delete route.
func TestTaskboardColumnsResource_Delete_IsStateOnly(t *testing.T) {
	r, _ := taskboardColumnsTestNewResource(t) // a mock with no expectations fails on any call
	resp := resource.DeleteResponse{State: taskboardColumnsTestState(t)}
	r.Delete(context.Background(), resource.DeleteRequest{State: taskboardColumnsTestState(t)}, &resp)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestTaskboardColumnsResource_ImportState(t *testing.T) {
	ctx := context.Background()
	r, _ := taskboardColumnsTestNewResource(t)
	schemaResp, typ := taskboardColumnsTestSchema(t)

	valid := taskboardColumnsTestProject + "/" + taskboardColumnsTestTeam
	resp := resource.ImportStateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.ImportState(ctx, resource.ImportStateRequest{ID: valid}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := taskboardColumnsTestStateModel(t, resp.State.Raw)
	assert.Equal(t, valid, got.ID.ValueString())
	assert.Equal(t, taskboardColumnsTestProject, got.ProjectID.ValueString())
	assert.Equal(t, taskboardColumnsTestTeam, got.TeamID.ValueString())

	for _, bad := range []string{"", "a", valid + "/extra", "p/" + taskboardColumnsTestTeam, taskboardColumnsTestProject + "/not-a-uuid"} {
		resp := resource.ImportStateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
		r.ImportState(ctx, resource.ImportStateRequest{ID: bad}, &resp)
		assert.True(t, resp.Diagnostics.HasError(), "import id %q must be rejected", bad)
	}
}

// ── Helpers and schema ────────────────────────────────────────────────────────

func TestTaskboardColumnsSatisfied(t *testing.T) {
	name := func(s string) *string { return &s }
	order := func(i int) *int { return &i }
	want := []azwork.UpdateTaskboardColumn{{
		Name: name("To Do"), Order: order(0),
		Mappings: &[]azwork.TaskboardColumnMapping{{WorkItemType: name("Task"), State: name("New")}},
	}}
	match := taskboardColumnsTestAPI(true, taskboardColumnsTestAPIColumn("", "To Do", 0, taskboardColumnsTestTaskNew))
	assert.True(t, taskboardColumnsSatisfied(want, match))
	assert.False(t, taskboardColumnsSatisfied(want, nil), "no answer cannot satisfy a write of columns")
	assert.False(t, taskboardColumnsSatisfied(want, taskboardColumnsTestAPI(true)), "no columns")
	assert.False(t, taskboardColumnsSatisfied(want, taskboardColumnsTestAPI(true, taskboardColumnsTestAPIColumn("", "Other", 0, taskboardColumnsTestTaskNew))), "name")
	assert.False(t, taskboardColumnsSatisfied(want, taskboardColumnsTestAPI(true, taskboardColumnsTestAPIColumn("", "To Do", 3, taskboardColumnsTestTaskNew))), "order set by the user")
	assert.False(t, taskboardColumnsSatisfied(want, taskboardColumnsTestAPI(true, taskboardColumnsTestAPIColumn("", "To Do", 0, taskboardColumnsTestTaskClosed))), "mapping")
	assert.False(t, taskboardColumnsSatisfied(want, taskboardColumnsTestAPI(true, taskboardColumnsTestAPIColumn("", "To Do", 0))), "mapping missing")

	noOrder := []azwork.UpdateTaskboardColumn{{Name: name("To Do"), Mappings: want[0].Mappings}}
	assert.True(t, taskboardColumnsSatisfied(noOrder, taskboardColumnsTestAPI(true, taskboardColumnsTestAPIColumn("", "To Do", 7, taskboardColumnsTestTaskNew))), "an unset order is not compared")
	assert.True(t, taskboardColumnsSatisfied(nil, nil))
}

func TestTaskboardColumnsSchemas_Validate(t *testing.T) {
	ctx := context.Background()
	resp, _ := taskboardColumnsTestSchema(t)
	assert.False(t, resp.Schema.ValidateImplementation(ctx).HasError())
	for _, name := range []string{"project_id", "team_id", "columns"} {
		assert.True(t, resp.Schema.Attributes[name].IsRequired(), name)
	}
	for _, name := range []string{"id", "is_customized", "is_valid", "validation_message"} {
		assert.True(t, resp.Schema.Attributes[name].IsComputed(), name)
	}
}

func TestTaskboardColumnsSchema_Validators(t *testing.T) {
	ctx := context.Background()
	resp, _ := taskboardColumnsTestSchema(t)

	runString := func(vs []validator.String, value string) bool {
		bad := false
		for _, v := range vs {
			var r validator.StringResponse
			v.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(value)}, &r)
			bad = bad || r.Diagnostics.HasError()
		}
		return bad
	}
	for _, name := range []string{"project_id", "team_id"} {
		vs := resp.Schema.Attributes[name].(interface{ StringValidators() []validator.String }).StringValidators()
		assert.False(t, runString(vs, taskboardColumnsTestProject), "%s accepts a UUID", name)
		assert.True(t, runString(vs, "Fabrikam Team"), "%s rejects a name", name)
	}

	cols := resp.Schema.Attributes["columns"].(interface{ ListValidators() []validator.List }).ListValidators()
	runList := func(n int) bool {
		bad := false
		for _, v := range cols {
			var r validator.ListResponse
			v.ValidateList(ctx, validator.ListRequest{ConfigValue: taskboardColumnsTestList(t, taskboardColumnsTestColumnsOfSize(n)...)}, &r)
			bad = bad || r.Diagnostics.HasError()
		}
		return bad
	}
	assert.True(t, runList(0), "no columns is rejected: the service answers 'count 0 is less than the minimum columns 2'")
	assert.True(t, runList(1), "one column is rejected")
	assert.False(t, runList(2), "two columns are accepted")
	assert.False(t, runList(5), "five columns are accepted")
}

func taskboardColumnsTestColumnsOfSize(n int) []taskboardColumnsTestColumn {
	out := make([]taskboardColumnsTestColumn, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, taskboardColumnsTestColumn{name: string(rune('A' + i))})
	}
	return out
}

func TestTaskboardColumnsSchema_OrderMustMatchPosition(t *testing.T) {
	ctx := context.Background()
	run := func(orders ...*int64) bool {
		cols := make([]taskboardColumnsTestColumn, 0, len(orders))
		for i, o := range orders {
			cols = append(cols, taskboardColumnsTestColumn{name: string(rune('A' + i)), order: o})
		}
		var r validator.ListResponse
		taskboardColumnsOrderMatchesPosition{}.ValidateList(ctx, validator.ListRequest{ConfigValue: taskboardColumnsTestList(t, cols...)}, &r)
		return r.Diagnostics.HasError()
	}
	o := taskboardColumnsTestOrder
	assert.False(t, run(o(0), o(1), o(2)), "orders equal to the positions are accepted")
	assert.False(t, run(o(0), nil, o(2)), "an unknown order is not judged")
	assert.True(t, run(o(1), o(2), o(3)), "orders shifted from the positions are rejected")
	assert.True(t, run(o(0), o(1), o(5)), "a gap is rejected")
	assert.True(t, run(o(1), o(0)), "swapped orders are rejected")

	var r validator.ListResponse
	taskboardColumnsOrderMatchesPosition{}.ValidateList(ctx, validator.ListRequest{ConfigValue: types.ListNull(types.ObjectType{AttrTypes: taskboardColumnAttrTypes})}, &r)
	assert.False(t, r.Diagnostics.HasError(), "a null list is not judged")
}
