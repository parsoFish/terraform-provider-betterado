//go:build all || datasource_build_definition_framework

package build

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// bddsDsReferencesDefinition is a definition with every reference attribute set to a non-default value.
func bddsDsReferencesDefinition() *build.BuildDefinition {
	def := apiDefinition()
	quality := build.DefinitionQualityValues.Draft
	defType := build.DefinitionTypeValues.Build
	def.Quality, def.Type = &quality, &defType
	def.Uri = converter.String("vstfs:///Build/Definition/11")
	def.Tags = &[]string{"nightly", "release"}
	def.VariableGroups = &[]build.VariableGroup{{Id: converter.Int(31)}, {Id: converter.Int(7)}}
	def.Queue.Id = converter.Int(42)
	def.Links = map[string]interface{}{"web": map[string]interface{}{"href": "https://dev.azure.com/o/p/_build/definition?definitionId=11"}}
	def.Properties = map[string]interface{}{
		"team":  map[string]interface{}{"$type": "System.String", "$value": "platform"},
		"plain": "value",
	}
	def.Process = map[string]interface{}{
		"type": float64(2), "yamlFilename": "azure-pipelines.yml",
		"errors": []interface{}{"/azure-pipelines.yml: unexpected value 'x'"},
	}
	def.Repository.CheckoutSubmodules = converter.Bool(true)
	def.Repository.Clean = converter.String("true")
	def.Repository.RootFolder = converter.String("$/root")
	def.Repository.Properties = &map[string]string{
		"connectedServiceId": "", "reportBuildStatus": "true", "fetchDepth": "5", "gitLfsSupport": "true",
	}
	def.RetentionRules = &[]build.RetentionPolicy{{
		Branches: &[]string{"+refs/heads/main"}, Artifacts: &[]string{"Drop"}, ArtifactTypesToDelete: &[]string{"FilePath"},
		DaysToKeep: converter.Int(15), MinimumToKeep: converter.Int(2),
		DeleteBuildRecord: converter.Bool(true), DeleteTestResults: converter.Bool(false),
	}}
	return def
}

// build-108, -131, -117, -149, -150, -151, -154, -157, -163: the tags, variable groups, property
// bag, uri, type, quality, queue ID, web URL and YAML errors.
func TestDataSourceRead_ReportsTheReferenceAttributes(t *testing.T) {
	resp, got := bddsDsFieldsReadByName(t, bddsDsReferencesDefinition())
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var tags []string
	require.False(t, got.Tags.ElementsAs(context.Background(), &tags, false).HasError())
	assert.ElementsMatch(t, []string{"nightly", "release"}, tags)
	var groups []int64
	require.False(t, got.VariableGroups.ElementsAs(context.Background(), &groups, false).HasError())
	assert.ElementsMatch(t, []int64{7, 31}, groups)
	props := got.Properties.Elements()
	assert.Equal(t, types.StringValue("platform"), props["team"], "a typed property reports its value")
	assert.Equal(t, types.StringValue("value"), props["plain"])
	assert.Equal(t, "vstfs:///Build/Definition/11", got.URI.ValueString())
	assert.Equal(t, "build", got.Type.ValueString())
	assert.Equal(t, "draft", got.Quality.ValueString())
	assert.Equal(t, int64(42), got.QueueID.ValueInt64())
	assert.Equal(t, "https://dev.azure.com/o/p/_build/definition?definitionId=11", got.WebURL.ValueString())
	errs := got.YamlErrors.Elements()
	require.Len(t, errs, 1)
	assert.Equal(t, "/azure-pipelines.yml: unexpected value 'x'", errs[0].(types.String).ValueString())
}

// A definition that has none of them reports empty collections, never null, so `length()` works.
func TestDataSourceRead_ReportsEmptyCollectionsForABareDefinition(t *testing.T) {
	resp, got := bddsDsFieldsReadByName(t, apiDefinition())
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	for name, v := range map[string]interface{ IsNull() bool }{
		"tags": got.Tags, "variable_groups": got.VariableGroups, "properties": got.Properties,
		"retention_rule": got.RetentionRule, "yaml_errors": got.YamlErrors,
	} {
		assert.False(t, v.IsNull(), "%s is empty, not null", name)
	}
	assert.Empty(t, got.Tags.Elements())
	assert.Empty(t, got.VariableGroups.Elements())
	assert.Empty(t, got.Properties.Elements())
	assert.Empty(t, got.RetentionRule.Elements())
	assert.Empty(t, got.YamlErrors.Elements())
	assert.True(t, got.URI.IsNull(), "the service reported no uri")
	assert.True(t, got.WebURL.IsNull())
	assert.True(t, got.QueueID.IsNull())
}

// build-143..146: the checkout options and the further properties of the repository.
func TestDataSourceRead_ReportsTheRepositoryCheckoutOptions(t *testing.T) {
	resp, got := bddsDsFieldsReadByName(t, bddsDsReferencesDefinition())
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	repos := got.Repository.Elements()
	require.Len(t, repos, 1)
	repo := repos[0].(types.Object).Attributes()
	assert.True(t, repo["checkout_submodules"].(types.Bool).ValueBool())
	assert.Equal(t, "true", repo["clean"].(types.String).ValueString())
	assert.Equal(t, "$/root", repo["root_folder"].(types.String).ValueString())
	props := repo["properties"].(types.Map).Elements()
	assert.Equal(t, map[string]string{"fetchDepth": "5", "gitLfsSupport": "true"}, map[string]string{
		"fetchDepth":    props["fetchDepth"].(types.String).ValueString(),
		"gitLfsSupport": props["gitLfsSupport"].(types.String).ValueString(),
	})
	assert.Len(t, props, 2, "connectedServiceId and reportBuildStatus have their own attributes")
	assert.Equal(t, "repo-guid", repo["repo_id"].(types.String).ValueString())
}

func TestDataSourceRead_RepositoryCheckoutOptionsDefaultWhenTheServiceHoldsNone(t *testing.T) {
	resp, got := bddsDsFieldsReadByName(t, apiDefinition())
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	repo := got.Repository.Elements()[0].(types.Object).Attributes()
	assert.False(t, repo["checkout_submodules"].(types.Bool).ValueBool())
	assert.True(t, repo["clean"].(types.String).IsNull())
	assert.True(t, repo["root_folder"].(types.String).IsNull())
	assert.Empty(t, repo["properties"].(types.Map).Elements())
	assert.False(t, repo["properties"].(types.Map).IsNull())
}

// build-118..124: the retention rules.
func TestDataSourceRead_ReportsTheRetentionRules(t *testing.T) {
	resp, got := bddsDsFieldsReadByName(t, bddsDsReferencesDefinition())
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	rules := got.RetentionRule.Elements()
	require.Len(t, rules, 1)
	rule := rules[0].(types.Object).Attributes()
	list := func(name string) []string {
		var out []string
		require.False(t, rule[name].(types.List).ElementsAs(context.Background(), &out, false).HasError())
		return out
	}
	assert.Equal(t, []string{"+refs/heads/main"}, list("branches"))
	assert.Equal(t, []string{"Drop"}, list("artifacts"))
	assert.Equal(t, []string{"FilePath"}, list("artifact_types_to_delete"))
	assert.Equal(t, int64(15), rule["days_to_keep"].(types.Int64).ValueInt64())
	assert.Equal(t, int64(2), rule["minimum_to_keep"].(types.Int64).ValueInt64())
	assert.True(t, rule["delete_build_record"].(types.Bool).ValueBool())
	assert.False(t, rule["delete_test_results"].(types.Bool).ValueBool())
}

// The property bag is only returned when asked for: both lookups must ask for all of it.
func TestDataSourceRead_AsksTheServiceForTheWholePropertyBag(t *testing.T) {
	check := func(t *testing.T, args build.GetDefinitionArgs) {
		t.Helper()
		require.NotNil(t, args.PropertyFilters, "propertyFilters is requested")
		assert.Equal(t, []string{"*"}, *args.PropertyFilters)
	}
	t.Run("by definition_id", func(t *testing.T) {
		resp, _ := bddsDsFieldsRead(t, map[string]interface{}{"project_id": "proj-guid", "definition_id": int64(11)}, func(m *azdosdkmocks.MockBuildClient) {
			m.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args build.GetDefinitionArgs) (*build.BuildDefinition, error) {
				check(t, args)
				return apiDefinition(), nil
			})
		})
		require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	})
	t.Run("by name", func(t *testing.T) {
		resp, _ := bddsDsFieldsRead(t, map[string]interface{}{"project_id": "proj-guid", "name": "pipeline"}, func(m *azdosdkmocks.MockBuildClient) {
			m.EXPECT().GetDefinitions(gomock.Any(), gomock.Any()).Return(&build.GetDefinitionsResponseValue{
				Value: []build.BuildDefinitionReference{{Id: converter.Int(11)}},
			}, nil)
			m.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args build.GetDefinitionArgs) (*build.BuildDefinition, error) {
				check(t, args)
				return apiDefinition(), nil
			})
		})
		require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	})
}
