//go:build all || git

package git

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/gitextras"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	gitLimitedRefTestProject = "22222222-2222-2222-2222-222222222222"
	gitLimitedRefTestRepo    = "11111111-1111-1111-1111-111111111111"
)

// gitLimitedRefFakeClient is a scripted gitextras.Client that records what the resource sends.
type gitLimitedRefFakeClient struct {
	getAnswer *gitextras.LimitedRefCriteria
	getErr    error
	putAnswer *gitextras.LimitedRefCriteria
	putErr    error
	puts      []gitextras.SetLimitedRefCriteriaArgs
	gets      []gitextras.GetLimitedRefCriteriaArgs
}

func (f *gitLimitedRefFakeClient) GetLimitedRefCriteria(_ context.Context, args gitextras.GetLimitedRefCriteriaArgs) (*gitextras.LimitedRefCriteria, error) {
	f.gets = append(f.gets, args)
	return f.getAnswer, f.getErr
}

func (f *gitLimitedRefFakeClient) SetLimitedRefCriteria(_ context.Context, args gitextras.SetLimitedRefCriteriaArgs) (*gitextras.LimitedRefCriteria, error) {
	f.puts = append(f.puts, args)
	return f.putAnswer, f.putErr
}

func gitLimitedRefTestResource(t *testing.T, fake *gitLimitedRefFakeClient, gitMock *azdosdkmocks.MockGitClient) *gitRepositoryLimitedRefCriteriaResource {
	t.Helper()
	oldTimeout, oldInterval := gitLimitedRefRestoreTimeout, gitLimitedRefRestoreInterval
	gitLimitedRefRestoreTimeout, gitLimitedRefRestoreInterval = 50*time.Millisecond, time.Millisecond
	t.Cleanup(func() { gitLimitedRefRestoreTimeout, gitLimitedRefRestoreInterval = oldTimeout, oldInterval })
	r, ok := NewGitRepositoryLimitedRefCriteriaResource().(*gitRepositoryLimitedRefCriteriaResource)
	require.True(t, ok)
	r.client = &client.AggregatedClient{GitExtrasClient: fake, GitReposClient: gitMock, Ctx: context.Background()}
	return r
}

func gitLimitedRefTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewGitRepositoryLimitedRefCriteriaResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func gitLimitedRefTestStringSet(values ...string) types.Set {
	elements := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elements = append(elements, types.StringValue(v))
	}
	return types.SetValueMust(types.StringType, elements)
}

func gitLimitedRefTestModel(exact, namespaces types.Set) gitRepositoryLimitedRefCriteriaModel {
	return gitRepositoryLimitedRefCriteriaModel{
		ID:              types.StringUnknown(),
		ProjectID:       types.StringValue(gitLimitedRefTestProject),
		RepositoryID:    types.StringValue(gitLimitedRefTestRepo),
		RefExactMatches: exact,
		RefNamespaces:   namespaces,
	}
}

func gitLimitedRefTestPlan(t *testing.T, m gitRepositoryLimitedRefCriteriaModel) tfsdk.Plan {
	t.Helper()
	s := gitLimitedRefTestSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Plan{Schema: s, Raw: st.Raw}
}

func gitLimitedRefTestState(t *testing.T, m gitRepositoryLimitedRefCriteriaModel) tfsdk.State {
	t.Helper()
	s := gitLimitedRefTestSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func gitLimitedRefTestEmptyState(t *testing.T) tfsdk.State {
	t.Helper()
	s := gitLimitedRefTestSchema(t).Schema
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
}

func gitLimitedRefTestStringsOf(t *testing.T, set types.Set) []string {
	t.Helper()
	var out []string
	require.False(t, set.ElementsAs(context.Background(), &out, false).HasError())
	return out
}

func TestGitRepositoryLimitedRefCriteria_schema(t *testing.T) {
	s := gitLimitedRefTestSchema(t).Schema
	assert.True(t, s.Attributes["project_id"].IsRequired())
	assert.True(t, s.Attributes["repository_id"].IsRequired())
	assert.True(t, s.Attributes["ref_exact_matches"].IsOptional())
	assert.True(t, s.Attributes["ref_namespaces"].IsOptional())
	assert.True(t, s.Attributes["id"].IsComputed())
}

func TestGitRepositoryLimitedRefCriteria_createStateComesFromTheWriteAnswer(t *testing.T) {
	// The service sorts both lists; a read straight after the write may still answer the old values.
	fake := &gitLimitedRefFakeClient{
		putAnswer: &gitextras.LimitedRefCriteria{RefExactMatches: []string{"refs/heads/a", "refs/heads/b"}, RefNamespaces: []string{"refs/heads/x/"}},
		getAnswer: &gitextras.LimitedRefCriteria{},
	}
	r := gitLimitedRefTestResource(t, fake, nil)
	plan := gitLimitedRefTestPlan(t, gitLimitedRefTestModel(
		gitLimitedRefTestStringSet("refs/heads/b", "refs/heads/a"), gitLimitedRefTestStringSet("refs/heads/x/"),
	))
	resp := &resource.CreateResponse{State: gitLimitedRefTestEmptyState(t)}
	gitAdoptionInitPrivate(t, resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, fake.puts, 1)
	assert.Equal(t, gitLimitedRefTestRepo, *fake.puts[0].RepositoryID)
	assert.Equal(t, gitLimitedRefTestProject, *fake.puts[0].Project)
	assert.ElementsMatch(t, []string{"refs/heads/a", "refs/heads/b"}, fake.puts[0].Criteria.RefExactMatches)
	assert.Len(t, fake.gets, 1, "Create reads the criteria to adopt before the write and never reads back after it")

	var got gitRepositoryLimitedRefCriteriaModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, gitLimitedRefTestRepo, got.ID.ValueString())
	assert.ElementsMatch(t, []string{"refs/heads/a", "refs/heads/b"}, gitLimitedRefTestStringsOf(t, got.RefExactMatches))
	assert.Equal(t, []string{"refs/heads/x/"}, gitLimitedRefTestStringsOf(t, got.RefNamespaces))
}

func TestGitRepositoryLimitedRefCriteria_createWithNoListsKeepsThemNull(t *testing.T) {
	fake := &gitLimitedRefFakeClient{
		getAnswer: &gitextras.LimitedRefCriteria{},
		putAnswer: &gitextras.LimitedRefCriteria{RefExactMatches: []string{}, RefNamespaces: []string{}},
	}
	r := gitLimitedRefTestResource(t, fake, nil)
	plan := gitLimitedRefTestPlan(t, gitLimitedRefTestModel(types.SetNull(types.StringType), types.SetNull(types.StringType)))
	resp := &resource.CreateResponse{State: gitLimitedRefTestEmptyState(t)}
	gitAdoptionInitPrivate(t, resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.NotNil(t, fake.puts[0].Criteria.RefExactMatches, "an omitted list is sent as an empty list")
	var got gitRepositoryLimitedRefCriteriaModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.RefExactMatches.IsNull())
	assert.True(t, got.RefNamespaces.IsNull())
}

func TestGitRepositoryLimitedRefCriteria_updateReplacesBothLists(t *testing.T) {
	fake := &gitLimitedRefFakeClient{putAnswer: &gitextras.LimitedRefCriteria{RefExactMatches: []string{}, RefNamespaces: []string{"refs/tags/v/"}}}
	r := gitLimitedRefTestResource(t, fake, nil)
	plan := gitLimitedRefTestPlan(t, gitLimitedRefTestModel(types.SetNull(types.StringType), gitLimitedRefTestStringSet("refs/tags/v/")))
	prior := gitLimitedRefTestModel(gitLimitedRefTestStringSet("refs/heads/a"), types.SetNull(types.StringType))
	prior.ID = types.StringValue(gitLimitedRefTestRepo)
	resp := &resource.UpdateResponse{State: gitLimitedRefTestState(t, prior)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: plan}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Empty(t, fake.puts[0].Criteria.RefExactMatches, "dropping a list from the configuration clears it")
	var got gitRepositoryLimitedRefCriteriaModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.RefExactMatches.IsNull())
	assert.Equal(t, []string{"refs/tags/v/"}, gitLimitedRefTestStringsOf(t, got.RefNamespaces))
}

func TestGitRepositoryLimitedRefCriteria_writeErrorIsReported(t *testing.T) {
	fake := &gitLimitedRefFakeClient{getAnswer: &gitextras.LimitedRefCriteria{}, putErr: errors.New("boom")}
	r := gitLimitedRefTestResource(t, fake, nil)
	plan := gitLimitedRefTestPlan(t, gitLimitedRefTestModel(gitLimitedRefTestStringSet("refs/heads/a"), types.SetNull(types.StringType)))
	resp := &resource.CreateResponse{State: gitLimitedRefTestEmptyState(t)}
	gitAdoptionInitPrivate(t, resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error setting the ref visibility of the repository", resp.Diagnostics.Errors()[0].Summary())
}

func TestGitRepositoryLimitedRefCriteria_readRefreshesAndDetectsDrift(t *testing.T) {
	fake := &gitLimitedRefFakeClient{getAnswer: &gitextras.LimitedRefCriteria{RefExactMatches: []string{"refs/heads/other"}, RefNamespaces: []string{}}}
	r := gitLimitedRefTestResource(t, fake, nil)
	prior := gitLimitedRefTestModel(gitLimitedRefTestStringSet("refs/heads/a"), types.SetNull(types.StringType))
	prior.ID = types.StringValue(gitLimitedRefTestRepo)
	resp := &resource.ReadResponse{State: gitLimitedRefTestState(t, prior)}
	r.Read(context.Background(), resource.ReadRequest{State: gitLimitedRefTestState(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got gitRepositoryLimitedRefCriteriaModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, []string{"refs/heads/other"}, gitLimitedRefTestStringsOf(t, got.RefExactMatches))
	assert.True(t, got.RefNamespaces.IsNull())
}

func TestGitRepositoryLimitedRefCriteria_readNotFoundRemovesResource(t *testing.T) {
	fake := &gitLimitedRefFakeClient{getErr: azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}}
	r := gitLimitedRefTestResource(t, fake, nil)
	prior := gitLimitedRefTestModel(types.SetNull(types.StringType), types.SetNull(types.StringType))
	prior.ID = types.StringValue(gitLimitedRefTestRepo)
	resp := &resource.ReadResponse{State: gitLimitedRefTestState(t, prior)}
	r.Read(context.Background(), resource.ReadRequest{State: gitLimitedRefTestState(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a repository that is gone removes the resource from state")
}

func TestGitRepositoryLimitedRefCriteria_readOtherErrorIsNotTreatedAsGone(t *testing.T) {
	fake := &gitLimitedRefFakeClient{getErr: azuredevops.WrappedError{StatusCode: converter.Int(http.StatusForbidden)}}
	r := gitLimitedRefTestResource(t, fake, nil)
	prior := gitLimitedRefTestModel(types.SetNull(types.StringType), types.SetNull(types.StringType))
	prior.ID = types.StringValue(gitLimitedRefTestRepo)
	resp := &resource.ReadResponse{State: gitLimitedRefTestState(t, prior)}
	r.Read(context.Background(), resource.ReadRequest{State: gitLimitedRefTestState(t, prior)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull())
}

// gitLimitedRefTestDelete runs Delete for a state; a non-nil record is the criteria recorded at adoption.
func gitLimitedRefTestDelete(t *testing.T, r *gitRepositoryLimitedRefCriteriaResource, record *gitextras.LimitedRefCriteria) *resource.DeleteResponse {
	t.Helper()
	state := gitLimitedRefTestModel(types.SetNull(types.StringType), types.SetNull(types.StringType))
	state.ID = types.StringValue(gitLimitedRefTestRepo)
	req := resource.DeleteRequest{State: gitLimitedRefTestState(t, state)}
	store := gitAdoptionInitPrivate(t, &req)
	if record != nil {
		require.False(t, adoption.Record(context.Background(), store, gitLimitedRefPriorKey, *record).HasError())
	}
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), req, resp)
	return resp
}

func TestGitRepositoryLimitedRefCriteria_deleteRestoresTheRecordedLists(t *testing.T) {
	recorded := &gitextras.LimitedRefCriteria{RefExactMatches: []string{"refs/heads/a"}, RefNamespaces: []string{"refs/heads/x/"}}
	fake := &gitLimitedRefFakeClient{putAnswer: recorded, getAnswer: &gitextras.LimitedRefCriteria{RefExactMatches: []string{"refs/heads/a"}, RefNamespaces: []string{"refs/heads/x/"}}}
	resp := gitLimitedRefTestDelete(t, gitLimitedRefTestResource(t, fake, nil), recorded)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, fake.puts, 1)
	assert.Equal(t, []string{"refs/heads/a"}, fake.puts[0].Criteria.RefExactMatches)
	assert.Equal(t, []string{"refs/heads/x/"}, fake.puts[0].Criteria.RefNamespaces)
	assert.NotEmpty(t, fake.gets, "the restored criteria are read back")
}

// A repository that had no criteria is restored to none: both lists are sent as empty lists, not null.
func TestGitRepositoryLimitedRefCriteria_deleteRestoresEmptyCriteria(t *testing.T) {
	fake := &gitLimitedRefFakeClient{putAnswer: &gitextras.LimitedRefCriteria{}, getAnswer: &gitextras.LimitedRefCriteria{}}
	resp := gitLimitedRefTestDelete(t, gitLimitedRefTestResource(t, fake, nil), &gitextras.LimitedRefCriteria{})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, fake.puts, 1)
	assert.NotNil(t, fake.puts[0].Criteria.RefExactMatches)
	assert.NotNil(t, fake.puts[0].Criteria.RefNamespaces)
}

func TestGitRepositoryLimitedRefCriteria_deleteReportsARefusedRestore(t *testing.T) {
	fake := &gitLimitedRefFakeClient{putErr: errors.New("boom: ref no longer exists")}
	resp := gitLimitedRefTestDelete(t, gitLimitedRefTestResource(t, fake, nil), &gitextras.LimitedRefCriteria{RefExactMatches: []string{"refs/heads/a"}})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom: ref no longer exists")
}

func TestGitRepositoryLimitedRefCriteria_deleteReportsCriteriaTheServiceDoesNotTakeBack(t *testing.T) {
	fake := &gitLimitedRefFakeClient{putAnswer: &gitextras.LimitedRefCriteria{}, getAnswer: &gitextras.LimitedRefCriteria{RefExactMatches: []string{"refs/heads/other"}}}
	resp := gitLimitedRefTestDelete(t, gitLimitedRefTestResource(t, fake, nil), &gitextras.LimitedRefCriteria{RefExactMatches: []string{"refs/heads/a"}})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "refs/heads/a")
}

// An imported resource has no record: destroy leaves the criteria as they are.
func TestGitRepositoryLimitedRefCriteria_deleteOfAnImportedResourceLeavesTheCriteria(t *testing.T) {
	fake := &gitLimitedRefFakeClient{getAnswer: &gitextras.LimitedRefCriteria{RefExactMatches: []string{"refs/heads/a"}}}
	resp := gitLimitedRefTestDelete(t, gitLimitedRefTestResource(t, fake, nil), nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, fake.puts)
	assert.Empty(t, fake.gets)
}

func TestGitRepositoryLimitedRefCriteria_deleteToleratesGoneRepositoryButNotOtherErrors(t *testing.T) {
	recorded := &gitextras.LimitedRefCriteria{RefExactMatches: []string{"refs/heads/a"}}

	gone := &gitLimitedRefFakeClient{putErr: azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}}
	assert.False(t, gitLimitedRefTestDelete(t, gitLimitedRefTestResource(t, gone, nil), recorded).Diagnostics.HasError())

	broken := &gitLimitedRefFakeClient{putErr: errors.New("boom")}
	assert.True(t, gitLimitedRefTestDelete(t, gitLimitedRefTestResource(t, broken, nil), recorded).Diagnostics.HasError())
}

// Create adopts the criteria the repository has: it records them before writing.
func TestGitRepositoryLimitedRefCriteria_createRecordsThePriorCriteria(t *testing.T) {
	fake := &gitLimitedRefFakeClient{
		getAnswer: &gitextras.LimitedRefCriteria{RefExactMatches: []string{"refs/heads/old"}, RefNamespaces: []string{"refs/tags/"}},
		putAnswer: &gitextras.LimitedRefCriteria{RefExactMatches: []string{"refs/heads/a"}, RefNamespaces: []string{}},
	}
	r := gitLimitedRefTestResource(t, fake, nil)
	plan := gitLimitedRefTestPlan(t, gitLimitedRefTestModel(gitLimitedRefTestStringSet("refs/heads/a"), types.SetNull(types.StringType)))
	resp := &resource.CreateResponse{State: gitLimitedRefTestEmptyState(t)}
	store := gitAdoptionInitPrivate(t, resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	prior, found, diags := adoption.Recorded[gitextras.LimitedRefCriteria](context.Background(), store, gitLimitedRefPriorKey)
	require.False(t, diags.HasError())
	assert.True(t, found)
	assert.Equal(t, []string{"refs/heads/old"}, prior.RefExactMatches)
	assert.Equal(t, []string{"refs/tags/"}, prior.RefNamespaces)
}

func TestGitRepositoryLimitedRefCriteria_createReadErrorWritesNothing(t *testing.T) {
	fake := &gitLimitedRefFakeClient{getErr: errors.New("boom: cannot read")}
	r := gitLimitedRefTestResource(t, fake, nil)
	plan := gitLimitedRefTestPlan(t, gitLimitedRefTestModel(gitLimitedRefTestStringSet("refs/heads/a"), types.SetNull(types.StringType)))
	resp := &resource.CreateResponse{State: gitLimitedRefTestEmptyState(t)}
	gitAdoptionInitPrivate(t, resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom: cannot read")
	assert.Empty(t, fake.puts)
}

// The write is accepted but the answer cannot be turned into state: the resource
// is still tracked (with its record) so that destroy restores the criteria.
func TestGitRepositoryLimitedRefCriteria_createKeepsStateAndRecordWhenTheAnswerIsUnusable(t *testing.T) {
	fake := &gitLimitedRefFakeClient{getAnswer: &gitextras.LimitedRefCriteria{RefExactMatches: []string{"refs/heads/old"}}} // the write answers nothing
	r := gitLimitedRefTestResource(t, fake, nil)
	plan := gitLimitedRefTestPlan(t, gitLimitedRefTestModel(gitLimitedRefTestStringSet("refs/heads/a"), types.SetNull(types.StringType)))
	resp := &resource.CreateResponse{State: gitLimitedRefTestEmptyState(t)}
	store := gitAdoptionInitPrivate(t, resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	require.True(t, resp.Diagnostics.HasError())
	require.False(t, resp.State.Raw.IsNull(), "the state must be saved before the error")
	assert.True(t, resp.State.Raw.IsFullyKnown())
	_, found, _ := adoption.Recorded[gitextras.LimitedRefCriteria](context.Background(), store, gitLimitedRefPriorKey)
	assert.True(t, found)
}

func TestGitRepositoryLimitedRefCriteria_importResolvesProjectID(t *testing.T) {
	repoUUID := uuid.MustParse(gitLimitedRefTestRepo)
	projectUUID := uuid.MustParse(gitLimitedRefTestProject)
	for name, tc := range map[string]struct{ id, wantProject string }{
		"project and repository": {"my-project/" + gitLimitedRefTestRepo, "my-project"},
		"bare repository id":     {gitLimitedRefTestRepo, ""},
	} {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			gitMock := azdosdkmocks.NewMockGitClient(ctrl)
			gitMock.EXPECT().GetRepository(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a git.GetRepositoryArgs) (*git.GitRepository, error) {
				assert.Equal(t, gitLimitedRefTestRepo, *a.RepositoryId)
				if tc.wantProject == "" {
					assert.Nil(t, a.Project)
				} else {
					assert.Equal(t, tc.wantProject, *a.Project)
				}
				return &git.GitRepository{Id: &repoUUID, Project: &core.TeamProjectReference{Id: &projectUUID}}, nil
			})
			r := gitLimitedRefTestResource(t, &gitLimitedRefFakeClient{}, gitMock)
			resp := &resource.ImportStateResponse{State: gitLimitedRefTestEmptyState(t)}
			r.ImportState(context.Background(), resource.ImportStateRequest{ID: tc.id}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			var id, repository, project types.String
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("repository_id"), &repository).HasError())
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("project_id"), &project).HasError())
			assert.Equal(t, gitLimitedRefTestRepo, id.ValueString())
			assert.Equal(t, gitLimitedRefTestRepo, repository.ValueString())
			assert.Equal(t, gitLimitedRefTestProject, project.ValueString())
		})
	}
}

func TestGitRepositoryLimitedRefCriteria_importRejectsBadIDsAndMissingRepositories(t *testing.T) {
	for _, id := range []string{"/repo", "project/"} {
		r := gitLimitedRefTestResource(t, &gitLimitedRefFakeClient{}, nil)
		resp := &resource.ImportStateResponse{State: gitLimitedRefTestEmptyState(t)}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		assert.True(t, resp.Diagnostics.HasError(), id)
	}
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	gitMock.EXPECT().GetRepository(gomock.Any(), gomock.Any()).Return(nil, errors.New("not found"))
	r := gitLimitedRefTestResource(t, &gitLimitedRefFakeClient{}, gitMock)
	resp := &resource.ImportStateResponse{State: gitLimitedRefTestEmptyState(t)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: gitLimitedRefTestRepo}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestGitRepositoryLimitedRefCriteria_validators(t *testing.T) {
	s := gitLimitedRefTestSchema(t).Schema
	check := func(attrName string, values []string) bool {
		a, ok := s.Attributes[attrName].(interface{ SetValidators() []validator.Set })
		if !ok {
			t.Fatalf("%s carries no set validators", attrName)
		}
		var resp validator.SetResponse
		for _, v := range a.SetValidators() {
			v.ValidateSet(context.Background(), validator.SetRequest{ConfigValue: gitLimitedRefTestStringSet(values...)}, &resp)
		}
		return resp.Diagnostics.HasError()
	}
	assert.False(t, check("ref_exact_matches", []string{"refs/heads/main"}))
	assert.True(t, check("ref_exact_matches", []string{""}), "an empty ref name is rejected")
	assert.False(t, check("ref_namespaces", []string{"refs/heads/release/"}))
	assert.True(t, check("ref_namespaces", []string{"refs/heads/release"}), "the service would store it with a trailing slash and the plan would never settle")
	assert.True(t, check("ref_namespaces", []string{""}))
}

func TestGitRepositoryLimitedRefCriteria_actionsWithoutClientFail(t *testing.T) {
	r, ok := NewGitRepositoryLimitedRefCriteriaResource().(*gitRepositoryLimitedRefCriteriaResource)
	require.True(t, ok)
	plan := gitLimitedRefTestPlan(t, gitLimitedRefTestModel(types.SetNull(types.StringType), types.SetNull(types.StringType)))
	createResp := &resource.CreateResponse{State: gitLimitedRefTestEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, createResp)
	assert.True(t, createResp.Diagnostics.HasError())
}
