//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func witQueriesTestTree() *[]workitemtracking.QueryHierarchyItem {
	rootID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	childID := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	leafID := uuid.MustParse("00000000-0000-0000-0000-000000000003")
	qt := workitemtracking.QueryTypeValues.Flat
	created := azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	leaf := workitemtracking.QueryHierarchyItem{
		Id: &leafID, Name: witReadStrPtr("Open"), Path: witReadStrPtr("Shared Queries/Folder/Open"),
		IsFolder: witReadBoolPtr(false), IsPublic: witReadBoolPtr(true), QueryType: &qt,
		Wiql:      witReadStrPtr("SELECT [System.Id] FROM WorkItems"),
		CreatedBy: &workitemtracking.IdentityReference{DisplayName: witReadStrPtr("Ada")}, CreatedDate: &created,
	}
	child := workitemtracking.QueryHierarchyItem{
		Id: &childID, Name: witReadStrPtr("Folder"), Path: witReadStrPtr("Shared Queries/Folder"),
		IsFolder: witReadBoolPtr(true), HasChildren: witReadBoolPtr(true),
		Children: &[]workitemtracking.QueryHierarchyItem{leaf},
	}
	root := workitemtracking.QueryHierarchyItem{
		Id: &rootID, Name: witReadStrPtr("Shared Queries"), Path: witReadStrPtr("Shared Queries"),
		IsFolder: witReadBoolPtr(true), HasChildren: witReadBoolPtr(true),
		Children: &[]workitemtracking.QueryHierarchyItem{child},
	}
	return &[]workitemtracking.QueryHierarchyItem{root}
}

func TestUnitWorkItemQueriesDataSource_HierarchyIsFlattenedDepthFirst(t *testing.T) {
	mock, agg := witReadMock(t)
	mock.EXPECT().GetQueries(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetQueriesArgs) (*[]workitemtracking.QueryHierarchyItem, error) {
			assert.Equal(t, witReadTestProject, *args.Project)
			assert.Equal(t, 1, *args.Depth, "depth defaults to 1")
			assert.Equal(t, workitemtracking.QueryExpandValues.Wiql, *args.Expand, "wiql is expanded by default")
			assert.False(t, *args.IncludeDeleted)
			return witQueriesTestTree(), nil
		},
	)
	ds := witReadConfigured(t, NewWorkItemQueriesDataSource(), agg)

	resp, _ := witReadRun(t, ds, map[string]tftypes.Value{"project_id": witReadStrCfg(witReadTestProject)})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model witQueriesModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	require.Len(t, model.Queries, 3)
	assert.Equal(t, "Shared Queries", model.Queries[0].Path.ValueString())
	assert.Equal(t, "Shared Queries/Folder", model.Queries[1].Path.ValueString())
	leaf := model.Queries[2]
	assert.Equal(t, "Shared Queries/Folder/Open", leaf.Path.ValueString())
	assert.False(t, leaf.IsFolder.ValueBool())
	assert.True(t, leaf.IsPublic.ValueBool())
	assert.Equal(t, "flat", leaf.QueryType.ValueString())
	assert.Equal(t, "SELECT [System.Id] FROM WorkItems", leaf.Wiql.ValueString())
	assert.Equal(t, "Ada", leaf.CreatedBy.ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", leaf.CreatedDate.ValueString())
	assert.Equal(t, "", leaf.LastModifiedBy.ValueString())
	assert.NotEmpty(t, model.ID.ValueString())
}

func TestUnitWorkItemQueriesDataSource_DepthExpandAndDeletedArePassed(t *testing.T) {
	mock, agg := witReadMock(t)
	mock.EXPECT().GetQueries(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetQueriesArgs) (*[]workitemtracking.QueryHierarchyItem, error) {
			assert.Equal(t, 0, *args.Depth)
			assert.Equal(t, workitemtracking.QueryExpandValues.None, *args.Expand)
			assert.True(t, *args.IncludeDeleted)
			return &[]workitemtracking.QueryHierarchyItem{}, nil
		},
	)
	ds := witReadConfigured(t, NewWorkItemQueriesDataSource(), agg)

	resp, _ := witReadRun(t, ds, map[string]tftypes.Value{
		"project_id":      witReadStrCfg(witReadTestProject),
		"depth":           witReadIntCfg(0),
		"expand":          witReadStrCfg("none"),
		"include_deleted": tftypes.NewValue(tftypes.Bool, true),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model witQueriesModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.NotNil(t, model.Queries)
	assert.Empty(t, model.Queries)
}

func TestUnitWorkItemQueriesDataSource_NameFilterSearches(t *testing.T) {
	mock, agg := witReadMock(t)
	mock.EXPECT().SearchQueries(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.SearchQueriesArgs) (*workitemtracking.QueryHierarchyItemsResult, error) {
			assert.Equal(t, "Open", *args.Filter)
			assert.Equal(t, 5, *args.Top)
			return &workitemtracking.QueryHierarchyItemsResult{Value: witQueriesTestTree()}, nil
		},
	)
	ds := witReadConfigured(t, NewWorkItemQueriesDataSource(), agg)

	resp, _ := witReadRun(t, ds, map[string]tftypes.Value{
		"project_id":  witReadStrCfg(witReadTestProject),
		"name_filter": witReadStrCfg("Open"),
		"top":         witReadIntCfg(5),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model witQueriesModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Len(t, model.Queries, 3)
}

func TestUnitWorkItemQueriesDataSource_IDsReadTheBatch(t *testing.T) {
	mock, agg := witReadMock(t)
	mock.EXPECT().GetQueriesBatch(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetQueriesBatchArgs) (*[]workitemtracking.QueryHierarchyItem, error) {
			assert.Equal(t, witReadTestProject, *args.Project)
			assert.Equal(t, []uuid.UUID{uuid.MustParse(witReadTestQueryID)}, *args.QueryGetRequest.Ids)
			assert.Equal(t, workitemtracking.QueryErrorPolicyValues.Fail, *args.QueryGetRequest.ErrorPolicy)
			return &[]workitemtracking.QueryHierarchyItem{{Id: &[]uuid.UUID{uuid.MustParse(witReadTestQueryID)}[0], Name: witReadStrPtr("Q")}}, nil
		},
	)
	ds := witReadConfigured(t, NewWorkItemQueriesDataSource(), agg)

	resp, _ := witReadRun(t, ds, map[string]tftypes.Value{
		"project_id": witReadStrCfg(witReadTestProject),
		"ids":        witReadSetCfg(tftypes.String, witReadStrCfg(witReadTestQueryID)),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model witQueriesModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	require.Len(t, model.Queries, 1)
	assert.Equal(t, witReadTestQueryID, model.Queries[0].ID.ValueString())
	assert.Equal(t, "Q", model.Queries[0].Name.ValueString())
}

func TestUnitWorkItemQueriesDataSource_ServiceErrorIsReturned(t *testing.T) {
	mock, agg := witReadMock(t)
	mock.EXPECT().GetQueries(gomock.Any(), gomock.Any()).Return(nil, witReadNotFoundErr())
	ds := witReadConfigured(t, NewWorkItemQueriesDataSource(), agg)

	resp, _ := witReadRun(t, ds, map[string]tftypes.Value{"project_id": witReadStrCfg(witReadTestProject)})
	require.True(t, resp.Diagnostics.HasError(), "a 404 is an error for a data source, never an empty list")
}

func TestUnitWorkItemQueriesDataSource_InvalidIDIsRejected(t *testing.T) {
	_, err := witQueriesParseIDs(context.Background(), setOfStrings(t, "not-a-uuid"))
	require.Error(t, err)
}

func TestUnitWorkItemQueriesDataSource_Validation(t *testing.T) {
	ds := NewWorkItemQueriesDataSource()
	ids := witReadSetCfg(tftypes.String, witReadStrCfg(witReadTestQueryID))
	project := witReadStrCfg(witReadTestProject)

	accepted := map[string]map[string]tftypes.Value{
		"project only":    {"project_id": project},
		"depth 2":         {"project_id": project, "depth": witReadIntCfg(2)},
		"search with top": {"project_id": project, "name_filter": witReadStrCfg("x"), "top": witReadIntCfg(200)},
		"ids":             {"project_id": project, "ids": ids},
		"expand all":      {"project_id": project, "expand": witReadStrCfg("all")},
	}
	for name, cfg := range accepted {
		assert.False(t, witReadValidate(t, ds, cfg).HasError(), name)
	}

	rejected := map[string]map[string]tftypes.Value{
		"project not a uuid":    {"project_id": witReadStrCfg("demo")},
		"depth 3":               {"project_id": project, "depth": witReadIntCfg(3)},
		"depth with filter":     {"project_id": project, "depth": witReadIntCfg(1), "name_filter": witReadStrCfg("x")},
		"top 201":               {"project_id": project, "name_filter": witReadStrCfg("x"), "top": witReadIntCfg(201)},
		"top without filter":    {"project_id": project, "top": witReadIntCfg(5)},
		"filter with ids":       {"project_id": project, "name_filter": witReadStrCfg("x"), "ids": ids},
		"blank filter":          {"project_id": project, "name_filter": witReadStrCfg("  ")},
		"deleted with ids":      {"project_id": project, "include_deleted": tftypes.NewValue(tftypes.Bool, true), "ids": ids},
		"unknown expand":        {"project_id": project, "expand": witReadStrCfg("everything")},
		"id that is not a uuid": {"project_id": project, "ids": witReadSetCfg(tftypes.String, witReadStrCfg("nope"))},
		"empty ids":             {"project_id": project, "ids": witReadSetCfg(tftypes.String)},
	}
	for name, cfg := range rejected {
		assert.True(t, witReadValidate(t, ds, cfg).HasError(), name)
	}
}
