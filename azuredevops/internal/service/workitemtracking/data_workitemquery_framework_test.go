//go:build all || data_workitemquery

package workitemtracking

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func wiqDataRead(t *testing.T, mock *azdosdkmocks.MockWorkitemtrackingClient, id, queryPath string) (*datasource.ReadResponse, workItemQueryDataModel) {
	t.Helper()
	d := &WorkItemQueryDataSource{client: &client.AggregatedClient{WorkItemTrackingClient: mock, Ctx: context.Background()}}
	var schemaResp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	cfg := workItemQueryDataModel{
		ID: types.StringNull(), Path: types.StringNull(), ProjectID: types.StringValue(wiqTestProject),
		Name: types.StringNull(), Wiql: types.StringNull(), IsPublic: types.BoolNull(),
		Columns:     types.ListNull(types.StringType),
		SortColumns: types.ListNull(types.ObjectType{AttrTypes: workItemQuerySortColumnAttrTypes}),
		QueryType:   types.StringNull(), RecursionOption: types.StringNull(), FilterOptions: types.StringNull(),
		Clauses: types.StringNull(), LinkClauses: types.StringNull(), SourceClauses: types.StringNull(),
		TargetClauses: types.StringNull(), IsInvalidSyntax: types.BoolNull(), CreatedBy: types.StringNull(),
		CreatedDate: types.StringNull(), LastModifiedBy: types.StringNull(), LastModifiedDate: types.StringNull(),
		LastExecutedBy: types.StringNull(), LastExecutedDate: types.StringNull(),
	}
	if id != "" {
		cfg.ID = types.StringValue(id)
	}
	if queryPath != "" {
		cfg.Path = types.StringValue(queryPath)
	}
	raw := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, raw.Set(context.Background(), cfg).HasError())

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: raw.Raw}}, resp)
	var out workItemQueryDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func TestUnitWorkItemQueryDataSource_ReadsByIdAndByPath(t *testing.T) {
	for name, c := range map[string]struct{ id, path, ref string }{
		"by id":   {id: wiqTestQuery, ref: wiqTestQuery},
		"by path": {path: "Shared Queries/team/q", ref: "Shared Queries/team/q"},
	} {
		t.Run(name, func(t *testing.T) {
			mock := azdosdkmocks.NewMockWorkitemtrackingClient(gomock.NewController(t))
			var args workitemtracking.GetQueryArgs
			mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, a workitemtracking.GetQueryArgs) (*workitemtracking.QueryHierarchyItem, error) {
					args = a
					return wiqAPIQuery("q", wiqTestServer, "Shared Queries/team/q"), nil
				},
			)
			resp, got := wiqDataRead(t, mock, c.id, c.path)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, c.ref, *args.Query)
			assert.Equal(t, wiqTestProject, *args.Project)
			assert.Equal(t, workitemtracking.QueryExpandValues.All, *args.Expand)
			assert.Equal(t, wiqTestQuery, got.ID.ValueString())
			assert.Equal(t, "Shared Queries/team/q", got.Path.ValueString())
			assert.Equal(t, "q", got.Name.ValueString())
			assert.Equal(t, wiqTestServer, got.Wiql.ValueString())
			assert.Equal(t, "flat", got.QueryType.ValueString())
			assert.Equal(t, "Ada", got.CreatedBy.ValueString())
		})
	}
}

func TestUnitWorkItemQueryDataSource_Failures(t *testing.T) {
	t.Run("not found", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWorkitemtrackingClient(gomock.NewController(t))
		mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(nil, wiqHTTPError(http.StatusNotFound))
		resp, _ := wiqDataRead(t, mock, wiqTestQuery, "")
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Work item query not found", resp.Diagnostics.Errors()[0].Summary())
	})
	t.Run("service error", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWorkitemtrackingClient(gomock.NewController(t))
		mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(nil, wiqHTTPError(http.StatusInternalServerError))
		resp, _ := wiqDataRead(t, mock, wiqTestQuery, "")
		require.True(t, resp.Diagnostics.HasError())
	})
	t.Run("a folder is rejected", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWorkitemtrackingClient(gomock.NewController(t))
		q := wiqAPIQuery("f", "", "Shared Queries/f")
		q.IsFolder = converter.Bool(true)
		mock.EXPECT().GetQuery(gomock.Any(), gomock.Any()).Return(q, nil)
		resp, _ := wiqDataRead(t, mock, "", "Shared Queries/f")
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Unexpected query type", resp.Diagnostics.Errors()[0].Summary())
	})
	t.Run("no id and no path", func(t *testing.T) {
		mock := azdosdkmocks.NewMockWorkitemtrackingClient(gomock.NewController(t))
		resp, _ := wiqDataRead(t, mock, "", "")
		require.True(t, resp.Diagnostics.HasError())
	})
	t.Run("unconfigured provider", func(t *testing.T) {
		d := &WorkItemQueryDataSource{}
		resp := &datasource.ReadResponse{}
		d.Read(context.Background(), datasource.ReadRequest{}, resp)
		require.True(t, resp.Diagnostics.HasError())
	})
}
