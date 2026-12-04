//go:build all || git

package git

import (
	"context"
	"encoding/base64"
	"io"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azgit "github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func gitFileDSSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewGitRepositoryFileDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func gitFileDSConfig(branch, tag, commit string) gitRepositoryFileDataModel {
	opt := func(v string) types.String {
		if v == "" {
			return types.StringNull()
		}
		return types.StringValue(v)
	}
	return gitRepositoryFileDataModel{
		ID: types.StringNull(), RepositoryID: types.StringValue(gitFileTestRepo), File: types.StringValue(gitFileTestPath),
		Branch: opt(branch), Tag: opt(tag), CommitID: opt(commit),
		Content: types.StringNull(), ContentBase64: types.StringNull(), LastCommitMessage: types.StringNull(),
		AuthorName: types.StringNull(), AuthorEmail: types.StringNull(), AuthorDate: types.StringNull(),
		CommitterName: types.StringNull(), CommitterEmail: types.StringNull(), CommitterDate: types.StringNull(),
		ObjectID: types.StringNull(), OriginalObjectID: types.StringNull(), IsFolder: types.BoolNull(),
		IsSymlink: types.BoolNull(), GitObjectType: types.StringNull(),
		ContentMetadata:    types.ObjectNull(gitRepositoryFileMetadataAttrTypes),
		LastChangeCommitID: types.StringNull(),
	}
}

func gitFileDSConfigOf(t *testing.T, m gitRepositoryFileDataModel) tfsdk.Config {
	t.Helper()
	s := gitFileDSSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

func readGitFileDS(t *testing.T, gitMock *azdosdkmocks.MockGitClient, cfg gitRepositoryFileDataModel) (*datasource.ReadResponse, gitRepositoryFileDataModel) {
	t.Helper()
	d, ok := NewGitRepositoryFileDataSource().(*gitRepositoryFileDataSource)
	require.True(t, ok)
	d.client = &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}
	s := gitFileDSSchema(t)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: gitFileDSConfigOf(t, cfg)}, resp)
	var got gitRepositoryFileDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestGitRepositoryFileDataSource_ReadsEveryFactAtABranch(t *testing.T) {
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	gitMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a azgit.GetItemArgs) (*azgit.GitItem, error) {
			assert.Equal(t, azgit.GitVersionTypeValues.Branch, *a.VersionDescriptor.VersionType)
			assert.Equal(t, "master", *a.VersionDescriptor.Version)
			assert.True(t, *a.IncludeContentMetadata)
			assert.True(t, *a.LatestProcessedChange)
			return gitFileTestItem(gitFileTestHead, "hello", false), nil
		})
	gitMock.EXPECT().GetCommit(gomock.Any(), gomock.Any()).Return(gitFileTestCommit(gitFileTestHead, "first commit"), nil)
	gitMock.EXPECT().GetItemContent(gomock.Any(), gomock.Any()).Return(io.NopCloser(strings.NewReader("hello")), nil)

	resp, got := readGitFileDS(t, gitMock, gitFileDSConfig(gitFileTestBranch, "", ""))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "hello", got.Content.ValueString())
	assert.Equal(t, base64.StdEncoding.EncodeToString([]byte("hello")), got.ContentBase64.ValueString())
	assert.Equal(t, "first commit", got.LastCommitMessage.ValueString())
	assert.Equal(t, gitFileTestHead, got.CommitID.ValueString())
	assert.Equal(t, gitFileTestHead, got.LastChangeCommitID.ValueString())
	assert.Equal(t, gitFileTestBlob, got.ObjectID.ValueString())
	assert.True(t, got.OriginalObjectID.IsNull())
	assert.False(t, got.IsFolder.ValueBool())
	assert.False(t, got.IsSymlink.ValueBool())
	assert.Equal(t, "blob", got.GitObjectType.ValueString())
	assert.Equal(t, "author", got.AuthorName.ValueString())
	assert.Equal(t, "author@example.test", got.AuthorEmail.ValueString())
	assert.Equal(t, "2026-12-04T10:00:00Z", got.AuthorDate.ValueString())
	assert.Equal(t, "committer", got.CommitterName.ValueString())
	assert.Equal(t, "committer@example.test", got.CommitterEmail.ValueString())
	assert.Equal(t, "2026-12-04T10:01:00Z", got.CommitterDate.ValueString())
	assert.Equal(t, "a.txt", got.ContentMetadata.Attributes()["file_name"].(types.String).ValueString())
	assert.Equal(t, gitFileTestRepo+"/"+gitFileTestPath+":branch:master", got.ID.ValueString())
}

func TestGitRepositoryFileDataSource_PinsToACommit(t *testing.T) {
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	gitMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a azgit.GetItemArgs) (*azgit.GitItem, error) {
			assert.Equal(t, azgit.GitVersionTypeValues.Commit, *a.VersionDescriptor.VersionType)
			assert.Equal(t, gitFileTestPushed, *a.VersionDescriptor.Version)
			return gitFileTestItem(gitFileTestPushed, "old", false), nil
		})
	gitMock.EXPECT().GetCommit(gomock.Any(), gomock.Any()).Return(gitFileTestCommit(gitFileTestPushed, "Add"), nil)
	gitMock.EXPECT().GetItemContent(gomock.Any(), gomock.Any()).Return(io.NopCloser(strings.NewReader("old")), nil)

	resp, got := readGitFileDS(t, gitMock, gitFileDSConfig("", "", gitFileTestPushed))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, gitFileTestPushed, got.CommitID.ValueString())
	assert.True(t, got.Branch.IsNull())
	assert.True(t, got.Tag.IsNull())
	assert.Equal(t, "old", got.Content.ValueString())
}

func TestGitRepositoryFileDataSource_KeepsTheConfiguredCommitSpelling(t *testing.T) {
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	gitMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(gitFileTestItem(gitFileTestPushed, "old", false), nil)
	gitMock.EXPECT().GetCommit(gomock.Any(), gomock.Any()).Return(gitFileTestCommit(gitFileTestPushed, "Add"), nil)
	gitMock.EXPECT().GetItemContent(gomock.Any(), gomock.Any()).Return(io.NopCloser(strings.NewReader("old")), nil)

	short := gitFileTestPushed[:7]
	_, got := readGitFileDS(t, gitMock, gitFileDSConfig("", "", short))
	assert.Equal(t, short, got.CommitID.ValueString(), "a configured value must come back unchanged")
}

func TestGitRepositoryFileDataSource_ABinaryFileHasNoTextContent(t *testing.T) {
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	gitMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(gitFileTestItem(gitFileTestHead, "�", true), nil)
	gitMock.EXPECT().GetCommit(gomock.Any(), gomock.Any()).Return(gitFileTestCommit(gitFileTestHead, "Add"), nil)
	gitMock.EXPECT().GetItemContent(gomock.Any(), gomock.Any()).Return(io.NopCloser(strings.NewReader(string(gitFileTestBytes))), nil)

	_, got := readGitFileDS(t, gitMock, gitFileDSConfig("", "v1", ""))
	assert.True(t, got.Content.IsNull())
	assert.Equal(t, base64.StdEncoding.EncodeToString(gitFileTestBytes), got.ContentBase64.ValueString())
	assert.Equal(t, "v1", got.Tag.ValueString())
}

func TestGitRepositoryFileDataSource_AFolderHasNoContent(t *testing.T) {
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	item := gitFileTestItem(gitFileTestHead, "", false)
	item.IsFolder = converter.Bool(true)
	tree := azgit.GitObjectTypeValues.Tree
	item.GitObjectType = &tree
	gitMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(item, nil)
	gitMock.EXPECT().GetCommit(gomock.Any(), gomock.Any()).Return(gitFileTestCommit(gitFileTestHead, "Add"), nil)
	// no GetItemContent: the content of a folder is a zip, not a file

	_, got := readGitFileDS(t, gitMock, gitFileDSConfig(gitFileTestBranch, "", ""))
	assert.True(t, got.IsFolder.ValueBool())
	assert.Equal(t, "tree", got.GitObjectType.ValueString())
	assert.True(t, got.Content.IsNull())
	assert.True(t, got.ContentBase64.IsNull())
}

func TestGitRepositoryFileDataSource_ItemNotFoundKeepsItsMessage(t *testing.T) {
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	gitMock.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(nil, gitFileTestStatus(404, "TF401174"))
	resp, _ := readGitFileDS(t, gitMock, gitFileDSConfig(gitFileTestBranch, "", ""))
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Item not found", resp.Diagnostics.Errors()[0].Summary())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "branch: master, file: "+gitFileTestPath)
}

func TestGitRepositoryFileDataSource_ExactlyOneOfBranchTagCommit(t *testing.T) {
	validate := func(branch, tag, commit string) bool {
		cfg := gitFileDSConfigOf(t, gitFileDSConfig(branch, tag, commit))
		attrs := gitFileDSSchema(t).Attributes
		for _, name := range []string{"branch", "tag", "commit_id"} {
			var v types.String
			require.False(t, cfg.GetAttribute(context.Background(), path.Root(name), &v).HasError())
			for _, val := range attrs[name].(dsschema.StringAttribute).Validators {
				resp := &validator.StringResponse{}
				val.ValidateString(context.Background(), validator.StringRequest{
					Path: path.Root(name), PathExpression: path.MatchRoot(name), Config: cfg, ConfigValue: v,
				}, resp)
				if resp.Diagnostics.HasError() {
					return false
				}
			}
		}
		return true
	}
	assert.True(t, validate("master", "", ""))
	assert.True(t, validate("", "v1", ""))
	assert.True(t, validate("", "", gitFileTestPushed))
	assert.False(t, validate("", "", ""), "none of the three")
	assert.False(t, validate("master", "v1", ""), "branch and tag")
	assert.False(t, validate("master", "", gitFileTestPushed), "branch and commit")
	assert.False(t, validate("", "v1", gitFileTestPushed), "tag and commit")
}
