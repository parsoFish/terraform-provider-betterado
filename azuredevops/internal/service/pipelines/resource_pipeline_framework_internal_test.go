//go:build all || resource_pipeline

package pipelines

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adoBuild "github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func pipelineTestResourceSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	resp := resource.SchemaResponse{}
	NewPipelineResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return resp
}

func pipelineTestYAMLModel() pipelineModel {
	return pipelineModel{
		ID:                      types.StringUnknown(),
		ProjectID:               types.StringValue("proj"),
		Name:                    types.StringValue("build"),
		Folder:                  types.StringValue(`\ci`),
		ConfigurationType:       types.StringValue("yaml"),
		RepoType:                types.StringValue("azureReposGit"),
		RepoID:                  types.StringValue("11111111-2222-3333-4444-555555555555"),
		RepoName:                types.StringNull(),
		RepoServiceConnectionID: types.StringNull(),
		YAMLPath:                types.StringValue("/azure-pipelines.yml"),
		Revision:                types.Int64Unknown(),
		URL:                     types.StringUnknown(),
		WebURL:                  types.StringUnknown(),
	}
}

func TestPipelineResource_SchemaParity(t *testing.T) {
	attrs := pipelineTestResourceSchema(t).Schema.Attributes

	for _, name := range []string{"repo_name", "repo_service_connection_id", "repo_id", "yaml_path"} {
		a, ok := attrs[name]
		require.True(t, ok, name)
		assert.True(t, a.IsOptional(), "%s must be optional", name)
		assert.False(t, a.IsRequired(), "%s must not be required", name)
	}
	repoType, ok := attrs["repo_type"]
	require.True(t, ok)
	assert.True(t, repoType.IsOptional() && repoType.IsComputed(), "repo_type must be optional and computed")
	webURL, ok := attrs["web_url"]
	require.True(t, ok)
	assert.True(t, webURL.IsComputed() && !webURL.IsOptional(), "web_url must be computed only")
}

func pipelineTestStringValidators(t *testing.T, attribute string) []validator.String {
	t.Helper()
	attrs := pipelineTestResourceSchema(t).Schema.Attributes
	a, ok := attrs[attribute]
	require.True(t, ok, attribute)
	withValidators, ok := a.(interface{ StringValidators() []validator.String })
	require.True(t, ok, "%s must carry string validators", attribute)
	return withValidators.StringValidators()
}

func pipelineTestValidates(t *testing.T, attribute, value string) bool {
	t.Helper()
	for _, v := range pipelineTestStringValidators(t, attribute) {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
		if resp.Diagnostics.HasError() {
			return false
		}
	}
	return true
}

func TestPipelineResource_ConfigurationTypeValidator(t *testing.T) {
	// The service's ConfigurationType enum, every value of it, is accepted so that a value read back can be stored.
	for _, accepted := range []string{"yaml", "designerJson", "justInTime", "designerHyphenJson", "unknown"} {
		assert.True(t, pipelineTestValidates(t, "configuration_type", accepted), accepted)
	}
	for _, rejected := range []string{"", "YAML", "json", "classic"} {
		assert.False(t, pipelineTestValidates(t, "configuration_type", rejected), rejected)
	}
}

func TestPipelineResource_RepoTypeValidator(t *testing.T) {
	for _, accepted := range []string{"azureReposGit", "gitHub", "gitHubEnterprise", "bitBucket", "azureReposGitHyphenated"} {
		assert.True(t, pipelineTestValidates(t, "repo_type", accepted), accepted)
	}
	for _, rejected := range []string{"", "github", "TfsGit", "gitlab"} {
		assert.False(t, pipelineTestValidates(t, "repo_type", rejected), rejected)
	}
}

func TestPipelineResource_ConnectionIDValidator(t *testing.T) {
	assert.True(t, pipelineTestValidates(t, "repo_service_connection_id", "11111111-2222-3333-4444-555555555555"))
	assert.False(t, pipelineTestValidates(t, "repo_service_connection_id", "my-connection"))
	assert.False(t, pipelineTestValidates(t, "repo_service_connection_id", ""))
}

func TestPipelineYAMLConfigValidator(t *testing.T) {
	ctx := context.Background()
	schemaResp := pipelineTestResourceSchema(t)
	str := func(v string) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }
	unknown := tftypes.NewValue(tftypes.String, tftypes.UnknownValue)

	cases := []struct {
		name      string
		values    map[string]tftypes.Value
		wantError bool
	}{
		{"yaml by default with nothing else", map[string]tftypes.Value{}, true},
		{"yaml with path and repo id", map[string]tftypes.Value{"configuration_type": str("yaml"), "yaml_path": str("/a.yml"), "repo_id": str("r")}, false},
		{"yaml with path and repo name", map[string]tftypes.Value{"yaml_path": str("/a.yml"), "repo_name": str("owner/repo")}, false},
		{"yaml without path", map[string]tftypes.Value{"repo_id": str("r")}, true},
		{"yaml without repository", map[string]tftypes.Value{"yaml_path": str("/a.yml")}, true},
		{"unknown path is not judged", map[string]tftypes.Value{"yaml_path": unknown, "repo_id": str("r")}, false},
		{"unknown repository is not judged", map[string]tftypes.Value{"yaml_path": str("/a.yml"), "repo_id": unknown}, false},
		{"unknown type is not judged", map[string]tftypes.Value{"configuration_type": unknown}, false},
		{"designer needs neither", map[string]tftypes.Value{"configuration_type": str("designerJson")}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := tfsdk.Config{Schema: schemaResp.Schema, Raw: pipelineTestRaw(ctx, t, schemaResp.Schema.Type(), tc.values)}
			resp := &resource.ValidateConfigResponse{}
			pipelineYAMLConfigValidator{}.ValidateResource(ctx, resource.ValidateConfigRequest{Config: config}, resp)
			assert.Equal(t, tc.wantError, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		})
	}
}

func TestPipelineResource_ImplementsConfigValidators(t *testing.T) {
	r, ok := NewPipelineResource().(resource.ResourceWithConfigValidators)
	require.True(t, ok)
	assert.Len(t, r.ConfigValidators(context.Background()), 1)
}

func TestParsePipelineImportID(t *testing.T) {
	project, id, err := parsePipelineImportID("proj-guid/42")
	require.NoError(t, err)
	assert.Equal(t, "proj-guid", project)
	assert.Equal(t, "42", id)

	for _, bad := range []string{"", "42", "proj/", "/42", "proj/abc", "a/b/42"} {
		_, _, err := parsePipelineImportID(bad)
		assert.Error(t, err, bad)
	}
}

func TestFlattenPipeline_ReadsConfigurationBack(t *testing.T) {
	prior := pipelineModel{ProjectID: types.StringValue("proj")}
	model := flattenPipeline(pipelineTestResponse(7, "build", `\ci`, 3), prior)

	assert.Equal(t, "7", model.ID.ValueString())
	assert.Equal(t, "build", model.Name.ValueString())
	assert.Equal(t, `\ci`, model.Folder.ValueString())
	assert.Equal(t, int64(3), model.Revision.ValueInt64())
	assert.Equal(t, "yaml", model.ConfigurationType.ValueString())
	assert.Equal(t, "/azure-pipelines.yml", model.YAMLPath.ValueString())
	assert.Equal(t, "11111111-2222-3333-4444-555555555555", model.RepoID.ValueString())
	assert.Equal(t, "azureReposGit", model.RepoType.ValueString())
	assert.Equal(t, "https://example.invalid/proj/_build/definition?definitionId=7", model.WebURL.ValueString())
	// The service does not echo these back for Azure Repos; an import leaves them unset.
	assert.True(t, model.RepoName.IsNull())
	assert.True(t, model.RepoServiceConnectionID.IsNull())
	// The input is not modified.
	assert.True(t, prior.Name.IsNull())
	assert.True(t, prior.YAMLPath.IsNull())
}

func TestFlattenPipeline_KeepsConfiguredSpellingAndWhatIsNotEchoed(t *testing.T) {
	prior := pipelineTestYAMLModel()
	prior.YAMLPath = types.StringValue("azure-pipelines.yml") // no leading slash
	prior.RepoID = types.StringValue("11111111-2222-3333-4444-555555555555")
	prior.RepoName = types.StringValue("owner/repo")
	prior.RepoServiceConnectionID = types.StringValue("99999999-2222-3333-4444-555555555555")

	response := pipelineTestResponse(7, "build", `\ci`, 1)
	response.Configuration.Repository.Id = pipelineTestString("11111111-2222-3333-4444-555555555555")
	model := flattenPipeline(response, prior)

	assert.Equal(t, "azure-pipelines.yml", model.YAMLPath.ValueString(), "an equivalent path keeps the configured spelling")
	assert.Equal(t, "owner/repo", model.RepoName.ValueString())
	assert.Equal(t, "99999999-2222-3333-4444-555555555555", model.RepoServiceConnectionID.ValueString())
}

func TestFlattenPipeline_DriftIsReported(t *testing.T) {
	prior := pipelineTestYAMLModel()
	prior.YAMLPath = types.StringValue("/old.yml")
	prior.RepoID = types.StringValue("00000000-0000-0000-0000-000000000000")

	model := flattenPipeline(pipelineTestResponse(7, "build", `\ci`, 1), prior)
	assert.Equal(t, "/azure-pipelines.yml", model.YAMLPath.ValueString())
	assert.Equal(t, "11111111-2222-3333-4444-555555555555", model.RepoID.ValueString())
}

func TestFlattenPipeline_UnknownComputedWithoutLinkBecomesNull(t *testing.T) {
	response := pipelineTestResponse(7, "build", `\ci`, 1)
	response.Links = nil
	model := flattenPipeline(response, pipelineTestYAMLModel())
	assert.True(t, model.WebURL.IsNull())
	assert.False(t, model.WebURL.IsUnknown())
}

func TestExpandPipelineConfiguration(t *testing.T) {
	t.Run("azure repos", func(t *testing.T) {
		cfg := expandPipelineConfiguration(pipelineTestYAMLModel())
		require.NotNil(t, cfg.Type)
		assert.Equal(t, adoPipelines.ConfigurationTypeValues.Yaml, *cfg.Type)
		assert.Equal(t, "/azure-pipelines.yml", *cfg.Path)
		require.NotNil(t, cfg.Repository)
		assert.Equal(t, "11111111-2222-3333-4444-555555555555", *cfg.Repository.Id)
		assert.Equal(t, adoPipelines.RepositoryTypeValues.AzureReposGit, *cfg.Repository.Type)
		assert.Nil(t, cfg.Repository.FullName)
		assert.Nil(t, cfg.Repository.Connection)
	})
	t.Run("github with connection", func(t *testing.T) {
		model := pipelineTestYAMLModel()
		model.RepoType = types.StringValue("gitHub")
		model.RepoID = types.StringNull()
		model.RepoName = types.StringValue("owner/repo")
		model.RepoServiceConnectionID = types.StringValue("99999999-2222-3333-4444-555555555555")
		cfg := expandPipelineConfiguration(model)
		require.NotNil(t, cfg.Repository)
		assert.Equal(t, adoPipelines.RepositoryTypeValues.GitHub, *cfg.Repository.Type)
		assert.Equal(t, "owner/repo", *cfg.Repository.FullName)
		assert.Nil(t, cfg.Repository.Id)
		assert.Equal(t, "99999999-2222-3333-4444-555555555555", *cfg.Repository.Connection.Id)
	})
	t.Run("designer pipeline sends no repository", func(t *testing.T) {
		model := pipelineTestYAMLModel()
		model.ConfigurationType = types.StringValue("designerJson")
		model.RepoID = types.StringNull()
		model.YAMLPath = types.StringNull()
		cfg := expandPipelineConfiguration(model)
		assert.Nil(t, cfg.Repository)
		assert.Nil(t, cfg.Path)
	})
}

func TestIsPipelineConcurrencyConflict(t *testing.T) {
	assert.True(t, isPipelineConcurrencyConflict(pipelineTestWrappedError(409, "", "conflict")))
	assert.True(t, isPipelineConcurrencyConflict(pipelineTestWrappedError(412, "", "precondition")))
	assert.True(t, isPipelineConcurrencyConflict(pipelineTestWrappedError(500, "CannotUpdateStaleDefinitionException", "stale")))
	assert.True(t, isPipelineConcurrencyConflict(errors.Join(errors.New("wrapped"), pipelineTestWrappedError(409, "", "conflict"))))

	assert.False(t, isPipelineConcurrencyConflict(pipelineTestWrappedError(400, "", "validation")))
	assert.False(t, isPipelineConcurrencyConflict(pipelineTestWrappedError(403, "", "permission")))
	assert.False(t, isPipelineConcurrencyConflict(pipelineTestWrappedError(500, "SomethingElse", "server")))
	assert.False(t, isPipelineConcurrencyConflict(errors.New("plain")))
	assert.False(t, isPipelineConcurrencyConflict(nil))
}

// ── Create / Read / Update through the mocked SDK ────────────────────────────

func pipelineTestClients(t *testing.T) (*client.AggregatedClient, *azdosdkmocks.MockPipelinesClient, *azdosdkmocks.MockBuildClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	pipelines := azdosdkmocks.NewMockPipelinesClient(ctrl)
	build := azdosdkmocks.NewMockBuildClient(ctrl)
	return &client.AggregatedClient{PipelinesClient: pipelines, BuildClient: build}, pipelines, build
}

func pipelineTestPlan(ctx context.Context, t *testing.T, s resource.SchemaResponse, model pipelineModel) tfsdk.Plan {
	t.Helper()
	plan := tfsdk.Plan{Schema: s.Schema, Raw: pipelineTestRaw(ctx, t, s.Schema.Type(), nil)}
	require.False(t, plan.Set(ctx, model).HasError())
	return plan
}

func pipelineTestState(ctx context.Context, t *testing.T, s resource.SchemaResponse, model pipelineModel) tfsdk.State {
	t.Helper()
	state := tfsdk.State{Schema: s.Schema, Raw: pipelineTestRaw(ctx, t, s.Schema.Type(), nil)}
	require.False(t, state.Set(ctx, model).HasError())
	return state
}

func TestPipelineResource_Create_SendsRepositoryAndBuildsStateFromResponse(t *testing.T) {
	ctx := context.Background()
	agg, pipelines, _ := pipelineTestClients(t)
	schemaResp := pipelineTestResourceSchema(t)

	pipelines.EXPECT().CreatePipeline(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adoPipelines.CreatePipelineArgs) (*adoPipelines.Pipeline, error) {
			assert.Equal(t, "proj", *args.Project)
			assert.Equal(t, "build", *args.InputParameters.Name)
			assert.Equal(t, `\ci`, *args.InputParameters.Folder)
			cfg := args.InputParameters.Configuration
			assert.Equal(t, "/azure-pipelines.yml", *cfg.Path)
			assert.Equal(t, "11111111-2222-3333-4444-555555555555", *cfg.Repository.Id)
			assert.Equal(t, adoPipelines.RepositoryTypeValues.AzureReposGit, *cfg.Repository.Type)
			return pipelineTestResponse(7, "build", `\ci`, 1), nil
		},
	)

	r := &PipelineResource{client: agg}
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: pipelineTestRaw(ctx, t, schemaResp.Schema.Type(), nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: pipelineTestPlan(ctx, t, schemaResp, pipelineTestYAMLModel())}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got pipelineModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, "7", got.ID.ValueString())
	assert.Equal(t, int64(1), got.Revision.ValueInt64())
	assert.Equal(t, "https://example.invalid/proj/_build/definition?definitionId=7", got.WebURL.ValueString())
	assert.False(t, got.URL.IsUnknown())
}

func TestPipelineResource_Create_ErrorIsReported(t *testing.T) {
	ctx := context.Background()
	agg, pipelines, _ := pipelineTestClients(t)
	schemaResp := pipelineTestResourceSchema(t)
	pipelines.EXPECT().CreatePipeline(gomock.Any(), gomock.Any()).Return(nil, pipelineTestWrappedError(400, "", "bad repository"))

	r := &PipelineResource{client: agg}
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: pipelineTestRaw(ctx, t, schemaResp.Schema.Type(), nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: pipelineTestPlan(ctx, t, schemaResp, pipelineTestYAMLModel())}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "bad repository")
}

func pipelineTestStateModel() pipelineModel {
	model := pipelineTestYAMLModel()
	model.ID = types.StringValue("7")
	model.Revision = types.Int64Value(1)
	model.URL = types.StringValue("https://example.invalid/proj/_apis/pipelines/7?revision=1")
	model.WebURL = types.StringValue("https://example.invalid/proj/_build/definition?definitionId=7")
	return model
}

func TestPipelineResource_Read(t *testing.T) {
	ctx := context.Background()
	schemaResp := pipelineTestResourceSchema(t)

	t.Run("not found removes the resource", func(t *testing.T) {
		agg, pipelines, _ := pipelineTestClients(t)
		pipelines.EXPECT().GetPipeline(gomock.Any(), gomock.Any()).Return(nil, pipelineTestWrappedError(404, "", "gone"))
		r := &PipelineResource{client: agg}
		state := pipelineTestState(ctx, t, schemaResp, pipelineTestStateModel())
		resp := &resource.ReadResponse{State: state}
		r.Read(ctx, resource.ReadRequest{State: state}, resp)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull(), "state must be removed")
	})

	t.Run("another error is returned and the resource kept", func(t *testing.T) {
		agg, pipelines, _ := pipelineTestClients(t)
		pipelines.EXPECT().GetPipeline(gomock.Any(), gomock.Any()).Return(nil, pipelineTestWrappedError(403, "", "no access"))
		r := &PipelineResource{client: agg}
		state := pipelineTestState(ctx, t, schemaResp, pipelineTestStateModel())
		resp := &resource.ReadResponse{State: state}
		r.Read(ctx, resource.ReadRequest{State: state}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})

	t.Run("drift in the YAML path is detected", func(t *testing.T) {
		agg, pipelines, _ := pipelineTestClients(t)
		response := pipelineTestResponse(7, "build", `\ci`, 2)
		response.Configuration.Path = pipelineTestString("/moved.yml")
		pipelines.EXPECT().GetPipeline(gomock.Any(), gomock.Any()).Return(response, nil)
		r := &PipelineResource{client: agg}
		state := pipelineTestState(ctx, t, schemaResp, pipelineTestStateModel())
		resp := &resource.ReadResponse{State: state}
		r.Read(ctx, resource.ReadRequest{State: state}, resp)
		require.False(t, resp.Diagnostics.HasError())
		var got pipelineModel
		require.False(t, resp.State.Get(ctx, &got).HasError())
		assert.Equal(t, "/moved.yml", got.YAMLPath.ValueString())
	})
}

func TestPipelineResource_ImportState_SetsIdentity(t *testing.T) {
	ctx := context.Background()
	schemaResp := pipelineTestResourceSchema(t)
	r := &PipelineResource{}

	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: pipelineTestRaw(ctx, t, schemaResp.Schema.Type(), nil)}}
	r.ImportState(ctx, resource.ImportStateRequest{ID: "proj-guid/42"}, resp)
	require.False(t, resp.Diagnostics.HasError())
	var got pipelineModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, "proj-guid", got.ProjectID.ValueString())
	assert.Equal(t, "42", got.ID.ValueString())

	bad := &resource.ImportStateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: pipelineTestRaw(ctx, t, schemaResp.Schema.Type(), nil)}}
	r.ImportState(ctx, resource.ImportStateRequest{ID: "nonsense"}, bad)
	assert.True(t, bad.Diagnostics.HasError())
}

// ── Update ───────────────────────────────────────────────────────────────────

var pipelineTestFastWait = pipelineWait{timeout: 200 * time.Millisecond, interval: time.Millisecond}

func pipelineTestDefinition(name, path string, revision int) *adoBuild.BuildDefinition {
	return &adoBuild.BuildDefinition{
		Name:     &name,
		Path:     &path,
		Revision: &revision,
		Process:  map[string]interface{}{"yamlFilename": "/azure-pipelines.yml", "type": float64(2)},
	}
}

func pipelineTestUpdatePlan() (state, plan pipelineModel) {
	state = pipelineTestStateModel()
	state.Name = types.StringValue("old")
	plan = pipelineTestStateModel()
	plan.Name = types.StringValue("renamed")
	plan.Folder = types.StringValue(`\moved`)
	plan.Revision = types.Int64Unknown()
	plan.URL = types.StringUnknown()
	return state, plan
}

func TestUpdatePipeline_WritesTheDefinitionAndWaitsForAStaleRead(t *testing.T) {
	ctx := context.Background()
	_, pipelines, build := pipelineTestClients(t)
	state, plan := pipelineTestUpdatePlan()

	build.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).Return(pipelineTestDefinition("old", `\ci`, 1), nil)
	build.EXPECT().UpdateDefinition(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adoBuild.UpdateDefinitionArgs) (*adoBuild.BuildDefinition, error) {
			assert.Equal(t, "renamed", *args.Definition.Name)
			assert.Equal(t, `\moved`, *args.Definition.Path)
			assert.Equal(t, 1, *args.Definition.Revision, "the update carries the revision it read")
			assert.Equal(t, 7, *args.DefinitionId)
			return pipelineTestDefinition("renamed", `\moved`, 2), nil
		},
	)
	// The pipeline route still shows the old state twice, then the written one.
	gomock.InOrder(
		pipelines.EXPECT().GetPipeline(gomock.Any(), gomock.Any()).Return(pipelineTestResponse(7, "old", `\ci`, 1), nil).Times(2),
		pipelines.EXPECT().GetPipeline(gomock.Any(), gomock.Any()).Return(pipelineTestResponse(7, "renamed", `\moved`, 2), nil),
	)

	got, err := updatePipeline(ctx, build, pipelines, "proj", 7, state, plan, pipelineTestFastWait)
	require.NoError(t, err)
	assert.Equal(t, "renamed", *got.Name)
	assert.Equal(t, `\moved`, *got.Folder)
	assert.Equal(t, 2, *got.Revision)
}

func TestUpdatePipeline_TimesOutWhenTheReadNeverCatchesUp(t *testing.T) {
	_, pipelines, build := pipelineTestClients(t)
	state, plan := pipelineTestUpdatePlan()
	build.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).Return(pipelineTestDefinition("old", `\ci`, 1), nil)
	build.EXPECT().UpdateDefinition(gomock.Any(), gomock.Any()).Return(pipelineTestDefinition("renamed", `\moved`, 2), nil)
	pipelines.EXPECT().GetPipeline(gomock.Any(), gomock.Any()).Return(pipelineTestResponse(7, "old", `\ci`, 1), nil).AnyTimes()

	_, err := updatePipeline(context.Background(), build, pipelines, "proj", 7, state, plan, pipelineTestFastWait)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "still shows its old state")
}

func TestUpdatePipeline_StopsWaitingWhenTheContextEnds(t *testing.T) {
	_, pipelines, build := pipelineTestClients(t)
	state, plan := pipelineTestUpdatePlan()
	build.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).Return(pipelineTestDefinition("old", `\ci`, 1), nil)
	build.EXPECT().UpdateDefinition(gomock.Any(), gomock.Any()).Return(pipelineTestDefinition("renamed", `\moved`, 2), nil)
	ctx, cancel := context.WithCancel(context.Background())
	pipelines.EXPECT().GetPipeline(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, adoPipelines.GetPipelineArgs) (*adoPipelines.Pipeline, error) {
			cancel()
			return pipelineTestResponse(7, "old", `\ci`, 1), nil
		},
	)

	_, err := updatePipeline(ctx, build, pipelines, "proj", 7, state, plan, pipelineWait{timeout: time.Minute, interval: time.Hour})
	require.ErrorIs(t, err, context.Canceled)
}

func TestUpdatePipeline_RetriesOnlyARevisionConflict(t *testing.T) {
	ctx := context.Background()
	state, plan := pipelineTestUpdatePlan()

	t.Run("a conflict is retried once with a fresh read", func(t *testing.T) {
		_, pipelines, build := pipelineTestClients(t)
		build.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).Return(pipelineTestDefinition("old", `\ci`, 1), nil)
		build.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).Return(pipelineTestDefinition("old", `\ci`, 2), nil)
		gomock.InOrder(
			build.EXPECT().UpdateDefinition(gomock.Any(), gomock.Any()).Return(nil, pipelineTestWrappedError(412, "", "stale")),
			build.EXPECT().UpdateDefinition(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args adoBuild.UpdateDefinitionArgs) (*adoBuild.BuildDefinition, error) {
					assert.Equal(t, 2, *args.Definition.Revision)
					return pipelineTestDefinition("renamed", `\moved`, 3), nil
				},
			),
		)
		pipelines.EXPECT().GetPipeline(gomock.Any(), gomock.Any()).Return(pipelineTestResponse(7, "renamed", `\moved`, 3), nil)
		_, err := updatePipeline(ctx, build, pipelines, "proj", 7, state, plan, pipelineTestFastWait)
		require.NoError(t, err)
	})

	t.Run("a validation error is returned at once, not retried", func(t *testing.T) {
		_, pipelines, build := pipelineTestClients(t)
		build.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).Return(pipelineTestDefinition("old", `\ci`, 1), nil).Times(1)
		build.EXPECT().UpdateDefinition(gomock.Any(), gomock.Any()).Return(nil, pipelineTestWrappedError(400, "", "name already used")).Times(1)
		_, err := updatePipeline(ctx, build, pipelines, "proj", 7, state, plan, pipelineTestFastWait)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "name already used", "the first error is what the user sees")
	})

	t.Run("a failed retry reports both attempts", func(t *testing.T) {
		_, pipelines, build := pipelineTestClients(t)
		build.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).Return(pipelineTestDefinition("old", `\ci`, 1), nil).Times(2)
		gomock.InOrder(
			build.EXPECT().UpdateDefinition(gomock.Any(), gomock.Any()).Return(nil, pipelineTestWrappedError(409, "", "first conflict")),
			build.EXPECT().UpdateDefinition(gomock.Any(), gomock.Any()).Return(nil, pipelineTestWrappedError(403, "", "no permission")),
		)
		_, err := updatePipeline(ctx, build, pipelines, "proj", 7, state, plan, pipelineTestFastWait)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "first conflict")
		assert.Contains(t, err.Error(), "no permission")
	})
}

func TestUpdatePipeline_ChangesTheYAMLPathInPlace(t *testing.T) {
	_, pipelines, build := pipelineTestClients(t)
	state, plan := pipelineTestUpdatePlan()
	plan.YAMLPath = types.StringValue("/pipelines/other.yml")

	build.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).Return(pipelineTestDefinition("old", `\ci`, 1), nil)
	build.EXPECT().UpdateDefinition(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adoBuild.UpdateDefinitionArgs) (*adoBuild.BuildDefinition, error) {
			process, ok := args.Definition.Process.(map[string]interface{})
			require.True(t, ok)
			assert.Equal(t, "/pipelines/other.yml", process["yamlFilename"])
			assert.Equal(t, float64(2), process["type"], "the rest of the process is kept")
			return pipelineTestDefinition("renamed", `\moved`, 2), nil
		},
	)
	response := pipelineTestResponse(7, "renamed", `\moved`, 2)
	response.Configuration.Path = pipelineTestString("/pipelines/other.yml")
	pipelines.EXPECT().GetPipeline(gomock.Any(), gomock.Any()).Return(response, nil)

	_, err := updatePipeline(context.Background(), build, pipelines, "proj", 7, state, plan, pipelineTestFastWait)
	require.NoError(t, err)
}

func TestUpdatePipeline_ADefinitionWithoutYAMLProcessCannotChangePath(t *testing.T) {
	_, pipelines, build := pipelineTestClients(t)
	state, plan := pipelineTestUpdatePlan()
	plan.YAMLPath = types.StringValue("/other.yml")
	def := pipelineTestDefinition("old", `\ci`, 1)
	def.Process = nil
	build.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).Return(def, nil)

	_, err := updatePipeline(context.Background(), build, pipelines, "proj", 7, state, plan, pipelineTestFastWait)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "yaml_path cannot be changed in place")
}

func TestPipelineResource_Update_BuildsStateFromTheWaitedForRead(t *testing.T) {
	ctx := context.Background()
	agg, pipelines, build := pipelineTestClients(t)
	schemaResp := pipelineTestResourceSchema(t)
	stateModel, planModel := pipelineTestUpdatePlan()

	build.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).Return(pipelineTestDefinition("old", `\ci`, 1), nil)
	build.EXPECT().UpdateDefinition(gomock.Any(), gomock.Any()).Return(pipelineTestDefinition("renamed", `\moved`, 2), nil)
	updated := pipelineTestResponse(7, "renamed", `\moved`, 2)
	updated.Url = pipelineTestString("https://example.invalid/proj/_apis/pipelines/7?revision=2")
	pipelines.EXPECT().GetPipeline(gomock.Any(), gomock.Any()).Return(updated, nil)

	r := &PipelineResource{client: agg}
	state := pipelineTestState(ctx, t, schemaResp, stateModel)
	resp := &resource.UpdateResponse{State: state}
	r.Update(ctx, resource.UpdateRequest{Plan: pipelineTestPlan(ctx, t, schemaResp, planModel), State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got pipelineModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, "renamed", got.Name.ValueString())
	assert.Equal(t, `\moved`, got.Folder.ValueString())
	assert.Equal(t, int64(2), got.Revision.ValueInt64())
	assert.Equal(t, "https://example.invalid/proj/_apis/pipelines/7?revision=2", got.URL.ValueString())
}
