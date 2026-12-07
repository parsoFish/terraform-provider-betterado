//go:build all || data_source_pipeline

package pipelines

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func pipelineTestDataSchema(t *testing.T) datasource.SchemaResponse {
	t.Helper()
	resp := datasource.SchemaResponse{}
	NewPipelineDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return resp
}

func pipelineTestDataClient(t *testing.T) (*PipelineDataSource, *azdosdkmocks.MockPipelinesClient) {
	t.Helper()
	pipelines := azdosdkmocks.NewMockPipelinesClient(gomock.NewController(t))
	return &PipelineDataSource{client: &client.AggregatedClient{PipelinesClient: pipelines}}, pipelines
}

// pipelineTestDataRead runs Read for a config and returns the response and the resulting state.
func pipelineTestDataRead(t *testing.T, d *PipelineDataSource, values map[string]tftypes.Value) (*datasource.ReadResponse, pipelineDataModel) {
	t.Helper()
	ctx := context.Background()
	s := pipelineTestDataSchema(t).Schema
	config := tfsdk.Config{Schema: s, Raw: pipelineTestRaw(ctx, t, s.Type(), values)}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: pipelineTestRaw(ctx, t, s.Type(), nil)}}
	d.Read(ctx, datasource.ReadRequest{Config: config}, resp)
	var got pipelineDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(ctx, &got).HasError())
	}
	return resp, got
}

func pipelineTestTfString(v string) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }

func pipelineTestTfNumber(v int64) tftypes.Value { return tftypes.NewValue(tftypes.Number, v) }

func TestPipelineDataSource_ReadByID_ExposesTheConfiguration(t *testing.T) {
	d, pipelines := pipelineTestDataClient(t)
	pipelines.EXPECT().GetPipeline(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adoPipelines.GetPipelineArgs) (*adoPipelines.Pipeline, error) {
			assert.Equal(t, 7, *args.PipelineId)
			assert.Nil(t, args.PipelineVersion)
			return pipelineTestResponse(7, "build", `\ci`, 4), nil
		},
	)

	resp, got := pipelineTestDataRead(t, d, map[string]tftypes.Value{
		"project_id":  pipelineTestTfString("proj"),
		"pipeline_id": pipelineTestTfNumber(7),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "7", got.ID.ValueString())
	assert.Equal(t, "build", got.Name.ValueString())
	assert.Equal(t, `\ci`, got.Folder.ValueString())
	assert.Equal(t, "yaml", got.ConfigurationType.ValueString())
	assert.Equal(t, "/azure-pipelines.yml", got.ConfigurationPath.ValueString())
	assert.Equal(t, "11111111-2222-3333-4444-555555555555", got.RepositoryID.ValueString())
	assert.Equal(t, "azureReposGit", got.RepositoryType.ValueString())
	assert.Equal(t, "https://example.invalid/proj/_build/definition?definitionId=7", got.WebURL.ValueString())
	assert.Equal(t, int64(4), got.Revision.ValueInt64())
	assert.True(t, got.PipelineVersion.IsNull())
}

func TestPipelineDataSource_ReadAtVersion(t *testing.T) {
	d, pipelines := pipelineTestDataClient(t)
	pipelines.EXPECT().GetPipeline(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adoPipelines.GetPipelineArgs) (*adoPipelines.Pipeline, error) {
			require.NotNil(t, args.PipelineVersion)
			assert.Equal(t, 2, *args.PipelineVersion)
			return pipelineTestResponse(7, "build", `\ci`, 2), nil
		},
	)

	resp, got := pipelineTestDataRead(t, d, map[string]tftypes.Value{
		"project_id":       pipelineTestTfString("proj"),
		"pipeline_id":      pipelineTestTfNumber(7),
		"pipeline_version": pipelineTestTfNumber(2),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, int64(2), got.PipelineVersion.ValueInt64(), "the configured version is kept")
	assert.Equal(t, int64(2), got.Revision.ValueInt64())
}

func TestPipelineDataSource_ReadNotFoundIsAnError(t *testing.T) {
	d, pipelines := pipelineTestDataClient(t)
	pipelines.EXPECT().GetPipeline(gomock.Any(), gomock.Any()).Return(nil, pipelineTestWrappedError(404, "", "no such pipeline"))

	resp, _ := pipelineTestDataRead(t, d, map[string]tftypes.Value{
		"project_id":  pipelineTestTfString("proj"),
		"pipeline_id": pipelineTestTfNumber(99),
	})
	require.True(t, resp.Diagnostics.HasError(), "a missing pipeline must not produce an empty successful state")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "99")
	assert.True(t, resp.State.Raw.IsNull() || resp.State.Raw.Equal(pipelineTestRaw(context.Background(), t, pipelineTestDataSchema(t).Schema.Type(), nil)), "no state is set")
}

func pipelineTestListed(id int, name, folder string) adoPipelines.Pipeline {
	return adoPipelines.Pipeline{Id: &id, Name: &name, Folder: &folder}
}

func TestPipelineDataSource_ReadByName_PagesThroughTheListing(t *testing.T) {
	d, pipelines := pipelineTestDataClient(t)
	gomock.InOrder(
		pipelines.EXPECT().ListPipelinesPage(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args adoPipelines.ListPipelinesArgs) (*adoPipelines.PipelinePage, error) {
				assert.Nil(t, args.ContinuationToken)
				return &adoPipelines.PipelinePage{
					Value:             []adoPipelines.Pipeline{pipelineTestListed(1, "other", `\`), pipelineTestListed(2, "build", `\ci`)},
					ContinuationToken: "next",
				}, nil
			},
		),
		pipelines.EXPECT().ListPipelinesPage(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args adoPipelines.ListPipelinesArgs) (*adoPipelines.PipelinePage, error) {
				require.NotNil(t, args.ContinuationToken)
				assert.Equal(t, "next", *args.ContinuationToken)
				return &adoPipelines.PipelinePage{Value: []adoPipelines.Pipeline{pipelineTestListed(3, "build", `\release`)}}, nil
			},
		),
	)
	pipelines.EXPECT().GetPipeline(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adoPipelines.GetPipelineArgs) (*adoPipelines.Pipeline, error) {
			assert.Equal(t, 3, *args.PipelineId, "the folder narrows the match to the second page")
			return pipelineTestResponse(3, "build", `\release`, 1), nil
		},
	)

	resp, got := pipelineTestDataRead(t, d, map[string]tftypes.Value{
		"project_id": pipelineTestTfString("proj"),
		"name":       pipelineTestTfString("build"),
		"folder":     pipelineTestTfString("release/"), // spelled differently from the service
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, int64(3), got.PipelineID.ValueInt64())
	assert.Equal(t, "release/", got.Folder.ValueString(), "the configured folder spelling is kept")
}

func TestPipelineDataSource_ReadByName_Errors(t *testing.T) {
	cases := []struct {
		name    string
		listed  []adoPipelines.Pipeline
		folder  tftypes.Value
		wantErr string
	}{
		{"no match", []adoPipelines.Pipeline{pipelineTestListed(1, "other", `\`)}, tftypes.NewValue(tftypes.String, nil), `no pipeline named "build"`},
		{"no match in folder", []adoPipelines.Pipeline{pipelineTestListed(1, "build", `\a`)}, pipelineTestTfString(`\b`), `in folder`},
		{"ambiguous", []adoPipelines.Pipeline{pipelineTestListed(1, "build", `\a`), pipelineTestListed(2, "build", `\b`)}, tftypes.NewValue(tftypes.String, nil), "set folder to choose one"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, pipelines := pipelineTestDataClient(t)
			pipelines.EXPECT().ListPipelinesPage(gomock.Any(), gomock.Any()).Return(&adoPipelines.PipelinePage{Value: tc.listed}, nil)
			resp, _ := pipelineTestDataRead(t, d, map[string]tftypes.Value{
				"project_id": pipelineTestTfString("proj"),
				"name":       pipelineTestTfString("build"),
				"folder":     tc.folder,
			})
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tc.wantErr)
		})
	}
}

func TestPipelineDataSource_ReadByName_ListErrorIsReturned(t *testing.T) {
	d, pipelines := pipelineTestDataClient(t)
	pipelines.EXPECT().ListPipelinesPage(gomock.Any(), gomock.Any()).Return(nil, pipelineTestWrappedError(403, "", "no access"))
	resp, _ := pipelineTestDataRead(t, d, map[string]tftypes.Value{
		"project_id": pipelineTestTfString("proj"),
		"name":       pipelineTestTfString("build"),
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no access")
}

func TestPipelineDataSource_ReadByName_StopsAtThePageBound(t *testing.T) {
	d, pipelines := pipelineTestDataClient(t)
	pipelines.EXPECT().ListPipelinesPage(gomock.Any(), gomock.Any()).
		Return(&adoPipelines.PipelinePage{ContinuationToken: "again"}, nil).Times(pipelineListMaxPages)
	resp, _ := pipelineTestDataRead(t, d, map[string]tftypes.Value{
		"project_id": pipelineTestTfString("proj"),
		"name":       pipelineTestTfString("build"),
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "pages")
}

func TestNormalisePipelineFolder(t *testing.T) {
	for in, want := range map[string]string{
		``:           `\`,
		`\`:          `\`,
		`/`:          `\`,
		`ci`:         `\ci`,
		`\ci`:        `\ci`,
		`\ci\`:       `\ci`,
		`a/b`:        `\a\b`,
		`\a\b\`:      `\a\b`,
		`/a/b/`:      `\a\b`,
		`\tf-acc\x`:  `\tf-acc\x`,
		`tf-acc\x\\`: `\tf-acc\x`,
	} {
		assert.Equal(t, want, normalisePipelineFolder(in), in)
	}
}

// pipelineTestDataIntValidators returns the validators of an int64 attribute of the data source.
func pipelineTestDataAttr(t *testing.T, name string) interface{} {
	t.Helper()
	a, ok := pipelineTestDataSchema(t).Schema.Attributes[name]
	require.True(t, ok, name)
	return a
}

func TestPipelineDataSource_LookupKeysAreValidated(t *testing.T) {
	ctx := context.Background()
	s := pipelineTestDataSchema(t).Schema

	validate := func(t *testing.T, attribute string, values map[string]tftypes.Value) bool {
		t.Helper()
		config := tfsdk.Config{Schema: s, Raw: pipelineTestRaw(ctx, t, s.Type(), values)}
		attrPath := path.Root(attribute)
		switch a := pipelineTestDataAttr(t, attribute).(type) {
		case interface{ Int64Validators() []validator.Int64 }:
			var v types.Int64
			require.False(t, config.GetAttribute(ctx, attrPath, &v).HasError())
			for _, val := range a.Int64Validators() {
				resp := &validator.Int64Response{}
				val.ValidateInt64(ctx, validator.Int64Request{Path: attrPath, PathExpression: attrPath.Expression(), Config: config, ConfigValue: v}, resp)
				if resp.Diagnostics.HasError() {
					return false
				}
			}
		case interface{ StringValidators() []validator.String }:
			var v types.String
			require.False(t, config.GetAttribute(ctx, attrPath, &v).HasError())
			for _, val := range a.StringValidators() {
				resp := &validator.StringResponse{}
				val.ValidateString(ctx, validator.StringRequest{Path: attrPath, PathExpression: attrPath.Expression(), Config: config, ConfigValue: v}, resp)
				if resp.Diagnostics.HasError() {
					return false
				}
			}
		default:
			t.Fatalf("%s carries no validators", attribute)
		}
		return true
	}

	project := pipelineTestTfString("proj")
	assert.True(t, validate(t, "pipeline_id", map[string]tftypes.Value{"project_id": project, "pipeline_id": pipelineTestTfNumber(1)}), "id alone")
	assert.True(t, validate(t, "pipeline_id", map[string]tftypes.Value{"project_id": project, "name": pipelineTestTfString("x")}), "name alone")
	assert.False(t, validate(t, "pipeline_id", map[string]tftypes.Value{"project_id": project, "pipeline_id": pipelineTestTfNumber(1), "name": pipelineTestTfString("x")}), "id and name")
	assert.False(t, validate(t, "pipeline_id", map[string]tftypes.Value{"project_id": project}), "neither")
	assert.True(t, validate(t, "folder", map[string]tftypes.Value{"project_id": project, "name": pipelineTestTfString("x"), "folder": pipelineTestTfString(`\a`)}), "folder with name")
	assert.False(t, validate(t, "folder", map[string]tftypes.Value{"project_id": project, "pipeline_id": pipelineTestTfNumber(1), "folder": pipelineTestTfString(`\a`)}), "folder without name")
	assert.False(t, validate(t, "pipeline_version", map[string]tftypes.Value{"project_id": project, "pipeline_id": pipelineTestTfNumber(1), "pipeline_version": pipelineTestTfNumber(0)}), "version 0")
	assert.True(t, validate(t, "pipeline_version", map[string]tftypes.Value{"project_id": project, "pipeline_id": pipelineTestTfNumber(1), "pipeline_version": pipelineTestTfNumber(1)}), "version 1")
}
