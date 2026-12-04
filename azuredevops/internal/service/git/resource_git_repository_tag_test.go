//go:build all || git

package git

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	gitTagTestCommit = "1111111111111111111111111111111111111111"
	gitTagTestObject = "2222222222222222222222222222222222222222"
	gitTagTestName   = "v1.0.0"
)

var (
	gitTagTestRepoID    = uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")
	gitTagTestProjectID = uuid.MustParse("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb")
	gitTagTestDate      = time.Date(2026, 12, 4, 10, 30, 0, 0, time.UTC)
)

func gitTagTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewGitRepositoryTagResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func gitTagTestResource(t *testing.T) (*gitRepositoryTagResource, *azdosdkmocks.MockGitClient) {
	t.Helper()
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	r, ok := NewGitRepositoryTagResource().(*gitRepositoryTagResource)
	require.True(t, ok)
	r.clients = &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}
	return r, gitMock
}

func gitTagNullModel() gitRepositoryTagModel {
	return gitRepositoryTagModel{
		ID: types.StringNull(), RepositoryID: types.StringNull(), Name: types.StringNull(), TargetCommitID: types.StringNull(),
		AnnotatedTag: types.ObjectNull(gitTagAnnotatedAttrTypes), ObjectID: types.StringNull(), PeeledObjectID: types.StringNull(),
		TaggedDate: types.StringNull(),
	}
}

func gitTagAnnotatedObject(message, name, email types.String) types.Object {
	return types.ObjectValueMust(gitTagAnnotatedAttrTypes, map[string]attr.Value{
		"message": message, "tagger_name": name, "tagger_email": email,
	})
}

// gitTagPlan is the plan of a new tag: the computed attributes are unknown.
func gitTagPlan(t *testing.T, annotated types.Object) tfsdk.Plan {
	t.Helper()
	s := gitTagTestSchema(t)
	m := gitTagNullModel()
	m.RepositoryID = types.StringValue(gitTagTestRepoID.String())
	m.Name = types.StringValue(gitTagTestName)
	m.TargetCommitID = types.StringValue(gitTagTestCommit)
	m.AnnotatedTag = annotated
	m.ID, m.ObjectID, m.PeeledObjectID, m.TaggedDate = types.StringUnknown(), types.StringUnknown(), types.StringUnknown(), types.StringUnknown()
	p := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, p.Set(context.Background(), &m).HasError())
	return p
}

func gitTagState(t *testing.T, m gitRepositoryTagModel) tfsdk.State {
	t.Helper()
	s := gitTagTestSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func gitTagEmptyState(t *testing.T) tfsdk.State {
	t.Helper()
	s := gitTagTestSchema(t)
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
}

func gitTagStoredModel(annotated types.Object) gitRepositoryTagModel {
	m := gitTagNullModel()
	m.ID = types.StringValue(gitTagTestRepoID.String() + ":" + gitTagTestName)
	m.RepositoryID = types.StringValue(gitTagTestRepoID.String())
	m.Name = types.StringValue(gitTagTestName)
	m.TargetCommitID = types.StringValue(gitTagTestCommit)
	m.AnnotatedTag = annotated
	return m
}

func gitTagAPIRepo() *git.GitRepository {
	return &git.GitRepository{Id: &gitTagTestRepoID, Project: &core.TeamProjectReference{Id: &gitTagTestProjectID}}
}

func gitTagAPIAnnotated(message string) *git.GitAnnotatedTag {
	date := azuredevops.Time{Time: gitTagTestDate}
	return &git.GitAnnotatedTag{
		Name:     converter.String(gitTagTestName),
		Message:  converter.String(message),
		ObjectId: converter.String(gitTagTestObject),
		TaggedBy: &git.GitUserDate{Name: converter.String("Tag Er"), Email: converter.String("tagger@example.test"), Date: &date},
	}
}

func gitTagRefsOf(refs ...git.GitRef) *git.GetRefsResponseValue {
	return &git.GetRefsResponseValue{Value: refs}
}

func gitTagStatusErr(code int) error { return azuredevops.WrappedError{StatusCode: &code} }

func gitTagUpdateOK() *[]git.GitRefUpdateResult {
	return &[]git.GitRefUpdateResult{{Success: converter.Bool(true)}}
}

func TestGitRepositoryTagSchema(t *testing.T) {
	s := gitTagTestSchema(t)
	for _, n := range []string{"repository_id", "name", "target_commit_id"} {
		assert.True(t, s.Attributes[n].IsRequired(), n)
	}
	assert.True(t, s.Attributes["annotated_tag"].IsOptional())
	assert.False(t, s.Attributes["annotated_tag"].IsComputed())
	for _, n := range []string{"id", "object_id", "peeled_object_id", "tagged_date"} {
		assert.True(t, s.Attributes[n].IsComputed(), n)
		assert.False(t, s.Attributes[n].IsOptional(), n)
	}
}

func TestGitTagNameValidator(t *testing.T) {
	for name, ok := range map[string]bool{
		"v1.0.0": true, "release/2026-12": true, "": false, "refs/tags/v1": false, "has space": false, "tab\there": false,
	} {
		resp := &validator.StringResponse{}
		gitTagNameValidator{}.ValidateString(context.Background(),
			validator.StringRequest{ConfigValue: types.StringValue(name)}, resp)
		assert.Equal(t, ok, !resp.Diagnostics.HasError(), "%q", name)
	}
	resp := &validator.StringResponse{}
	gitTagNameValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringUnknown()}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "an unknown name is not judged")
}

func TestGitTagCommitIDPattern(t *testing.T) {
	assert.True(t, gitTagCommitIDPattern.MatchString(gitTagTestCommit))
	for _, bad := range []string{"", "abc123", "main", "refs/heads/main", gitTagTestCommit + "0", "ABCDEFABCDEFABCDEFABCDEFABCDEFABCDEFABCD"} {
		assert.False(t, gitTagCommitIDPattern.MatchString(bad), bad)
	}
}

func TestGitRepositoryTag_createLightweightBuildsStateFromTheWriteAlone(t *testing.T) {
	r, gitMock := gitTagTestResource(t)
	// No GetRefs / GetAnnotatedTag expectation: a read after the write would fail the mock.
	gitMock.EXPECT().UpdateRefs(gomock.Any(), git.UpdateRefsArgs{
		RefUpdates: &[]git.GitRefUpdate{{
			Name:        converter.String("refs/tags/" + gitTagTestName),
			NewObjectId: converter.String(gitTagTestCommit),
			OldObjectId: converter.String(gitTagZeroObjectID),
		}},
		RepositoryId: converter.String(gitTagTestRepoID.String()),
	}).Return(gitTagUpdateOK(), nil)

	resp := &resource.CreateResponse{State: gitTagEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: gitTagPlan(t, types.ObjectNull(gitTagAnnotatedAttrTypes))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got gitRepositoryTagModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, gitTagTestRepoID.String()+":"+gitTagTestName, got.ID.ValueString())
	assert.Equal(t, gitTagTestCommit, got.ObjectID.ValueString())
	assert.Equal(t, gitTagTestCommit, got.PeeledObjectID.ValueString())
	assert.True(t, got.AnnotatedTag.IsNull())
	assert.True(t, got.TaggedDate.IsNull())
}

func TestGitRepositoryTag_createAnnotatedCreatesTheObjectThenTheRef(t *testing.T) {
	r, gitMock := gitTagTestResource(t)
	gitMock.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(gitTagAPIRepo(), nil)

	var sent git.CreateAnnotatedTagArgs
	// The service answers with a message that gained a trailing newline: it must not read as an inconsistent result.
	gitMock.EXPECT().CreateAnnotatedTag(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a git.CreateAnnotatedTagArgs) (*git.GitAnnotatedTag, error) {
			sent = a
			return gitTagAPIAnnotated("first release\n"), nil
		})
	gitMock.EXPECT().UpdateRefs(gomock.Any(), git.UpdateRefsArgs{
		RefUpdates: &[]git.GitRefUpdate{{
			Name:        converter.String("refs/tags/" + gitTagTestName),
			NewObjectId: converter.String(gitTagTestObject),
			OldObjectId: converter.String(gitTagZeroObjectID),
		}},
		RepositoryId: converter.String(gitTagTestRepoID.String()),
	}).Return(gitTagUpdateOK(), nil)

	annotated := gitTagAnnotatedObject(types.StringValue("first release"), types.StringValue("Tag Er"), types.StringUnknown())
	resp := &resource.CreateResponse{State: gitTagEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: gitTagPlan(t, annotated)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, gitTagTestProjectID.String(), *sent.Project)
	assert.Equal(t, gitTagTestRepoID.String(), *sent.RepositoryId)
	assert.Equal(t, gitTagTestName, *sent.TagObject.Name)
	assert.Equal(t, "first release", *sent.TagObject.Message)
	assert.Equal(t, gitTagTestCommit, *sent.TagObject.TaggedObject.ObjectId)
	assert.Equal(t, git.GitObjectTypeValues.Commit, *sent.TagObject.TaggedObject.ObjectType)
	assert.Equal(t, "Tag Er", *sent.TagObject.TaggedBy.Name)
	assert.Nil(t, sent.TagObject.TaggedBy.Email, "an unknown tagger email is left to the service")

	var got gitRepositoryTagModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, gitTagTestObject, got.ObjectID.ValueString())
	assert.Equal(t, gitTagTestCommit, got.PeeledObjectID.ValueString())
	assert.Equal(t, gitTagTestDate.Format(time.RFC3339Nano), got.TaggedDate.ValueString())
	attrs := got.AnnotatedTag.Attributes()
	assert.Equal(t, "first release", attrs["message"].(types.String).ValueString(), "the configured spelling is kept")
	assert.Equal(t, "Tag Er", attrs["tagger_name"].(types.String).ValueString())
	assert.Equal(t, "tagger@example.test", attrs["tagger_email"].(types.String).ValueString(), "the computed tagger comes from the response")
}

func TestGitRepositoryTag_createErrorsAreReported(t *testing.T) {
	t.Run("the ref update is rejected", func(t *testing.T) {
		r, gitMock := gitTagTestResource(t)
		gitMock.EXPECT().UpdateRefs(gomock.Any(), gomock.Any()).Return(&[]git.GitRefUpdateResult{{
			Success: converter.Bool(false), UpdateStatus: &git.GitRefUpdateStatusValues.StaleOldObjectId,
		}}, nil)
		resp := &resource.CreateResponse{State: gitTagEmptyState(t)}
		r.Create(context.Background(), resource.CreateRequest{Plan: gitTagPlan(t, types.ObjectNull(gitTagAnnotatedAttrTypes))}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "staleOldObjectId")
		assert.True(t, resp.State.Raw.IsNull(), "no state for a tag that was not created")
	})

	t.Run("the annotated tag object is rejected, no ref is written", func(t *testing.T) {
		r, gitMock := gitTagTestResource(t)
		gitMock.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(gitTagAPIRepo(), nil)
		gitMock.EXPECT().CreateAnnotatedTag(gomock.Any(), gomock.Any()).Return(nil, gitTagStatusErr(http.StatusBadRequest))
		annotated := gitTagAnnotatedObject(types.StringValue("m"), types.StringUnknown(), types.StringUnknown())
		resp := &resource.CreateResponse{State: gitTagEmptyState(t)}
		r.Create(context.Background(), resource.CreateRequest{Plan: gitTagPlan(t, annotated)}, resp)
		require.True(t, resp.Diagnostics.HasError())
	})

	t.Run("the service returns no object id for the annotated tag", func(t *testing.T) {
		r, gitMock := gitTagTestResource(t)
		gitMock.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(gitTagAPIRepo(), nil)
		gitMock.EXPECT().CreateAnnotatedTag(gomock.Any(), gomock.Any()).Return(&git.GitAnnotatedTag{}, nil)
		annotated := gitTagAnnotatedObject(types.StringValue("m"), types.StringUnknown(), types.StringUnknown())
		resp := &resource.CreateResponse{State: gitTagEmptyState(t)}
		r.Create(context.Background(), resource.CreateRequest{Plan: gitTagPlan(t, annotated)}, resp)
		require.True(t, resp.Diagnostics.HasError())
	})

	t.Run("the repository cannot be resolved", func(t *testing.T) {
		r, gitMock := gitTagTestResource(t)
		gitMock.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(nil, gitTagStatusErr(http.StatusInternalServerError))
		annotated := gitTagAnnotatedObject(types.StringValue("m"), types.StringUnknown(), types.StringUnknown())
		resp := &resource.CreateResponse{State: gitTagEmptyState(t)}
		r.Create(context.Background(), resource.CreateRequest{Plan: gitTagPlan(t, annotated)}, resp)
		require.True(t, resp.Diagnostics.HasError())
	})
}

func gitTagReadOf(t *testing.T, r *gitRepositoryTagResource, prev gitRepositoryTagModel) (*resource.ReadResponse, gitRepositoryTagModel) {
	t.Helper()
	resp := &resource.ReadResponse{State: gitTagState(t, prev)}
	r.Read(context.Background(), resource.ReadRequest{State: resp.State}, resp)
	var got gitRepositoryTagModel
	if !resp.Diagnostics.HasError() && !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestGitRepositoryTag_readLightweight(t *testing.T) {
	r, gitMock := gitTagTestResource(t)
	gitMock.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(gitTagAPIRepo(), nil)
	gitMock.EXPECT().GetRefs(gomock.Any(), git.GetRefsArgs{
		RepositoryId: converter.String(gitTagTestRepoID.String()),
		Filter:       converter.String("tags/" + gitTagTestName),
		PeelTags:     converter.Bool(true),
	}).Return(gitTagRefsOf(
		git.GitRef{Name: converter.String("refs/tags/" + gitTagTestName), ObjectId: converter.String(gitTagTestCommit)},
		git.GitRef{Name: converter.String("refs/tags/" + gitTagTestName + ".1"), ObjectId: converter.String(gitTagTestObject)},
	), nil)

	resp, got := gitTagReadOf(t, r, gitTagStoredModel(types.ObjectNull(gitTagAnnotatedAttrTypes)))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, gitTagTestCommit, got.ObjectID.ValueString())
	assert.Equal(t, gitTagTestCommit, got.PeeledObjectID.ValueString())
	assert.Equal(t, gitTagTestCommit, got.TargetCommitID.ValueString())
	assert.True(t, got.AnnotatedTag.IsNull())
}

func TestGitRepositoryTag_readAnnotatedResolvesTheCommit(t *testing.T) {
	r, gitMock := gitTagTestResource(t)
	gitMock.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(gitTagAPIRepo(), nil)
	gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(gitTagRefsOf(git.GitRef{
		Name: converter.String("refs/tags/" + gitTagTestName), ObjectId: converter.String(gitTagTestObject),
		PeeledObjectId: converter.String(gitTagTestCommit),
	}), nil)
	gitMock.EXPECT().GetAnnotatedTag(gomock.Any(), git.GetAnnotatedTagArgs{
		Project:      converter.String(gitTagTestProjectID.String()),
		RepositoryId: converter.String(gitTagTestRepoID.String()),
		ObjectId:     converter.String(gitTagTestObject),
	}).Return(gitTagAPIAnnotated("first release"), nil)

	// An imported tag has nothing but its id in state.
	prev := gitTagNullModel()
	prev.ID = types.StringValue(gitTagTestRepoID.String() + ":" + gitTagTestName)
	resp, got := gitTagReadOf(t, r, prev)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, gitTagTestObject, got.ObjectID.ValueString())
	assert.Equal(t, gitTagTestCommit, got.PeeledObjectID.ValueString())
	assert.Equal(t, gitTagTestCommit, got.TargetCommitID.ValueString())
	assert.Equal(t, gitTagTestRepoID.String(), got.RepositoryID.ValueString())
	assert.Equal(t, gitTagTestName, got.Name.ValueString())
	assert.Equal(t, gitTagTestDate.Format(time.RFC3339Nano), got.TaggedDate.ValueString())
	assert.Equal(t, "first release", got.AnnotatedTag.Attributes()["message"].(types.String).ValueString())
	assert.Equal(t, "Tag Er", got.AnnotatedTag.Attributes()["tagger_name"].(types.String).ValueString())
}

func TestGitRepositoryTag_readGoneAndFailures(t *testing.T) {
	prev := gitTagStoredModel(types.ObjectNull(gitTagAnnotatedAttrTypes))

	t.Run("the tag ref is gone", func(t *testing.T) {
		r, gitMock := gitTagTestResource(t)
		gitMock.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(gitTagAPIRepo(), nil)
		gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(gitTagRefsOf(
			git.GitRef{Name: converter.String("refs/tags/" + gitTagTestName + ".1"), ObjectId: converter.String(gitTagTestObject)},
		), nil)
		resp, _ := gitTagReadOf(t, r, prev)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull(), "a prefix match is not the tag: it is removed from state")
	})

	t.Run("the repository is gone", func(t *testing.T) {
		r, gitMock := gitTagTestResource(t)
		gitMock.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(nil, gitTagStatusErr(http.StatusNotFound))
		resp, _ := gitTagReadOf(t, r, prev)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("another error is reported and the state is kept", func(t *testing.T) {
		r, gitMock := gitTagTestResource(t)
		gitMock.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(gitTagAPIRepo(), nil)
		gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(nil, gitTagStatusErr(http.StatusInternalServerError))
		resp, _ := gitTagReadOf(t, r, prev)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})

	t.Run("a failing annotated tag read is an error, not a deletion", func(t *testing.T) {
		r, gitMock := gitTagTestResource(t)
		gitMock.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(gitTagAPIRepo(), nil)
		gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(gitTagRefsOf(git.GitRef{
			Name: converter.String("refs/tags/" + gitTagTestName), ObjectId: converter.String(gitTagTestObject),
			PeeledObjectId: converter.String(gitTagTestCommit),
		}), nil)
		gitMock.EXPECT().GetAnnotatedTag(gomock.Any(), gomock.Any()).Return(nil, gitTagStatusErr(http.StatusNotFound))
		resp, _ := gitTagReadOf(t, r, prev)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})

	t.Run("a malformed id is an error", func(t *testing.T) {
		r, _ := gitTagTestResource(t)
		bad := gitTagNullModel()
		bad.ID = types.StringValue("no-separator")
		resp, _ := gitTagReadOf(t, r, bad)
		require.True(t, resp.Diagnostics.HasError())
	})
}

func TestGitRepositoryTag_deleteRemovesTheRefAgainstItsCurrentObject(t *testing.T) {
	r, gitMock := gitTagTestResource(t)
	gitMock.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(gitTagAPIRepo(), nil)
	gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(gitTagRefsOf(git.GitRef{
		Name: converter.String("refs/tags/" + gitTagTestName), ObjectId: converter.String(gitTagTestObject),
		PeeledObjectId: converter.String(gitTagTestCommit),
	}), nil)
	gitMock.EXPECT().GetAnnotatedTag(gomock.Any(), gomock.Any()).Return(gitTagAPIAnnotated("m"), nil)
	gitMock.EXPECT().UpdateRefs(gomock.Any(), git.UpdateRefsArgs{
		RefUpdates: &[]git.GitRefUpdate{{
			Name:        converter.String("refs/tags/" + gitTagTestName),
			OldObjectId: converter.String(gitTagTestObject),
			NewObjectId: converter.String(gitTagZeroObjectID),
		}},
		RepositoryId: converter.String(gitTagTestRepoID.String()),
	}).Return(gitTagUpdateOK(), nil)

	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: gitTagState(t, gitTagStoredModel(types.ObjectNull(gitTagAnnotatedAttrTypes)))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestGitRepositoryTag_deleteOfAnAlreadyGoneTagSucceeds(t *testing.T) {
	r, gitMock := gitTagTestResource(t)
	gitMock.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(gitTagAPIRepo(), nil)
	gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(gitTagRefsOf(), nil)
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: gitTagState(t, gitTagStoredModel(types.ObjectNull(gitTagAnnotatedAttrTypes)))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestGitRepositoryTag_deleteFailuresAreReported(t *testing.T) {
	r, gitMock := gitTagTestResource(t)
	gitMock.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(gitTagAPIRepo(), nil)
	gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(gitTagRefsOf(git.GitRef{
		Name: converter.String("refs/tags/" + gitTagTestName), ObjectId: converter.String(gitTagTestCommit),
	}), nil)
	gitMock.EXPECT().UpdateRefs(gomock.Any(), gomock.Any()).Return(nil, gitTagStatusErr(http.StatusForbidden))
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: gitTagState(t, gitTagStoredModel(types.ObjectNull(gitTagAnnotatedAttrTypes)))}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestGitRepositoryTag_importState(t *testing.T) {
	r, _ := gitTagTestResource(t)
	s := gitTagTestSchema(t)
	id := gitTagTestRepoID.String() + ":" + gitTagTestName

	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got gitRepositoryTagModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, id, got.ID.ValueString())
	assert.Equal(t, gitTagTestRepoID.String(), got.RepositoryID.ValueString())
	assert.Equal(t, gitTagTestName, got.Name.ValueString())

	for _, bad := range []string{"", "repo", ":name", "repo:", "repo:refs/tags/v1"} {
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "%q", bad)
	}
}

// ---------- data source ------------------------------------------------------

func gitTagTestDataSource(t *testing.T) (*gitRepositoryTagDataSource, *azdosdkmocks.MockGitClient, datasource.SchemaResponse) {
	t.Helper()
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	d, ok := NewGitRepositoryTagDataSource().(*gitRepositoryTagDataSource)
	require.True(t, ok)
	d.client = &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}
	var sr datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sr)
	require.False(t, sr.Diagnostics.HasError(), "%v", sr.Diagnostics)
	return d, gitMock, sr
}

func gitTagDataRead(t *testing.T, d *gitRepositoryTagDataSource, sr datasource.SchemaResponse, name string) (*datasource.ReadResponse, gitRepositoryTagModel) {
	t.Helper()
	cfg := gitTagNullModel()
	cfg.RepositoryID = types.StringValue(gitTagTestRepoID.String())
	cfg.Name = types.StringValue(name)
	raw := tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)
	st := tfsdk.State{Schema: sr.Schema, Raw: raw}
	require.False(t, st.Set(context.Background(), &cfg).HasError())
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sr.Schema, Raw: raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sr.Schema, Raw: st.Raw}}, resp)
	var got gitRepositoryTagModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestGitRepositoryTagDataSource_schema(t *testing.T) {
	_, _, sr := gitTagTestDataSource(t)
	assert.True(t, sr.Schema.Attributes["repository_id"].IsRequired())
	assert.True(t, sr.Schema.Attributes["name"].IsRequired())
	for _, n := range []string{"id", "target_commit_id", "annotated_tag", "object_id", "peeled_object_id", "tagged_date"} {
		assert.True(t, sr.Schema.Attributes[n].IsComputed(), n)
	}
}

func TestGitRepositoryTagDataSource_readAnnotated(t *testing.T) {
	d, gitMock, sr := gitTagTestDataSource(t)
	gitMock.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(gitTagAPIRepo(), nil)
	gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(gitTagRefsOf(git.GitRef{
		Name: converter.String("refs/tags/" + gitTagTestName), ObjectId: converter.String(gitTagTestObject),
		PeeledObjectId: converter.String(gitTagTestCommit),
	}), nil)
	gitMock.EXPECT().GetAnnotatedTag(gomock.Any(), gomock.Any()).Return(gitTagAPIAnnotated("first release"), nil)

	resp, got := gitTagDataRead(t, d, sr, gitTagTestName)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, gitTagTestRepoID.String()+":"+gitTagTestName, got.ID.ValueString())
	assert.Equal(t, gitTagTestObject, got.ObjectID.ValueString())
	assert.Equal(t, gitTagTestCommit, got.PeeledObjectID.ValueString())
	assert.Equal(t, gitTagTestCommit, got.TargetCommitID.ValueString())
	assert.Equal(t, "first release", got.AnnotatedTag.Attributes()["message"].(types.String).ValueString())
	assert.Equal(t, "tagger@example.test", got.AnnotatedTag.Attributes()["tagger_email"].(types.String).ValueString())
	assert.Equal(t, gitTagTestDate.Format(time.RFC3339Nano), got.TaggedDate.ValueString())
}

func TestGitRepositoryTagDataSource_readLightweightAndMissing(t *testing.T) {
	t.Run("lightweight", func(t *testing.T) {
		d, gitMock, sr := gitTagTestDataSource(t)
		gitMock.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(gitTagAPIRepo(), nil)
		gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(gitTagRefsOf(git.GitRef{
			Name: converter.String("refs/tags/" + gitTagTestName), ObjectId: converter.String(gitTagTestCommit),
		}), nil)
		resp, got := gitTagDataRead(t, d, sr, gitTagTestName)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, gitTagTestCommit, got.PeeledObjectID.ValueString())
		assert.True(t, got.AnnotatedTag.IsNull())
		assert.True(t, got.TaggedDate.IsNull())
	})

	t.Run("a missing tag is an error", func(t *testing.T) {
		d, gitMock, sr := gitTagTestDataSource(t)
		gitMock.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(gitTagAPIRepo(), nil)
		gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(gitTagRefsOf(), nil)
		resp, _ := gitTagDataRead(t, d, sr, gitTagTestName)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
	})

	t.Run("a name with the refs/tags/ prefix is rejected before any call", func(t *testing.T) {
		d, _, sr := gitTagTestDataSource(t)
		resp, _ := gitTagDataRead(t, d, sr, "refs/tags/v1")
		require.True(t, resp.Diagnostics.HasError())
	})
}
