//go:build all || workitemtracking

package workitemtracking

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func boardsGithubReposDataTestConfig(connectionID string) boardsGithubConnectionReposDataModel {
	return boardsGithubConnectionReposDataModel{
		ID: types.StringNull(), ProjectID: types.StringValue(witMiscTestProjectID), ConnectionID: types.StringValue(connectionID),
		Repositories: types.ListNull(types.ObjectType{AttrTypes: boardsGithubRepoAttrTypes}),
	}
}

func TestBoardsGithubConnectionReposDataSource_Read(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetGithubConnectionRepositories(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.GitHubConnectionRepoModel{
		{GitHubRepositoryUrl: converter.String(boardsGithubTestRepoA)},
		{GitHubRepositoryUrl: converter.String(boardsGithubTestRepoB), ErrorMessage: converter.String("no access")},
	}, nil)

	var got boardsGithubConnectionReposDataModel
	resp := witMiscTestDataSourceRead(t, &BoardsGithubConnectionReposDataSource{client: c}, boardsGithubReposDataTestConfig(witMiscTestObjectID), &got)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, witMiscTestProjectID+"/"+witMiscTestObjectID, got.ID.ValueString())
	require.Len(t, got.Repositories.Elements(), 2)
	first := got.Repositories.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue(boardsGithubTestRepoA), first["url"])
	assert.Equal(t, types.StringValue(""), first["error_message"])
	assert.Equal(t, types.StringValue("no access"), got.Repositories.Elements()[1].(types.Object).Attributes()["error_message"])
}

func TestBoardsGithubConnectionReposDataSource_Errors(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetGithubConnectionRepositories(gomock.Any(), gomock.Any()).Return(nil, witMiscTestNotFound())
	d := &BoardsGithubConnectionReposDataSource{client: c}
	assert.True(t, witMiscTestDataSourceRead(t, d, boardsGithubReposDataTestConfig(witMiscTestObjectID), nil).Diagnostics.HasError(), "a connection that does not exist is an error")
	assert.True(t, witMiscTestDataSourceRead(t, d, boardsGithubReposDataTestConfig("not-a-uuid"), nil).Diagnostics.HasError())
}
