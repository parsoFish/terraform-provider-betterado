//go:build all || git

package git

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func gitDeletedRepositoriesTestConfig() gitDeletedRepositoriesModel {
	return gitDeletedRepositoriesModel{
		ID: types.StringNull(), ProjectID: types.StringValue(gitReadOnlyTestProject), Name: types.StringNull(),
		RecycleBinOnly: types.BoolNull(),
		Repositories:   types.ListNull(types.ObjectType{AttrTypes: gitDeletedRepositoriesItemAttrTypes}),
	}
}

func gitDeletedRepositoriesTestRepo(name string, withDeleter bool) git.GitDeletedRepository {
	id := uuid.MustParse(gitReadOnlyTestRepo)
	projectID := uuid.MustParse(gitReadOnlyTestProject)
	created := azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	deleted := azuredevops.Time{Time: time.Date(2026, 1, 3, 3, 4, 5, 0, time.UTC)}
	repo := git.GitDeletedRepository{
		Id: &id, Name: converter.String(name), Project: &core.TeamProjectReference{Id: &projectID},
		CreatedDate: &created, DeletedDate: &deleted,
	}
	if withDeleter {
		repo.DeletedBy = &webapi.IdentityRef{Id: converter.String("44444444-4444-4444-4444-444444444444"), DisplayName: converter.String("Dee"), UniqueName: converter.String("dee@example.test")}
	}
	return repo
}

func TestGitDeletedRepositoriesDataSource_readsEveryDeletedRepository(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	gitMock.EXPECT().GetDeletedRepositories(gomock.Any(), git.GetDeletedRepositoriesArgs{Project: converter.String(gitReadOnlyTestProject)}).
		Return(&[]git.GitDeletedRepository{gitDeletedRepositoriesTestRepo("one", true), gitDeletedRepositoriesTestRepo("two", false)}, nil)

	resp, state := gitReadOnlyTestRead(t, NewGitDeletedRepositoriesDataSource(), gitMock, gitDeletedRepositoriesTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, gitReadOnlyTestProject+"#deleted", state.ID.ValueString())
	require.Len(t, state.Repositories.Elements(), 2)
	one := state.Repositories.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, gitReadOnlyTestRepo, one["id"].(types.String).ValueString())
	assert.Equal(t, "one", one["name"].(types.String).ValueString())
	assert.Equal(t, gitReadOnlyTestProject, one["project_id"].(types.String).ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", one["created_date"].(types.String).ValueString())
	assert.Equal(t, "2026-01-03T03:04:05Z", one["deleted_date"].(types.String).ValueString())
	by := one["deleted_by"].(types.Object).Attributes()
	assert.Equal(t, "Dee", by["display_name"].(types.String).ValueString())
	assert.Equal(t, "dee@example.test", by["unique_name"].(types.String).ValueString())

	two := state.Repositories.Elements()[1].(types.Object).Attributes()
	assert.True(t, two["deleted_by"].(types.Object).IsNull(), "no identity reported for the deletion")
}

func TestGitDeletedRepositoriesDataSource_recycleBinOnlyReadsTheRecycleBin(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	gitMock.EXPECT().GetRecycleBinRepositories(gomock.Any(), git.GetRecycleBinRepositoriesArgs{Project: converter.String(gitReadOnlyTestProject)}).
		Return(&[]git.GitDeletedRepository{gitDeletedRepositoriesTestRepo("one", true)}, nil)

	cfg := gitDeletedRepositoriesTestConfig()
	cfg.RecycleBinOnly = types.BoolValue(true)
	resp, state := gitReadOnlyTestRead(t, NewGitDeletedRepositoriesDataSource(), gitMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, gitReadOnlyTestProject+"#recycle-bin", state.ID.ValueString())
	assert.Len(t, state.Repositories.Elements(), 1)
}

func TestGitDeletedRepositoriesDataSource_filtersByNameIgnoringCase(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	gitMock.EXPECT().GetDeletedRepositories(gomock.Any(), gomock.Any()).
		Return(&[]git.GitDeletedRepository{gitDeletedRepositoriesTestRepo("Alpha", true), gitDeletedRepositoriesTestRepo("beta", true)}, nil)

	cfg := gitDeletedRepositoriesTestConfig()
	cfg.Name = types.StringValue("alpha")
	resp, state := gitReadOnlyTestRead(t, NewGitDeletedRepositoriesDataSource(), gitMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, state.Repositories.Elements(), 1)
	assert.Equal(t, "Alpha", state.Repositories.Elements()[0].(types.Object).Attributes()["name"].(types.String).ValueString())
}

func TestGitDeletedRepositoriesDataSource_nothingDeletedIsAnEmptyList(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	gitMock.EXPECT().GetDeletedRepositories(gomock.Any(), gomock.Any()).Return(&[]git.GitDeletedRepository{}, nil)

	resp, state := gitReadOnlyTestRead(t, NewGitDeletedRepositoriesDataSource(), gitMock, gitDeletedRepositoriesTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, state.Repositories.IsNull())
	assert.Equal(t, []attr.Value{}, state.Repositories.Elements())
}

func TestGitDeletedRepositoriesDataSource_aFailedReadIsAnError(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	gitMock.EXPECT().GetDeletedRepositories(gomock.Any(), gomock.Any()).Return(nil, gitReadOnlyTestServerError)

	resp, _ := gitReadOnlyTestRead(t, NewGitDeletedRepositoriesDataSource(), gitMock, gitDeletedRepositoriesTestConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Error reading deleted repositories")
}

func TestGitDeletedRepositoriesDataSource_anUnknownProjectIsAnError(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	gitMock.EXPECT().GetDeletedRepositories(gomock.Any(), gomock.Any()).Return(nil, gitReadOnlyTestStatus(404))

	resp, _ := gitReadOnlyTestRead(t, NewGitDeletedRepositoriesDataSource(), gitMock, gitDeletedRepositoriesTestConfig())
	require.True(t, resp.Diagnostics.HasError(), "a 404 for the project is not an empty answer")
}
