//go:build all || build

package build

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func build04WorkItemsConfig() buildWorkItemsDataSourceModel {
	return buildWorkItemsDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"),
		BuildID: types.Int64Null(), FromBuildID: types.Int64Null(), ToBuildID: types.Int64Null(), Top: types.Int64Null(),
	}
}

func build04WorkItemRefs(ids ...string) *[]webapi.ResourceRef {
	refs := []webapi.ResourceRef{}
	for _, id := range ids {
		refs = append(refs, webapi.ResourceRef{Id: build04StringPtr(id), Url: build04StringPtr("https://example.invalid/_apis/wit/workItems/" + id)})
	}
	return &refs
}

func build04WorkItemsRead(t *testing.T, env build04Env, cfg buildWorkItemsDataSourceModel) (buildWorkItemsDataSourceModel, bool) {
	t.Helper()
	resp := build04DataSourceRead(t, &BuildWorkItemsDataSource{client: env.client}, &cfg)
	if resp.Diagnostics.HasError() {
		return buildWorkItemsDataSourceModel{}, false
	}
	var out buildWorkItemsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	return out, true
}

func build04WorkItemsConfigRejected(t *testing.T, cfg buildWorkItemsDataSourceModel) bool {
	t.Helper()
	d := &BuildWorkItemsDataSource{}
	s := build04DataSourceSchema(t, d)
	failed := false
	for _, v := range d.ConfigValidators(context.Background()) {
		resp := &datasource.ValidateConfigResponse{}
		v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: build04DataSourceConfig(t, s, &cfg)}, resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return failed
}

func TestBuildWorkItemsDataSource_ConfigValidators(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*buildWorkItemsDataSourceModel)
		reject bool
	}{
		{"build id only", func(m *buildWorkItemsDataSourceModel) { m.BuildID = types.Int64Value(5) }, false},
		{"range", func(m *buildWorkItemsDataSourceModel) {
			m.FromBuildID = types.Int64Value(1)
			m.ToBuildID = types.Int64Value(5)
		}, false},
		{"neither", func(*buildWorkItemsDataSourceModel) {}, true},
		{"build id and range", func(m *buildWorkItemsDataSourceModel) {
			m.BuildID = types.Int64Value(5)
			m.FromBuildID = types.Int64Value(1)
			m.ToBuildID = types.Int64Value(5)
		}, true},
		{"from without to", func(m *buildWorkItemsDataSourceModel) { m.FromBuildID = types.Int64Value(1) }, true},
		{"to without from", func(m *buildWorkItemsDataSourceModel) {
			m.BuildID = types.Int64Value(5)
			m.ToBuildID = types.Int64Value(5)
		}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := build04WorkItemsConfig()
			c.mutate(&cfg)
			assert.Equal(t, c.reject, build04WorkItemsConfigRejected(t, cfg))
		})
	}
}

func TestBuildWorkItemsDataSource_ReadsTheWorkItemsOfARun(t *testing.T) {
	env := build04NewEnv(t)
	env.mock.EXPECT().GetBuildWorkItemsRefs(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetBuildWorkItemsRefsArgs) (*[]webapi.ResourceRef, error) {
			assert.Equal(t, "proj", *args.Project)
			assert.Equal(t, 129, *args.BuildId)
			require.NotNil(t, args.Top)
			assert.Equal(t, 5, *args.Top)
			return build04WorkItemRefs("42", "43"), nil
		},
	)
	cfg := build04WorkItemsConfig()
	cfg.BuildID = types.Int64Value(129)
	cfg.Top = types.Int64Value(5)

	got, ok := build04WorkItemsRead(t, env, cfg)
	require.True(t, ok)
	assert.Equal(t, "proj/129", got.ID.ValueString())
	require.Len(t, got.WorkItems, 2)
	assert.Equal(t, "42", got.WorkItems[0].ID.ValueString())
	assert.Equal(t, "https://example.invalid/_apis/wit/workItems/43", got.WorkItems[1].URL.ValueString())
}

func TestBuildWorkItemsDataSource_ReadsTheWorkItemsBetweenTwoRuns(t *testing.T) {
	env := build04NewEnv(t)
	env.mock.EXPECT().GetWorkItemsBetweenBuilds(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetWorkItemsBetweenBuildsArgs) (*[]webapi.ResourceRef, error) {
			assert.Equal(t, 100, *args.FromBuildId)
			assert.Equal(t, 129, *args.ToBuildId)
			assert.Nil(t, args.Top)
			return &[]webapi.ResourceRef{}, nil
		},
	)
	cfg := build04WorkItemsConfig()
	cfg.FromBuildID = types.Int64Value(100)
	cfg.ToBuildID = types.Int64Value(129)

	got, ok := build04WorkItemsRead(t, env, cfg)
	require.True(t, ok)
	assert.Equal(t, "proj/100..129", got.ID.ValueString())
	assert.NotNil(t, got.WorkItems)
	assert.Empty(t, got.WorkItems, "no work items read as an empty list")
}

func TestBuildWorkItemsDataSource_NoReferencesInTheResponseIsAnEmptyList(t *testing.T) {
	env := build04NewEnv(t)
	env.mock.EXPECT().GetBuildWorkItemsRefs(gomock.Any(), gomock.Any()).Return(nil, nil)
	cfg := build04WorkItemsConfig()
	cfg.BuildID = types.Int64Value(129)

	got, ok := build04WorkItemsRead(t, env, cfg)
	require.True(t, ok)
	assert.Empty(t, got.WorkItems)
}

func TestBuildWorkItemsDataSource_ReturnsAnAPIError(t *testing.T) {
	env := build04NewEnv(t)
	env.mock.EXPECT().GetBuildWorkItemsRefs(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	cfg := build04WorkItemsConfig()
	cfg.BuildID = types.Int64Value(129)
	_, ok := build04WorkItemsRead(t, env, cfg)
	assert.False(t, ok)
}
