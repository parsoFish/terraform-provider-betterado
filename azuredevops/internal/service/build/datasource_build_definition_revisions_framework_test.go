//go:build all || build

package build

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func build04RevisionsConfig() buildDefinitionRevisionsDataSourceModel {
	return buildDefinitionRevisionsDataSourceModel{ID: types.StringNull(), ProjectID: types.StringValue("proj"), DefinitionID: types.Int64Value(607)}
}

func build04RevisionsRead(t *testing.T, env build04Env) (buildDefinitionRevisionsDataSourceModel, bool) {
	t.Helper()
	cfg := build04RevisionsConfig()
	resp := build04DataSourceRead(t, &BuildDefinitionRevisionsDataSource{client: env.client}, &cfg)
	if resp.Diagnostics.HasError() {
		return buildDefinitionRevisionsDataSourceModel{}, false
	}
	var out buildDefinitionRevisionsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	return out, true
}

func TestBuildDefinitionRevisionsDataSource_ReadsTheHistory(t *testing.T) {
	env := build04NewEnv(t)
	env.mock.EXPECT().GetDefinitionRevisions(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.GetDefinitionRevisionsArgs) (*[]build.BuildDefinitionRevision, error) {
			assert.Equal(t, "proj", *args.Project)
			assert.Equal(t, 607, *args.DefinitionId)
			update, add := build.AuditActionValues.Update, build.AuditActionValues.Add
			return &[]build.BuildDefinitionRevision{
				{
					Revision: build04Int(2), Name: build04StringPtr("pipeline"), ChangeType: &update, Comment: build04StringPtr("renamed"),
					ChangedDate:   &azuredevops.Time{Time: time.Date(2026, 7, 3, 6, 51, 0, 0, time.UTC)},
					ChangedBy:     &webapi.IdentityRef{Id: build04StringPtr("abc"), DisplayName: build04StringPtr("Ada"), UniqueName: build04StringPtr("ada@example.invalid")},
					DefinitionUrl: build04StringPtr("https://example.invalid/definitions/607?revision=2"),
				},
				{Revision: build04Int(1), Name: build04StringPtr("first"), ChangeType: &add},
			}, nil
		},
	)

	got, ok := build04RevisionsRead(t, env)
	require.True(t, ok)
	assert.Equal(t, "proj/607", got.ID.ValueString())
	require.Len(t, got.Revisions, 2)
	assert.Equal(t, int64(2), got.Revisions[0].Revision.ValueInt64())
	assert.Equal(t, "update", got.Revisions[0].ChangeType.ValueString())
	assert.Equal(t, "2026-07-03T06:51:00Z", got.Revisions[0].ChangedDate.ValueString())
	assert.Equal(t, "Ada", got.Revisions[0].ChangedByName.ValueString())
	assert.Equal(t, "renamed", got.Revisions[0].Comment.ValueString())
	assert.Equal(t, "add", got.Revisions[1].ChangeType.ValueString())
	assert.True(t, got.Revisions[1].ChangedByID.IsNull(), "a revision without an author has null author fields")
	assert.True(t, got.Revisions[1].ChangedDate.IsNull())
}

func TestBuildDefinitionRevisionsDataSource_NoHistoryIsAnEmptyList(t *testing.T) {
	env := build04NewEnv(t)
	env.mock.EXPECT().GetDefinitionRevisions(gomock.Any(), gomock.Any()).Return(nil, nil)
	got, ok := build04RevisionsRead(t, env)
	require.True(t, ok)
	assert.NotNil(t, got.Revisions)
	assert.Empty(t, got.Revisions)
}

func TestBuildDefinitionRevisionsDataSource_ReturnsAnAPIError(t *testing.T) {
	env := build04NewEnv(t)
	env.mock.EXPECT().GetDefinitionRevisions(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	_, ok := build04RevisionsRead(t, env)
	assert.False(t, ok)

	env.mock.EXPECT().GetDefinitionRevisions(gomock.Any(), gomock.Any()).Return(nil, build04NotFound())
	_, ok = build04RevisionsRead(t, env)
	assert.False(t, ok, "a definition that is not there is an error, not an empty history")
}
