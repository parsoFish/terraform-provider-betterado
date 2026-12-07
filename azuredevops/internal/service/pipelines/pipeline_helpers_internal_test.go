//go:build all || resource_pipeline || data_source_pipeline

package pipelines

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"
	"github.com/stretchr/testify/require"
)

func pipelineTestString(v string) *string { return &v }

func pipelineTestInt(v int) *int { return &v }

// pipelineTestWrappedError is an Azure DevOps error with a status code and an optional TypeKey.
func pipelineTestWrappedError(status int, typeKey, message string) error {
	wrapped := azuredevops.WrappedError{StatusCode: &status, Message: &message}
	if typeKey != "" {
		wrapped.TypeKey = &typeKey
	}
	return wrapped
}

// pipelineTestResponse is a pipeline as the service returns it for a yaml pipeline in Azure Repos.
func pipelineTestResponse(id int, name, folder string, revision int) *adoPipelines.Pipeline {
	configType := adoPipelines.ConfigurationTypeValues.Yaml
	repoType := adoPipelines.RepositoryTypeValues.AzureReposGit
	return &adoPipelines.Pipeline{
		Id:       &id,
		Name:     &name,
		Folder:   &folder,
		Revision: &revision,
		Url:      pipelineTestString("https://example.invalid/proj/_apis/pipelines/7?revision=1"),
		Links: map[string]interface{}{
			"web": map[string]interface{}{"href": "https://example.invalid/proj/_build/definition?definitionId=7"},
		},
		Configuration: &adoPipelines.PipelineConfiguration{
			Type: &configType,
			Path: pipelineTestString("/azure-pipelines.yml"),
			Repository: &adoPipelines.ConfigurationRepository{
				Id:   pipelineTestString("11111111-2222-3333-4444-555555555555"),
				Type: &repoType,
			},
		},
	}
}

// pipelineTestRaw builds the raw value of an object whose attributes are null except those given.
func pipelineTestRaw(ctx context.Context, t *testing.T, typ attr.Type, values map[string]tftypes.Value) tftypes.Value {
	t.Helper()
	objType, ok := typ.TerraformType(ctx).(tftypes.Object)
	require.True(t, ok, "schema type must be an object")
	attrs := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for name, attrType := range objType.AttributeTypes {
		if value, set := values[name]; set {
			attrs[name] = value
			continue
		}
		attrs[name] = tftypes.NewValue(attrType, nil)
	}
	for name := range values {
		_, known := objType.AttributeTypes[name]
		require.True(t, known, "unknown attribute %q in test values", name)
	}
	return tftypes.NewValue(objType, attrs)
}
