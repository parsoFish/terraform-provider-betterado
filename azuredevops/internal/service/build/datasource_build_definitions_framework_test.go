//go:build all || build

package build

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func build05DefinitionsConfig() *buildDefinitionsModel {
	return &buildDefinitionsModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"), Name: types.StringNull(), Path: types.StringNull(),
		RepositoryID: types.StringNull(), RepositoryType: types.StringNull(), QueryOrder: types.StringNull(), Top: types.Int64Null(),
		Tags: types.SetNull(types.StringType), ProcessType: types.Int64Null(), TaskID: types.StringNull(),
		YamlFilename: types.StringNull(), IncludeLatestBuild: types.BoolNull(),
	}
}

func TestBuildDefinitions_SchemaAndMetadata(t *testing.T) {
	t.Parallel()
	s := build05Schema(t, NewBuildDefinitionsDataSource())
	assert.True(t, s.Attributes["project_id"].IsRequired())
	for _, name := range []string{"name", "path", "repository_id", "repository_type", "query_order", "top", "tags", "process_type", "task_id", "yaml_filename", "include_latest_builds"} {
		assert.True(t, s.Attributes[name].IsOptional(), name)
	}
	assert.True(t, s.Attributes["definitions"].IsComputed())
	var resp datasource.MetadataResponse
	NewBuildDefinitionsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_build_definitions", resp.TypeName)
}

func TestBuildDefinitions_GUIDPattern(t *testing.T) {
	t.Parallel()
	assert.True(t, buildDefinitionsGUIDPattern.MatchString("5d58cc01-7c75-450c-be18-a388ddb129ec"))
	assert.True(t, buildDefinitionsGUIDPattern.MatchString("5D58CC01-7C75-450C-BE18-A388DDB129EC"))
	for _, bad := range []string{"", "not-a-guid", "5d58cc017c75450cbe18a388ddb129ec", "5d58cc01-7c75-450c-be18-a388ddb129ec "} {
		assert.False(t, buildDefinitionsGUIDPattern.MatchString(bad), bad)
	}
}

func TestBuildDefinitions_ArgsMapEveryFilter(t *testing.T) {
	t.Parallel()
	cfg := build05DefinitionsConfig()
	cfg.Name = types.StringValue("ci-*")
	cfg.Path = types.StringValue(`\Team`)
	cfg.RepositoryID = types.StringValue("repo-1")
	cfg.RepositoryType = types.StringValue("TfsGit")
	cfg.QueryOrder = types.StringValue("definitionNameDescending")
	cfg.Top = types.Int64Value(5)
	cfg.Tags = types.SetValueMust(types.StringType, []attr.Value{types.StringValue("b"), types.StringValue("a")})
	cfg.ProcessType = types.Int64Value(2)
	cfg.TaskID = types.StringValue("5d58cc01-7c75-450c-be18-a388ddb129ec")
	cfg.YamlFilename = types.StringValue("azure-pipelines.yml")
	cfg.IncludeLatestBuild = types.BoolValue(true)

	args, diags := buildDefinitionsArgs(context.Background(), *cfg)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, "proj", *args.Project)
	assert.Equal(t, "ci-*", *args.Name)
	assert.Equal(t, `\Team`, *args.Path)
	assert.Equal(t, "repo-1", *args.RepositoryId)
	assert.Equal(t, "TfsGit", *args.RepositoryType)
	assert.Equal(t, build.DefinitionQueryOrderValues.DefinitionNameDescending, *args.QueryOrder)
	assert.Equal(t, 5, *args.Top)
	assert.ElementsMatch(t, []string{"a", "b"}, *args.TagFilters)
	assert.Equal(t, 2, *args.ProcessType)
	assert.Equal(t, uuid.MustParse("5d58cc01-7c75-450c-be18-a388ddb129ec"), *args.TaskIdFilter)
	assert.Equal(t, "azure-pipelines.yml", *args.YamlFilename)
	assert.True(t, *args.IncludeAllProperties, "the service applies the file name filter to full definitions only")
	assert.True(t, *args.IncludeLatestBuilds)
}

func TestBuildDefinitions_ArgsWithoutFiltersSendNone(t *testing.T) {
	t.Parallel()
	args, diags := buildDefinitionsArgs(context.Background(), *build05DefinitionsConfig())
	require.False(t, diags.HasError())
	assert.Equal(t, build.GetDefinitionsArgs{Project: args.Project}, args)
}

func TestBuildDefinitions_ArgsRejectBadTaskID(t *testing.T) {
	t.Parallel()
	cfg := build05DefinitionsConfig()
	cfg.TaskID = types.StringValue("nope")
	_, diags := buildDefinitionsArgs(context.Background(), *cfg)
	require.True(t, diags.HasError())
}

func TestBuildDefinitions_ReadMapsRows(t *testing.T) {
	t.Parallel()
	env := build05NewEnv(t)
	at := &azuredevops.Time{Time: time.Date(2026, 7, 3, 6, 0, 0, 0, time.UTC)}
	typ, qs, quality := build.DefinitionTypeValues.Build, build.DefinitionQueueStatusValues.Enabled, build.DefinitionQualityValues.Definition
	result := build.BuildResultValues.Succeeded
	env.mock.EXPECT().GetDefinitions(gomock.Any(), gomock.Any()).Return(&build.GetDefinitionsResponseValue{Value: []build.BuildDefinitionReference{
		{
			Id: build05Int(79), Name: build05Str("ci"), Path: build05Str(`\`), Revision: build05Int(3), Type: &typ, QueueStatus: &qs, Quality: &quality,
			Uri: build05Str("vstfs:///Build/Definition/79"), CreatedDate: at,
			AuthoredBy:           &webapi.IdentityRef{Id: build05Str("u1"), DisplayName: build05Str("Ada")},
			Queue:                &build.AgentPoolQueue{Id: build05Int(1917), Name: build05Str("Azure Pipelines")},
			LatestBuild:          &build.Build{Id: build05Int(200), BuildNumber: build05Str("20260703.2")},
			LatestCompletedBuild: &build.Build{Id: build05Int(199), BuildNumber: build05Str("20260703.1"), Result: &result},
		},
		{Id: build05Int(80), Name: build05Str("bare")},
	}}, nil)

	resp := build05DataSourceRead(t, &BuildDefinitionsDataSource{client: env.client}, build05DefinitionsConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var out buildDefinitionsModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())

	assert.Equal(t, "proj", out.ID.ValueString())
	require.Len(t, out.Definitions, 2)
	d := out.Definitions[0]
	assert.Equal(t, int64(79), d.ID.ValueInt64())
	assert.Equal(t, "ci", d.Name.ValueString())
	assert.Equal(t, int64(3), d.Revision.ValueInt64())
	assert.Equal(t, "build", d.Type.ValueString())
	assert.Equal(t, "enabled", d.QueueStatus.ValueString())
	assert.Equal(t, "definition", d.Quality.ValueString())
	assert.Equal(t, "2026-07-03T06:00:00Z", d.CreatedDate.ValueString())
	assert.Equal(t, "Ada", d.AuthoredByDisplayName.ValueString())
	assert.Equal(t, int64(1917), d.QueueID.ValueInt64())
	assert.Equal(t, int64(200), d.LatestBuildID.ValueInt64())
	assert.Equal(t, "20260703.1", d.LatestCompletedBuildNo.ValueString())
	assert.Equal(t, "succeeded", d.LatestCompletedBuildState.ValueString())
	bare := out.Definitions[1]
	assert.True(t, bare.Type.IsNull())
	assert.True(t, bare.QueueID.IsNull())
	assert.True(t, bare.LatestBuildID.IsNull())
	assert.True(t, bare.AuthoredByID.IsNull())
}

func TestBuildDefinitions_EmptyAndError(t *testing.T) {
	t.Parallel()
	env := build05NewEnv(t)
	env.mock.EXPECT().GetDefinitions(gomock.Any(), gomock.Any()).Return(&build.GetDefinitionsResponseValue{}, nil)
	resp := build05DataSourceRead(t, &BuildDefinitionsDataSource{client: env.client}, build05DefinitionsConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var out buildDefinitionsModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	assert.NotNil(t, out.Definitions)
	assert.Empty(t, out.Definitions)

	env = build05NewEnv(t)
	env.mock.EXPECT().GetDefinitions(gomock.Any(), gomock.Any()).Return(nil, build05Err(500, "Boom", "boom"))
	resp = build05DataSourceRead(t, &BuildDefinitionsDataSource{client: env.client}, build05DefinitionsConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error reading build definitions", resp.Diagnostics.Errors()[0].Summary())
}
