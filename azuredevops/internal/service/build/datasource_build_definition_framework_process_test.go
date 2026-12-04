//go:build all || datasource_build_definition_framework

package build

import (
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/distributedtaskcommon"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// build-125..127: the classic build options.
func TestDataSourceRead_ReportsTheBuildOptions(t *testing.T) {
	linkWork := uuid.MustParse("5d58cc01-7c75-450c-be18-a388ddb129ec")
	createBug := uuid.MustParse("a9db38f9-9fdc-478c-b0f9-464221e58316")
	def := apiDefinition()
	def.Options = &[]build.BuildOption{
		{
			Definition: &build.BuildOptionDefinitionReference{Id: &linkWork}, Enabled: converter.Bool(true),
			Inputs: &map[string]string{"branchFilters": `["+refs/heads/main"]`, "workItemType": "Task"},
		},
		{Definition: &build.BuildOptionDefinitionReference{Id: &createBug}, Enabled: converter.Bool(false)},
	}
	resp, got := bddsDsFieldsReadByName(t, def)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	opts := got.Option.Elements()
	require.Len(t, opts, 2)
	first := opts[0].(types.Object).Attributes()
	assert.Equal(t, linkWork.String(), first["definition_id"].(types.String).ValueString())
	assert.True(t, first["enabled"].(types.Bool).ValueBool())
	inputs := first["inputs"].(types.Map).Elements()
	assert.Equal(t, `["+refs/heads/main"]`, inputs["branchFilters"].(types.String).ValueString(), "every input the service returns is reported")
	assert.Equal(t, "Task", inputs["workItemType"].(types.String).ValueString())
	second := opts[1].(types.Object).Attributes()
	assert.Equal(t, createBug.String(), second["definition_id"].(types.String).ValueString())
	assert.False(t, second["enabled"].(types.Bool).ValueBool())
	assert.True(t, second["inputs"].(types.Map).IsNull())
}

func TestDataSourceRead_BuildOptionWithoutAnIDIsAnError(t *testing.T) {
	def := apiDefinition()
	def.Options = &[]build.BuildOption{{Enabled: converter.Bool(true)}}
	resp, _ := bddsDsFieldsReadByName(t, def)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "without an id")
}

// build-128..130: the process parameter schema.
func TestDataSourceRead_ReportsTheProcessParameters(t *testing.T) {
	def := apiDefinition()
	def.ProcessParameters = &distributedtaskcommon.ProcessParameters{
		Inputs: &[]distributedtaskcommon.TaskInputDefinitionBase{{
			Name: converter.String("env"), Label: converter.String("Environment"), Type: converter.String("pickList"),
			DefaultValue: converter.String("dev"), GroupName: converter.String("deploy"), HelpMarkDown: converter.String("pick one"),
			VisibleRule: converter.String("flag = true"), Required: converter.Bool(true),
			Aliases: &[]string{"environment"}, Options: &map[string]string{"dev": "Development"},
			Properties: &map[string]string{"editableOptions": "false"},
			Validation: &distributedtaskcommon.TaskInputValidation{Expression: converter.String("isIn(value, 'dev')"), Message: converter.String("dev only")},
		}},
		SourceDefinitions: &[]distributedtaskcommon.TaskSourceDefinitionBase{{
			AuthKey: converter.String("k"), Endpoint: converter.String("/e"), KeySelector: converter.String("$.k"),
			Selector: converter.String("$.items"), Target: converter.String("env"),
		}},
		DataSourceBindings: &[]distributedtaskcommon.DataSourceBindingBase{{
			DataSourceName: converter.String("Projects"), Target: converter.String("env"), EndpointId: converter.String("ep-1"),
			EndpointUrl: converter.String("https://x"), RequestVerb: converter.String("GET"), RequestContent: converter.String("body"),
			ResultSelector: converter.String("jsonpath"), ResultTemplate: converter.String("{}"),
			InitialContextTemplate: converter.String("ic"), CallbackContextTemplate: converter.String("cc"), CallbackRequiredTemplate: converter.String("cr"),
			Parameters: &map[string]string{"top": "10"},
			Headers:    &[]distributedtaskcommon.AuthorizationHeader{{Name: converter.String("X-Key"), Value: converter.String("v")}},
		}},
	}
	resp, got := bddsDsFieldsReadByName(t, def)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	require.Len(t, got.ProcessParameters.Elements(), 1)
	pp := got.ProcessParameters.Elements()[0].(types.Object).Attributes()

	inputs := pp["inputs"].(types.List).Elements()
	require.Len(t, inputs, 1)
	in := inputs[0].(types.Object).Attributes()
	for attr, want := range map[string]string{
		"name": "env", "label": "Environment", "type": "pickList", "default_value": "dev", "group_name": "deploy",
		"help_markdown": "pick one", "visible_rule": "flag = true",
	} {
		assert.Equal(t, want, in[attr].(types.String).ValueString(), attr)
	}
	assert.True(t, in["required"].(types.Bool).ValueBool())
	assert.Equal(t, "environment", in["aliases"].(types.List).Elements()[0].(types.String).ValueString())
	assert.Equal(t, "Development", in["options"].(types.Map).Elements()["dev"].(types.String).ValueString())
	assert.Equal(t, "false", in["properties"].(types.Map).Elements()["editableOptions"].(types.String).ValueString())
	validation := in["validation"].(types.List).Elements()[0].(types.Object).Attributes()
	assert.Equal(t, "dev only", validation["message"].(types.String).ValueString())
	assert.Equal(t, "isIn(value, 'dev')", validation["expression"].(types.String).ValueString())

	sources := pp["source_definitions"].(types.List).Elements()
	require.Len(t, sources, 1)
	src := sources[0].(types.Object).Attributes()
	for attr, want := range map[string]string{"auth_key": "k", "endpoint": "/e", "key_selector": "$.k", "selector": "$.items", "target": "env"} {
		assert.Equal(t, want, src[attr].(types.String).ValueString(), attr)
	}

	bindings := pp["data_source_bindings"].(types.List).Elements()
	require.Len(t, bindings, 1)
	b := bindings[0].(types.Object).Attributes()
	for attr, want := range map[string]string{
		"data_source_name": "Projects", "target": "env", "endpoint_id": "ep-1", "endpoint_url": "https://x", "request_verb": "GET",
		"request_content": "body", "result_selector": "jsonpath", "result_template": "{}", "initial_context_template": "ic",
		"callback_context_template": "cc", "callback_required_template": "cr",
	} {
		assert.Equal(t, want, b[attr].(types.String).ValueString(), attr)
	}
	assert.Equal(t, "10", b["parameters"].(types.Map).Elements()["top"].(types.String).ValueString())
	header := b["headers"].(types.List).Elements()[0].(types.Object).Attributes()
	assert.Equal(t, "X-Key", header["name"].(types.String).ValueString())
	assert.Equal(t, "v", header["value"].(types.String).ValueString())
}

func TestDataSourceRead_NoProcessParametersIsAnEmptyList(t *testing.T) {
	resp, got := bddsDsFieldsReadByName(t, apiDefinition())
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	assert.False(t, got.ProcessParameters.IsNull())
	assert.Empty(t, got.ProcessParameters.Elements())
	assert.False(t, got.Option.IsNull())
	assert.Empty(t, got.Option.Elements())
}

// build-087..089, -159..161: the resources the YAML pipeline references.
func TestDataSourceRead_ReportsTheProcessResources(t *testing.T) {
	def := apiDefinition()
	def.Process = bddsDsJSON(t, `{"type":2,"yamlFilename":"azure-pipelines.yml","resources":{
	  "endpoints":[{"id":"11111111-2222-3333-4444-555555555555","alias":"ep"}],
	  "files":[{"id":"66666666-7777-8888-9999-000000000000","alias":"cert"}],
	  "queues":[{"id":12,"alias":"pool"}],
	  "variableGroups":[{"id":34,"alias":"vg"}]}}`)
	resp, got := bddsDsFieldsReadByName(t, def)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	res := got.ProcessResources.Attributes()
	ep := res["endpoints"].(types.List).Elements()[0].(types.Object).Attributes()
	assert.Equal(t, "11111111-2222-3333-4444-555555555555", ep["id"].(types.String).ValueString())
	assert.Equal(t, "ep", ep["alias"].(types.String).ValueString())
	file := res["files"].(types.List).Elements()[0].(types.Object).Attributes()
	assert.Equal(t, "66666666-7777-8888-9999-000000000000", file["id"].(types.String).ValueString())
	assert.Equal(t, "cert", file["alias"].(types.String).ValueString())
	queue := res["queues"].(types.List).Elements()[0].(types.Object).Attributes()
	assert.Equal(t, int64(12), queue["id"].(types.Int64).ValueInt64())
	assert.Equal(t, "pool", queue["alias"].(types.String).ValueString())
	group := res["variable_groups"].(types.List).Elements()[0].(types.Object).Attributes()
	assert.Equal(t, int64(34), group["id"].(types.Int64).ValueInt64())
}

func TestDataSourceRead_NoProcessResourcesAreEmptyLists(t *testing.T) {
	resp, got := bddsDsFieldsReadByName(t, apiDefinition())
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	require.False(t, got.ProcessResources.IsNull())
	for name, v := range got.ProcessResources.Attributes() {
		assert.Empty(t, v.(types.List).Elements(), name)
	}
}

// build-164: the process type.
func TestDataSourceRead_ReportsTheProcessType(t *testing.T) {
	resp, got := bddsDsFieldsReadByName(t, apiDefinition())
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	assert.Equal(t, int64(2), got.ProcessType.ValueInt64(), "a YAML pipeline")

	def := apiDefinition()
	def.Process = bddsDsJSON(t, `{"type":1,"phases":[]}`)
	resp, got = bddsDsFieldsReadByName(t, def)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	assert.Equal(t, int64(1), got.ProcessType.ValueInt64(), "a designer pipeline")

	// A response without a process type: the jobs decide.
	def.Process = bddsDsJSON(t, `{"phases":[{"name":"a","refName":"a","target":{"type":1},"steps":[]}]}`)
	resp, got = bddsDsFieldsReadByName(t, def)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	assert.Equal(t, int64(1), got.ProcessType.ValueInt64())
}

func TestDataSourceProcessAttributesAreComputedOnly(t *testing.T) {
	for name, a := range bddsDsProcessAttributes() {
		assert.True(t, a.IsComputed(), name)
		assert.False(t, a.IsRequired() || a.IsOptional(), name)
	}
}
