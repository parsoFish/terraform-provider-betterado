//go:build all || wiki

package wiki

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func newPagesDS(wc *azdosdkmocks.MockWikiClient) datasource.DataSource {
	ds := NewWikiPagesDataSource().(*wikiPagesDataSource)
	ds.client = &client.AggregatedClient{WikiClient: wc, Ctx: context.Background()}
	return ds
}

func pageDetail(id int, path string) azwiki.WikiPageDetail {
	return azwiki.WikiPageDetail{Id: converter.Int(id), Path: converter.String(path)}
}

func TestWikiPagesDataSource_Metadata(t *testing.T) {
	resp := &datasource.MetadataResponse{}
	NewWikiPagesDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, resp)
	assert.Equal(t, "betterado_wiki_pages", resp.TypeName)
}

func TestWikiPagesDataSource_Schema(t *testing.T) {
	resp := &datasource.SchemaResponse{}
	NewWikiPagesDataSource().Schema(context.Background(), datasource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.Schema.Attributes["project_id"].IsRequired())
	assert.True(t, resp.Schema.Attributes["wiki_id"].IsRequired())
	assert.True(t, resp.Schema.Attributes["version"].IsOptional())
	assert.True(t, resp.Schema.Attributes["pages"].IsComputed())
}

// The provider pages through the continuation token internally and returns
// every page of every batch.
func TestWikiPagesDataSource_ReadFollowsContinuationToken(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	wc := azdosdkmocks.NewMockWikiClient(ctrl)

	var tokens []string
	wc.EXPECT().GetPagesBatch(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwiki.GetPagesBatchArgs) (*azwiki.GetPagesBatchResponseValue, error) {
			assert.Equal(t, "proj", *args.Project)
			assert.Equal(t, "wiki-1", *args.WikiIdentifier)
			require.NotNil(t, args.PagesBatchRequest.Top)
			assert.Equal(t, wikiPagesBatchSize, *args.PagesBatchRequest.Top)
			assert.Nil(t, args.VersionDescriptor, "no version configured -> no descriptor")
			tok := ""
			if args.PagesBatchRequest.ContinuationToken != nil {
				tok = *args.PagesBatchRequest.ContinuationToken
			}
			tokens = append(tokens, tok)
			switch tok {
			case "":
				return &azwiki.GetPagesBatchResponseValue{Value: []azwiki.WikiPageDetail{pageDetail(1, "/"), pageDetail(2, "/a")}, ContinuationToken: "t1"}, nil
			case "t1":
				return &azwiki.GetPagesBatchResponseValue{Value: []azwiki.WikiPageDetail{pageDetail(3, "/a/b")}, ContinuationToken: "t2"}, nil
			default:
				return &azwiki.GetPagesBatchResponseValue{Value: []azwiki.WikiPageDetail{pageDetail(4, "/c")}}, nil
			}
		},
	).Times(3)

	resp := readDataSource(t, newPagesDS(wc), map[string]string{"project_id": "proj", "wiki_id": "wiki-1"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"", "t1", "t2"}, tokens)

	var model wikiPagesDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	require.Len(t, model.Pages, 4)
	assert.Equal(t, int64(3), model.Pages[2].ID.ValueInt64())
	assert.Equal(t, "/a/b", model.Pages[2].Path.ValueString())
	assert.Equal(t, "proj/wiki-1", model.ID.ValueString())
}

func TestWikiPagesDataSource_ReadSendsVersionDescriptor(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	wc := azdosdkmocks.NewMockWikiClient(ctrl)
	wc.EXPECT().GetPagesBatch(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwiki.GetPagesBatchArgs) (*azwiki.GetPagesBatchResponseValue, error) {
			require.NotNil(t, args.VersionDescriptor)
			assert.Equal(t, "main", *args.VersionDescriptor.Version)
			assert.Equal(t, git.GitVersionTypeValues.Branch, *args.VersionDescriptor.VersionType)
			return &azwiki.GetPagesBatchResponseValue{}, nil
		},
	)
	resp := readDataSource(t, newPagesDS(wc), map[string]string{"project_id": "p", "wiki_id": "w", "version": "main"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model wikiPagesDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.NotNil(t, model.Pages)
	assert.Empty(t, model.Pages)
	assert.Equal(t, "main", model.Version.ValueString())
}

func TestWikiPagesDataSource_ReadErrorOnSecondBatchIsSurfaced(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	wc := azdosdkmocks.NewMockWikiClient(ctrl)
	gomock.InOrder(
		wc.EXPECT().GetPagesBatch(gomock.Any(), gomock.Any()).Return(&azwiki.GetPagesBatchResponseValue{Value: []azwiki.WikiPageDetail{pageDetail(1, "/")}, ContinuationToken: "t1"}, nil),
		wc.EXPECT().GetPagesBatch(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom")),
	)
	resp := readDataSource(t, newPagesDS(wc), map[string]string{"project_id": "p", "wiki_id": "w"})
	assert.True(t, resp.Diagnostics.HasError(), "a partial listing must be an error")
}

// A server that keeps returning the same token must not hang the provider.
func TestWikiPagesDataSource_ReadRejectsRepeatedContinuationToken(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	wc := azdosdkmocks.NewMockWikiClient(ctrl)
	wc.EXPECT().GetPagesBatch(gomock.Any(), gomock.Any()).
		Return(&azwiki.GetPagesBatchResponseValue{Value: []azwiki.WikiPageDetail{pageDetail(1, "/")}, ContinuationToken: "same"}, nil).
		Times(2)
	resp := readDataSource(t, newPagesDS(wc), map[string]string{"project_id": "p", "wiki_id": "w"})
	assert.True(t, resp.Diagnostics.HasError())
}

func TestWikiPagesDataSource_ReadWithoutClient(t *testing.T) {
	resp := readDataSource(t, NewWikiPagesDataSource(), map[string]string{"project_id": "p", "wiki_id": "w"})
	assert.True(t, resp.Diagnostics.HasError())
}
