//go:build all || build

package build

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func build03ArtifactsRead(t *testing.T, env build03Env, cfg buildArtifactsDataSourceModel) (*datasource.ReadResponse, buildArtifactsDataSourceModel) {
	t.Helper()
	d := &BuildArtifactsDataSource{client: env.client}
	s := build03DataSourceSchema(t, d)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: build03DataSourceConfig(t, s, &cfg)}, resp)
	var out buildArtifactsDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func build03ArtifactsConfig(name types.String) buildArtifactsDataSourceModel {
	return buildArtifactsDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"), BuildID: types.Int64Value(129),
		Name: name, Artifacts: nil,
	}
}

func build03SampleArtifact(id int, name string) build.BuildArtifact {
	typ, data, dl, url := "Container", "#/1/drop", "https://dl/"+name, "https://res/"+name
	props := map[string]string{"artifactsize": "42"}
	src := "job-1"
	return build.BuildArtifact{
		Id: &id, Name: &name, Source: &src,
		Resource: &build.ArtifactResource{Type: &typ, Data: &data, DownloadUrl: &dl, Url: &url, Properties: &props},
	}
}

func TestBuildArtifactsDataSource_Schema(t *testing.T) {
	s := build03DataSourceSchema(t, NewBuildArtifactsDataSource())
	assert.True(t, s.Attributes["project_id"].IsRequired())
	assert.True(t, s.Attributes["build_id"].IsRequired())
	assert.True(t, s.Attributes["name"].IsOptional())
	assert.True(t, s.Attributes["artifacts"].IsComputed())
}

func TestBuildArtifactsDataSource_ReadsEveryArtifactOfABuild(t *testing.T) {
	env := build03NewEnv(t)
	list := []build.BuildArtifact{build03SampleArtifact(1, "drop"), build03SampleArtifact(2, "logs")}
	env.mock.EXPECT().GetArtifacts(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetArtifactsArgs) (*[]build.BuildArtifact, error) {
			assert.Equal(t, "proj", *args.Project)
			assert.Equal(t, 129, *args.BuildId)
			return &list, nil
		},
	)

	resp, got := build03ArtifactsRead(t, env, build03ArtifactsConfig(types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proj/129", got.ID.ValueString())
	require.Len(t, got.Artifacts, 2)
	assert.Equal(t, "drop", got.Artifacts[0].Name.ValueString())
	assert.Equal(t, int64(1), got.Artifacts[0].ID.ValueInt64())
	assert.Equal(t, "Container", got.Artifacts[0].ResourceType.ValueString())
	assert.Equal(t, "https://dl/drop", got.Artifacts[0].DownloadURL.ValueString())
	assert.Equal(t, "job-1", got.Artifacts[0].Source.ValueString())
	assert.Equal(t, "42", got.Artifacts[0].Properties.Elements()["artifactsize"].(types.String).ValueString())
}

func TestBuildArtifactsDataSource_BuildWithoutArtifactsReadsAsEmptyList(t *testing.T) {
	env := build03NewEnv(t)
	empty := []build.BuildArtifact{}
	env.mock.EXPECT().GetArtifacts(gomock.Any(), gomock.Any()).Return(&empty, nil)

	resp, got := build03ArtifactsRead(t, env, build03ArtifactsConfig(types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.NotNil(t, got.Artifacts)
	assert.Empty(t, got.Artifacts)
}

func TestBuildArtifactsDataSource_NameReadsOneArtifact(t *testing.T) {
	env := build03NewEnv(t)
	one := build03SampleArtifact(7, "drop")
	env.mock.EXPECT().GetArtifact(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetArtifactArgs) (*build.BuildArtifact, error) {
			assert.Equal(t, "drop", *args.ArtifactName)
			return &one, nil
		},
	)

	resp, got := build03ArtifactsRead(t, env, build03ArtifactsConfig(types.StringValue("drop")))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proj/129/drop", got.ID.ValueString())
	require.Len(t, got.Artifacts, 1)
	assert.Equal(t, int64(7), got.Artifacts[0].ID.ValueInt64())
}

func TestBuildArtifactsDataSource_UnknownNameIsAnError(t *testing.T) {
	env := build03NewEnv(t)
	env.mock.EXPECT().GetArtifact(gomock.Any(), gomock.Any()).Return(nil, build03NotFound())

	resp, _ := build03ArtifactsRead(t, env, build03ArtifactsConfig(types.StringValue("zzz")))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
}

func TestBuildArtifactsDataSource_APIErrorIsReturned(t *testing.T) {
	env := build03NewEnv(t)
	env.mock.EXPECT().GetArtifacts(gomock.Any(), gomock.Any()).Return(nil, build03Err(500, "Boom", "boom"))

	resp, _ := build03ArtifactsRead(t, env, build03ArtifactsConfig(types.StringNull()))
	require.True(t, resp.Diagnostics.HasError())
}
