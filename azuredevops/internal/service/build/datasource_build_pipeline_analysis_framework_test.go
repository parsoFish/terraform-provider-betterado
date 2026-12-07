//go:build all || build

package build

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func build05AnalysisConfig() *buildPipelineAnalysisModel {
	return &buildPipelineAnalysisModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"), BuildID: types.Int64Value(7),
		AnalysisJSON: types.StringNull(), AnalysisResult: types.StringNull(),
	}
}

func build05AnalysisRead(t *testing.T, f *build05ExtrasFake) (buildPipelineAnalysisModel, []string) {
	t.Helper()
	resp := build05DataSourceRead(t, &BuildPipelineAnalysisDataSource{client: build05NodesClient(f)}, build05AnalysisConfig())
	var errs []string
	for _, e := range resp.Diagnostics.Errors() {
		errs = append(errs, e.Summary()+": "+e.Detail())
	}
	var out buildPipelineAnalysisModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return out, errs
}

func TestBuildPipelineAnalysis_SchemaAndMetadata(t *testing.T) {
	t.Parallel()
	s := build05Schema(t, NewBuildPipelineAnalysisDataSource())
	for _, name := range []string{"project_id", "build_id"} {
		assert.True(t, s.Attributes[name].IsRequired())
	}
	for _, name := range []string{"analysis_json", "analysis_result_json"} {
		assert.True(t, s.Attributes[name].IsComputed())
	}
	var resp datasource.MetadataResponse
	NewBuildPipelineAnalysisDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_build_pipeline_analysis", resp.TypeName)
}

func TestBuildPipelineAnalysis_ReadReturnsBothBodies(t *testing.T) {
	t.Parallel()
	f := &build05ExtrasFake{analysis: `{"a":1}`, result: `{"r":2}`}
	out, errs := build05AnalysisRead(t, f)
	require.Empty(t, errs)
	assert.Equal(t, "proj/7", out.ID.ValueString())
	assert.Equal(t, `{"a":1}`, out.AnalysisJSON.ValueString())
	assert.Equal(t, `{"r":2}`, out.AnalysisResult.ValueString())
	assert.Equal(t, 7, *f.gotAnalysis.BuildID)
}

func TestBuildPipelineAnalysis_OneRouteMissingReadsNull(t *testing.T) {
	t.Parallel()
	out, errs := build05AnalysisRead(t, &build05ExtrasFake{analysis: `{"a":1}`, resultErr: build05NotFound()})
	require.Empty(t, errs)
	assert.Equal(t, `{"a":1}`, out.AnalysisJSON.ValueString())
	assert.True(t, out.AnalysisResult.IsNull())

	out, errs = build05AnalysisRead(t, &build05ExtrasFake{analysisErr: build05NotFound(), result: `{"r":2}`})
	require.Empty(t, errs)
	assert.True(t, out.AnalysisJSON.IsNull())
	assert.Equal(t, `{"r":2}`, out.AnalysisResult.ValueString())
}

func TestBuildPipelineAnalysis_BothMissingIsAnError(t *testing.T) {
	t.Parallel()
	_, errs := build05AnalysisRead(t, &build05ExtrasFake{analysisErr: build05NotFound(), resultErr: build05NotFound()})
	require.Len(t, errs, 1)
	assert.Contains(t, errs[0], "Pipeline analysis not available")
}

func TestBuildPipelineAnalysis_OtherErrorIsReturned(t *testing.T) {
	t.Parallel()
	_, errs := build05AnalysisRead(t, &build05ExtrasFake{analysis: "{}", resultErr: build05Err(500, "Boom", "boom")})
	require.Len(t, errs, 1)
	assert.Contains(t, errs[0], "Error reading the pipeline analysis")
}
