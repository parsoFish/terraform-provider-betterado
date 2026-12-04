//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const workItemTestProject = "00000000-0000-0000-0000-000000000001"

func workItemTestResource(mock *azdosdkmocks.MockWorkitemtrackingClient) *WorkItemResource {
	return &WorkItemResource{client: &client.AggregatedClient{
		WorkItemTrackingClient: mock,
		Ctx:                    context.Background(),
		OrganizationURL:        workItemTestOrgURL,
	}}
}

func workItemTestResourceSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewWorkItemResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp
}

func workItemTestState(t *testing.T, m workItemModel) tfsdk.State {
	t.Helper()
	s := workItemTestResourceSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func workItemTestPlan(t *testing.T, m workItemModel) tfsdk.Plan {
	t.Helper()
	st := workItemTestState(t, m)
	return tfsdk.Plan{Schema: st.Schema, Raw: st.Raw}
}

func workItemTestResponse(id int, rev int, title string) *workitemtracking.WorkItem {
	fields := map[string]interface{}{
		"System.Title": title, "System.WorkItemType": "Issue", "System.State": "Active",
		"System.AreaPath": "proj", "System.IterationPath": "proj",
		"System.CreatedBy": map[string]interface{}{"uniqueName": "c@example.com"},
	}
	return &workitemtracking.WorkItem{
		Id: &id, Rev: &rev, Url: converter.String("https://x/_apis/wit/workItems/7"), Fields: &fields,
	}
}

func workItemTestExistingModel(title string) workItemModel {
	m := workItemNullModel()
	m.ID = types.StringValue("7")
	m.ProjectID = types.StringValue(workItemTestProject)
	m.Title = types.StringValue(title)
	m.Type = types.StringValue("Issue")
	m.State = types.StringValue("Active")
	m.AreaPath = types.StringValue("proj")
	m.IterationPath = types.StringValue("proj")
	m.Description = types.StringValue("")
	m.DestroyOnDelete = types.BoolValue(false)
	return m
}

// wit-153, wit-154, wit-023: the request flags are sent, the organization URL may be
// any host form, and state is built from the write's own response.
func TestWorkItemCreate_sendsRequestFlagsAndUsesTheWriteResponse(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	r := workItemTestResource(mock)

	plan := workItemUnknownPlan()
	plan.ID = types.StringUnknown()
	plan.URL = types.StringUnknown()
	plan.Relations = types.ListUnknown(plan.Relations.ElementType(context.Background()))
	plan.Rev = types.Int64Unknown()
	plan.BypassRules = types.BoolValue(true)
	plan.SuppressNotifications = types.BoolValue(true)
	plan.DestroyOnDelete = types.BoolValue(false)
	plan.ParentID = types.Int64Value(3)

	mock.EXPECT().CreateWorkItem(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.CreateWorkItemArgs) (*workitemtracking.WorkItem, error) {
			assert.True(t, *args.BypassRules)
			assert.True(t, *args.SuppressNotifications)
			assert.Equal(t, workitemtracking.WorkItemExpandValues.All, *args.Expand)
			assert.Equal(t, "Issue", *args.Type)
			var parentURL string
			for _, op := range *args.Document {
				if *op.Path == "/relations/-" {
					parentURL = op.Value.(map[string]interface{})["url"].(string)
				}
			}
			assert.Equal(t, "https://acme.visualstudio.com/_apis/wit/workItems/3", parentURL)
			return workItemTestResponse(7, 1, "t"), nil
		},
	)

	resp := &resource.CreateResponse{State: workItemTestState(t, workItemNullModel())}
	r.Create(context.Background(), resource.CreateRequest{Plan: workItemTestPlan(t, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got workItemModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "7", got.ID.ValueString())
	assert.Equal(t, int64(1), got.Rev.ValueInt64())
	assert.Equal(t, "c@example.com", got.CreatedBy.ValueString())
	assert.False(t, got.AssignedTo.IsUnknown(), "computed attributes the service did not return become null, not unknown")
}

func TestWorkItemCreate_rejectsAnUnparsableOrganizationURLWithoutPanicking(t *testing.T) {
	ctrl := gomock.NewController(t)
	r := workItemTestResource(azdosdkmocks.NewMockWorkitemtrackingClient(ctrl))
	r.client.OrganizationURL = "acme"

	plan := workItemUnknownPlan()
	resp := &resource.CreateResponse{State: workItemTestState(t, workItemNullModel())}
	assert.NotPanics(t, func() {
		r.Create(context.Background(), resource.CreateRequest{Plan: workItemTestPlan(t, plan)}, resp)
	})
	assert.True(t, resp.Diagnostics.HasError())
}

// wit-021
func TestWorkItemCreate_invalidAdditionalFieldsJSONFailsBeforeAnyWrite(t *testing.T) {
	ctrl := gomock.NewController(t)
	r := workItemTestResource(azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)) // no call expected

	plan := workItemUnknownPlan()
	plan.AdditionalFieldsJSON = types.StringValue("{oops")
	resp := &resource.CreateResponse{State: workItemTestState(t, workItemNullModel())}
	r.Create(context.Background(), resource.CreateRequest{Plan: workItemTestPlan(t, plan)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

// The service can answer a read issued after a write with the previous revision. The
// state after Update is the write's response, whatever a later read would return.
func TestWorkItemUpdate_stateComesFromTheWriteResponseNotAFollowUpRead(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	r := workItemTestResource(mock)

	state := workItemTestExistingModel("old title")
	plan := workItemTestExistingModel("new title")
	plan.Type = types.StringValue("Bug")

	// Exactly one GET, before the write, which is what a stale read would look like.
	mock.EXPECT().GetWorkItem(gomock.Any(), gomock.Any()).Return(workItemTestResponse(7, 1, "old title"), nil).Times(1)
	mock.EXPECT().UpdateWorkItem(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.UpdateWorkItemArgs) (*workitemtracking.WorkItem, error) {
			var typeOp string
			for _, op := range *args.Document {
				if *op.Path == "/fields/System.WorkItemType" {
					typeOp = op.Value.(string)
				}
			}
			assert.Equal(t, "Bug", typeOp, "a type change is an in-place update")
			resp := workItemTestResponse(7, 2, "new title")
			(*resp.Fields)["System.WorkItemType"] = "Bug"
			return resp, nil
		},
	)

	resp := &resource.UpdateResponse{State: workItemTestState(t, state)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: workItemTestPlan(t, plan), State: workItemTestState(t, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got workItemModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "new title", got.Title.ValueString())
	assert.Equal(t, "Bug", got.Type.ValueString())
	assert.Equal(t, int64(2), got.Rev.ValueInt64())
}

// wit-019
func TestWorkItemDelete_destroyOnDelete(t *testing.T) {
	for _, destroy := range []bool{false, true} {
		ctrl := gomock.NewController(t)
		mock := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
		mock.EXPECT().DeleteWorkItem(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args workitemtracking.DeleteWorkItemArgs) (*workitemtracking.WorkItemDelete, error) {
				assert.Equal(t, 7, *args.Id)
				assert.Nil(t, args.Destroy, "the destroy flag makes the service answer with an unparsable empty body")
				return &workitemtracking.WorkItemDelete{}, nil
			},
		)
		if destroy {
			mock.EXPECT().DestroyWorkItem(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args workitemtracking.DestroyWorkItemArgs) error {
					assert.Equal(t, 7, *args.Id)
					assert.Equal(t, workItemTestProject, *args.Project)
					return nil
				},
			)
		}
		m := workItemTestExistingModel("t")
		m.DestroyOnDelete = types.BoolValue(destroy)
		resp := &resource.DeleteResponse{}
		workItemTestResource(mock).Delete(context.Background(), resource.DeleteRequest{State: workItemTestState(t, m)}, resp)
		assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	}
}

func TestWorkItemDelete_destroyStillRunsWhenTheSoftDeleteFindsItGone(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	status := http.StatusNotFound
	mock.EXPECT().DeleteWorkItem(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &status})
	mock.EXPECT().DestroyWorkItem(gomock.Any(), gomock.Any()).Return(nil)
	m := workItemTestExistingModel("t")
	m.DestroyOnDelete = types.BoolValue(true)
	resp := &resource.DeleteResponse{}
	workItemTestResource(mock).Delete(context.Background(), resource.DeleteRequest{State: workItemTestState(t, m)}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestWorkItemDelete_destroyFailureIsReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	mock.EXPECT().DeleteWorkItem(gomock.Any(), gomock.Any()).Return(&workitemtracking.WorkItemDelete{}, nil)
	mock.EXPECT().DestroyWorkItem(gomock.Any(), gomock.Any()).Return(errors.New("no permission"))
	m := workItemTestExistingModel("t")
	m.DestroyOnDelete = types.BoolValue(true)
	resp := &resource.DeleteResponse{}
	workItemTestResource(mock).Delete(context.Background(), resource.DeleteRequest{State: workItemTestState(t, m)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestWorkItemDelete_alreadyGoneIsFine(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	status := http.StatusNotFound
	mock.EXPECT().DeleteWorkItem(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &status})
	resp := &resource.DeleteResponse{}
	workItemTestResource(mock).Delete(context.Background(), resource.DeleteRequest{State: workItemTestState(t, workItemTestExistingModel("t"))}, resp)
	assert.False(t, resp.Diagnostics.HasError())
}

func TestWorkItemRead_notFoundRemovesTheResourceOtherErrorsAreReturned(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	status := http.StatusNotFound
	mock.EXPECT().GetWorkItem(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &status})
	resp := &resource.ReadResponse{State: workItemTestState(t, workItemTestExistingModel("t"))}
	workItemTestResource(mock).Read(context.Background(), resource.ReadRequest{State: workItemTestState(t, workItemTestExistingModel("t"))}, resp)
	assert.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "state removed")

	mock2 := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	mock2.EXPECT().GetWorkItem(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp2 := &resource.ReadResponse{State: workItemTestState(t, workItemTestExistingModel("t"))}
	workItemTestResource(mock2).Read(context.Background(), resource.ReadRequest{State: workItemTestState(t, workItemTestExistingModel("t"))}, resp2)
	assert.True(t, resp2.Diagnostics.HasError())
	assert.False(t, resp2.State.Raw.IsNull(), "a failure other than 404 must not drop the resource from state")
}

func TestWorkItemImportState_rejectsMalformedIDs(t *testing.T) {
	ctrl := gomock.NewController(t)
	r := workItemTestResource(azdosdkmocks.NewMockWorkitemtrackingClient(ctrl))
	for _, id := range []string{"", "only", "p/", "/7", "p/notanumber"} {
		resp := &resource.ImportStateResponse{State: workItemTestState(t, workItemNullModel())}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "import id %q", id)
	}
}

func TestWorkItemImportState_readsTheWorkItem(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	mock.EXPECT().GetWorkItem(gomock.Any(), gomock.Any()).Return(workItemTestResponse(7, 4, "imported"), nil)
	resp := &resource.ImportStateResponse{State: workItemTestState(t, workItemNullModel())}
	workItemTestResource(mock).ImportState(context.Background(), resource.ImportStateRequest{ID: workItemTestProject + "/7"}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got workItemModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "imported", got.Title.ValueString())
	assert.False(t, got.DestroyOnDelete.ValueBool())
	assert.True(t, got.Relation.IsNull())
}

// wit-026
func TestWorkItemDataSource_readsAWorkItemByID(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	rels := []workitemtracking.WorkItemRelation{workItemTestRel("Hyperlink", "https://example.com", map[string]interface{}{"comment": "c"})}
	wi := workItemTestResponse(7, 9, "found")
	wi.Relations = &rels
	mock.EXPECT().GetWorkItem(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetWorkItemArgs) (*workitemtracking.WorkItem, error) {
			assert.Equal(t, 7, *args.Id)
			assert.Equal(t, workItemTestProject, *args.Project)
			return wi, nil
		},
	)

	d := &WorkItemDataSource{client: &client.AggregatedClient{WorkItemTrackingClient: mock, Ctx: context.Background()}}
	var sresp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError())
	require.False(t, sresp.Schema.ValidateImplementation(context.Background()).HasError())

	cfgModel := workItemDataModelFrom(workItemNullModel())
	cfgModel.ID = types.StringValue("7")
	cfgModel.ProjectID = types.StringValue(workItemTestProject)
	empty := tfsdk.State{Schema: sresp.Schema, Raw: tftypes.NewValue(sresp.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, empty.Set(context.Background(), &cfgModel).HasError())

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sresp.Schema, Raw: empty.Raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sresp.Schema, Raw: empty.Raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got workItemDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "found", got.Title.ValueString())
	assert.Equal(t, int64(9), got.Rev.ValueInt64())
	assert.Len(t, got.Relations.Elements(), 1)
	assert.Equal(t, "c@example.com", got.CreatedBy.ValueString())
}

func TestWorkItemDataSource_notFoundIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	status := http.StatusNotFound
	mock.EXPECT().GetWorkItem(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &status})
	d := &WorkItemDataSource{client: &client.AggregatedClient{WorkItemTrackingClient: mock, Ctx: context.Background()}}
	var sresp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	cfgModel := workItemDataModelFrom(workItemNullModel())
	cfgModel.ID = types.StringValue("7")
	cfgModel.ProjectID = types.StringValue(workItemTestProject)
	st := tfsdk.State{Schema: sresp.Schema, Raw: tftypes.NewValue(sresp.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &cfgModel).HasError())
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sresp.Schema, Raw: st.Raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sresp.Schema, Raw: st.Raw}}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestWorkItemSchema_shape(t *testing.T) {
	s := workItemTestResourceSchema(t).Schema
	for _, n := range []string{"assigned_to", "board_column", "board_lane", "board_column_done", "destroy_on_delete"} {
		assert.True(t, s.Attributes[n].IsOptional(), n)
		assert.True(t, s.Attributes[n].IsComputed(), n)
	}
	for _, n := range []string{"relation", "attachment", "bypass_rules", "suppress_notifications"} {
		assert.True(t, s.Attributes[n].IsOptional(), n)
		assert.False(t, s.Attributes[n].IsComputed(), n)
	}
	for _, n := range []string{
		"reason", "created_by", "created_date", "changed_by", "changed_date", "comment_count", "rev",
		"comment_version_ref", "fields", "state_change_date", "revised_date", "authorized_as", "authorized_date",
		"watermark", "team_project", "area_id", "iteration_id",
	} {
		a, ok := s.Attributes[n]
		require.True(t, ok, n)
		assert.True(t, a.IsComputed(), n)
		assert.False(t, a.IsOptional(), n)
	}
}
