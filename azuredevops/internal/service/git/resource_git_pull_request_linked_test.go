//go:build all || git

package git

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const gitPullRequestTestArtifact = "vstfs:///Git/PullRequestId/p%2Fr%2F42"

func gitPullRequestTestStringMap(values map[string]string) types.Map {
	elems := make(map[string]attr.Value, len(values))
	for k, v := range values {
		elems[k] = types.StringValue(v)
	}
	return types.MapValueMust(types.StringType, elems)
}

func gitPullRequestTestIntSet(ids ...int64) types.Set {
	elems := make([]attr.Value, 0, len(ids))
	for _, id := range ids {
		elems = append(elems, types.Int64Value(id))
	}
	return types.SetValueMust(types.Int64Type, elems)
}

// gitPullRequestTestStored is a stored pull request without labels, as a read produced it.
func gitPullRequestTestStored() gitPullRequestModel {
	api := gitPullRequestTestAPI()
	api.ArtifactId = converter.String(gitPullRequestTestArtifact)
	state, _ := flattenGitPullRequest(context.Background(), gitPullRequestModel{}, api, false)
	state.Labels = types.SetValueMust(types.StringType, []attr.Value{})
	return state
}

// gitPullRequestTestUpdateResource is a resource whose work item client is a mock.
func gitPullRequestTestUpdateResource(t *testing.T) (*gitPullRequestResource, *azdosdkmocks.MockGitClient, *azdosdkmocks.MockWorkitemtrackingClient) {
	t.Helper()
	r, gitMock := newGitPullRequestBareTestResource(t)
	witMock := azdosdkmocks.NewMockWorkitemtrackingClient(gomock.NewController(t))
	r.clients.WorkItemTrackingClient = witMock
	return r, gitMock, witMock
}

func gitPullRequestTestRunUpdate(t *testing.T, r *gitPullRequestResource, state, plan gitPullRequestModel) *resource.UpdateResponse {
	t.Helper()
	s := gitPullRequestTestSchema(t)
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: gitPullRequestTestRaw(t, plan)},
		State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)},
	}, resp)
	return resp
}

// ---------- properties --------------------------------------------------------

func TestGitPullRequestPropertyPath(t *testing.T) {
	assert.Equal(t, "/betterado.key", gitPullRequestPropertyPath("betterado.key"))
	assert.Equal(t, "/a~1b~0c", gitPullRequestPropertyPath("a/b~c"))
}

func TestGitPullRequestPropertiesPatch(t *testing.T) {
	ops := gitPullRequestPropertiesPatch(
		map[string]string{"keep": "same", "change": "old", "drop": "gone"},
		map[string]string{"keep": "same", "change": "new", "fresh": "1"},
	)
	require.Len(t, ops, 3)
	byPath := map[string]webapi.JsonPatchOperation{}
	for _, op := range ops {
		byPath[*op.Path] = op
	}
	assert.Equal(t, webapi.OperationValues.Replace, *byPath["/change"].Op)
	assert.Equal(t, "new", byPath["/change"].Value)
	assert.Equal(t, webapi.OperationValues.Add, *byPath["/fresh"].Op)
	assert.Equal(t, webapi.OperationValues.Remove, *byPath["/drop"].Op)
	assert.Nil(t, byPath["/drop"].Value)
	assert.NotContains(t, byPath, "/keep")

	assert.Empty(t, gitPullRequestPropertiesPatch(map[string]string{"a": "b"}, map[string]string{"a": "b"}))
}

func TestGitPullRequestParseProperties(t *testing.T) {
	got, err := gitPullRequestParseProperties(map[string]interface{}{
		"count": 3.0,
		"value": map[string]interface{}{
			"mine":                      map[string]interface{}{"$type": "System.String", "$value": "v"},
			"number":                    map[string]interface{}{"$type": "System.Int32", "$value": 7.0},
			"Microsoft.Git.PullRequest": map[string]interface{}{"$type": "System.String", "$value": "system"},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"mine": "v", "number": "7"}, got, "the service's own properties are left out")

	for name, raw := range map[string]interface{}{"nil": nil, "no value": map[string]interface{}{"count": 0.0}, "null value": map[string]interface{}{"value": nil}} {
		got, err := gitPullRequestParseProperties(raw)
		require.NoError(t, err, name)
		assert.Empty(t, got, name)
	}
	for name, raw := range map[string]interface{}{
		"not an object":    "text",
		"value not object": map[string]interface{}{"value": "text"},
		"entry not object": map[string]interface{}{"value": map[string]interface{}{"k": "text"}},
	} {
		_, err := gitPullRequestParseProperties(raw)
		assert.Error(t, err, name)
	}
}

func TestGitPullRequestValidateConfig_reservedPropertyKeys(t *testing.T) {
	m := gitPullRequestTestPlanModel()
	m.Properties = gitPullRequestTestStringMap(map[string]string{"Microsoft.Git.PullRequest.IsDraft": "x", "mine": "y"})
	errs := gitPullRequestTestValidate(t, m)
	require.Len(t, errs, 1)
	assert.Contains(t, errs[0], "reserved")

	m.Properties = gitPullRequestTestStringMap(map[string]string{"mine": "y"})
	assert.Empty(t, gitPullRequestTestValidate(t, m))
}

func TestGitPullRequestRead_readsPropertiesAndWorkItemsFromTheirRoutes(t *testing.T) {
	r, gitMock := newGitPullRequestBareTestResource(t)
	s := gitPullRequestTestSchema(t)
	state := gitPullRequestTestStored()

	gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil)
	gitMock.EXPECT().GetPullRequestLabels(gomock.Any(), gomock.Any()).Return(&[]core.WebApiTagDefinition{}, nil)
	gitMock.EXPECT().GetPullRequestWorkItemRefs(gomock.Any(), gomock.Any()).Return(
		&[]webapi.ResourceRef{{Id: converter.String("9")}, {Id: converter.String("4")}}, nil,
	)
	gitMock.EXPECT().GetPullRequestProperties(gomock.Any(), gomock.Any()).Return(map[string]interface{}{
		"value": map[string]interface{}{
			"mine":                        map[string]interface{}{"$value": "v"},
			"Microsoft.Git.PullRequest.X": map[string]interface{}{"$value": "system"},
		},
	}, nil)

	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got gitPullRequestModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, gitPullRequestTestStringMap(map[string]string{"mine": "v"}), got.Properties)
	assert.Equal(t, gitPullRequestTestIntSet(4, 9), got.WorkItemIDs)
}

func TestGitPullRequestRead_aFailedPropertiesReadIsAnError(t *testing.T) {
	r, gitMock := newGitPullRequestBareTestResource(t)
	s := gitPullRequestTestSchema(t)
	state := gitPullRequestTestStored()

	gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil)
	gitMock.EXPECT().GetPullRequestLabels(gomock.Any(), gomock.Any()).Return(&[]core.WebApiTagDefinition{}, nil)
	gitMock.EXPECT().GetPullRequestWorkItemRefs(gomock.Any(), gomock.Any()).Return(&[]webapi.ResourceRef{}, nil)
	gitMock.EXPECT().GetPullRequestProperties(gomock.Any(), gomock.Any()).Return(nil,
		azuredevops.WrappedError{StatusCode: converter.Int(http.StatusForbidden)})

	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "an error is not read as gone")
}

// ---------- create ------------------------------------------------------------

func TestGitPullRequestCreate_sendsTheForkAndTheMergeOptionsAndWritesTheProperties(t *testing.T) {
	r, gitMock := newGitPullRequestBareTestResource(t)
	s := gitPullRequestTestSchema(t)

	forkID := "44444444-4444-4444-4444-444444444444"
	plan := gitPullRequestTestPlanModel()
	plan.SourceRepositoryID = types.StringValue(forkID)
	plan.MergeOptions = gitPullRequestTestMergeOptions(t, types.BoolUnknown(), types.BoolValue(true), types.BoolValue(true))
	plan.Properties = gitPullRequestTestStringMap(map[string]string{"mine": "v"})

	gitMock.EXPECT().CreatePullRequest(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.CreatePullRequestArgs) (*git.GitPullRequest, error) {
			sent := args.GitPullRequestToCreate
			require.NotNil(t, sent.ForkSource)
			assert.Equal(t, forkID, sent.ForkSource.Repository.Id.String())
			assert.True(t, *sent.MergeOptions.DisableRenames)
			assert.True(t, *sent.MergeOptions.DetectRenameFalsePositives)
			assert.Nil(t, sent.MergeOptions.ConflictAuthorshipCommits, "an option the plan leaves open is not sent")
			assert.Nil(t, sent.WorkItemRefs, "work items are linked through the work items")
			return gitPullRequestTestAPI(), nil
		},
	)
	gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil).AnyTimes()
	gitMock.EXPECT().UpdatePullRequestProperties(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.UpdatePullRequestPropertiesArgs) (interface{}, error) {
			require.Len(t, *args.PatchDocument, 1)
			assert.Equal(t, "/mine", *(*args.PatchDocument)[0].Path)
			assert.Equal(t, webapi.OperationValues.Add, *(*args.PatchDocument)[0].Op)
			return nil, nil
		},
	)
	gitMock.EXPECT().GetPullRequestWorkItemRefs(gomock.Any(), gomock.Any()).Return(&[]webapi.ResourceRef{}, nil)

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: gitPullRequestTestRaw(t, plan)}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var state gitPullRequestModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, forkID, state.SourceRepositoryID.ValueString())
	assert.Equal(t, plan.Properties, state.Properties)
	assert.False(t, state.MergeOptions.IsUnknown())
	assert.True(t, state.MergeOptions.Attributes()["disable_renames"].(types.Bool).ValueBool())
	assert.False(t, state.MergeOptions.Attributes()["conflict_authorship_commits"].(types.Bool).ValueBool(), "an option the plan left open settles to false")
	assert.False(t, state.WorkItemIDs.IsUnknown())
	assert.False(t, state.Reviewers.IsUnknown())
	assert.False(t, state.MergeStatus.IsUnknown())
}

func TestGitPullRequestCreate_aFailedPropertiesWriteKeepsThePullRequestTracked(t *testing.T) {
	r, gitMock := newGitPullRequestBareTestResource(t)
	s := gitPullRequestTestSchema(t)
	plan := gitPullRequestTestPlanModel()
	plan.Properties = gitPullRequestTestStringMap(map[string]string{"mine": "v"})

	gitMock.EXPECT().CreatePullRequest(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil)
	gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil).AnyTimes()
	gitMock.EXPECT().UpdatePullRequestProperties(gomock.Any(), gomock.Any()).Return(nil, errors.New("refused"))

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: gitPullRequestTestRaw(t, plan)}}, resp)
	require.True(t, resp.Diagnostics.HasError())

	var state gitPullRequestModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError(), "the pull request that was created is stored")
	assert.Equal(t, int64(gitPullRequestTestID), state.PullRequestID.ValueInt64())
	assert.Empty(t, state.Properties.Elements(), "properties that were not written are not claimed")
}

// ---------- update ------------------------------------------------------------

func TestGitPullRequestUpdate_aNewTargetBranchRetargetsAndWaitsForTheMerge(t *testing.T) {
	r, gitMock := newGitPullRequestBareTestResource(t)
	gitMock.EXPECT().GetPullRequestProperties(gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	gitMock.EXPECT().GetPullRequestWorkItemRefs(gomock.Any(), gomock.Any()).Return(&[]webapi.ResourceRef{}, nil).AnyTimes()
	state := gitPullRequestTestStored()
	plan := state
	plan.TargetBranch = types.StringValue("release")
	plan.MergeStatus = types.StringUnknown()
	plan.LastMergeCommitID = types.StringUnknown()

	retargeted := gitPullRequestTestAPI()
	retargeted.TargetRefName = converter.String("refs/heads/release")
	queued := git.PullRequestAsyncStatusValues.Queued
	retargeted.MergeStatus = &queued

	gitMock.EXPECT().UpdatePullRequest(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.UpdatePullRequestArgs) (*git.GitPullRequest, error) {
			assert.Equal(t, "refs/heads/release", *args.GitPullRequestToUpdate.TargetRefName)
			assert.Nil(t, args.GitPullRequestToUpdate.Title)
			return retargeted, nil
		},
	)
	reads := 0
	gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ git.GetPullRequestArgs) (*git.GitPullRequest, error) {
			reads++
			if reads < 3 {
				return retargeted, nil // the merge is still queued
			}
			done := gitPullRequestTestAPI()
			done.TargetRefName = converter.String("refs/heads/release")
			done.LastMergeCommit = &git.GitCommitRef{CommitId: converter.String("new-merge")}
			return done, nil
		},
	).AnyTimes()

	resp := gitPullRequestTestRunUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, resp.Diagnostics.Warnings())

	var got gitPullRequestModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "release", got.TargetBranch.ValueString(), "the configured spelling is kept")
	assert.Equal(t, "succeeded", got.MergeStatus.ValueString(), "the merge the retarget queued has finished")
	assert.Equal(t, "new-merge", got.LastMergeCommitID.ValueString())
}

func TestGitPullRequestUpdate_aRetargetThatNeverShowsIsAnError(t *testing.T) {
	r, gitMock := newGitPullRequestBareTestResource(t)
	state := gitPullRequestTestStored()
	plan := state
	plan.TargetBranch = types.StringValue("release")

	gitMock.EXPECT().UpdatePullRequest(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil) // still the old target
	gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil).AnyTimes()

	resp := gitPullRequestTestRunUpdate(t, r, state, plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show the change")
}

func TestGitPullRequestUpdate_newMergeOptionsAreSentAndTheMergeIsAwaited(t *testing.T) {
	r, gitMock := newGitPullRequestBareTestResource(t)
	gitMock.EXPECT().GetPullRequestProperties(gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	gitMock.EXPECT().GetPullRequestWorkItemRefs(gomock.Any(), gomock.Any()).Return(&[]webapi.ResourceRef{}, nil).AnyTimes()
	state := gitPullRequestTestStored()
	state.MergeOptions = gitPullRequestTestMergeOptions(t, types.BoolValue(false), types.BoolValue(false), types.BoolValue(false))
	plan := state
	plan.MergeOptions = gitPullRequestTestMergeOptions(t, types.BoolUnknown(), types.BoolUnknown(), types.BoolValue(true))

	gitMock.EXPECT().UpdatePullRequest(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.UpdatePullRequestArgs) (*git.GitPullRequest, error) {
			opts := args.GitPullRequestToUpdate.MergeOptions
			assert.True(t, *opts.DisableRenames)
			assert.False(t, *opts.ConflictAuthorshipCommits, "an option the plan leaves open keeps its stored value")
			out := gitPullRequestTestAPI()
			out.MergeOptions = opts
			return out, nil
		},
	)
	gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil).AnyTimes()

	resp := gitPullRequestTestRunUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got gitPullRequestModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.MergeOptions.Attributes()["disable_renames"].(types.Bool).ValueBool())
}

func TestGitPullRequestUpdate_propertiesAreWrittenAsAPatchAndKeptAsPlanned(t *testing.T) {
	r, gitMock := newGitPullRequestBareTestResource(t)
	gitMock.EXPECT().GetPullRequestWorkItemRefs(gomock.Any(), gomock.Any()).Return(&[]webapi.ResourceRef{}, nil).AnyTimes()
	state := gitPullRequestTestStored()
	state.Properties = gitPullRequestTestStringMap(map[string]string{"old": "1", "keep": "2"})
	plan := state
	plan.Properties = gitPullRequestTestStringMap(map[string]string{"keep": "2", "new": "3"})

	var ops []webapi.JsonPatchOperation
	gitMock.EXPECT().UpdatePullRequestProperties(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.UpdatePullRequestPropertiesArgs) (interface{}, error) {
			ops = *args.PatchDocument
			return nil, nil
		},
	)
	gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil).AnyTimes()

	resp := gitPullRequestTestRunUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, ops, 2)
	var got gitPullRequestModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, plan.Properties, got.Properties)
}

func TestGitPullRequestUpdate_propertiesTheConfigurationLeavesOpenAreRead(t *testing.T) {
	r, gitMock := newGitPullRequestBareTestResource(t)
	gitMock.EXPECT().GetPullRequestWorkItemRefs(gomock.Any(), gomock.Any()).Return(&[]webapi.ResourceRef{}, nil).AnyTimes()
	state := gitPullRequestTestStored()
	plan := state
	plan.Title = types.StringValue("Renamed")
	plan.Properties = types.MapUnknown(types.StringType)

	renamed := gitPullRequestTestAPI()
	renamed.Title = converter.String("Renamed")
	gitMock.EXPECT().UpdatePullRequest(gomock.Any(), gomock.Any()).Return(renamed, nil)
	gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(renamed, nil).AnyTimes()
	gitMock.EXPECT().GetPullRequestProperties(gomock.Any(), gomock.Any()).Return(map[string]interface{}{
		"value": map[string]interface{}{"external": map[string]interface{}{"$value": "set elsewhere"}},
	}, nil)

	resp := gitPullRequestTestRunUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got gitPullRequestModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, gitPullRequestTestStringMap(map[string]string{"external": "set elsewhere"}), got.Properties)
}

func TestGitPullRequestUpdate_workItemsAreLinkedAndUnlinkedThroughTheWorkItems(t *testing.T) {
	r, gitMock, witMock := gitPullRequestTestUpdateResource(t)
	gitMock.EXPECT().GetPullRequestProperties(gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil).AnyTimes()
	state := gitPullRequestTestStored()
	state.WorkItemIDs = gitPullRequestTestIntSet(1, 2)
	plan := state
	plan.WorkItemIDs = gitPullRequestTestIntSet(2, 3)

	// 1 is unlinked: its ArtifactLink is the second relation of the work item
	rel := func(kind, url string) workitemtracking.WorkItemRelation {
		return workitemtracking.WorkItemRelation{Rel: converter.String(kind), Url: converter.String(url)}
	}
	witMock.EXPECT().GetWorkItem(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetWorkItemArgs) (*workitemtracking.WorkItem, error) {
			assert.Equal(t, 1, *args.Id)
			assert.Equal(t, workitemtracking.WorkItemExpandValues.Relations, *args.Expand)
			return &workitemtracking.WorkItem{Relations: &[]workitemtracking.WorkItemRelation{
				rel("System.LinkTypes.Hierarchy-Forward", "https://example.test/wi/9"),
				rel(gitPullRequestArtifactLinkRel, "vstfs:///Git/PullRequestId/p/r/42"), // the same artifact, not percent-encoded
				rel(gitPullRequestArtifactLinkRel, "vstfs:///Git/PullRequestId/p/r/43"),
			}}, nil
		},
	)
	var updates []workitemtracking.UpdateWorkItemArgs
	witMock.EXPECT().UpdateWorkItem(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.UpdateWorkItemArgs) (*workitemtracking.WorkItem, error) {
			updates = append(updates, args)
			return &workitemtracking.WorkItem{}, nil
		},
	).Times(2)
	refs := 0
	gitMock.EXPECT().GetPullRequestWorkItemRefs(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ git.GetPullRequestWorkItemRefsArgs) (*[]webapi.ResourceRef, error) {
			refs++
			if refs < 3 {
				return &[]webapi.ResourceRef{{Id: converter.String("1")}, {Id: converter.String("2")}}, nil // stale
			}
			return &[]webapi.ResourceRef{{Id: converter.String("2")}, {Id: converter.String("3")}}, nil
		},
	).AnyTimes()

	resp := gitPullRequestTestRunUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, updates, 2)
	assert.Equal(t, 1, *updates[0].Id)
	assert.Equal(t, webapi.OperationValues.Remove, *(*updates[0].Document)[0].Op)
	assert.Equal(t, "/relations/1", *(*updates[0].Document)[0].Path)
	assert.Equal(t, 3, *updates[1].Id)
	add := (*updates[1].Document)[0]
	assert.Equal(t, webapi.OperationValues.Add, *add.Op)
	assert.Equal(t, "/relations/-", *add.Path)
	link, ok := add.Value.(workitemtracking.WorkItemRelation)
	require.True(t, ok)
	assert.Equal(t, gitPullRequestArtifactLinkRel, *link.Rel)
	assert.Equal(t, gitPullRequestTestArtifact, *link.Url)

	var got gitPullRequestModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, gitPullRequestTestIntSet(2, 3), got.WorkItemIDs, "a read that still shows the old links is read again")
	assert.GreaterOrEqual(t, refs, 3)
}

func TestGitPullRequestUpdate_workItemsThatNeverShowAreAnError(t *testing.T) {
	r, gitMock, witMock := gitPullRequestTestUpdateResource(t)
	gitMock.EXPECT().GetPullRequestProperties(gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil).AnyTimes()
	gitMock.EXPECT().GetPullRequestWorkItemRefs(gomock.Any(), gomock.Any()).Return(&[]webapi.ResourceRef{}, nil).AnyTimes()
	witMock.EXPECT().UpdateWorkItem(gomock.Any(), gomock.Any()).Return(&workitemtracking.WorkItem{}, nil)
	state := gitPullRequestTestStored()
	plan := state
	plan.WorkItemIDs = gitPullRequestTestIntSet(5)

	resp := gitPullRequestTestRunUpdate(t, r, state, plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show the work items")
}

func TestGitPullRequestUpdate_aFailedLinkIsAnError(t *testing.T) {
	r, gitMock, witMock := gitPullRequestTestUpdateResource(t)
	gitMock.EXPECT().GetPullRequestProperties(gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	witMock.EXPECT().UpdateWorkItem(gomock.Any(), gomock.Any()).Return(nil, errors.New("no such work item"))
	state := gitPullRequestTestStored()
	plan := state
	plan.WorkItemIDs = gitPullRequestTestIntSet(5)

	resp := gitPullRequestTestRunUpdate(t, r, state, plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "linking work item 5")
}

func TestGitPullRequestUpdate_workItemsTheConfigurationLeavesOpenAreNotTouched(t *testing.T) {
	r, gitMock, _ := gitPullRequestTestUpdateResource(t) // no work item call is expected
	gitMock.EXPECT().GetPullRequestProperties(gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	state := gitPullRequestTestStored()
	state.WorkItemIDs = gitPullRequestTestIntSet(8)
	plan := state
	plan.Title = types.StringValue("Renamed")
	plan.WorkItemIDs = types.SetUnknown(types.Int64Type)

	renamed := gitPullRequestTestAPI()
	renamed.Title = converter.String("Renamed")
	gitMock.EXPECT().UpdatePullRequest(gomock.Any(), gomock.Any()).Return(renamed, nil)
	gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(renamed, nil).AnyTimes()
	gitMock.EXPECT().GetPullRequestWorkItemRefs(gomock.Any(), gomock.Any()).Return(&[]webapi.ResourceRef{{Id: converter.String("8")}}, nil)

	resp := gitPullRequestTestRunUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got gitPullRequestModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, gitPullRequestTestIntSet(8), got.WorkItemIDs)
}

func TestGitPullRequestWaitForWorkItems_respectsTheContext(t *testing.T) {
	r, gitMock := newGitPullRequestBareTestResource(t)
	r.pollInterval = time.Hour
	gitMock.EXPECT().GetPullRequestWorkItemRefs(gomock.Any(), gomock.Any()).Return(&[]webapi.ResourceRef{}, nil).AnyTimes()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, ok, err := r.waitForWorkItems(ctx, gitPullRequestRef{repo: testRepoUUID.String(), id: 1}, []int64{3})
	require.Error(t, err)
	assert.False(t, ok)
}
