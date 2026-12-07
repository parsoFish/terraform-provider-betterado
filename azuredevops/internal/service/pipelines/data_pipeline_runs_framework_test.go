//go:build all || pipelines

package pipelines

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func pipelineRunsDSRun(id int, name string, state adoPipelines.RunState, result *adoPipelines.RunResult, created, finished *time.Time) adoPipelines.Run {
	run := adoPipelines.Run{Id: converter.Int(id), Name: converter.String(name), State: &state, Result: result}
	if created != nil {
		run.CreatedDate = &azuredevops.Time{Time: *created}
	}
	if finished != nil {
		run.FinishedDate = &azuredevops.Time{Time: *finished}
	}
	return run
}

func pipelineRunsDSSchema(t *testing.T) datasource.SchemaResponse {
	t.Helper()
	resp := datasource.SchemaResponse{}
	NewPipelineRunsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp
}

func pipelineRunsDSRead(t *testing.T, ds *PipelineRunsDataSource, project string, pipelineID int64) datasource.ReadResponse {
	t.Helper()
	sch := pipelineRunsDSSchema(t).Schema
	objType := sch.Type().TerraformType(context.Background())
	vals := map[string]tftypes.Value{}
	for k, typ := range objType.(tftypes.Object).AttributeTypes {
		vals[k] = tftypes.NewValue(typ, nil)
	}
	vals["project_id"] = tftypes.NewValue(tftypes.String, project)
	vals["pipeline_id"] = tftypes.NewValue(tftypes.Number, pipelineID)
	cfg := tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(objType, vals)}
	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: cfg}, &resp)
	return resp
}

func pipelineRunsDSClient(t *testing.T) (*client.AggregatedClient, *azdosdkmocks.MockPipelinesClient) {
	t.Helper()
	m := azdosdkmocks.NewMockPipelinesClient(gomock.NewController(t))
	return &client.AggregatedClient{PipelinesClient: m, Ctx: context.Background()}, m
}

func TestPipelineRunsDataSource_Metadata(t *testing.T) {
	t.Parallel()
	resp := &datasource.MetadataResponse{}
	NewPipelineRunsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, resp)
	assert.Equal(t, "betterado_pipeline_runs", resp.TypeName)
}

func TestPipelineRunsDataSource_Schema(t *testing.T) {
	t.Parallel()
	resp := pipelineRunsDSSchema(t)
	assert.True(t, resp.Schema.Attributes["project_id"].IsRequired())
	assert.True(t, resp.Schema.Attributes["pipeline_id"].IsRequired())
	assert.True(t, resp.Schema.Attributes["id"].IsComputed())
	assert.True(t, resp.Schema.Attributes["runs"].IsComputed())
}

func TestFlattenPipelineRunsItems_MapsEveryFieldAndKeepsServerOrder(t *testing.T) {
	t.Parallel()
	created := time.Date(2026, 7, 3, 6, 51, 43, 0, time.UTC)
	finished := created.Add(19 * time.Second)
	succeeded := adoPipelines.RunResultValues.Succeeded
	got := flattenPipelineRunsItems([]adoPipelines.Run{
		pipelineRunsDSRun(129, "20260703.1", adoPipelines.RunStateValues.Completed, &succeeded, &created, &finished),
		pipelineRunsDSRun(130, "20260703.2", adoPipelines.RunStateValues.InProgress, nil, &created, nil),
		{},
	})
	require.Len(t, got, 3)
	assert.Equal(t, int64(129), got[0].ID.ValueInt64())
	assert.Equal(t, "20260703.1", got[0].Name.ValueString())
	assert.Equal(t, "completed", got[0].State.ValueString())
	assert.Equal(t, "succeeded", got[0].Result.ValueString())
	assert.Equal(t, "2026-07-03T06:51:43Z", got[0].CreatedDate.ValueString())
	assert.Equal(t, "2026-07-03T06:52:02Z", got[0].FinishedDate.ValueString())
	assert.Equal(t, int64(130), got[1].ID.ValueInt64())
	assert.Equal(t, "inProgress", got[1].State.ValueString())
	assert.Equal(t, "", got[1].Result.ValueString(), "a run that has not finished has no result")
	assert.Equal(t, "", got[1].FinishedDate.ValueString())
	assert.Equal(t, "", got[2].Name.ValueString())
	assert.Equal(t, "", got[2].CreatedDate.ValueString())
}

func TestPipelineRunsDataSource_ReadSetsState(t *testing.T) {
	t.Parallel()
	agg, m := pipelineRunsDSClient(t)
	created := time.Date(2026, 7, 3, 6, 51, 43, 0, time.UTC)
	failed := adoPipelines.RunResultValues.Failed
	runs := []adoPipelines.Run{pipelineRunsDSRun(5, "r5", adoPipelines.RunStateValues.Completed, &failed, &created, &created)}
	m.EXPECT().ListRuns(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a adoPipelines.ListRunsArgs) (*[]adoPipelines.Run, error) {
		assert.Equal(t, "proj", *a.Project)
		assert.Equal(t, 42, *a.PipelineId)
		return &runs, nil
	})

	resp := pipelineRunsDSRead(t, &PipelineRunsDataSource{client: agg}, "proj", 42)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model pipelineRunsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "proj/42", model.ID.ValueString())
	assert.Equal(t, int64(42), model.PipelineID.ValueInt64())
	require.Len(t, model.Runs, 1)
	assert.Equal(t, "failed", model.Runs[0].Result.ValueString())
}

func TestPipelineRunsDataSource_ReadNoRunsGivesEmptyList(t *testing.T) {
	t.Parallel()
	agg, m := pipelineRunsDSClient(t)
	m.EXPECT().ListRuns(gomock.Any(), gomock.Any()).Return(&[]adoPipelines.Run{}, nil)
	resp := pipelineRunsDSRead(t, &PipelineRunsDataSource{client: agg}, "proj", 42)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model pipelineRunsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.NotNil(t, model.Runs)
	assert.Empty(t, model.Runs)
}

func TestPipelineRunsDataSource_ReadNilResultGivesEmptyList(t *testing.T) {
	t.Parallel()
	agg, m := pipelineRunsDSClient(t)
	m.EXPECT().ListRuns(gomock.Any(), gomock.Any()).Return(nil, nil)
	resp := pipelineRunsDSRead(t, &PipelineRunsDataSource{client: agg}, "proj", 42)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestPipelineRunsDataSource_ReadSurfacesAnApiError(t *testing.T) {
	t.Parallel()
	agg, m := pipelineRunsDSClient(t)
	m.EXPECT().ListRuns(gomock.Any(), gomock.Any()).Return(nil, errors.New("pipeline 42 does not exist"))
	resp := pipelineRunsDSRead(t, &PipelineRunsDataSource{client: agg}, "proj", 42)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "pipeline 42 does not exist")
}

func TestPipelineRunsDataSource_ReadWithoutClientFails(t *testing.T) {
	t.Parallel()
	resp := pipelineRunsDSRead(t, &PipelineRunsDataSource{}, "proj", 42)
	require.True(t, resp.Diagnostics.HasError())
}
