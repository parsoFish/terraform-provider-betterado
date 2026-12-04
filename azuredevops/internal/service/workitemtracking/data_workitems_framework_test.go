//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func witItemsTestItem(id int, title string) workitemtracking.WorkItem {
	fields := map[string]interface{}{
		"System.Title":      title,
		"System.Id":         float64(id),
		"System.AssignedTo": map[string]interface{}{"displayName": "Ada"},
		"System.Tags":       nil,
	}
	return workitemtracking.WorkItem{
		Id: witReadIntPtr(id), Rev: witReadIntPtr(2), Url: witReadStrPtr("https://x/wi"), Fields: &fields,
		Relations: &[]workitemtracking.WorkItemRelation{{Rel: witReadStrPtr("System.LinkTypes.Hierarchy-Forward"), Url: witReadStrPtr("https://x/wi/9")}},
	}
}

func witItemsIntSet(vals ...int64) tftypes.Value {
	out := make([]tftypes.Value, 0, len(vals))
	for _, v := range vals {
		out = append(out, witReadIntCfg(v))
	}
	return witReadSetCfg(tftypes.Number, out...)
}

func TestUnitWorkItemsDataSource_IDsReadTheBatchInIDOrder(t *testing.T) {
	mock, agg := witReadMock(t)
	mock.EXPECT().GetWorkItemsBatch(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetWorkItemsBatchArgs) (*[]workitemtracking.WorkItem, error) {
			assert.Nil(t, args.Project, "no project is passed when none is configured")
			assert.Equal(t, []int{3, 7}, *args.WorkItemGetRequest.Ids)
			assert.Equal(t, []string{"System.Id", "System.Title"}, *args.WorkItemGetRequest.Fields)
			assert.Nil(t, args.WorkItemGetRequest.Expand)
			return &[]workitemtracking.WorkItem{witItemsTestItem(7, "seven"), witItemsTestItem(3, "three")}, nil
		},
	)
	ds := witReadConfigured(t, NewWorkItemsDataSource(), agg)

	resp, _ := witReadRun(t, ds, map[string]tftypes.Value{
		"ids":    witItemsIntSet(7, 3),
		"fields": witReadSetCfg(tftypes.String, witReadStrCfg("System.Title"), witReadStrCfg("System.Id")),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model witItemsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, []int64{3, 7}, model.WorkItemIDs)
	require.Len(t, model.WorkItems, 2)
	first := model.WorkItems[0]
	assert.EqualValues(t, 3, first.ID.ValueInt64())
	assert.EqualValues(t, 2, first.Rev.ValueInt64())
	assert.Equal(t, "three", first.Fields["System.Title"])
	assert.Equal(t, "3", first.Fields["System.Id"])
	assert.JSONEq(t, `{"displayName":"Ada"}`, first.Fields["System.AssignedTo"])
	assert.Equal(t, "", first.Fields["System.Tags"])
	require.Len(t, first.Relations, 1)
	assert.Equal(t, "System.LinkTypes.Hierarchy-Forward", first.Relations[0].Rel.ValueString())
	assert.NotEmpty(t, model.ID.ValueString())
}

func TestUnitWorkItemsDataSource_WiqlRunsThenReadsTheResult(t *testing.T) {
	mock, agg := witReadMock(t)
	mock.EXPECT().QueryByWiql(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.QueryByWiqlArgs) (*workitemtracking.WorkItemQueryResult, error) {
			assert.Equal(t, "SELECT [System.Id] FROM WorkItems", *args.Wiql.Query)
			assert.Equal(t, witReadTestProject, *args.Project)
			assert.Equal(t, 10, *args.Top)
			return &workitemtracking.WorkItemQueryResult{WorkItems: &[]workitemtracking.WorkItemReference{{Id: witReadIntPtr(9)}, {Id: witReadIntPtr(4)}}}, nil
		},
	)
	mock.EXPECT().GetWorkItemsBatch(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetWorkItemsBatchArgs) (*[]workitemtracking.WorkItem, error) {
			assert.Equal(t, witReadTestProject, *args.Project)
			assert.Equal(t, []int{9, 4}, *args.WorkItemGetRequest.Ids, "the query's sort order is kept")
			assert.Equal(t, workitemtracking.WorkItemExpandValues.Relations, *args.WorkItemGetRequest.Expand)
			return &[]workitemtracking.WorkItem{witItemsTestItem(4, "four"), witItemsTestItem(9, "nine")}, nil
		},
	)
	ds := witReadConfigured(t, NewWorkItemsDataSource(), agg)

	resp, _ := witReadRun(t, ds, map[string]tftypes.Value{
		"project_id": witReadStrCfg(witReadTestProject),
		"wiql":       witReadStrCfg("SELECT [System.Id] FROM WorkItems"),
		"top":        witReadIntCfg(10),
		"expand":     witReadStrCfg("relations"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model witItemsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, []int64{9, 4}, model.WorkItemIDs)
}

func TestUnitWorkItemsDataSource_QueryIDWithLinksListsEachItemOnce(t *testing.T) {
	mock, agg := witReadMock(t)
	mock.EXPECT().QueryById(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.QueryByIdArgs) (*workitemtracking.WorkItemQueryResult, error) {
			assert.Equal(t, uuid.MustParse(witReadTestQueryID), *args.Id)
			assert.Equal(t, witReadTestProject, *args.Project)
			link := func(s, tg int) workitemtracking.WorkItemLink {
				l := workitemtracking.WorkItemLink{Target: &workitemtracking.WorkItemReference{Id: &tg}}
				if s != 0 {
					l.Source = &workitemtracking.WorkItemReference{Id: &s}
				}
				return l
			}
			return &workitemtracking.WorkItemQueryResult{WorkItemRelations: &[]workitemtracking.WorkItemLink{link(0, 1), link(1, 2), link(1, 3), link(2, 3)}}, nil
		},
	)
	mock.EXPECT().GetWorkItemsBatch(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetWorkItemsBatchArgs) (*[]workitemtracking.WorkItem, error) {
			assert.Equal(t, []int{1, 2, 3}, *args.WorkItemGetRequest.Ids)
			return &[]workitemtracking.WorkItem{witItemsTestItem(1, "a"), witItemsTestItem(2, "b"), witItemsTestItem(3, "c")}, nil
		},
	)
	ds := witReadConfigured(t, NewWorkItemsDataSource(), agg)

	resp, _ := witReadRun(t, ds, map[string]tftypes.Value{
		"project_id": witReadStrCfg(witReadTestProject),
		"query_id":   witReadStrCfg(witReadTestQueryID),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model witItemsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, []int64{1, 2, 3}, model.WorkItemIDs)
}

func TestUnitWorkItemsDataSource_EmptyQueryResultMakesNoBatchCall(t *testing.T) {
	mock, agg := witReadMock(t)
	mock.EXPECT().QueryByWiql(gomock.Any(), gomock.Any()).Return(&workitemtracking.WorkItemQueryResult{}, nil)
	ds := witReadConfigured(t, NewWorkItemsDataSource(), agg)

	resp, _ := witReadRun(t, ds, map[string]tftypes.Value{"wiql": witReadStrCfg("SELECT [System.Id] FROM WorkItems")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model witItemsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.NotNil(t, model.WorkItems)
	assert.Empty(t, model.WorkItems)
	assert.Empty(t, model.WorkItemIDs)
}

func TestUnitWorkItemsDataSource_LargeResultIsFetchedInBatches(t *testing.T) {
	mock, agg := witReadMock(t)
	total := witItemsBatchSize + 5
	refs := make([]workitemtracking.WorkItemReference, 0, total)
	for i := 1; i <= total; i++ {
		refs = append(refs, workitemtracking.WorkItemReference{Id: witReadIntPtr(i)})
	}
	mock.EXPECT().QueryByWiql(gomock.Any(), gomock.Any()).Return(&workitemtracking.WorkItemQueryResult{WorkItems: &refs}, nil)
	mock.EXPECT().GetWorkItemsBatch(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetWorkItemsBatchArgs) (*[]workitemtracking.WorkItem, error) {
			out := []workitemtracking.WorkItem{}
			for _, id := range *args.WorkItemGetRequest.Ids {
				out = append(out, witItemsTestItem(id, "t"))
			}
			assert.LessOrEqual(t, len(out), witItemsBatchSize)
			return &out, nil
		},
	).Times(2)
	ds := witReadConfigured(t, NewWorkItemsDataSource(), agg)

	resp, _ := witReadRun(t, ds, map[string]tftypes.Value{"wiql": witReadStrCfg("SELECT [System.Id] FROM WorkItems")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model witItemsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Len(t, model.WorkItems, total)
}

func TestUnitWorkItemsDataSource_OmittedItemsAreLeftOut(t *testing.T) {
	mock, agg := witReadMock(t)
	mock.EXPECT().GetWorkItemsBatch(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetWorkItemsBatchArgs) (*[]workitemtracking.WorkItem, error) {
			assert.Equal(t, workitemtracking.WorkItemErrorPolicyValues.Omit, *args.WorkItemGetRequest.ErrorPolicy)
			return &[]workitemtracking.WorkItem{witItemsTestItem(1, "a"), {}}, nil
		},
	)
	ds := witReadConfigured(t, NewWorkItemsDataSource(), agg)

	resp, _ := witReadRun(t, ds, map[string]tftypes.Value{
		"ids":          witItemsIntSet(1, 2),
		"error_policy": witReadStrCfg("omit"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model witItemsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, []int64{1}, model.WorkItemIDs)
}

func TestUnitWorkItemsDataSource_ServiceErrorsAreReturned(t *testing.T) {
	t.Run("wiql", func(t *testing.T) {
		mock, agg := witReadMock(t)
		mock.EXPECT().QueryByWiql(gomock.Any(), gomock.Any()).Return(nil, errors.New("bad wiql"))
		ds := witReadConfigured(t, NewWorkItemsDataSource(), agg)
		resp, _ := witReadRun(t, ds, map[string]tftypes.Value{"wiql": witReadStrCfg("nonsense")})
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "bad wiql")
	})
	t.Run("batch 404", func(t *testing.T) {
		mock, agg := witReadMock(t)
		mock.EXPECT().GetWorkItemsBatch(gomock.Any(), gomock.Any()).Return(nil, witReadNotFoundErr())
		ds := witReadConfigured(t, NewWorkItemsDataSource(), agg)
		resp, _ := witReadRun(t, ds, map[string]tftypes.Value{"ids": witItemsIntSet(404)})
		require.True(t, resp.Diagnostics.HasError(), "a missing work item is an error, never an empty result")
	})
}

func TestUnitWorkItemsDataSource_Validation(t *testing.T) {
	ds := NewWorkItemsDataSource()
	project := witReadStrCfg(witReadTestProject)
	wiql := witReadStrCfg("SELECT [System.Id] FROM WorkItems")

	accepted := map[string]map[string]tftypes.Value{
		"ids":         {"ids": witItemsIntSet(1, 2)},
		"wiql":        {"wiql": wiql, "top": witReadIntCfg(20000)},
		"query":       {"project_id": project, "query_id": witReadStrCfg(witReadTestQueryID)},
		"fields":      {"ids": witItemsIntSet(1), "fields": witReadSetCfg(tftypes.String, witReadStrCfg("System.Title"))},
		"expand only": {"ids": witItemsIntSet(1), "expand": witReadStrCfg("all")},
	}
	for name, cfg := range accepted {
		assert.False(t, witReadValidate(t, ds, cfg).HasError(), name)
	}

	rejected := map[string]map[string]tftypes.Value{
		"none selected":        {"project_id": project},
		"ids and wiql":         {"ids": witItemsIntSet(1), "wiql": wiql},
		"wiql and query":       {"wiql": wiql, "query_id": witReadStrCfg(witReadTestQueryID), "project_id": project},
		"query without proj":   {"query_id": witReadStrCfg(witReadTestQueryID)},
		"too many ids":         {"ids": witItemsIntSet(witItemsManyInts(201)...)},
		"id zero":              {"ids": witItemsIntSet(0)},
		"top with ids":         {"ids": witItemsIntSet(1), "top": witReadIntCfg(5)},
		"top over the limit":   {"wiql": wiql, "top": witReadIntCfg(20001)},
		"fields with expand":   {"ids": witItemsIntSet(1), "fields": witReadSetCfg(tftypes.String, witReadStrCfg("a")), "expand": witReadStrCfg("all")},
		"unknown error policy": {"ids": witItemsIntSet(1), "error_policy": witReadStrCfg("ignore")},
		"blank wiql":           {"wiql": witReadStrCfg(" ")},
	}
	for name, cfg := range rejected {
		assert.True(t, witReadValidate(t, ds, cfg).HasError(), name)
	}
}

func witItemsManyInts(n int) []int64 {
	out := make([]int64, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, int64(i))
	}
	return out
}
