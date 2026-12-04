//go:build all || pipelines

package pipelines

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	schemavalidator "github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/cix"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelinestemplates"
)

const pipelineAnalysisTestConnection = "11111111-2222-3333-4444-555555555555"

func pipelineAnalysisSourceConfig(branch string) map[string]tftypes.Value {
	cfg := map[string]tftypes.Value{
		"project_id":      pipelineAnalysisString("Contoso Web"),
		"repository_type": pipelineAnalysisString("TfsGit"),
		"repository_id":   pipelineAnalysisString("repo-1"),
	}
	if branch != "" {
		cfg["branch"] = pipelineAnalysisString(branch)
	}
	return cfg
}

func TestUnitPipelineRepositoryAnalysis_Metadata(t *testing.T) {
	for typeName, ds := range map[string]datasource.DataSource{
		"betterado_pipeline_detected_build_frameworks": NewPipelineDetectedBuildFrameworksDataSource(),
		"betterado_pipeline_repository_configurations": NewPipelineRepositoryConfigurationsDataSource(),
		"betterado_pipeline_recommended_templates":     NewPipelineRecommendedTemplatesDataSource(),
	} {
		var resp datasource.MetadataResponse
		ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		assert.Equal(t, typeName, resp.TypeName)
	}
}

// The service refuses a configurations request without a branch, so only there is branch required.
func TestUnitPipelineRepositoryAnalysis_SchemaInputs(t *testing.T) {
	cases := map[string]struct {
		ds             datasource.DataSource
		branchRequired bool
		computed       []string
	}{
		"detected":       {NewPipelineDetectedBuildFrameworksDataSource(), false, []string{"id", "frameworks"}},
		"configurations": {NewPipelineRepositoryConfigurationsDataSource(), true, []string{"id", "configurations"}},
		"templates":      {NewPipelineRecommendedTemplatesDataSource(), false, []string{"id", "templates"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			attrs := pipelineAnalysisSchema(t, tc.ds).Schema.Attributes
			for _, required := range []string{"project_id", "repository_type", "repository_id"} {
				assert.True(t, attrs[required].IsRequired(), required)
			}
			assert.Equal(t, tc.branchRequired, attrs["branch"].IsRequired())
			assert.Equal(t, !tc.branchRequired, attrs["branch"].IsOptional())
			assert.True(t, attrs["service_connection_id"].IsOptional())
			for _, computed := range tc.computed {
				assert.True(t, attrs[computed].IsComputed(), computed)
			}
		})
	}
}

func TestUnitPipelineAnalysisUUIDValidator(t *testing.T) {
	for value, valid := range map[string]bool{pipelineAnalysisTestConnection: true, "not-a-guid": false, "": false} {
		resp := &schemavalidator.StringResponse{}
		pipelineAnalysisUUIDValidator{}.ValidateString(context.Background(),
			schemavalidator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
		assert.Equal(t, !valid, resp.Diagnostics.HasError(), "value %q", value)
	}
	resp := &schemavalidator.StringResponse{}
	pipelineAnalysisUUIDValidator{}.ValidateString(context.Background(), schemavalidator.StringRequest{ConfigValue: types.StringNull()}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "a null value is not validated")
}

func TestUnitPipelineDetectedBuildFrameworks_ReadFlattensFrameworks(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockCixClient(ctrl)
	mock.EXPECT().GetDetectedBuildFrameworks(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args cix.GetDetectedBuildFrameworksArgs) (*[]cix.DetectedBuildFramework, error) {
			assert.Equal(t, "Contoso Web", *args.Project)
			assert.Equal(t, "TfsGit", *args.RepositoryType)
			assert.Equal(t, "repo-1", *args.RepositoryId)
			assert.Equal(t, "main", *args.Branch)
			assert.Equal(t, cix.BuildFrameworkDetectionTypeValues.Full, *args.DetectionType)
			assert.Equal(t, pipelineAnalysisTestConnection, args.ServiceConnectionId.String())
			return &[]cix.DetectedBuildFramework{
				{
					Id:       pipelineAnalysisStringPtr("node"),
					Version:  pipelineAnalysisStringPtr("20"),
					Settings: &map[string]string{"packageManager": "npm"},
					BuildTargets: &[]cix.DetectedBuildTarget{
						{Type: pipelineAnalysisStringPtr("npm"), Path: pipelineAnalysisStringPtr("/package.json"), Settings: &map[string]string{"k": "v"}},
						{}, // sparse target: must not panic
					},
				},
				{Id: pipelineAnalysisStringPtr("dotnet")}, // sparse framework
			}, nil
		})
	ds := pipelineAnalysisConfigure(t, NewPipelineDetectedBuildFrameworksDataSource(), &client.AggregatedClient{CixClient: mock})

	cfg := pipelineAnalysisSourceConfig("main")
	cfg["detection_type"] = pipelineAnalysisString("full")
	cfg["service_connection_id"] = pipelineAnalysisString(pipelineAnalysisTestConnection)
	resp := pipelineAnalysisRead(t, ds, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model pipelineDetectedBuildFrameworksModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "Contoso Web/detectedbuildframeworks/TfsGit/repo-1/main", model.ID.ValueString())
	require.Len(t, model.Frameworks.Elements(), 2)

	first, ok := model.Frameworks.Elements()[0].(types.Object)
	require.True(t, ok)
	attrs := first.Attributes()
	assert.Equal(t, types.StringValue("node"), attrs["id"])
	assert.Equal(t, types.StringValue("20"), attrs["version"])
	targets, ok := attrs["build_targets"].(types.List)
	require.True(t, ok)
	require.Len(t, targets.Elements(), 2)
	target, ok := targets.Elements()[0].(types.Object)
	require.True(t, ok)
	assert.Equal(t, types.StringValue("/package.json"), target.Attributes()["path"])

	second, ok := model.Frameworks.Elements()[1].(types.Object)
	require.True(t, ok)
	assert.Equal(t, types.StringValue(""), second.Attributes()["version"])
}

// A repository with no recognisable files returns an empty collection: an empty list, not null.
func TestUnitPipelineDetectedBuildFrameworks_ReadEmpty(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockCixClient(ctrl)
	mock.EXPECT().GetDetectedBuildFrameworks(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args cix.GetDetectedBuildFrameworksArgs) (*[]cix.DetectedBuildFramework, error) {
			assert.Nil(t, args.Branch, "an unset branch is not sent")
			assert.Nil(t, args.DetectionType)
			assert.Nil(t, args.ServiceConnectionId)
			return &[]cix.DetectedBuildFramework{}, nil
		})
	ds := pipelineAnalysisConfigure(t, NewPipelineDetectedBuildFrameworksDataSource(), &client.AggregatedClient{CixClient: mock})

	resp := pipelineAnalysisRead(t, ds, pipelineAnalysisSourceConfig(""))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model pipelineDetectedBuildFrameworksModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.False(t, model.Frameworks.IsNull())
	assert.Empty(t, model.Frameworks.Elements())
}

func TestUnitPipelineRepositoryConfigurations_ReadFlattensFiles(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockCixClient(ctrl)
	mock.EXPECT().GetConfigurations(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args cix.GetConfigurationsArgs) (*[]cix.ConfigurationFile, error) {
			assert.Equal(t, "main", *args.Branch)
			assert.Equal(t, "repo-1", *args.RepositoryId)
			return &[]cix.ConfigurationFile{
				{Path: pipelineAnalysisStringPtr("/azure-pipelines.yml"), Content: pipelineAnalysisStringPtr("trigger: none\n"), IsBase64Encoded: pipelineAnalysisBoolPtr(false)},
				{Path: pipelineAnalysisStringPtr("/other.yml"), Content: pipelineAnalysisStringPtr("dHJpZ2dlcg=="), IsBase64Encoded: pipelineAnalysisBoolPtr(true)},
				{}, // sparse file
			}, nil
		})
	ds := pipelineAnalysisConfigure(t, NewPipelineRepositoryConfigurationsDataSource(), &client.AggregatedClient{CixClient: mock})

	resp := pipelineAnalysisRead(t, ds, pipelineAnalysisSourceConfig("main"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model pipelineRepositoryConfigurationsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "Contoso Web/configurations/TfsGit/repo-1/main", model.ID.ValueString())
	require.Len(t, model.Configurations.Elements(), 3)
	second, ok := model.Configurations.Elements()[1].(types.Object)
	require.True(t, ok)
	assert.Equal(t, types.BoolValue(true), second.Attributes()["is_base64_encoded"])
	assert.Equal(t, types.StringValue("dHJpZ2dlcg=="), second.Attributes()["content"])
	third, ok := model.Configurations.Elements()[2].(types.Object)
	require.True(t, ok)
	assert.Equal(t, types.BoolValue(false), third.Attributes()["is_base64_encoded"])
}

func TestUnitPipelineRecommendedTemplates_ReadFlattensTemplates(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockPipelinestemplatesClient(ctrl)
	mock.EXPECT().GetRecommendedTemplates(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args pipelinestemplates.GetRecommendedTemplatesArgs) (*[]pipelinestemplates.RecommendedTemplate, error) {
			assert.Equal(t, "repo-1", *args.RepositoryID)
			return &[]pipelinestemplates.RecommendedTemplate{
				{ID: pipelineAnalysisStringPtr("nodejs"), Name: pipelineAnalysisStringPtr("Node.js"), Description: pipelineAnalysisStringPtr("Build a Node.js project"), JSON: `{"id":"nodejs"}`},
				{JSON: `{"x":1}`}, // a template with none of the well-known fields
			}, nil
		})
	ds := pipelineAnalysisConfigure(t, NewPipelineRecommendedTemplatesDataSource(), &client.AggregatedClient{PipelinesTemplatesClient: mock})

	resp := pipelineAnalysisRead(t, ds, pipelineAnalysisSourceConfig("main"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model pipelineRecommendedTemplatesModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	require.Len(t, model.Templates.Elements(), 2)
	first, ok := model.Templates.Elements()[0].(types.Object)
	require.True(t, ok)
	assert.Equal(t, types.StringValue("Node.js"), first.Attributes()["name"])
	assert.Equal(t, types.StringValue(`{"id":"nodejs"}`), first.Attributes()["json"])
	second, ok := model.Templates.Elements()[1].(types.Object)
	require.True(t, ok)
	assert.Equal(t, types.StringValue(""), second.Attributes()["name"])
}

// An API failure, a 404 included, is returned as a diagnostic by every analysis data source: nothing is
// "gone" for a read-only analysis, and nothing is swallowed.
func TestUnitPipelineRepositoryAnalysis_ReadErrorIsADiagnostic(t *testing.T) {
	boom := errors.New("service says no")
	ctrl := gomock.NewController(t)
	cixMock := azdosdkmocks.NewMockCixClient(ctrl)
	cixMock.EXPECT().GetDetectedBuildFrameworks(gomock.Any(), gomock.Any()).Return(nil, boom)
	cixMock.EXPECT().GetConfigurations(gomock.Any(), gomock.Any()).Return(nil, boom)
	templatesMock := azdosdkmocks.NewMockPipelinestemplatesClient(ctrl)
	templatesMock.EXPECT().GetRecommendedTemplates(gomock.Any(), gomock.Any()).Return(nil, boom)
	agg := &client.AggregatedClient{CixClient: cixMock, PipelinesTemplatesClient: templatesMock}

	for name, ds := range map[string]datasource.DataSource{
		"detected":       NewPipelineDetectedBuildFrameworksDataSource(),
		"configurations": NewPipelineRepositoryConfigurationsDataSource(),
		"templates":      NewPipelineRecommendedTemplatesDataSource(),
	} {
		t.Run(name, func(t *testing.T) {
			resp := pipelineAnalysisRead(t, pipelineAnalysisConfigure(t, ds, agg), pipelineAnalysisSourceConfig("main"))
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "service says no")
		})
	}
}

func TestUnitPipelineRepositoryAnalysis_ReadWithoutClientFails(t *testing.T) {
	for _, ds := range []datasource.DataSource{
		NewPipelineDetectedBuildFrameworksDataSource(),
		NewPipelineRepositoryConfigurationsDataSource(),
		NewPipelineRecommendedTemplatesDataSource(),
	} {
		resp := pipelineAnalysisRead(t, ds, pipelineAnalysisSourceConfig("main"))
		assert.True(t, resp.Diagnostics.HasError())
	}
}

func TestUnitPipelineRepositorySourceFrom(t *testing.T) {
	source, err := pipelineRepositorySourceFrom(types.StringValue("p"), types.StringValue("TfsGit"), types.StringValue("r"), types.StringNull(), types.StringNull())
	require.NoError(t, err)
	assert.Nil(t, source.Branch)
	assert.Nil(t, source.ServiceConnectionID)

	source, err = pipelineRepositorySourceFrom(types.StringValue("p"), types.StringValue("GitHub"), types.StringValue("o/r"), types.StringValue("dev"), types.StringValue(pipelineAnalysisTestConnection))
	require.NoError(t, err)
	assert.Equal(t, "dev", *source.Branch)
	assert.Equal(t, uuid.MustParse(pipelineAnalysisTestConnection), *source.ServiceConnectionID)

	_, err = pipelineRepositorySourceFrom(types.StringValue("p"), types.StringValue("GitHub"), types.StringValue("o/r"), types.StringNull(), types.StringValue("nope"))
	assert.Error(t, err)
}
