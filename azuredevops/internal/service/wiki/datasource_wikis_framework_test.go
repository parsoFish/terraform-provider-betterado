//go:build all || wiki

package wiki

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func TestWikisDataSource_Metadata(t *testing.T) {
	resp := &datasource.MetadataResponse{}
	NewWikisDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, resp)
	assert.Equal(t, "betterado_wikis", resp.TypeName)
}

func TestWikisDataSource_Schema(t *testing.T) {
	resp := &datasource.SchemaResponse{}
	NewWikisDataSource().Schema(context.Background(), datasource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.Schema.Attributes["project_id"].IsRequired(), "project_id must be required")
	assert.True(t, resp.Schema.Attributes["wikis"].IsComputed())
}

func TestWikisDataSource_ReadListsProjectAndCodeWikis(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	wc := azdosdkmocks.NewMockWikiClient(ctrl)

	projID := uuid.New()
	pwID, cwID, repoID := uuid.New(), uuid.New(), uuid.New()
	pwType, cwType := azwiki.WikiTypeValues.ProjectWiki, azwiki.WikiTypeValues.CodeWiki
	branch := "main"
	wc.EXPECT().GetAllWikis(gomock.Any(), azwiki.GetAllWikisArgs{Project: converter.String(projID.String())}).
		Return(&[]azwiki.WikiV2{
			{Id: &pwID, Name: converter.String("proj.wiki"), Type: &pwType, ProjectId: &projID, RemoteUrl: converter.String("https://x/proj.wiki"), Url: converter.String("https://u/pw")},
			{
				Id: &cwID, Name: converter.String("code"), Type: &cwType, ProjectId: &projID, RepositoryId: &repoID, MappedPath: converter.String("/docs"),
				Versions: &[]git.GitVersionDescriptor{{Version: &branch}}, IsDisabled: converter.Bool(true),
			},
		}, nil)

	ds := NewWikisDataSource().(*wikisDataSource)
	ds.client = &client.AggregatedClient{WikiClient: wc, Ctx: context.Background()}
	resp := readDataSource(t, ds, map[string]string{"project_id": projID.String()})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model wikisDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, projID.String(), model.ID.ValueString())
	require.Len(t, model.Wikis, 2)
	assert.Equal(t, pwID.String(), model.Wikis[0].ID.ValueString())
	assert.Equal(t, "proj.wiki", model.Wikis[0].Name.ValueString())
	assert.Equal(t, "projectWiki", model.Wikis[0].Type.ValueString())
	assert.Equal(t, "https://x/proj.wiki", model.Wikis[0].RemoteURL.ValueString())
	assert.False(t, model.Wikis[0].IsDisabled.ValueBool())
	assert.Equal(t, cwID.String(), model.Wikis[1].ID.ValueString())
	assert.Equal(t, "codeWiki", model.Wikis[1].Type.ValueString())
	assert.Equal(t, "/docs", model.Wikis[1].MappedPath.ValueString())
	assert.Equal(t, "main", model.Wikis[1].Version.ValueString())
	assert.Equal(t, repoID.String(), model.Wikis[1].RepositoryID.ValueString())
	assert.Equal(t, projID.String(), model.Wikis[1].ProjectID.ValueString())
	assert.True(t, model.Wikis[1].IsDisabled.ValueBool())
}

func TestWikisDataSource_ReadEmpty(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	wc := azdosdkmocks.NewMockWikiClient(ctrl)
	wc.EXPECT().GetAllWikis(gomock.Any(), gomock.Any()).Return(&[]azwiki.WikiV2{}, nil)

	ds := NewWikisDataSource().(*wikisDataSource)
	ds.client = &client.AggregatedClient{WikiClient: wc, Ctx: context.Background()}
	resp := readDataSource(t, ds, map[string]string{"project_id": "p"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model wikisDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.NotNil(t, model.Wikis)
	assert.Empty(t, model.Wikis)
}

func TestWikisDataSource_ReadErrorsAreSurfaced(t *testing.T) {
	for name, err := range map[string]error{
		"server error": errors.New("boom"),
		"not found":    azuredevops.WrappedError{StatusCode: converter.Int(404)},
	} {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()
			wc := azdosdkmocks.NewMockWikiClient(ctrl)
			wc.EXPECT().GetAllWikis(gomock.Any(), gomock.Any()).Return(nil, err)
			ds := NewWikisDataSource().(*wikisDataSource)
			ds.client = &client.AggregatedClient{WikiClient: wc, Ctx: context.Background()}
			resp := readDataSource(t, ds, map[string]string{"project_id": "p"})
			assert.True(t, resp.Diagnostics.HasError(), "a failed list must be an error, never an empty result")
		})
	}
}

func TestWikisDataSource_ReadWithoutClient(t *testing.T) {
	resp := readDataSource(t, NewWikisDataSource(), map[string]string{"project_id": "p"})
	assert.True(t, resp.Diagnostics.HasError())
}
