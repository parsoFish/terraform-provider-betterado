//go:build all || build

package build

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func build05LogsConfig() *buildLogsModel {
	return &buildLogsModel{ID: types.StringNull(), ProjectID: types.StringValue("proj"), BuildID: types.Int64Value(129)}
}

func TestBuildLogs_SchemaAndMetadata(t *testing.T) {
	t.Parallel()
	s := build05Schema(t, NewBuildLogsDataSource())
	assert.True(t, s.Attributes["project_id"].IsRequired())
	assert.True(t, s.Attributes["build_id"].IsRequired())
	assert.True(t, s.Attributes["logs"].IsComputed())
	var resp datasource.MetadataResponse
	NewBuildLogsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_build_logs", resp.TypeName)
}

func TestBuildLogs_ReadMapsRows(t *testing.T) {
	t.Parallel()
	env := build05NewEnv(t)
	at := &azuredevops.Time{Time: time.Date(2026, 7, 3, 6, 51, 43, 0, time.UTC)}
	lines := uint64(17)
	env.mock.EXPECT().GetBuildLogs(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetBuildLogsArgs) (*[]build.BuildLog, error) {
			assert.Equal(t, "proj", *args.Project)
			assert.Equal(t, 129, *args.BuildId)
			return &[]build.BuildLog{
				{Id: build05Int(1), Type: build05Str("Container"), LineCount: &lines, CreatedOn: at, LastChangedOn: at},
				{Id: build05Int(2)},
			}, nil
		},
	)
	resp := build05DataSourceRead(t, &BuildLogsDataSource{client: env.client}, build05LogsConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var out buildLogsModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())

	assert.Equal(t, "proj/129", out.ID.ValueString())
	require.Len(t, out.Logs, 2)
	assert.Equal(t, int64(1), out.Logs[0].ID.ValueInt64())
	assert.Equal(t, "Container", out.Logs[0].Type.ValueString())
	assert.Equal(t, int64(17), out.Logs[0].LineCount.ValueInt64())
	assert.Equal(t, "2026-07-03T06:51:43Z", out.Logs[0].CreatedOn.ValueString())
	assert.True(t, out.Logs[1].LineCount.IsNull())
	assert.True(t, out.Logs[1].CreatedOn.IsNull())
}

func TestBuildLogs_NoLogsIsEmptyList(t *testing.T) {
	t.Parallel()
	env := build05NewEnv(t)
	env.mock.EXPECT().GetBuildLogs(gomock.Any(), gomock.Any()).Return(nil, nil)
	resp := build05DataSourceRead(t, &BuildLogsDataSource{client: env.client}, build05LogsConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var out buildLogsModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	assert.NotNil(t, out.Logs)
	assert.Empty(t, out.Logs)
}

func TestBuildLogs_NotFoundAndOtherErrors(t *testing.T) {
	t.Parallel()
	env := build05NewEnv(t)
	env.mock.EXPECT().GetBuildLogs(gomock.Any(), gomock.Any()).Return(nil, build05NotFound())
	resp := build05DataSourceRead(t, &BuildLogsDataSource{client: env.client}, build05LogsConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Build not found", resp.Diagnostics.Errors()[0].Summary())

	env = build05NewEnv(t)
	env.mock.EXPECT().GetBuildLogs(gomock.Any(), gomock.Any()).Return(nil, build05Err(500, "Boom", "boom"))
	resp = build05DataSourceRead(t, &BuildLogsDataSource{client: env.client}, build05LogsConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error reading build logs", resp.Diagnostics.Errors()[0].Summary())
}
