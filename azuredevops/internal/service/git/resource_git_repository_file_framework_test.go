//go:build all || git

package git

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	azgit "github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	gitFileTestRepo   = "11111111-1111-1111-1111-111111111111"
	gitFileTestBranch = "refs/heads/master"
	gitFileTestPath   = "docs/a.txt"
	gitFileTestHead   = "aaaa000000000000000000000000000000000001"
	gitFileTestPushed = "bbbb000000000000000000000000000000000002"
	gitFileTestBlob   = "cccc000000000000000000000000000000000003"
)

var gitFileTestBytes = []byte{0x89, 'P', 'N', 'G', 0x00, 0xff}

func gitFileTestStatus(code int, msg string) error {
	return azuredevops.WrappedError{StatusCode: converter.Int(code), Message: converter.String(msg)}
}

func gitFileTestModel() gitRepositoryFileModel {
	return gitRepositoryFileModel{
		ID: types.StringNull(), RepositoryID: types.StringNull(), File: types.StringNull(),
		Content: types.StringNull(), ContentBase64: types.StringNull(),
		ContentTemplate: types.ObjectNull(gitRepositoryFileTemplateAttrTypes),
		Branch:          types.StringValue(gitFileTestBranch), CommitMessage: types.StringNull(),
		CommitterName: types.StringNull(), CommitterEmail: types.StringNull(),
		AuthorName: types.StringNull(), AuthorEmail: types.StringNull(),
		OverwriteOnCreate: types.BoolValue(false),
		CommitID:          types.StringNull(), ObjectID: types.StringNull(), OriginalObjectID: types.StringNull(),
		IsSymlink: types.BoolNull(), IsFolder: types.BoolNull(), GitObjectType: types.StringNull(),
		ContentMetadata:    types.ObjectNull(gitRepositoryFileMetadataAttrTypes),
		LastChangeCommitID: types.StringNull(), AuthorDate: types.StringNull(), AuthorImageURL: types.StringNull(),
		CommitterDate: types.StringNull(), CommitterImageURL: types.StringNull(),
	}
}

// gitFileTestPlanModel is a create/update plan: the configured fields set, every computed one unknown.
func gitFileTestPlanModel(content string) gitRepositoryFileModel {
	m := gitFileTestModel()
	m.RepositoryID = types.StringValue(gitFileTestRepo)
	m.File = types.StringValue(gitFileTestPath)
	m.Content = types.StringValue(content)
	m.ID = types.StringUnknown()
	m.CommitMessage = types.StringUnknown()
	m.CommitterName, m.CommitterEmail = types.StringUnknown(), types.StringUnknown()
	m.AuthorName, m.AuthorEmail = types.StringUnknown(), types.StringUnknown()
	m.CommitID, m.ObjectID, m.OriginalObjectID = types.StringUnknown(), types.StringUnknown(), types.StringUnknown()
	m.IsSymlink, m.IsFolder, m.GitObjectType = types.BoolUnknown(), types.BoolUnknown(), types.StringUnknown()
	m.ContentMetadata = types.ObjectUnknown(gitRepositoryFileMetadataAttrTypes)
	m.LastChangeCommitID, m.AuthorDate, m.AuthorImageURL = types.StringUnknown(), types.StringUnknown(), types.StringUnknown()
	m.CommitterDate, m.CommitterImageURL = types.StringUnknown(), types.StringUnknown()
	return m
}

type gitFileTestFixture struct {
	r   *gitRepositoryFileResource
	git *azdosdkmocks.MockGitClient
}

func newGitFileTestFixture(t *testing.T) *gitFileTestFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	f := &gitFileTestFixture{git: azdosdkmocks.NewMockGitClient(ctrl)}
	f.r = &gitRepositoryFileResource{clients: &client.AggregatedClient{GitReposClient: f.git, Ctx: context.Background()}}
	prevDelay, prevSettle := gitRepositoryFileRetryDelay, gitRepositoryFileSettleTimeout
	gitRepositoryFileRetryDelay, gitRepositoryFileSettleTimeout = time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { gitRepositoryFileRetryDelay, gitRepositoryFileSettleTimeout = prevDelay, prevSettle })
	return f
}

func gitFileTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewGitRepositoryFileResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func gitFileTestState(t *testing.T, m gitRepositoryFileModel) tfsdk.State {
	t.Helper()
	s := gitFileTestSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func gitFileTestPlan(t *testing.T, m gitRepositoryFileModel) tfsdk.Plan {
	t.Helper()
	st := gitFileTestState(t, m)
	return tfsdk.Plan{Schema: st.Schema, Raw: st.Raw}
}

func gitFileTestResult(t *testing.T, st tfsdk.State) gitRepositoryFileModel {
	t.Helper()
	var m gitRepositoryFileModel
	require.False(t, st.Get(context.Background(), &m).HasError())
	return m
}

func gitFileTestNewState(t *testing.T) tfsdk.State {
	t.Helper()
	s := gitFileTestSchema(t).Schema
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
}

func gitFileTestUser(name string, when time.Time) *azgit.GitUserDate {
	return &azgit.GitUserDate{
		Name: converter.String(name), Email: converter.String(name + "@example.test"),
		ImageUrl: converter.String("https://example.test/" + name + ".png"),
		Date:     &azuredevops.Time{Time: when},
	}
}

func gitFileTestCommit(id, message string) *azgit.GitCommit {
	when := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	return &azgit.GitCommit{
		CommitId: converter.String(id), Comment: converter.String(message),
		Author: gitFileTestUser("author", when), Committer: gitFileTestUser("committer", when.Add(time.Minute)),
	}
}

func gitFileTestItem(commit string, content string, binary bool) *azgit.GitItem {
	blob := azgit.GitObjectTypeValues.Blob
	return &azgit.GitItem{
		Path: converter.String("/" + gitFileTestPath), Content: converter.String(content),
		CommitId: converter.String(commit), ObjectId: converter.String(gitFileTestBlob),
		IsFolder: converter.Bool(false), IsSymLink: converter.Bool(false), GitObjectType: &blob,
		ContentMetadata: &azgit.FileContentMetadata{
			ContentType: converter.String("text/plain"), Encoding: converter.Int(65001),
			Extension: converter.String(".txt"), FileName: converter.String("a.txt"),
			IsBinary: converter.Bool(binary), IsImage: converter.Bool(false),
		},
		LatestProcessedChange: &azgit.GitCommitRef{CommitId: converter.String(commit)},
	}
}

// expectBranch makes the branch lookups the resource runs before a write succeed.
func (f *gitFileTestFixture) expectBranch() {
	f.git.EXPECT().GetRefs(gomock.Any(), gomock.Any()).
		Return(&azgit.GetRefsResponseValue{Value: []azgit.GitRef{{Name: converter.String(gitFileTestBranch)}}}, nil).AnyTimes()
}

func (f *gitFileTestFixture) expectHead(id string) {
	f.git.EXPECT().GetCommits(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a azgit.GetCommitsArgs) (*[]azgit.GitCommitRef, error) {
			return &[]azgit.GitCommitRef{{CommitId: converter.String(id)}}, nil
		}).AnyTimes()
}

// ── schema and validators ────────────────────────────────────────────────────

func TestGitRepositoryFile_Schema(t *testing.T) {
	attrs := gitFileTestSchema(t).Schema.Attributes
	for _, n := range []string{"repository_id", "file"} {
		assert.True(t, attrs[n].IsRequired(), n)
	}
	for _, n := range []string{"content", "content_base64", "content_template"} {
		assert.True(t, attrs[n].IsOptional() && !attrs[n].IsComputed(), n)
	}
	for _, n := range []string{
		"commit_id", "object_id", "original_object_id", "is_symlink", "is_folder", "git_object_type",
		"content_metadata", "last_change_commit_id", "author_date", "author_image_url", "committer_date", "committer_image_url",
	} {
		assert.True(t, attrs[n].IsComputed() && !attrs[n].IsOptional(), n)
	}
}

func TestGitRepositoryFile_BranchAndFileValidators(t *testing.T) {
	attrs := gitFileTestSchema(t).Schema.Attributes
	validate := func(name, value string) bool {
		sa, ok := attrs[name].(rschema.StringAttribute)
		require.True(t, ok, name)
		for _, v := range sa.Validators {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{
				Path: path.Root(name), ConfigValue: types.StringValue(value),
			}, resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	assert.True(t, validate("branch", "refs/heads/master"))
	assert.True(t, validate("branch", "refs/heads/feature/x"))
	assert.False(t, validate("branch", "master"), "a bare branch name is not a ref the push API accepts")
	assert.False(t, validate("branch", "refs/tags/v1"))
	assert.False(t, validate("branch", "refs/heads/"))

	assert.True(t, validate("file", "a.txt"))
	assert.True(t, validate("file", "/dir/a.txt"), "the service accepts a leading slash")
	assert.False(t, validate("file", ""))
	assert.False(t, validate("file", "   "))
}

func TestGitRepositoryFile_ContentValidators(t *testing.T) {
	validate := func(m gitRepositoryFileModel) bool {
		st := gitFileTestState(t, m)
		cfg := tfsdk.Config{Schema: st.Schema, Raw: st.Raw}
		var content types.String
		require.False(t, cfg.GetAttribute(context.Background(), path.Root("content"), &content).HasError())
		sa := gitFileTestSchema(t).Schema.Attributes["content"].(rschema.StringAttribute)
		for _, v := range sa.Validators {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{
				Path: path.Root("content"), PathExpression: path.MatchRoot("content"), Config: cfg, ConfigValue: content,
			}, resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	tmpl := types.ObjectValueMust(gitRepositoryFileTemplateAttrTypes, map[string]attr.Value{
		"name": types.StringValue("README.md"), "type": types.StringValue("readme"),
	})

	only := gitFileTestModel()
	only.Content = types.StringValue("x")
	assert.True(t, validate(only))

	b64 := gitFileTestModel()
	b64.ContentBase64 = types.StringValue("AA==")
	assert.True(t, validate(b64))

	tp := gitFileTestModel()
	tp.ContentTemplate = tmpl
	assert.True(t, validate(tp))

	none := gitFileTestModel()
	assert.False(t, validate(none), "no content source")

	both := gitFileTestModel()
	both.Content, both.ContentBase64 = types.StringValue("x"), types.StringValue("AA==")
	assert.False(t, validate(both))

	withTmpl := gitFileTestModel()
	withTmpl.Content, withTmpl.ContentTemplate = types.StringValue("x"), tmpl
	assert.False(t, validate(withTmpl))
}

func TestGitRepositoryFile_Base64Validator(t *testing.T) {
	run := func(v types.String) bool {
		resp := &validator.StringResponse{}
		gitRepositoryFileBase64Validator{}.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("content_base64"), ConfigValue: v}, resp)
		return !resp.Diagnostics.HasError()
	}
	assert.True(t, run(types.StringValue(base64.StdEncoding.EncodeToString(gitFileTestBytes))))
	assert.True(t, run(types.StringValue("")))
	assert.True(t, run(types.StringNull()))
	assert.True(t, run(types.StringUnknown()))
	assert.False(t, run(types.StringValue("not base64!")))
	assert.False(t, run(types.StringValue("AAA")), "unpadded input is not standard base64")
}

// ── create ───────────────────────────────────────────────────────────────────

func TestGitRepositoryFile_CreateBuildsStateFromThePushedCommit(t *testing.T) {
	f := newGitFileTestFixture(t)
	f.expectBranch()
	f.expectHead(gitFileTestHead)

	// The file does not exist yet.
	f.git.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(nil, gitFileTestStatus(404, "not found")).Times(1)

	var pushed azgit.CreatePushArgs
	f.git.EXPECT().CreatePush(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a azgit.CreatePushArgs) (*azgit.GitPush, error) {
			pushed = a
			return &azgit.GitPush{Commits: &[]azgit.GitCommitRef{{CommitId: converter.String(gitFileTestPushed)}}}, nil
		})

	// Stale service: the new commit is not visible on the first two reads.
	itemCalls := 0
	f.git.EXPECT().GetItem(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a azgit.GetItemArgs) (*azgit.GitItem, error) {
			itemCalls++
			require.Equal(t, azgit.GitVersionTypeValues.Commit, *a.VersionDescriptor.VersionType, "state is read at the pushed commit, never at the branch")
			require.Equal(t, gitFileTestPushed, *a.VersionDescriptor.Version)
			if itemCalls < 3 {
				return nil, gitFileTestStatus(404, "not yet")
			}
			return gitFileTestItem(gitFileTestPushed, "hello", false), nil
		}).AnyTimes()
	commitCalls := 0
	f.git.EXPECT().GetCommit(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a azgit.GetCommitArgs) (*azgit.GitCommit, error) {
			commitCalls++
			require.Equal(t, gitFileTestPushed, *a.CommitId)
			if commitCalls < 2 {
				return nil, gitFileTestStatus(404, "not yet")
			}
			return gitFileTestCommit(gitFileTestPushed, "Add docs/a.txt"), nil
		}).AnyTimes()

	resp := &resource.CreateResponse{State: gitFileTestNewState(t)}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: gitFileTestPlan(t, gitFileTestPlanModel("hello"))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	// push shape
	commit := (*pushed.Push.Commits)[0]
	assert.Equal(t, "Add docs/a.txt", *commit.Comment, "default message")
	change := (*commit.Changes)[0].(azgit.GitChange)
	assert.Equal(t, azgit.VersionControlChangeTypeValues.Add, *change.ChangeType)
	assert.Equal(t, azgit.ItemContentTypeValues.RawText, *change.NewContent.ContentType)
	assert.Equal(t, "hello", *change.NewContent.Content)
	assert.Equal(t, gitFileTestHead, *(*pushed.Push.RefUpdates)[0].OldObjectId)

	got := gitFileTestResult(t, resp.State)
	assert.Equal(t, gitFileTestRepo+"/"+gitFileTestPath, got.ID.ValueString())
	assert.Equal(t, "hello", got.Content.ValueString())
	assert.True(t, got.ContentBase64.IsNull())
	assert.Equal(t, "Add docs/a.txt", got.CommitMessage.ValueString())
	assert.Equal(t, gitFileTestPushed, got.CommitID.ValueString())
	assert.Equal(t, gitFileTestPushed, got.LastChangeCommitID.ValueString())
	assert.Equal(t, gitFileTestBlob, got.ObjectID.ValueString())
	assert.True(t, got.OriginalObjectID.IsNull(), "absent from the response: null, not unknown")
	assert.False(t, got.IsFolder.ValueBool())
	assert.False(t, got.IsSymlink.ValueBool())
	assert.Equal(t, "blob", got.GitObjectType.ValueString())
	assert.Equal(t, "author", got.AuthorName.ValueString())
	assert.Equal(t, "committer@example.test", got.CommitterEmail.ValueString())
	assert.Equal(t, "2026-12-04T10:00:00Z", got.AuthorDate.ValueString())
	assert.Equal(t, "2026-12-04T10:01:00Z", got.CommitterDate.ValueString())
	assert.Equal(t, "https://example.test/author.png", got.AuthorImageURL.ValueString())
	assert.Equal(t, "https://example.test/committer.png", got.CommitterImageURL.ValueString())
	meta := got.ContentMetadata.Attributes()
	assert.Equal(t, types.StringValue("text/plain"), meta["content_type"])
	assert.Equal(t, types.Int64Value(65001), meta["encoding"])
	assert.Equal(t, types.BoolValue(false), meta["is_binary"])
	assert.GreaterOrEqual(t, itemCalls, 3)
}

func TestGitRepositoryFile_CreateSettleTimesOutWithAClearError(t *testing.T) {
	f := newGitFileTestFixture(t)
	f.expectBranch()
	f.expectHead(gitFileTestHead)
	f.git.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(nil, gitFileTestStatus(404, "not found")).AnyTimes()
	f.git.EXPECT().CreatePush(gomock.Any(), gomock.Any()).
		Return(&azgit.GitPush{Commits: &[]azgit.GitCommitRef{{CommitId: converter.String(gitFileTestPushed)}}}, nil)

	resp := &resource.CreateResponse{State: gitFileTestNewState(t)}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: gitFileTestPlan(t, gitFileTestPlanModel("hello"))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not visible after write")
}

func TestGitRepositoryFile_CreateRefusesAnExistingFile(t *testing.T) {
	f := newGitFileTestFixture(t)
	f.expectBranch()
	f.git.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(gitFileTestItem(gitFileTestHead, "old", false), nil)

	resp := &resource.CreateResponse{State: gitFileTestNewState(t)}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: gitFileTestPlan(t, gitFileTestPlanModel("hello"))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "File already exists", resp.Diagnostics.Errors()[0].Summary())
}

func TestGitRepositoryFile_CreateBase64PushesBase64AndKeepsTheConfiguredSpelling(t *testing.T) {
	f := newGitFileTestFixture(t)
	f.expectBranch()
	f.expectHead(gitFileTestHead)

	configured := base64.StdEncoding.EncodeToString(gitFileTestBytes)
	var pushed azgit.CreatePushArgs
	f.git.EXPECT().CreatePush(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a azgit.CreatePushArgs) (*azgit.GitPush, error) {
			pushed = a
			return &azgit.GitPush{Commits: &[]azgit.GitCommitRef{{CommitId: converter.String(gitFileTestPushed)}}}, nil
		})
	f.git.EXPECT().GetItem(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a azgit.GetItemArgs) (*azgit.GitItem, error) {
		if *a.VersionDescriptor.VersionType == azgit.GitVersionTypeValues.Branch {
			return nil, gitFileTestStatus(404, "not found")
		}
		return gitFileTestItem(gitFileTestPushed, "�", true), nil
	}).Times(2)
	f.git.EXPECT().GetItemContent(gomock.Any(), gomock.Any()).
		Return(io.NopCloser(strings.NewReader(string(gitFileTestBytes))), nil)
	f.git.EXPECT().GetCommit(gomock.Any(), gomock.Any()).Return(gitFileTestCommit(gitFileTestPushed, "Add"), nil)

	plan := gitFileTestPlanModel("")
	plan.Content = types.StringNull()
	plan.ContentBase64 = types.StringValue(configured)
	resp := &resource.CreateResponse{State: gitFileTestNewState(t)}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: gitFileTestPlan(t, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	change := (*(*pushed.Push.Commits)[0].Changes)[0].(azgit.GitChange)
	assert.Equal(t, azgit.ItemContentTypeValues.Base64Encoded, *change.NewContent.ContentType)
	assert.Equal(t, configured, *change.NewContent.Content)

	got := gitFileTestResult(t, resp.State)
	assert.Equal(t, configured, got.ContentBase64.ValueString())
	assert.True(t, got.Content.IsNull())
}

func TestGitRepositoryFile_CreateFromATemplatePushesTheTemplateOnly(t *testing.T) {
	f := newGitFileTestFixture(t)
	f.expectBranch()
	f.expectHead(gitFileTestHead)

	var pushed azgit.CreatePushArgs
	f.git.EXPECT().CreatePush(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a azgit.CreatePushArgs) (*azgit.GitPush, error) {
			pushed = a
			return &azgit.GitPush{Commits: &[]azgit.GitCommitRef{{CommitId: converter.String(gitFileTestPushed)}}}, nil
		})
	f.git.EXPECT().GetItem(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a azgit.GetItemArgs) (*azgit.GitItem, error) {
		if *a.VersionDescriptor.VersionType == azgit.GitVersionTypeValues.Branch {
			return nil, gitFileTestStatus(404, "not found")
		}
		return gitFileTestItem(gitFileTestPushed, "generated", false), nil
	}).Times(2)
	f.git.EXPECT().GetCommit(gomock.Any(), gomock.Any()).Return(gitFileTestCommit(gitFileTestPushed, "Add"), nil)

	plan := gitFileTestPlanModel("")
	plan.Content = types.StringNull()
	plan.ContentTemplate = types.ObjectValueMust(gitRepositoryFileTemplateAttrTypes, map[string]attr.Value{
		"name": types.StringValue("Terraform.gitignore"), "type": types.StringValue("gitignore"),
	})
	resp := &resource.CreateResponse{State: gitFileTestNewState(t)}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: gitFileTestPlan(t, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	change := (*(*pushed.Push.Commits)[0].Changes)[0].(azgit.GitChange)
	assert.Nil(t, change.NewContent)
	require.NotNil(t, change.NewContentTemplate)
	assert.Equal(t, "Terraform.gitignore", *change.NewContentTemplate.Name)
	assert.Equal(t, "gitignore", *change.NewContentTemplate.Type)

	got := gitFileTestResult(t, resp.State)
	assert.True(t, got.Content.IsNull(), "a template-created file keeps no inline content")
	assert.True(t, got.ContentBase64.IsNull())
	assert.Equal(t, gitFileTestBlob, got.ObjectID.ValueString())
}

// ── update ───────────────────────────────────────────────────────────────────

func TestGitRepositoryFile_UpdateDefaultsTheMessageAndSettlesOnThePushedCommit(t *testing.T) {
	f := newGitFileTestFixture(t)
	f.expectBranch()
	f.expectHead(gitFileTestHead)

	var pushed azgit.CreatePushArgs
	f.git.EXPECT().CreatePush(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a azgit.CreatePushArgs) (*azgit.GitPush, error) {
			pushed = a
			return &azgit.GitPush{Commits: &[]azgit.GitCommitRef{{CommitId: converter.String(gitFileTestPushed)}}}, nil
		})
	f.git.EXPECT().GetItem(gomock.Any(), gomock.Any()).
		Return(gitFileTestItem(gitFileTestPushed, "second", false), nil)
	f.git.EXPECT().GetCommit(gomock.Any(), gomock.Any()).Return(gitFileTestCommit(gitFileTestPushed, "Update docs/a.txt"), nil)

	prior := gitFileTestPlanModel("first")
	prior.ID = types.StringValue(gitFileTestRepo + "/" + gitFileTestPath)
	prior.CommitMessage = types.StringValue("Add docs/a.txt")
	prior.AuthorName, prior.AuthorEmail = types.StringValue("author"), types.StringValue("author@example.test")
	prior.CommitterName, prior.CommitterEmail = types.StringValue("committer"), types.StringValue("committer@example.test")
	plan := gitFileTestPlanModel("second")
	plan.AuthorName, plan.AuthorEmail = prior.AuthorName, prior.AuthorEmail
	plan.CommitterName, plan.CommitterEmail = prior.CommitterName, prior.CommitterEmail

	resp := &resource.UpdateResponse{State: gitFileTestState(t, prior)}
	f.r.Update(context.Background(), resource.UpdateRequest{Plan: gitFileTestPlan(t, plan), State: gitFileTestState(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	commit := (*pushed.Push.Commits)[0]
	assert.Equal(t, "Update docs/a.txt", *commit.Comment)
	change := (*commit.Changes)[0].(azgit.GitChange)
	assert.Equal(t, azgit.VersionControlChangeTypeValues.Edit, *change.ChangeType)

	got := gitFileTestResult(t, resp.State)
	assert.Equal(t, "second", got.Content.ValueString())
	assert.Equal(t, "Update docs/a.txt", got.CommitMessage.ValueString(), "the message follows the new commit")
	assert.Equal(t, gitFileTestRepo+"/"+gitFileTestPath, got.ID.ValueString())
	assert.Equal(t, gitFileTestPushed, got.CommitID.ValueString())
}

func TestGitRepositoryFile_UpdateOfATemplateFileDoesNotPush(t *testing.T) {
	f := newGitFileTestFixture(t)
	f.expectBranch()
	f.git.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(gitFileTestItem(gitFileTestHead, "generated", false), nil)
	f.git.EXPECT().GetCommits(gomock.Any(), gomock.Any()).
		Return(&[]azgit.GitCommitRef{*gitFileTestCommitRef(gitFileTestHead, "Add")}, nil)
	f.git.EXPECT().GetCommit(gomock.Any(), gomock.Any()).Return(gitFileTestCommit(gitFileTestHead, "Add"), nil)
	// no CreatePush expectation: a push would fail the test

	tmpl := types.ObjectValueMust(gitRepositoryFileTemplateAttrTypes, map[string]attr.Value{
		"name": types.StringValue("README.md"), "type": types.StringValue("readme"),
	})
	prior := gitFileTestPlanModel("")
	prior.Content, prior.ContentTemplate = types.StringNull(), tmpl
	prior.ID = types.StringValue(gitFileTestRepo + "/" + gitFileTestPath)
	plan := prior
	plan.CommitMessage = types.StringValue("a different message")

	resp := &resource.UpdateResponse{State: gitFileTestState(t, prior)}
	f.r.Update(context.Background(), resource.UpdateRequest{Plan: gitFileTestPlan(t, plan), State: gitFileTestState(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 1, resp.Diagnostics.WarningsCount())
}

func gitFileTestCommitRef(id, message string) *azgit.GitCommitRef {
	c := gitFileTestCommit(id, message)
	return &azgit.GitCommitRef{CommitId: c.CommitId, Comment: c.Comment, Author: c.Author, Committer: c.Committer}
}

// ── read ─────────────────────────────────────────────────────────────────────

func gitFileTestStored(content string) gitRepositoryFileModel {
	m := gitFileTestModel()
	m.ID = types.StringValue(gitFileTestRepo + "/" + gitFileTestPath)
	m.RepositoryID, m.File = types.StringValue(gitFileTestRepo), types.StringValue(gitFileTestPath)
	m.Content = types.StringValue(content)
	m.CommitMessage, m.AuthorName, m.AuthorEmail = types.StringValue("x"), types.StringValue("x"), types.StringValue("x")
	m.CommitterName, m.CommitterEmail = types.StringValue("x"), types.StringValue("x")
	return m
}

func TestGitRepositoryFile_ReadUsesTheFilesOwnLastCommit(t *testing.T) {
	f := newGitFileTestFixture(t)
	f.expectBranch()
	f.git.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(&azgit.GitRepository{}, nil)
	// The branch head moved on (another file changed); the file's own history says otherwise.
	f.git.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(gitFileTestItem(gitFileTestHead, "hello", false), nil)
	f.git.EXPECT().GetCommits(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a azgit.GetCommitsArgs) (*[]azgit.GitCommitRef, error) {
			assert.Equal(t, gitFileTestPath, *a.SearchCriteria.ItemPath, "history of this file only")
			return &[]azgit.GitCommitRef{*gitFileTestCommitRef(gitFileTestPushed, "Add docs/a.txt")}, nil
		})
	f.git.EXPECT().GetCommit(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a azgit.GetCommitArgs) (*azgit.GitCommit, error) {
			assert.Equal(t, gitFileTestPushed, *a.CommitId, "the commit that last changed the file, not the branch head")
			return gitFileTestCommit(gitFileTestPushed, "Add docs/a.txt"), nil
		})

	st := gitFileTestState(t, gitFileTestStored("hello"))
	resp := &resource.ReadResponse{State: st}
	f.r.Read(context.Background(), resource.ReadRequest{State: st}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := gitFileTestResult(t, resp.State)
	assert.Equal(t, gitFileTestPushed, got.LastChangeCommitID.ValueString())
	assert.Equal(t, gitFileTestHead, got.CommitID.ValueString())
	assert.Equal(t, "Add docs/a.txt", got.CommitMessage.ValueString())
}

func TestGitRepositoryFile_ReadRemovesAFileThatIsGone(t *testing.T) {
	t.Run("file", func(t *testing.T) {
		f := newGitFileTestFixture(t)
		f.expectBranch()
		f.git.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(&azgit.GitRepository{}, nil)
		f.git.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(nil, gitFileTestStatus(404, "gone"))
		st := gitFileTestState(t, gitFileTestStored("hello"))
		resp := &resource.ReadResponse{State: st}
		f.r.Read(context.Background(), resource.ReadRequest{State: st}, resp)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("repository", func(t *testing.T) {
		f := newGitFileTestFixture(t)
		f.git.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(nil, gitFileTestStatus(404, "gone"))
		st := gitFileTestState(t, gitFileTestStored("hello"))
		resp := &resource.ReadResponse{State: st}
		f.r.Read(context.Background(), resource.ReadRequest{State: st}, resp)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("another error is not treated as gone", func(t *testing.T) {
		f := newGitFileTestFixture(t)
		f.git.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(nil, gitFileTestStatus(500, "boom"))
		st := gitFileTestState(t, gitFileTestStored("hello"))
		resp := &resource.ReadResponse{State: st}
		f.r.Read(context.Background(), resource.ReadRequest{State: st}, resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestGitRepositoryFile_ReadOfAnImportedBinaryFileHoldsBase64(t *testing.T) {
	f := newGitFileTestFixture(t)
	f.expectBranch()
	f.git.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(&azgit.GitRepository{}, nil)
	f.git.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(gitFileTestItem(gitFileTestHead, "�", true), nil)
	f.git.EXPECT().GetItemContent(gomock.Any(), gomock.Any()).
		Return(io.NopCloser(strings.NewReader(string(gitFileTestBytes))), nil)
	f.git.EXPECT().GetCommits(gomock.Any(), gomock.Any()).
		Return(&[]azgit.GitCommitRef{*gitFileTestCommitRef(gitFileTestHead, "Add")}, nil)
	f.git.EXPECT().GetCommit(gomock.Any(), gomock.Any()).Return(gitFileTestCommit(gitFileTestHead, "Add"), nil)

	imported := gitFileTestStored("")
	imported.Content = types.StringNull() // what ImportState leaves
	st := gitFileTestState(t, imported)
	resp := &resource.ReadResponse{State: st}
	f.r.Read(context.Background(), resource.ReadRequest{State: st}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := gitFileTestResult(t, resp.State)
	assert.Equal(t, base64.StdEncoding.EncodeToString(gitFileTestBytes), got.ContentBase64.ValueString())
	assert.True(t, got.Content.IsNull())
}

func TestGitRepositoryFile_ReadOfAnImportedTextFileHoldsContent(t *testing.T) {
	f := newGitFileTestFixture(t)
	f.expectBranch()
	f.git.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(&azgit.GitRepository{}, nil)
	f.git.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(gitFileTestItem(gitFileTestHead, "hello", false), nil)
	f.git.EXPECT().GetCommits(gomock.Any(), gomock.Any()).
		Return(&[]azgit.GitCommitRef{*gitFileTestCommitRef(gitFileTestHead, "Add")}, nil)
	f.git.EXPECT().GetCommit(gomock.Any(), gomock.Any()).Return(gitFileTestCommit(gitFileTestHead, "Add"), nil)

	imported := gitFileTestStored("")
	imported.Content = types.StringNull()
	st := gitFileTestState(t, imported)
	resp := &resource.ReadResponse{State: st}
	f.r.Read(context.Background(), resource.ReadRequest{State: st}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := gitFileTestResult(t, resp.State)
	assert.Equal(t, "hello", got.Content.ValueString())
	assert.True(t, got.ContentBase64.IsNull())
}

func TestGitRepositoryFile_ReconcileBase64(t *testing.T) {
	canonical := base64.StdEncoding.EncodeToString(gitFileTestBytes)
	assert.Equal(t, canonical, gitRepositoryFileReconcileBase64(types.StringValue(canonical), gitFileTestBytes).ValueString())
	assert.Equal(t, canonical, gitRepositoryFileReconcileBase64(types.StringValue(canonical), gitFileTestBytes).ValueString())
	assert.Equal(t, canonical, gitRepositoryFileReconcileBase64(types.StringValue("AAAA"), gitFileTestBytes).ValueString(), "drifted bytes are reported")
	assert.Equal(t, canonical, gitRepositoryFileReconcileBase64(types.StringNull(), gitFileTestBytes).ValueString())
}

// ── delete (git-063) ─────────────────────────────────────────────────────────

func gitFileTestDelete(t *testing.T, f *gitFileTestFixture) *resource.DeleteResponse {
	t.Helper()
	st := gitFileTestState(t, gitFileTestStored("hello"))
	resp := &resource.DeleteResponse{State: st}
	f.r.Delete(context.Background(), resource.DeleteRequest{State: st}, resp)
	return resp
}

func TestGitRepositoryFile_DeleteWhenTheRepositoryIsGone(t *testing.T) {
	f := newGitFileTestFixture(t)
	f.git.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(nil, gitFileTestStatus(404, "gone"))
	resp := gitFileTestDelete(t, f)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestGitRepositoryFile_DeleteWhenTheBranchIsGone(t *testing.T) {
	f := newGitFileTestFixture(t)
	f.git.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(&azgit.GitRepository{}, nil)
	f.git.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(&azgit.GetRefsResponseValue{}, nil)
	resp := gitFileTestDelete(t, f)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestGitRepositoryFile_DeleteWhenTheFileIsGone(t *testing.T) {
	f := newGitFileTestFixture(t)
	f.expectBranch()
	f.git.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(&azgit.GitRepository{}, nil)
	f.git.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(nil, gitFileTestStatus(404, "gone"))
	// no CreatePush and no GetCommits: nothing to delete
	resp := gitFileTestDelete(t, f)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestGitRepositoryFile_DeleteReportsARealLookupError(t *testing.T) {
	f := newGitFileTestFixture(t)
	f.git.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(nil, gitFileTestStatus(500, "boom"))
	resp := gitFileTestDelete(t, f)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestGitRepositoryFile_DeletePushesAndRetriesWhenTheBranchMoves(t *testing.T) {
	f := newGitFileTestFixture(t)
	f.expectBranch()
	f.expectHead(gitFileTestHead)
	f.git.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(&azgit.GitRepository{}, nil).AnyTimes()
	f.git.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(gitFileTestItem(gitFileTestHead, "hello", false), nil).AnyTimes()

	pushes := 0
	f.git.EXPECT().CreatePush(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a azgit.CreatePushArgs) (*azgit.GitPush, error) {
			pushes++
			change := (*(*a.Push.Commits)[0].Changes)[0].(*azgit.GitChange)
			assert.Equal(t, azgit.VersionControlChangeTypeValues.Delete, *change.ChangeType)
			if pushes == 1 {
				return nil, gitFileTestStatus(409, "The ref has already been updated by another client")
			}
			return &azgit.GitPush{}, nil
		}).Times(2)
	resp := gitFileTestDelete(t, f)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 2, pushes)
}

func TestGitRepositoryFile_DeleteReportsAPushFailure(t *testing.T) {
	f := newGitFileTestFixture(t)
	f.expectBranch()
	f.expectHead(gitFileTestHead)
	f.git.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(&azgit.GitRepository{}, nil)
	f.git.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(gitFileTestItem(gitFileTestHead, "hello", false), nil)
	f.git.EXPECT().CreatePush(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))
	resp := gitFileTestDelete(t, f)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}

func TestGitRepositoryFile_BranchHeadWithNoCommitsIsAnError(t *testing.T) {
	f := newGitFileTestFixture(t)
	f.git.EXPECT().GetCommits(gomock.Any(), gomock.Any()).Return(&[]azgit.GitCommitRef{}, nil)
	_, err := gitRepositoryFileBranchHead(context.Background(), f.r.clients, gitFileTestRepo, gitFileTestBranch)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no commits")
}

// ── import ───────────────────────────────────────────────────────────────────

func TestGitRepositoryFile_ImportLeavesContentForRead(t *testing.T) {
	f := newGitFileTestFixture(t)
	f.git.EXPECT().GetItem(gomock.Any(), gomock.Any()).Return(gitFileTestItem(gitFileTestHead, "hello", false), nil)
	resp := &resource.ImportStateResponse{State: gitFileTestNewState(t)}
	f.r.ImportState(context.Background(), resource.ImportStateRequest{ID: gitFileTestRepo + "/" + gitFileTestPath}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := gitFileTestResult(t, resp.State)
	assert.True(t, got.Content.IsNull())
	assert.True(t, got.ContentBase64.IsNull())
	assert.Equal(t, gitFileTestPath, got.File.ValueString())
	assert.Equal(t, gitFileTestBranch, got.Branch.ValueString())
}

func TestGitRepositoryFile_FactsTreatOmittedFlagsAsFalse(t *testing.T) {
	// The service leaves isFolder, isSymLink and the metadata flags out when they are false.
	blob := azgit.GitObjectTypeValues.Blob
	f := gitRepositoryFileItemFacts(&azgit.GitItem{
		GitObjectType:   &blob,
		ContentMetadata: &azgit.FileContentMetadata{FileName: converter.String("a.txt")},
	})
	assert.Equal(t, types.BoolValue(false), f.IsFolder)
	assert.Equal(t, types.BoolValue(false), f.IsSymlink)
	assert.Equal(t, types.BoolValue(false), f.ContentMetadata.Attributes()["is_binary"])
	assert.Equal(t, types.BoolValue(false), f.ContentMetadata.Attributes()["is_image"])
	assert.True(t, f.ContentMetadata.Attributes()["content_type"].IsNull())
	assert.True(t, f.OriginalObjectID.IsNull())
	assert.True(t, f.CommitID.IsNull())

	none := gitRepositoryFileItemFacts(&azgit.GitItem{})
	assert.True(t, none.ContentMetadata.IsNull())
	assert.True(t, none.GitObjectType.IsNull())
	assert.False(t, gitRepositoryFileIsBinary(&azgit.GitItem{}))
}
