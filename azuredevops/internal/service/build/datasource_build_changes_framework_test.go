//go:build all || build

package build

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func build03ChangesConfig() buildChangesDataSourceModel {
	return buildChangesDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"),
		BuildID: types.Int64Null(), FromBuildID: types.Int64Null(), ToBuildID: types.Int64Null(),
		Top: types.Int64Null(), IncludeSourceChange: types.BoolNull(),
	}
}

func build03ChangesRead(t *testing.T, env build03Env, cfg buildChangesDataSourceModel) (*datasource.ReadResponse, buildChangesDataSourceModel) {
	t.Helper()
	d := &BuildChangesDataSource{client: env.client}
	s := build03DataSourceSchema(t, d)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: build03DataSourceConfig(t, s, &cfg)}, resp)
	var out buildChangesDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func build03Change(sha, message string) build.Change {
	typ, who, unique, pusher := "TfsGit", "Ada", "ada@example.invalid", "pusher-1"
	when := azuredevops.Time{Time: time.Date(2026, 6, 12, 13, 11, 3, 0, time.UTC)}
	truncated := false
	return build.Change{
		Id: &sha, Message: &message, Type: &typ, MessageTruncated: &truncated, Pusher: &pusher, Timestamp: &when,
		Author: &webapi.IdentityRef{DisplayName: &who, UniqueName: &unique},
	}
}

// validateConfig runs the data source's config validators against cfg and reports whether any failed.
func build03ChangesConfigRejected(t *testing.T, cfg buildChangesDataSourceModel) bool {
	t.Helper()
	d := &BuildChangesDataSource{}
	s := build03DataSourceSchema(t, d)
	failed := false
	for _, v := range d.ConfigValidators(context.Background()) {
		resp := &datasource.ValidateConfigResponse{}
		v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: build03DataSourceConfig(t, s, &cfg)}, resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return failed
}

func TestBuildChangesDataSource_ConfigValidators(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*buildChangesDataSourceModel)
		reject bool
	}{
		{"build id only", func(m *buildChangesDataSourceModel) { m.BuildID = types.Int64Value(5) }, false},
		{"range", func(m *buildChangesDataSourceModel) {
			m.FromBuildID = types.Int64Value(1)
			m.ToBuildID = types.Int64Value(5)
		}, false},
		{"neither", func(*buildChangesDataSourceModel) {}, true},
		{"build id and range", func(m *buildChangesDataSourceModel) {
			m.BuildID = types.Int64Value(5)
			m.FromBuildID = types.Int64Value(1)
			m.ToBuildID = types.Int64Value(5)
		}, true},
		{"from without to", func(m *buildChangesDataSourceModel) { m.FromBuildID = types.Int64Value(1) }, true},
		{"to without from", func(m *buildChangesDataSourceModel) {
			m.BuildID = types.Int64Value(5)
			m.ToBuildID = types.Int64Value(5)
		}, true},
		{"source change with a range", func(m *buildChangesDataSourceModel) {
			m.FromBuildID = types.Int64Value(1)
			m.ToBuildID = types.Int64Value(5)
			m.IncludeSourceChange = types.BoolValue(true)
		}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := build03ChangesConfig()
			c.mutate(&cfg)
			assert.Equal(t, c.reject, build03ChangesConfigRejected(t, cfg))
		})
	}
}

func TestBuildChangesDataSource_ReadsABuildAcrossPages(t *testing.T) {
	env := build03NewEnv(t)
	gomock.InOrder(
		env.mock.EXPECT().GetBuildChanges(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args build.GetBuildChangesArgs) (*build.GetBuildChangesResponseValue, error) {
				assert.Nil(t, args.ContinuationToken)
				return &build.GetBuildChangesResponseValue{Value: []build.Change{build03Change("aaa", "first")}, ContinuationToken: "next"}, nil
			},
		),
		env.mock.EXPECT().GetBuildChanges(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args build.GetBuildChangesArgs) (*build.GetBuildChangesResponseValue, error) {
				require.NotNil(t, args.ContinuationToken)
				assert.Equal(t, "next", *args.ContinuationToken)
				return &build.GetBuildChangesResponseValue{Value: []build.Change{build03Change("bbb", "second")}}, nil
			},
		),
	)
	cfg := build03ChangesConfig()
	cfg.BuildID = types.Int64Value(129)

	resp, got := build03ChangesRead(t, env, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proj/129", got.ID.ValueString())
	require.Len(t, got.Changes, 2)
	assert.Equal(t, "aaa", got.Changes[0].ID.ValueString())
	assert.Equal(t, "second", got.Changes[1].Message.ValueString())
	assert.Equal(t, "Ada", got.Changes[0].AuthorName.ValueString())
	assert.Equal(t, "ada@example.invalid", got.Changes[0].AuthorUniqueName.ValueString())
	assert.Equal(t, "2026-06-12T13:11:03Z", got.Changes[0].Timestamp.ValueString())
}

func TestBuildChangesDataSource_TopIsASinglePage(t *testing.T) {
	env := build03NewEnv(t)
	env.mock.EXPECT().GetBuildChanges(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetBuildChangesArgs) (*build.GetBuildChangesResponseValue, error) {
			assert.Equal(t, 1, *args.Top)
			assert.Equal(t, true, *args.IncludeSourceChange)
			return &build.GetBuildChangesResponseValue{Value: []build.Change{build03Change("aaa", "first")}, ContinuationToken: "more"}, nil
		},
	)
	cfg := build03ChangesConfig()
	cfg.BuildID = types.Int64Value(129)
	cfg.Top = types.Int64Value(1)
	cfg.IncludeSourceChange = types.BoolValue(true)

	resp, got := build03ChangesRead(t, env, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, got.Changes, 1)
}

func TestBuildChangesDataSource_ReadsChangesBetweenTwoBuilds(t *testing.T) {
	env := build03NewEnv(t)
	list := []build.Change{build03Change("ccc", "between")}
	env.mock.EXPECT().GetChangesBetweenBuilds(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetChangesBetweenBuildsArgs) (*[]build.Change, error) {
			assert.Equal(t, 10, *args.FromBuildId)
			assert.Equal(t, 20, *args.ToBuildId)
			assert.Nil(t, args.Top)
			return &list, nil
		},
	)
	cfg := build03ChangesConfig()
	cfg.FromBuildID = types.Int64Value(10)
	cfg.ToBuildID = types.Int64Value(20)

	resp, got := build03ChangesRead(t, env, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proj/10..20", got.ID.ValueString())
	require.Len(t, got.Changes, 1)
	assert.Equal(t, "ccc", got.Changes[0].ID.ValueString())
}

func TestBuildChangesDataSource_NoChangesReadsAsEmptyList(t *testing.T) {
	env := build03NewEnv(t)
	env.mock.EXPECT().GetBuildChanges(gomock.Any(), gomock.Any()).Return(&build.GetBuildChangesResponseValue{}, nil)
	cfg := build03ChangesConfig()
	cfg.BuildID = types.Int64Value(1)

	resp, got := build03ChangesRead(t, env, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.NotNil(t, got.Changes)
	assert.Empty(t, got.Changes)
}

func TestBuildChangesDataSource_APIErrorIsReturned(t *testing.T) {
	env := build03NewEnv(t)
	env.mock.EXPECT().GetBuildChanges(gomock.Any(), gomock.Any()).Return(nil, build03Err(500, "Boom", "boom"))
	cfg := build03ChangesConfig()
	cfg.BuildID = types.Int64Value(1)

	resp, _ := build03ChangesRead(t, env, cfg)
	require.True(t, resp.Diagnostics.HasError())
}
