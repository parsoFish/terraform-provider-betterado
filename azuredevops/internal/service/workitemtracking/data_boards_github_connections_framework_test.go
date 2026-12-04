//go:build all || workitemtracking

package workitemtracking

import (
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func boardsGithubConnectionsTestConfig() boardsGithubConnectionsModel {
	return boardsGithubConnectionsModel{
		ID: types.StringNull(), ProjectID: types.StringValue(witMiscTestProjectID),
		Connections: types.ListNull(types.ObjectType{AttrTypes: boardsGithubConnectionAttrTypes}),
	}
}

func TestBoardsGithubConnectionsDataSource_Read(t *testing.T) {
	c, mock := witMiscTestClient(t)
	id := uuid.MustParse(witMiscTestObjectID)
	mock.EXPECT().GetGithubConnections(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.GitHubConnectionModel{
		{
			Id: &id, Name: converter.String("octo-org"), AuthorizationType: converter.String("OAuth"), IsConnectionValid: converter.Bool(true),
			CreatedBy: &webapi.IdentityRef{Id: converter.String("user-1"), DisplayName: converter.String("Octo Cat")},
		},
		{Id: &id, Name: converter.String("bare")},
	}, nil)

	var got boardsGithubConnectionsModel
	resp := witMiscTestDataSourceRead(t, &BoardsGithubConnectionsDataSource{client: c}, boardsGithubConnectionsTestConfig(), &got)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, witMiscTestProjectID, got.ID.ValueString())
	require.Len(t, got.Connections.Elements(), 2)

	first := got.Connections.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue(witMiscTestObjectID), first["id"])
	assert.Equal(t, types.StringValue("octo-org"), first["name"])
	assert.Equal(t, types.StringValue("OAuth"), first["authorization_type"])
	assert.Equal(t, types.BoolValue(true), first["is_connection_valid"])
	assert.Equal(t, types.StringValue("Octo Cat"), first["created_by_display_name"])

	second := got.Connections.Elements()[1].(types.Object).Attributes()
	assert.True(t, second["created_by_id"].IsNull(), "an absent creator is null, not an empty string")
	assert.True(t, second["is_connection_valid"].IsNull())
}

func TestBoardsGithubConnectionsDataSource_EmptyAndError(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetGithubConnections(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.GitHubConnectionModel{}, nil)
	mock.EXPECT().GetGithubConnections(gomock.Any(), gomock.Any()).Return(nil, witMiscTestServerError())

	var got boardsGithubConnectionsModel
	resp := witMiscTestDataSourceRead(t, &BoardsGithubConnectionsDataSource{client: c}, boardsGithubConnectionsTestConfig(), &got)
	require.False(t, resp.Diagnostics.HasError())
	assert.False(t, got.Connections.IsNull())
	assert.Empty(t, got.Connections.Elements())

	resp = witMiscTestDataSourceRead(t, &BoardsGithubConnectionsDataSource{client: c}, boardsGithubConnectionsTestConfig(), nil)
	assert.True(t, resp.Diagnostics.HasError())
}
