//go:build all || datasource_build_definition_framework

package build

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// bddsDsReadDefinition runs the data source Read against a mocked service holding def.
func bddsDsReadDefinition(t *testing.T, def *build.BuildDefinition) (*datasource.ReadResponse, buildDefinitionDataSourceModel) {
	t.Helper()
	ctx := context.Background()
	m := azdosdkmocks.NewMockBuildClient(gomock.NewController(t))
	m.EXPECT().GetDefinitions(gomock.Any(), gomock.Any()).Return(&build.GetDefinitionsResponseValue{
		Value: []build.BuildDefinitionReference{{Id: def.Id}},
	}, nil)
	m.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).Return(def, nil)

	ds := &BuildDefinitionDataSource{client: &client.AggregatedClient{BuildClient: m, Ctx: ctx}}
	schemaResp := &datasource.SchemaResponse{}
	ds.Schema(ctx, datasource.SchemaRequest{}, schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%s", schemaResp.Diagnostics)

	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	vals := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		vals[name] = tftypes.NewValue(typ, nil)
	}
	vals["project_id"] = tftypes.NewValue(tftypes.String, "proj-guid")
	vals["name"] = tftypes.NewValue(tftypes.String, "pipeline")

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, vals)}}, resp)

	var got buildDefinitionDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(ctx, &got).HasError())
	}
	return resp, got
}

func bddsDsJSON(t *testing.T, raw string) interface{} {
	t.Helper()
	var v interface{}
	require.NoError(t, json.Unmarshal([]byte(raw), &v))
	return v
}

func bddsDsTriggerDefinition(t *testing.T) *build.BuildDefinition {
	t.Helper()
	def := apiDefinition()
	def.Repository.Properties = &map[string]string{"connectedServiceId": "", "reportBuildStatus": "true", "tfvcMapping": "{\"mappings\":[]}"}
	def.Process = bddsDsJSON(t, `{"type":2,"yamlFilename":"ci/pipeline.yml","target":{"agentSpecification":{"identifier":"ubuntu-24.04"}}}`)
	def.Triggers = &[]interface{}{
		bddsDsJSON(t, `{"triggerType":"continuousIntegration","settingsSourceType":1,"batchChanges":false,
		  "maxConcurrentBuildsPerBranch":3,"pollingInterval":120,"pollingJobId":"11111111-2222-3333-4444-555555555555",
		  "branchFilters":["+refs/heads/main","-refs/heads/old"],"pathFilters":["+src"]}`),
		bddsDsJSON(t, `{"triggerType":"pullRequest","settingsSourceType":1,"autoCancel":false,
		  "branchFilters":["+refs/heads/main"],"pathFilters":["-docs"],
		  "forks":{"enabled":true,"allowSecrets":true,"allowFullAccessToken":false},
		  "isCommentRequiredForPullRequest":true,"requireCommentsForNonTeamMembersOnly":true}`),
		bddsDsJSON(t, `{"triggerType":"gatedCheckIn","pathFilters":["+$/proj"],"runContinuousIntegration":true,"useWorkspaceMappings":true}`),
	}
	return def
}

// build-317..322: the CI trigger settings, build-323..327: the pull request trigger settings,
// build-314..316: the gated check-in trigger.
func TestDataSourceRead_ReportsTheTriggers(t *testing.T) {
	resp, got := bddsDsReadDefinition(t, bddsDsTriggerDefinition(t))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	ctx := context.Background()

	var ci []buildDefinitionCITriggerModel
	require.False(t, got.CITrigger.ElementsAs(ctx, &ci, false).HasError())
	require.Len(t, ci, 1)
	assert.False(t, ci[0].UseYAML.ValueBool())
	var ciOverride []buildDefinitionCIOverrideModel
	require.False(t, ci[0].Override.ElementsAs(ctx, &ciOverride, false).HasError())
	require.Len(t, ciOverride, 1)
	ov := ciOverride[0]
	assert.False(t, ov.Batch.ValueBool())
	assert.Equal(t, int64(3), ov.MaxConcurrentBuildsPerBranch.ValueInt64())
	assert.Equal(t, int64(120), ov.PollingInterval.ValueInt64())
	assert.Equal(t, "11111111-2222-3333-4444-555555555555", ov.PollingJobID.ValueString())
	assert.True(t, ov.BranchFilter.Equal(filterList(t, []string{"refs/heads/main"}, []string{"refs/heads/old"})))
	assert.True(t, ov.PathFilter.Equal(filterList(t, []string{"src"}, nil)))

	var pr []buildDefinitionPRTriggerModel
	require.False(t, got.PullRequestTrigger.ElementsAs(ctx, &pr, false).HasError())
	require.Len(t, pr, 1)
	assert.Equal(t, "NonTeamMembers", pr[0].CommentRequired.ValueString())
	assert.True(t, pr[0].InitialBranch.IsNull(), "the service reports an initial branch only for a YAML trigger")
	var prOverride []buildDefinitionPROverrideModel
	require.False(t, pr[0].Override.ElementsAs(ctx, &prOverride, false).HasError())
	require.Len(t, prOverride, 1)
	assert.False(t, prOverride[0].AutoCancel.ValueBool())
	assert.True(t, prOverride[0].BranchFilter.Equal(filterList(t, []string{"refs/heads/main"}, nil)))
	assert.True(t, prOverride[0].PathFilter.Equal(filterList(t, nil, []string{"docs"})))
	var forks []buildDefinitionForksModel
	require.False(t, pr[0].Forks.ElementsAs(ctx, &forks, false).HasError())
	require.Len(t, forks, 1)
	assert.True(t, forks[0].Enabled.ValueBool())
	assert.True(t, forks[0].ShareSecrets.ValueBool())
	assert.False(t, forks[0].AllowFullAccessToken.ValueBool())

	var gated []buildDefinitionGatedTriggerModel
	require.False(t, got.GatedCheckInTrigger.ElementsAs(ctx, &gated, false).HasError())
	require.Len(t, gated, 1)
	assert.True(t, gated[0].RunContinuousIntegration.ValueBool())
	assert.True(t, gated[0].UseWorkspaceMappings.ValueBool())
	assert.True(t, gated[0].PathFilter.Equal(filterList(t, []string{"$/proj"}, nil)))
}

func TestDataSourceRead_YamlTriggersCarryNoOverride(t *testing.T) {
	def := apiDefinition()
	def.Triggers = &[]interface{}{
		bddsDsJSON(t, `{"triggerType":"continuousIntegration","settingsSourceType":2}`),
		bddsDsJSON(t, `{"triggerType":"pullRequest","settingsSourceType":2,"branchFilters":["+refs/heads/dev"],"forks":{"enabled":false,"allowSecrets":false}}`),
	}
	resp, got := bddsDsReadDefinition(t, def)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	ctx := context.Background()

	var ci []buildDefinitionCITriggerModel
	require.False(t, got.CITrigger.ElementsAs(ctx, &ci, false).HasError())
	require.Len(t, ci, 1)
	assert.True(t, ci[0].UseYAML.ValueBool())
	assert.Empty(t, ci[0].Override.Elements())

	var pr []buildDefinitionPRTriggerModel
	require.False(t, got.PullRequestTrigger.ElementsAs(ctx, &pr, false).HasError())
	require.Len(t, pr, 1)
	assert.True(t, pr[0].UseYAML.ValueBool())
	assert.Equal(t, "refs/heads/dev", pr[0].InitialBranch.ValueString(), "a YAML trigger reports its initial branch")
	assert.Empty(t, got.GatedCheckInTrigger.Elements(), "no gated trigger, no element")
}

func TestDataSourceRead_NoTriggersAreEmptyLists(t *testing.T) {
	resp, got := bddsDsReadDefinition(t, apiDefinition())
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	for name, l := range map[string]types.List{"ci": got.CITrigger, "pr": got.PullRequestTrigger, "gated": got.GatedCheckInTrigger, "jobs": got.Jobs} {
		assert.False(t, l.IsNull(), name)
		assert.Empty(t, l.Elements(), name)
	}
}

// build-308: yml_path is the process's yamlFilename, never the repository's tfvcMapping.
func TestDataSourceRead_YmlPathComesFromTheProcess(t *testing.T) {
	resp, got := bddsDsReadDefinition(t, bddsDsTriggerDefinition(t))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	require.Len(t, got.Repository.Elements(), 1)
	repo := got.Repository.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, "ci/pipeline.yml", repo["yml_path"].(types.String).ValueString())

	// A process without a yamlFilename (a designer pipeline) has no YAML path.
	def := apiDefinition()
	def.Repository.Properties = &map[string]string{"tfvcMapping": "{\"mappings\":[]}"}
	def.Process = bddsDsJSON(t, `{"type":1,"phases":[]}`)
	resp, got = bddsDsReadDefinition(t, def)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	repo = got.Repository.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, "", repo["yml_path"].(types.String).ValueString())
}

// build-105: the agent specification the service echoes in the process is reported.
func TestDataSourceRead_AgentSpecificationComesFromTheProcess(t *testing.T) {
	resp, got := bddsDsReadDefinition(t, bddsDsTriggerDefinition(t))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	assert.Equal(t, "ubuntu-24.04", got.AgentSpecification.ValueString())

	resp, got = bddsDsReadDefinition(t, apiDefinition())
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	assert.Equal(t, "", got.AgentSpecification.ValueString(), "a process that echoes none reports an empty string")
}

// build-310: the execution options type of a server (agentless) job; an agent job has none.
func TestDataSourceRead_ServerJobExecutionOptionsType(t *testing.T) {
	def := apiDefinition()
	def.Process = bddsDsJSON(t, `{"type":1,"phases":[
	  {"name":"agent","refName":"a","target":{"type":1,"executionOptions":{"type":0}},"steps":[]},
	  {"name":"server","refName":"s","target":{"type":2,"executionOptions":{"type":1,"multipliers":["x"]}},"steps":[]},
	  {"name":"plain","refName":"p","target":{"type":2,"executionOptions":{"type":0}},"steps":[]}]}`)
	resp, got := bddsDsReadDefinition(t, def)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	jobs := got.Jobs.Elements()
	require.Len(t, jobs, 3)
	serverType := func(i int) types.String {
		targets := jobs[i].(types.Object).Attributes()["target"].(types.List).Elements()
		require.Len(t, targets, 1)
		return targets[0].(types.Object).Attributes()["server_execution_options_type"].(types.String)
	}
	assert.True(t, serverType(0).IsNull(), "an agent job has no server execution options")
	assert.Equal(t, "Multi-Configuration", serverType(1).ValueString())
	assert.Equal(t, "None", serverType(2).ValueString())
}

func TestDataSourceRead_UnknownExecutionOptionsTypeIsAnError(t *testing.T) {
	def := apiDefinition()
	def.Process = bddsDsJSON(t, `{"type":1,"phases":[{"name":"s","refName":"s","target":{"type":2,"executionOptions":{"type":9}},"steps":[]}]}`)
	resp, _ := bddsDsReadDefinition(t, def)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "execution options type 9")
}

func TestDataSourceFlattenJobs_NonObjectPhaseIsAnError(t *testing.T) {
	_, err := bddsDsFlattenJobs(context.Background(), map[string]interface{}{"phases": []interface{}{"oops"}})
	require.Error(t, err)
	got, err := bddsDsFlattenJobs(context.Background(), &build.YamlProcess{YamlFilename: converter.String("x.yml")})
	require.NoError(t, err)
	assert.Empty(t, got.Elements())
}
