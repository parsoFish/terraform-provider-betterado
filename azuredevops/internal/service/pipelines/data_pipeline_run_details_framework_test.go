//go:build all || pipelines

package pipelines

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

func pipelineRunDetailsConfig(extra map[string]tftypes.Value) map[string]tftypes.Value {
	cfg := map[string]tftypes.Value{
		"project_id":  pipelineAnalysisString("Contoso Web"),
		"pipeline_id": pipelineAnalysisNumber(7),
		"run_id":      pipelineAnalysisNumber(42),
	}
	for k, v := range extra {
		cfg[k] = v
	}
	return cfg
}

func pipelineRunDetailsLog(id int, lines uint64, created time.Time) adoPipelines.Log {
	return adoPipelines.Log{
		Id:            &id,
		LineCount:     &lines,
		CreatedOn:     &azuredevops.Time{Time: created},
		LastChangedOn: &azuredevops.Time{Time: created.Add(time.Minute)},
	}
}

func TestUnitPipelineRunDetails_MetadataAndSchema(t *testing.T) {
	cases := map[string]struct {
		ds       datasource.DataSource
		required []string
		computed []string
	}{
		"betterado_pipeline_run_logs":     {NewPipelineRunLogsDataSource(), []string{"project_id", "pipeline_id", "run_id"}, []string{"id", "logs"}},
		"betterado_pipeline_run_log":      {NewPipelineRunLogDataSource(), []string{"project_id", "pipeline_id", "run_id", "log_id"}, []string{"id", "created_on", "last_changed_on", "line_count"}},
		"betterado_pipeline_run_artifact": {NewPipelineRunArtifactDataSource(), []string{"project_id", "pipeline_id", "run_id", "artifact_name"}, []string{"id", "name"}},
	}
	for typeName, tc := range cases {
		t.Run(typeName, func(t *testing.T) {
			var meta datasource.MetadataResponse
			tc.ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, typeName, meta.TypeName)
			attrs := pipelineAnalysisSchema(t, tc.ds).Schema.Attributes
			for _, name := range tc.required {
				assert.True(t, attrs[name].IsRequired(), name)
			}
			for _, name := range tc.computed {
				assert.True(t, attrs[name].IsComputed(), name)
			}
		})
	}
}

func TestUnitPipelineRunLogs_ReadFlattensLogs(t *testing.T) {
	created := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockPipelinesClient(ctrl)
	mock.EXPECT().ListLogs(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args adoPipelines.ListLogsArgs) (*adoPipelines.LogCollection, error) {
			assert.Equal(t, "Contoso Web", *args.Project)
			assert.Equal(t, 7, *args.PipelineId)
			assert.Equal(t, 42, *args.RunId)
			return &adoPipelines.LogCollection{Logs: &[]adoPipelines.Log{
				pipelineRunDetailsLog(1, 12, created),
				{Id: func() *int { i := 2; return &i }()}, // sparse log: no timestamps, no line count
			}}, nil
		})
	ds := pipelineAnalysisConfigure(t, NewPipelineRunLogsDataSource(), &client.AggregatedClient{PipelinesClient: mock})

	resp := pipelineAnalysisRead(t, ds, pipelineRunDetailsConfig(nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model pipelineRunLogsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "Contoso Web/7/42", model.ID.ValueString())
	require.Len(t, model.Logs.Elements(), 2)
	first, ok := model.Logs.Elements()[0].(types.Object)
	require.True(t, ok)
	assert.Equal(t, types.Int64Value(1), first.Attributes()["id"])
	assert.Equal(t, types.Int64Value(12), first.Attributes()["line_count"])
	assert.Equal(t, types.StringValue("2026-12-04T10:00:00Z"), first.Attributes()["created_on"])
	assert.Equal(t, types.StringValue("2026-12-04T10:01:00Z"), first.Attributes()["last_changed_on"])
	second, ok := model.Logs.Elements()[1].(types.Object)
	require.True(t, ok)
	assert.Equal(t, types.StringValue(""), second.Attributes()["created_on"])
}

// A run that has produced no logs yet yields an empty list rather than null.
func TestUnitPipelineRunLogs_ReadNoLogs(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockPipelinesClient(ctrl)
	mock.EXPECT().ListLogs(gomock.Any(), gomock.Any()).Return(&adoPipelines.LogCollection{}, nil)
	ds := pipelineAnalysisConfigure(t, NewPipelineRunLogsDataSource(), &client.AggregatedClient{PipelinesClient: mock})

	resp := pipelineAnalysisRead(t, ds, pipelineRunDetailsConfig(nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model pipelineRunLogsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.False(t, model.Logs.IsNull())
	assert.Empty(t, model.Logs.Elements())
}

func TestUnitPipelineRunLog_ReadSetsMetadata(t *testing.T) {
	created := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockPipelinesClient(ctrl)
	mock.EXPECT().GetLog(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args adoPipelines.GetLogArgs) (*adoPipelines.Log, error) {
			assert.Equal(t, 3, *args.LogId)
			assert.Equal(t, 42, *args.RunId)
			log := pipelineRunDetailsLog(3, 99, created)
			return &log, nil
		})
	ds := pipelineAnalysisConfigure(t, NewPipelineRunLogDataSource(), &client.AggregatedClient{PipelinesClient: mock})

	resp := pipelineAnalysisRead(t, ds, pipelineRunDetailsConfig(map[string]tftypes.Value{"log_id": pipelineAnalysisNumber(3)}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model pipelineRunLogModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "Contoso Web/7/42/3", model.ID.ValueString())
	assert.Equal(t, int64(99), model.LineCount.ValueInt64())
	assert.Equal(t, "2026-12-04T10:00:00Z", model.CreatedOn.ValueString())
}

func TestUnitPipelineRunLog_LineCountBeyondInt64IsAnError(t *testing.T) {
	_, err := pipelineRunLogFieldsOf(pipelineRunDetailsLog(1, math.MaxUint64, time.Now()))
	assert.Error(t, err)
}

func TestUnitPipelineRunArtifact_ReadSetsName(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockPipelinesClient(ctrl)
	mock.EXPECT().GetArtifact(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args adoPipelines.GetArtifactArgs) (*adoPipelines.Artifact, error) {
			assert.Equal(t, "drop", *args.ArtifactName)
			return &adoPipelines.Artifact{Name: pipelineAnalysisStringPtr("drop")}, nil
		})
	ds := pipelineAnalysisConfigure(t, NewPipelineRunArtifactDataSource(), &client.AggregatedClient{PipelinesClient: mock})

	resp := pipelineAnalysisRead(t, ds, pipelineRunDetailsConfig(map[string]tftypes.Value{"artifact_name": pipelineAnalysisString("drop")}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model pipelineRunArtifactModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "Contoso Web/7/42/drop", model.ID.ValueString())
	assert.Equal(t, "drop", model.Name.ValueString())
}

// A response without a name is an error: the data source would otherwise report an artifact that is not there.
func TestUnitPipelineRunArtifact_ReadWithoutNameIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockPipelinesClient(ctrl)
	mock.EXPECT().GetArtifact(gomock.Any(), gomock.Any()).Return(&adoPipelines.Artifact{}, nil)
	ds := pipelineAnalysisConfigure(t, NewPipelineRunArtifactDataSource(), &client.AggregatedClient{PipelinesClient: mock})

	resp := pipelineAnalysisRead(t, ds, pipelineRunDetailsConfig(map[string]tftypes.Value{"artifact_name": pipelineAnalysisString("drop")}))
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitPipelineRunDetails_ReadErrorIsADiagnostic(t *testing.T) {
	boom := errors.New("ArtifactNotFoundException")
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockPipelinesClient(ctrl)
	mock.EXPECT().ListLogs(gomock.Any(), gomock.Any()).Return(nil, boom)
	mock.EXPECT().GetLog(gomock.Any(), gomock.Any()).Return(nil, boom)
	mock.EXPECT().GetArtifact(gomock.Any(), gomock.Any()).Return(nil, boom)
	agg := &client.AggregatedClient{PipelinesClient: mock}

	cases := map[string]struct {
		ds    datasource.DataSource
		extra map[string]tftypes.Value
	}{
		"logs":     {NewPipelineRunLogsDataSource(), nil},
		"log":      {NewPipelineRunLogDataSource(), map[string]tftypes.Value{"log_id": pipelineAnalysisNumber(1)}},
		"artifact": {NewPipelineRunArtifactDataSource(), map[string]tftypes.Value{"artifact_name": pipelineAnalysisString("nope")}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resp := pipelineAnalysisRead(t, pipelineAnalysisConfigure(t, tc.ds, agg), pipelineRunDetailsConfig(tc.extra))
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "ArtifactNotFoundException")
		})
	}
}

func TestUnitPipelineRunDetails_ReadWithoutClientFails(t *testing.T) {
	cases := map[string]struct {
		ds    datasource.DataSource
		extra map[string]tftypes.Value
	}{
		"logs":     {NewPipelineRunLogsDataSource(), nil},
		"log":      {NewPipelineRunLogDataSource(), map[string]tftypes.Value{"log_id": pipelineAnalysisNumber(1)}},
		"artifact": {NewPipelineRunArtifactDataSource(), map[string]tftypes.Value{"artifact_name": pipelineAnalysisString("a")}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resp := pipelineAnalysisRead(t, tc.ds, pipelineRunDetailsConfig(tc.extra))
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}
