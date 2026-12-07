//go:build all || build

package build

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func build04AttachmentsConfig() buildAttachmentsDataSourceModel {
	return buildAttachmentsDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"), BuildID: types.Int64Value(129), Type: types.StringValue("report"),
	}
}

func build04AttachmentsRead(t *testing.T, env build04Env, cfg buildAttachmentsDataSourceModel) (buildAttachmentsDataSourceModel, bool) {
	t.Helper()
	resp := build04DataSourceRead(t, &BuildAttachmentsDataSource{client: env.client}, &cfg)
	if resp.Diagnostics.HasError() {
		return buildAttachmentsDataSourceModel{}, false
	}
	var out buildAttachmentsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	return out, true
}

func TestBuildAttachmentsDataSource_ReadsNamesAndSelfLinks(t *testing.T) {
	env := build04NewEnv(t)
	env.mock.EXPECT().GetAttachments(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetAttachmentsArgs) (*[]build.Attachment, error) {
			assert.Equal(t, "proj", *args.Project)
			assert.Equal(t, 129, *args.BuildId)
			assert.Equal(t, "report", *args.Type)
			return &[]build.Attachment{
				{Name: build04StringPtr("summary.md"), Links: map[string]interface{}{"self": map[string]interface{}{"href": "https://example.invalid/a/1"}}},
				{Name: build04StringPtr("no-link.md")},
				{Name: build04StringPtr("odd-link.md"), Links: map[string]interface{}{"self": "text"}},
			}, nil
		},
	)

	got, ok := build04AttachmentsRead(t, env, build04AttachmentsConfig())
	require.True(t, ok)
	assert.Equal(t, "proj/129/report", got.ID.ValueString())
	require.Len(t, got.Attachments, 3)
	assert.Equal(t, "summary.md", got.Attachments[0].Name.ValueString())
	assert.Equal(t, "https://example.invalid/a/1", got.Attachments[0].URL.ValueString())
	assert.True(t, got.Attachments[1].URL.IsNull())
	assert.True(t, got.Attachments[2].URL.IsNull())
}

func TestBuildAttachmentsDataSource_NoAttachmentsIsAnEmptyList(t *testing.T) {
	env := build04NewEnv(t)
	env.mock.EXPECT().GetAttachments(gomock.Any(), gomock.Any()).Return(&[]build.Attachment{}, nil)
	got, ok := build04AttachmentsRead(t, env, build04AttachmentsConfig())
	require.True(t, ok)
	assert.NotNil(t, got.Attachments)
	assert.Empty(t, got.Attachments)
}

func TestBuildAttachmentsDataSource_ReturnsAnAPIError(t *testing.T) {
	env := build04NewEnv(t)
	env.mock.EXPECT().GetAttachments(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	_, ok := build04AttachmentsRead(t, env, build04AttachmentsConfig())
	assert.False(t, ok)

	env.mock.EXPECT().GetAttachments(gomock.Any(), gomock.Any()).Return(nil, build04NotFound())
	_, ok = build04AttachmentsRead(t, env, build04AttachmentsConfig())
	assert.False(t, ok, "a build that is not there is an error, not an empty list")
}
