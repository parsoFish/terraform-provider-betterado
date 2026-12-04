//go:build all || resource_build_definition_framework

package build

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// ── helpers ──────────────────────────────────────────────────────────────────

func strList(t *testing.T, vals ...string) types.List {
	t.Helper()
	l, diags := types.ListValueFrom(context.Background(), types.StringType, vals)
	require.False(t, diags.HasError(), "%s", diags)
	return l
}

func filterList(t *testing.T, include, exclude []string) types.List {
	t.Helper()
	f := buildDefinitionFilterModel{Include: types.ListNull(types.StringType), Exclude: types.ListNull(types.StringType)}
	if include != nil {
		f.Include = strList(t, include...)
	}
	if exclude != nil {
		f.Exclude = strList(t, exclude...)
	}
	l, diags := types.ListValueFrom(context.Background(), bdFwFilterObjType, []buildDefinitionFilterModel{f})
	require.False(t, diags.HasError(), "%s", diags)
	return l
}

func newTestModel(t *testing.T) buildDefinitionModel {
	t.Helper()
	repo := buildDefinitionRepositoryModel{
		YmlPath:             types.StringValue("azure-pipelines.yml"),
		RepoID:              types.StringValue("repo-guid"),
		RepoType:            types.StringValue("TfsGit"),
		BranchName:          types.StringValue("refs/heads/main"),
		ServiceConnectionID: types.StringValue(""),
		GithubEnterpriseURL: types.StringValue(""),
		URL:                 types.StringValue(""),
		ReportBuildStatus:   types.BoolValue(true),
		Name:                types.StringUnknown(),
		CheckoutSubmodules:  types.BoolUnknown(),
		Clean:               types.StringUnknown(),
		RootFolder:          types.StringUnknown(),
		Properties:          types.MapUnknown(types.StringType),
	}
	repoList, diags := types.ListValueFrom(context.Background(), bdFwRepoObjType, []buildDefinitionRepositoryModel{repo})
	require.False(t, diags.HasError(), "%s", diags)

	return buildDefinitionModel{
		ID:                        types.StringUnknown(),
		Name:                      types.StringValue("pipeline"),
		ProjectID:                 types.StringValue("proj-guid"),
		Revision:                  types.Int64Unknown(),
		Path:                      types.StringValue(`\`),
		AgentPoolName:             types.StringValue("Azure Pipelines"),
		AgentSpecification:        types.StringNull(),
		JobAuthorizationScope:     types.StringValue("projectCollection"),
		QueueStatus:               types.StringValue("enabled"),
		SkipFirstRun:              types.BoolValue(true),
		Variable:                  types.SetNull(bdFwVarObjType),
		Repository:                repoList,
		CITrigger:                 types.ListNull(bdFwCIObjType),
		PullRequestTrigger:        types.ListNull(bdFwPRObjType),
		BuildCompletionTrigger:    types.ListNull(bdFwCompletionObjType),
		GatedCheckInTrigger:       types.ListNull(bdFwGatedObjType),
		Description:               types.StringNull(),
		BuildNumberFormat:         types.StringUnknown(),
		BadgeEnabled:              types.BoolValue(false),
		JobTimeoutInMinutes:       types.Int64Unknown(),
		JobCancelTimeoutInMinutes: types.Int64Unknown(),
		Comment:                   types.StringNull(),
		Demands:                   types.ListNull(types.StringType),
		DropLocation:              types.StringNull(),
		AgentPoolID:               types.Int64Unknown(),
		AgentPoolIsHosted:         types.BoolUnknown(),
		AuthoredBy:                types.ObjectUnknown(bdFwAuthoredByObjType.AttrTypes),
		CreatedDate:               types.StringUnknown(),
		DraftOf:                   types.ObjectUnknown(bdFwDefRefObjType.AttrTypes),
		Drafts:                    types.ListUnknown(bdFwDefRefObjType),
		Jobs:                      types.ListNull(bdFwJobObjType),
		LatestBuild:               types.ObjectUnknown(bdFwLatestBuildObjType.AttrTypes),
		Quality:                   types.StringUnknown(),
		QueueID:                   types.Int64Unknown(),
		ProcessType:               types.Int64Unknown(),
		ProcessResources:          types.ObjectUnknown(bdFwProcessResourcesObjType.AttrTypes),
		LatestCompletedBuild:      types.ObjectUnknown(bdFwLatestBuildObjType.AttrTypes),
		Properties:                types.MapUnknown(types.StringType),
		Option:                    types.ListNull(bdFwOptionObjType),
		RetentionRule:             types.ListNull(bdFwRetentionObjType),
		ProcessParameters:         types.ListNull(bdFwProcessParametersObjType),
		Schedules:                 types.ListNull(bdFwScheduleObjType),
		Tags:                      types.SetNull(types.StringType),
		VariableGroups:            types.SetNull(types.Int64Type),
		URI:                       types.StringUnknown(),
		Type:                      types.StringUnknown(),
		WebURL:                    types.StringUnknown(),
		YamlErrors:                types.ListUnknown(types.StringType),
	}
}

func prModel(t *testing.T, useYAML bool, initial, comment string) types.List {
	t.Helper()
	forks, diags := types.ListValueFrom(context.Background(), bdFwForksObjType, []buildDefinitionForksModel{{
		Enabled: types.BoolValue(false), ShareSecrets: types.BoolValue(false), AllowFullAccessToken: types.BoolValue(false),
	}})
	require.False(t, diags.HasError(), "%s", diags)
	override := types.ListValueMust(bdFwPROverrideObjType, []attr.Value{})
	if !useYAML {
		o, d := types.ListValueFrom(context.Background(), bdFwPROverrideObjType, []buildDefinitionPROverrideModel{{
			AutoCancel:   types.BoolValue(false),
			BranchFilter: filterList(t, []string{"main"}, []string{"old"}),
			PathFilter:   filterList(t, []string{"src"}, nil),
		}})
		require.False(t, d.HasError(), "%s", d)
		override = o
	}
	l, d := types.ListValueFrom(context.Background(), bdFwPRObjType, []buildDefinitionPRTriggerModel{{
		UseYAML: types.BoolValue(useYAML), InitialBranch: types.StringValue(initial),
		CommentRequired: types.StringValue(comment), Override: override, Forks: forks,
	}})
	require.False(t, d.HasError(), "%s", d)
	return l
}

// ── schema ───────────────────────────────────────────────────────────────────

func TestBuildDefinitionFramework_SchemaImplementationValid(t *testing.T) {
	t.Parallel()
	resp := &resource.SchemaResponse{}
	(&BuildDefinitionResource{}).Schema(context.Background(), resource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	diags := resp.Schema.ValidateImplementation(context.Background())
	require.False(t, diags.HasError(), "%s", diags)
}

func TestBuildDefinitionFramework_SchemaDeclaresNewFields(t *testing.T) {
	t.Parallel()
	resp := &resource.SchemaResponse{}
	(&BuildDefinitionResource{}).Schema(context.Background(), resp2req(), resp)
	for _, a := range []string{
		"description", "build_number_format", "badge_enabled", "job_timeout_in_minutes",
		"job_cancel_timeout_in_minutes", "comment", "demands", "drop_location",
		"agent_pool_id", "agent_pool_is_hosted", "authored_by", "created_date", "draft_of", "drafts",
	} {
		assert.Contains(t, resp.Schema.Attributes, a)
	}
	for _, a := range []string{"agent_pool_id", "agent_pool_is_hosted", "authored_by", "created_date", "draft_of", "drafts"} {
		assert.True(t, resp.Schema.Attributes[a].IsComputed(), "%s must be computed", a)
		assert.False(t, resp.Schema.Attributes[a].IsOptional(), "%s must not be settable", a)
	}
}

func resp2req() resource.SchemaRequest { return resource.SchemaRequest{} }

func TestBuildDefinitionFramework_RepoTypeAcceptsTfvc(t *testing.T) {
	t.Parallel()
	v := bdFwStringOneOf{values: []string{"GitHub", "TfsGit", "TfsVersionControl"}}
	assert.Contains(t, v.Description(context.Background()), "TfsVersionControl")
}

// ── stale revision (build-095) ───────────────────────────────────────────────

func wrapped(status int, typeKey string) azuredevops.WrappedError {
	return azuredevops.WrappedError{StatusCode: converter.Int(status), TypeKey: converter.String(typeKey), Message: converter.String("boom 400 revision")}
}

func TestIsStaleDefinitionError(t *testing.T) {
	t.Parallel()
	stale := wrapped(500, "CannotUpdateStaleDefinitionException")
	assert.True(t, isStaleDefinitionError(stale))
	assert.True(t, isStaleDefinitionError(&stale))
	assert.True(t, isStaleDefinitionError(errors.Join(errors.New("ctx"), stale)))

	// A message that merely mentions 400 or "revision" must NOT retry.
	assert.False(t, isStaleDefinitionError(wrapped(400, "ArgumentException")))
	assert.False(t, isStaleDefinitionError(errors.New("HTTP 400: revision is invalid")))
	assert.False(t, isStaleDefinitionError(nil))
}

func TestUpdateBdFwDefinition_RetriesOnlyStale(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	project, defID := "p", 7

	t.Run("stale revision is re-read and retried once", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		c := azdosdkmocks.NewMockBuildClient(ctrl)
		def := &build.BuildDefinition{Revision: converter.Int(1)}
		gomock.InOrder(
			c.EXPECT().UpdateDefinition(ctx, gomock.Any()).Return(nil, wrapped(500, "CannotUpdateStaleDefinitionException")),
			c.EXPECT().GetDefinition(ctx, gomock.Any()).Return(&build.BuildDefinition{Revision: converter.Int(5)}, nil),
			c.EXPECT().UpdateDefinition(ctx, gomock.Any()).DoAndReturn(func(_ context.Context, a build.UpdateDefinitionArgs) (*build.BuildDefinition, error) {
				assert.Equal(t, 5, *a.Definition.Revision)
				return &build.BuildDefinition{Id: converter.Int(7)}, nil
			}),
		)
		got, err := updateBdFwDefinition(ctx, c, project, defID, def)
		require.NoError(t, err)
		assert.Equal(t, 7, *got.Id, "the definition the service returned for the retried write is what state is built from")
	})

	t.Run("a 400 validation error is returned without retry", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		c := azdosdkmocks.NewMockBuildClient(ctrl)
		c.EXPECT().UpdateDefinition(ctx, gomock.Any()).Return(nil, wrapped(400, "ArgumentException")).Times(1)
		_, err := updateBdFwDefinition(ctx, c, project, defID, &build.BuildDefinition{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "updating build definition")
	})

	t.Run("a failing retry is reported", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		c := azdosdkmocks.NewMockBuildClient(ctrl)
		stale := wrapped(500, "CannotUpdateStaleDefinitionException")
		gomock.InOrder(
			c.EXPECT().UpdateDefinition(ctx, gomock.Any()).Return(nil, stale),
			c.EXPECT().GetDefinition(ctx, gomock.Any()).Return(&build.BuildDefinition{Revision: converter.Int(2)}, nil),
			c.EXPECT().UpdateDefinition(ctx, gomock.Any()).Return(nil, stale),
		)
		_, err := updateBdFwDefinition(ctx, c, project, defID, &build.BuildDefinition{})
		require.Error(t, err)
	})
}

func TestParseBuildDefinitionImportID(t *testing.T) {
	t.Parallel()
	p, d, err := parseBuildDefinitionImportID("proj/12")
	require.NoError(t, err)
	assert.Equal(t, "proj", p)
	assert.Equal(t, "12", d)
	for _, bad := range []string{"", "proj", "proj/", "/12", "proj/abc", "a/b/c"} {
		_, _, err := parseBuildDefinitionImportID(bad)
		assert.Error(t, err, "%q must be rejected", bad)
	}
}

// ── expand ───────────────────────────────────────────────────────────────────

func TestExpandPRTrigger_CommentRequired(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cases := []struct {
		value                 string
		required, nonTeamOnly bool
	}{
		{"", false, false}, {"All", true, false}, {"NonTeamMembers", true, true},
	}
	for _, c := range cases {
		trig, err := expandBdFwPRTrigger(ctx, prModel(t, true, "main", c.value))
		require.NoError(t, err)
		assert.Equal(t, c.required, trig["isCommentRequiredForPullRequest"], c.value)
		assert.Equal(t, c.nonTeamOnly, trig["requireCommentsForNonTeamMembersOnly"], c.value)
		assert.NotContains(t, trig, "requireCommentsStrategy", "the key does not exist in the API")
	}
}

func TestExpandPRTrigger_InitialBranchWrittenForYAML(t *testing.T) {
	t.Parallel()
	trig, err := expandBdFwPRTrigger(context.Background(), prModel(t, true, "release", ""))
	require.NoError(t, err)
	assert.Equal(t, []string{"+release"}, trig["branchFilters"])
	assert.Equal(t, []string{}, trig["pathFilters"])
	assert.Equal(t, settingsSourceTypeYAML, trig["settingsSourceType"])
}

func TestExpandPRTrigger_OverrideFilters(t *testing.T) {
	t.Parallel()
	trig, err := expandBdFwPRTrigger(context.Background(), prModel(t, false, "ignored", ""))
	require.NoError(t, err)
	assert.Equal(t, []string{"+main", "-old"}, trig["branchFilters"])
	assert.Equal(t, []string{"+src"}, trig["pathFilters"])
	assert.Equal(t, false, trig["autoCancel"])
	assert.Equal(t, settingsSourceTypeDefinition, trig["settingsSourceType"])
}

func TestExpandBuildCompletionTrigger(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := newTestModel(t)
	list, diags := types.ListValueFrom(ctx, bdFwCompletionObjType, []buildDefinitionCompletionTriggerModel{{
		DefinitionID: types.Int64Value(42), RequiresSuccessfulBuild: types.BoolValue(false),
		BranchFilter: filterList(t, []string{"refs/heads/main"}, nil),
	}})
	require.False(t, diags.HasError(), "%s", diags)
	m.BuildCompletionTrigger = list

	triggers, err := expandBdFwTriggers(ctx, m)
	require.NoError(t, err)
	require.Len(t, triggers, 1)
	trig := triggers[0].(map[string]interface{})
	assert.Equal(t, "buildCompletion", trig["triggerType"])
	assert.Equal(t, []string{"+refs/heads/main"}, trig["branchFilters"])
	assert.Equal(t, false, trig["requiresSuccessfulBuild"])
	def := trig["definition"].(map[string]interface{})
	assert.Equal(t, 42, def["id"])
	assert.Equal(t, "proj-guid", def["project"].(map[string]interface{})["id"], "the service requires the project on the referenced definition")
}

func TestExpandGatedCheckInTrigger(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	list, diags := types.ListValueFrom(ctx, bdFwGatedObjType, []buildDefinitionGatedTriggerModel{{
		RunContinuousIntegration: types.BoolValue(true), UseWorkspaceMappings: types.BoolValue(true),
		PathFilter: filterList(t, []string{"$/Proj/src"}, []string{"$/Proj/docs"}),
	}})
	require.False(t, diags.HasError(), "%s", diags)
	trig, err := expandBdFwGatedTrigger(ctx, list)
	require.NoError(t, err)
	assert.Equal(t, "gatedCheckIn", trig["triggerType"])
	assert.Equal(t, []string{"+$/Proj/src", "-$/Proj/docs"}, trig["pathFilters"])
	assert.Equal(t, true, trig["runContinuousIntegration"])
	assert.Equal(t, true, trig["useWorkspaceMappings"])
}

func TestExpandDefinition_ScalarFields(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := newTestModel(t)
	m.Description = types.StringValue("desc")
	m.BuildNumberFormat = types.StringValue("$(Date:yyyyMMdd)$(Rev:.r)")
	m.BadgeEnabled = types.BoolValue(true)
	m.JobTimeoutInMinutes = types.Int64Value(45)
	m.JobCancelTimeoutInMinutes = types.Int64Value(10)
	m.Comment = types.StringValue("why")
	m.DropLocation = types.StringValue(`\\share\drop`)
	m.Demands = strList(t, "npm", "Agent.Version -gtVersion 2.0.0")

	def, err := (&BuildDefinitionResource{}).expandBuildDefinitionFw(ctx, m, "")
	require.NoError(t, err)
	assert.Equal(t, "desc", *def.Description)
	assert.Equal(t, "$(Date:yyyyMMdd)$(Rev:.r)", *def.BuildNumberFormat)
	assert.True(t, *def.BadgeEnabled)
	assert.Equal(t, 45, *def.JobTimeoutInMinutes)
	assert.Equal(t, 10, *def.JobCancelTimeoutInMinutes)
	assert.Equal(t, "why", *def.Comment)
	assert.Equal(t, `\\share\drop`, *def.DropLocation)
	assert.Equal(t, []interface{}{"npm", "Agent.Version -gtVersion 2.0.0"}, *def.Demands)
	assert.Nil(t, def.Revision, "a create carries no revision")
	assert.Equal(t, "repo-guid", *def.Repository.Id)
	assert.IsType(t, &build.YamlProcess{}, def.Process)
}

func TestExpandDefinition_UnsetOptionalFieldsAreOmitted(t *testing.T) {
	t.Parallel()
	def, err := (&BuildDefinitionResource{}).expandBuildDefinitionFw(context.Background(), newTestModel(t), "9")
	require.NoError(t, err)
	assert.Nil(t, def.Description)
	assert.Nil(t, def.BuildNumberFormat)
	assert.Nil(t, def.JobTimeoutInMinutes)
	assert.Nil(t, def.Demands)
	assert.Equal(t, 9, *def.Id)
}

func TestExpandDefinition_AgentSpecificationReachesTheAPI(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.AgentSpecification = types.StringValue("ubuntu-latest")
	def, err := (&BuildDefinitionResource{}).expandBuildDefinitionFw(context.Background(), m, "")
	require.NoError(t, err)
	proc, ok := def.Process.(map[string]interface{})
	require.True(t, ok, "process must be sent as a map carrying the target")
	assert.Equal(t, "azure-pipelines.yml", proc["yamlFilename"])
	spec := proc["target"].(map[string]interface{})["agentSpecification"].(map[string]interface{})
	assert.Equal(t, "ubuntu-latest", spec["identifier"])
}

func TestExpandVariables_DefaultsAndSecrets(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	set, diags := types.SetValueFrom(ctx, bdFwVarObjType, []buildDefinitionVariableModel{
		{Name: types.StringValue("plain"), Value: types.StringValue("v"), SecretValue: types.StringNull(), IsSecret: types.BoolNull(), AllowOverride: types.BoolNull()},
		{Name: types.StringValue("sec"), Value: types.StringNull(), SecretValue: types.StringValue("s3"), IsSecret: types.BoolValue(true), AllowOverride: types.BoolValue(false)},
	})
	require.False(t, diags.HasError(), "%s", diags)
	vars, err := expandBdFwVariables(ctx, set)
	require.NoError(t, err)
	require.NotNil(t, vars)
	plain := (*vars)["plain"]
	assert.Equal(t, "v", *plain.Value)
	assert.False(t, *plain.IsSecret)
	assert.True(t, *plain.AllowOverride, "allow_override defaults to true")
	sec := (*vars)["sec"]
	assert.Equal(t, "s3", *sec.Value)
	assert.True(t, *sec.IsSecret)
	assert.False(t, *sec.AllowOverride)

	none, err := expandBdFwVariables(ctx, types.SetValueMust(bdFwVarObjType, []attr.Value{}))
	require.NoError(t, err)
	assert.Nil(t, none)
}

// ── flatten ──────────────────────────────────────────────────────────────────

func TestFlattenYmlPath_FromProcessMap(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "ci/azure-pipelines.yml", bdFwYamlFilename(map[string]interface{}{"type": float64(2), "yamlFilename": "ci/azure-pipelines.yml"}))
	assert.Equal(t, "a.yml", bdFwYamlFilename(&build.YamlProcess{YamlFilename: converter.String("a.yml")}))
	assert.Equal(t, "", bdFwYamlFilename(nil))
	assert.Equal(t, "", bdFwYamlFilename(map[string]interface{}{"type": float64(1)}))
}

func apiDefinition() *build.BuildDefinition {
	return &build.BuildDefinition{
		Id:       converter.Int(11),
		Name:     converter.String("pipeline"),
		Path:     converter.String(`\`),
		Revision: converter.Int(3),
		Process:  map[string]interface{}{"type": float64(2), "yamlFilename": "azure-pipelines.yml"},
		Repository: &build.BuildRepository{
			Id: converter.String("repo-guid"), Name: converter.String("friendly-repo"), Type: converter.String("TfsGit"),
			DefaultBranch: converter.String("refs/heads/main"), Url: converter.String("https://x/_git/friendly-repo"),
			Properties: &map[string]string{"connectedServiceId": "", "reportBuildStatus": "true"},
		},
		Queue: &build.AgentPoolQueue{Pool: &build.TaskAgentPoolReference{
			Id: converter.Int(9), Name: converter.String("Azure Pipelines"), IsHosted: converter.Bool(true),
		}},
		AuthoredBy: &webapi.IdentityRef{
			Id: converter.String("id-1"), DisplayName: converter.String("Dev"), UniqueName: converter.String("dev@example.invalid"),
		},
		CreatedDate: &azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)},
	}
}

func TestFlattenDefinition_ReadsRepositoryAndComputedFields(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := newTestModel(t)
	require.NoError(t, flattenBdFwDefinition(ctx, apiDefinition(), "proj-guid", &m))

	var repos []buildDefinitionRepositoryModel
	require.False(t, m.Repository.ElementsAs(ctx, &repos, false).HasError())
	require.Len(t, repos, 1)
	assert.Equal(t, "azure-pipelines.yml", repos[0].YmlPath.ValueString(), "yml_path must be recovered from the map-typed process")
	assert.Equal(t, "friendly-repo", repos[0].Name.ValueString(), "repository.name must be read back")
	assert.Equal(t, "repo-guid", repos[0].RepoID.ValueString())

	assert.Equal(t, int64(9), m.AgentPoolID.ValueInt64())
	assert.True(t, m.AgentPoolIsHosted.ValueBool())
	assert.Equal(t, "2026-01-02T03:04:05Z", m.CreatedDate.ValueString())
	assert.Equal(t, int64(3), m.Revision.ValueInt64())
	assert.Equal(t, "id-1", m.AuthoredBy.Attributes()["id"].(types.String).ValueString())
	assert.Equal(t, "Dev", m.AuthoredBy.Attributes()["display_name"].(types.String).ValueString())
	assert.True(t, m.DraftOf.IsNull())
	assert.Empty(t, m.Drafts.Elements())
	assert.False(t, m.Drafts.IsNull())
	assert.True(t, m.BuildNumberFormat.IsNull(), "an unreported computed value resolves to null, never stays unknown")
	assert.True(t, m.JobTimeoutInMinutes.IsNull())
	assert.False(t, m.BadgeEnabled.ValueBool())
	assert.True(t, m.Demands.IsNull())
	assert.True(t, m.Description.IsNull())
}

func TestFlattenDefinition_ReadsOptionalFields(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	def := apiDefinition()
	def.Description = converter.String("desc")
	def.BuildNumberFormat = converter.String("fmt")
	def.BadgeEnabled = converter.Bool(true)
	def.JobTimeoutInMinutes = converter.Int(45)
	def.JobCancelTimeoutInMinutes = converter.Int(10)
	def.Comment = converter.String("why")
	def.Demands = &[]interface{}{"npm", "Agent.Name -equals x"}
	def.DraftOf = &build.DefinitionReference{Id: converter.Int(5), Name: converter.String("base")}
	def.Drafts = &[]build.DefinitionReference{{Id: converter.Int(6), Name: converter.String("d")}}
	def.Process = map[string]interface{}{
		"type": float64(2), "yamlFilename": "p.yml",
		"target": map[string]interface{}{"agentSpecification": map[string]interface{}{"identifier": "ubuntu-latest"}},
	}

	m := newTestModel(t)
	m.DropLocation = types.StringValue("kept")
	require.NoError(t, flattenBdFwDefinition(ctx, def, "proj-guid", &m))

	assert.Equal(t, "desc", m.Description.ValueString())
	assert.Equal(t, "fmt", m.BuildNumberFormat.ValueString())
	assert.True(t, m.BadgeEnabled.ValueBool())
	assert.Equal(t, int64(45), m.JobTimeoutInMinutes.ValueInt64())
	assert.Equal(t, int64(10), m.JobCancelTimeoutInMinutes.ValueInt64())
	assert.Equal(t, "why", m.Comment.ValueString())
	assert.Equal(t, "kept", m.DropLocation.ValueString(), "dropLocation is not echoed for YAML pipelines: the configured value is kept")
	assert.Equal(t, "ubuntu-latest", m.AgentSpecification.ValueString())
	assert.Len(t, m.Demands.Elements(), 2)
	assert.Equal(t, int64(5), m.DraftOf.Attributes()["id"].(types.Int64).ValueInt64())
	assert.Len(t, m.Drafts.Elements(), 1)
}

func TestFlattenDefinition_AgentSpecificationKeptWhenNotEchoed(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.AgentSpecification = types.StringValue("windows-latest")
	require.NoError(t, flattenBdFwDefinition(context.Background(), apiDefinition(), "proj-guid", &m))
	assert.Equal(t, "windows-latest", m.AgentSpecification.ValueString())
}

func TestFlattenDefinition_ImportDefaultsSkipFirstRun(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.SkipFirstRun = types.BoolNull()
	require.NoError(t, flattenBdFwDefinition(context.Background(), apiDefinition(), "proj-guid", &m))
	assert.True(t, m.SkipFirstRun.ValueBool())
}

func TestFlattenVariables(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("no variables from the API is drift against a configured set", func(t *testing.T) {
		prior, diags := types.SetValueFrom(ctx, bdFwVarObjType, []buildDefinitionVariableModel{{
			Name: types.StringValue("gone"), Value: types.StringValue("x"), SecretValue: types.StringNull(),
			IsSecret: types.BoolNull(), AllowOverride: types.BoolNull(),
		}})
		require.False(t, diags.HasError(), "%s", diags)
		for _, api := range []*map[string]build.BuildDefinitionVariable{nil, {}} {
			got, err := flattenBdFwVariables(ctx, api, prior)
			require.NoError(t, err)
			assert.False(t, got.IsNull())
			assert.Empty(t, got.Elements(), "out-of-band removal of every variable must show as drift, not keep the plan value")
		}
	})

	t.Run("API omissions map to the defaults and fold to null", func(t *testing.T) {
		api := &map[string]build.BuildDefinitionVariable{
			"plain":  {Value: converter.String("hello"), AllowOverride: converter.Bool(true)},
			"secret": {IsSecret: converter.Bool(true)},
		}
		prior, diags := types.SetValueFrom(ctx, bdFwVarObjType, []buildDefinitionVariableModel{
			{Name: types.StringValue("plain"), Value: types.StringValue("hello"), SecretValue: types.StringNull(), IsSecret: types.BoolNull(), AllowOverride: types.BoolNull()},
			{Name: types.StringValue("secret"), Value: types.StringNull(), SecretValue: types.StringValue("s3"), IsSecret: types.BoolValue(true), AllowOverride: types.BoolValue(false)},
		})
		require.False(t, diags.HasError(), "%s", diags)
		got, err := flattenBdFwVariables(ctx, api, prior)
		require.NoError(t, err)
		// The set round-trips exactly onto the prior one: no spurious diff.
		assert.True(t, prior.Equal(got), "flattened %s != prior %s", got, prior)
	})

	t.Run("a variable cleared out of band is drift", func(t *testing.T) {
		prior, _ := types.SetValueFrom(ctx, bdFwVarObjType, []buildDefinitionVariableModel{{
			Name: types.StringValue("v"), Value: types.StringValue("x"), SecretValue: types.StringNull(), IsSecret: types.BoolNull(), AllowOverride: types.BoolNull(),
		}})
		got, err := flattenBdFwVariables(ctx, &map[string]build.BuildDefinitionVariable{"v": {AllowOverride: converter.Bool(true)}}, prior)
		require.NoError(t, err)
		assert.False(t, prior.Equal(got))
	})
}

func TestFlattenTriggers_PullRequest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := newTestModel(t)
	trigger := map[string]interface{}{
		"triggerType": "pullRequest", "settingsSourceType": float64(2),
		"isCommentRequiredForPullRequest": true, "requireCommentsForNonTeamMembersOnly": true,
		"branchFilters": []interface{}{"+release"}, "pathFilters": []interface{}{},
		"forks": map[string]interface{}{"enabled": true, "allowSecrets": false},
	}
	require.NoError(t, (&BuildDefinitionResource{}).flattenTriggersIntoModel(ctx, []interface{}{trigger}, &m))

	var prs []buildDefinitionPRTriggerModel
	require.False(t, m.PullRequestTrigger.ElementsAs(ctx, &prs, false).HasError())
	require.Len(t, prs, 1)
	assert.Equal(t, "NonTeamMembers", prs[0].CommentRequired.ValueString())
	assert.Equal(t, "release", prs[0].InitialBranch.ValueString())
	assert.True(t, prs[0].UseYAML.ValueBool())
	assert.Empty(t, prs[0].Override.Elements())
}

func TestFlattenTriggers_PullRequestOverrideKeepsConfiguredInitialBranch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := newTestModel(t)
	m.PullRequestTrigger = prModel(t, false, "configured", "")
	trigger := map[string]interface{}{
		"triggerType": "pullRequest", "settingsSourceType": float64(1), "autoCancel": false,
		"isCommentRequiredForPullRequest": false, "requireCommentsForNonTeamMembersOnly": false,
		"branchFilters": []interface{}{"+main", "-old"}, "pathFilters": []interface{}{"+src"},
		"forks": map[string]interface{}{"enabled": false, "allowSecrets": false},
	}
	require.NoError(t, (&BuildDefinitionResource{}).flattenTriggersIntoModel(ctx, []interface{}{trigger}, &m))
	var prs []buildDefinitionPRTriggerModel
	require.False(t, m.PullRequestTrigger.ElementsAs(ctx, &prs, false).HasError())
	assert.Equal(t, "configured", prs[0].InitialBranch.ValueString(), "initial_branch is not an echoed value outside YAML mode")
	assert.True(t, prModel(t, false, "configured", "").Equal(m.PullRequestTrigger), "a stored override trigger must flatten back onto its configuration")
}

func TestFlattenTriggers_CompletionAndGated(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := newTestModel(t)
	triggers := []interface{}{
		map[string]interface{}{
			"triggerType": "buildCompletion", "requiresSuccessfulBuild": true,
			"branchFilters": []interface{}{"+refs/heads/main"},
			"definition":    map[string]interface{}{"id": float64(42)},
		},
		map[string]interface{}{
			"triggerType": "gatedCheckIn", "runContinuousIntegration": true, "useWorkspaceMappings": false,
			"pathFilters": []interface{}{"+$/P/src", "-$/P/docs"},
		},
	}
	require.NoError(t, (&BuildDefinitionResource{}).flattenTriggersIntoModel(ctx, triggers, &m))

	var cts []buildDefinitionCompletionTriggerModel
	require.False(t, m.BuildCompletionTrigger.ElementsAs(ctx, &cts, false).HasError())
	require.Len(t, cts, 1)
	assert.Equal(t, int64(42), cts[0].DefinitionID.ValueInt64())
	assert.True(t, cts[0].RequiresSuccessfulBuild.ValueBool())
	assert.True(t, filterList(t, []string{"refs/heads/main"}, nil).Equal(cts[0].BranchFilter))

	var gts []buildDefinitionGatedTriggerModel
	require.False(t, m.GatedCheckInTrigger.ElementsAs(ctx, &gts, false).HasError())
	require.Len(t, gts, 1)
	assert.True(t, gts[0].RunContinuousIntegration.ValueBool())
	assert.False(t, gts[0].UseWorkspaceMappings.ValueBool())
	assert.True(t, filterList(t, []string{"$/P/src"}, []string{"$/P/docs"}).Equal(gts[0].PathFilter))
}

func TestFlattenTriggers_AbsentKindsBecomeEmptyLists(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	m.CITrigger = types.ListValueMust(bdFwCIObjType, []attr.Value{types.ObjectNull(bdFwCIObjType.AttrTypes)})
	require.NoError(t, (&BuildDefinitionResource{}).flattenTriggersIntoModel(context.Background(), nil, &m))
	for _, l := range []types.List{m.CITrigger, m.PullRequestTrigger, m.BuildCompletionTrigger, m.GatedCheckInTrigger} {
		assert.False(t, l.IsNull())
		assert.Empty(t, l.Elements())
	}
}

// revision changes on every update: a UseStateForUnknown on it makes the plan promise the old
// revision and the apply return the new one ("inconsistent result after apply").
func TestBuildDefinitionFramework_RevisionHasNoStateForUnknown(t *testing.T) {
	t.Parallel()
	resp := &resource.SchemaResponse{}
	(&BuildDefinitionResource{}).Schema(context.Background(), resource.SchemaRequest{}, resp)
	rev, ok := resp.Schema.Attributes["revision"].(rschema.Int64Attribute)
	require.True(t, ok)
	assert.Empty(t, rev.PlanModifiers)
	assert.True(t, rev.Computed)
}
