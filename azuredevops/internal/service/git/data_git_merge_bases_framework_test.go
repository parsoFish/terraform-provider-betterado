//go:build all || git

package git

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var (
	gitMergeBasesTestCommit = strings.Repeat("a", 40)
	gitMergeBasesTestOther  = strings.Repeat("b", 40)
	gitMergeBasesTestBase   = strings.Repeat("c", 40)
)

func gitMergeBasesTestConfig() gitMergeBasesModel {
	return gitMergeBasesModel{
		ID: types.StringNull(), ProjectID: types.StringValue(gitReadOnlyTestProject), RepositoryID: types.StringValue(gitReadOnlyTestRepo),
		CommitID: types.StringValue(gitMergeBasesTestCommit), OtherCommitID: types.StringValue(gitMergeBasesTestOther),
		OtherRepositoryID:  types.StringNull(),
		MergeBaseCommitIDs: types.ListNull(types.StringType), MergeBaseCommitID: types.StringNull(),
	}
}

func TestGitMergeBasesDataSource_readsTheMergeBase(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	gitMock.EXPECT().GetMergeBases(gomock.Any(), git.GetMergeBasesArgs{
		Project:            converter.String(gitReadOnlyTestProject),
		RepositoryNameOrId: converter.String(gitReadOnlyTestRepo),
		CommitId:           converter.String(gitMergeBasesTestCommit),
		OtherCommitId:      converter.String(gitMergeBasesTestOther),
	}).Return(&[]git.GitCommitRef{{CommitId: converter.String(gitMergeBasesTestBase)}, {CommitId: converter.String(gitMergeBasesTestOther)}}, nil)

	resp, state := gitReadOnlyTestRead(t, NewGitMergeBasesDataSource(), gitMock, gitMergeBasesTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, gitReadOnlyTestRepo+"/"+gitMergeBasesTestCommit+"/"+gitMergeBasesTestOther, state.ID.ValueString())
	assert.Len(t, state.MergeBaseCommitIDs.Elements(), 2)
	assert.Equal(t, gitMergeBasesTestBase, state.MergeBaseCommitID.ValueString(), "the first merge base")
}

func TestGitMergeBasesDataSource_noCommonHistoryIsNoMergeBase(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	gitMock.EXPECT().GetMergeBases(gomock.Any(), gomock.Any()).Return(&[]git.GitCommitRef{}, nil)

	resp, state := gitReadOnlyTestRead(t, NewGitMergeBasesDataSource(), gitMock, gitMergeBasesTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, state.MergeBaseCommitIDs.IsNull())
	assert.Empty(t, state.MergeBaseCommitIDs.Elements())
	assert.True(t, state.MergeBaseCommitID.IsNull())
}

func TestGitMergeBasesDataSource_sendsTheOtherRepository(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	var got git.GetMergeBasesArgs
	gitMock.EXPECT().GetMergeBases(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.GetMergeBasesArgs) (*[]git.GitCommitRef, error) {
			got = args
			return &[]git.GitCommitRef{}, nil
		},
	)

	cfg := gitMergeBasesTestConfig()
	cfg.OtherRepositoryID = types.StringValue(gitReadOnlyTestProject)
	resp, _ := gitReadOnlyTestRead(t, NewGitMergeBasesDataSource(), gitMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.NotNil(t, got.OtherRepositoryId)
	assert.Equal(t, uuid.MustParse(gitReadOnlyTestProject), *got.OtherRepositoryId)
}

func TestGitMergeBasesDataSource_aFailedReadIsAnError(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	gitMock.EXPECT().GetMergeBases(gomock.Any(), gomock.Any()).Return(nil, gitReadOnlyTestServerError)

	resp, _ := gitReadOnlyTestRead(t, NewGitMergeBasesDataSource(), gitMock, gitMergeBasesTestConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Error reading merge bases")
}

func TestGitMergeBasesDataSource_validatesTheIDs(t *testing.T) {
	var schemaResp datasource.SchemaResponse
	NewGitMergeBasesDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	commitAttr, ok := schemaResp.Schema.Attributes["commit_id"].(dsschema.StringAttribute)
	require.True(t, ok)
	require.NotEmpty(t, commitAttr.Validators)

	commitOK := func(value string) bool {
		out := &validator.StringResponse{}
		for _, v := range commitAttr.Validators {
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, out)
		}
		return !out.Diagnostics.HasError()
	}
	assert.True(t, commitOK(gitMergeBasesTestCommit))
	assert.True(t, commitOK(strings.Repeat("A", 40)))
	assert.False(t, commitOK("master"))
	assert.False(t, commitOK(strings.Repeat("a", 39)))

	uuidOK := func(value types.String) bool {
		out := &validator.StringResponse{}
		gitMergeBasesUUIDValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: value}, out)
		return !out.Diagnostics.HasError()
	}
	assert.True(t, uuidOK(types.StringValue(gitReadOnlyTestRepo)))
	assert.True(t, uuidOK(types.StringNull()))
	assert.False(t, uuidOK(types.StringValue("a-name")))
}
