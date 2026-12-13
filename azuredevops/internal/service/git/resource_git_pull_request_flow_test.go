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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// ---------- create / update / read / delete ----------------------------------

func TestGitPullRequestCreate_writesWhatIsPlannedAndBuildsStateFromTheResponses(t *testing.T) {
	r, gitMock := newGitPullRequestTestResource(t)
	s := gitPullRequestTestSchema(t)

	plan := gitPullRequestTestPlanModel()
	plan.Description = types.StringValue("the body")
	plan.IsDraft = types.BoolValue(true)
	plan.AutoComplete = types.BoolValue(true)
	plan.Labels = types.SetValueMust(types.StringType, []attr.Value{types.StringValue("one"), types.StringValue("two")})
	plan.CompletionOptions = gitPullRequestTestObject(t, map[string]attr.Value{
		"auto_complete_ignore_config_ids": types.SetValueMust(types.Int64Type, []attr.Value{types.Int64Value(7)}),
		"bypass_policy":                   types.BoolUnknown(),
		"bypass_reason":                   types.StringUnknown(),
		"delete_source_branch":            types.BoolValue(true),
		"merge_commit_message":            types.StringValue("msg"),
		"merge_strategy":                  types.StringValue("squash"),
		"transition_work_items":           types.BoolUnknown(),
	})

	var created *git.GitPullRequest
	gitMock.EXPECT().CreatePullRequest(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.CreatePullRequestArgs) (*git.GitPullRequest, error) {
			created = args.GitPullRequestToCreate
			assert.Equal(t, testRepoUUID.String(), *args.RepositoryId)
			assert.Equal(t, testProjectUUID.String(), *args.Project)
			out := gitPullRequestTestAPI()
			out.Description = created.Description
			out.IsDraft = created.IsDraft
			return out, nil
		},
	)
	gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ git.GetPullRequestArgs) (*git.GitPullRequest, error) {
			out := gitPullRequestTestAPI()
			out.Description = converter.String("the body")
			out.IsDraft = converter.Bool(true)
			return out, nil
		},
	).AnyTimes()
	var labels []string
	gitMock.EXPECT().CreatePullRequestLabel(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.CreatePullRequestLabelArgs) (*core.WebApiTagDefinition, error) {
			labels = append(labels, *args.Label.Name)
			return &core.WebApiTagDefinition{Name: args.Label.Name}, nil
		},
	).Times(2)
	var patch *git.GitPullRequest
	gitMock.EXPECT().UpdatePullRequest(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.UpdatePullRequestArgs) (*git.GitPullRequest, error) {
			patch = args.GitPullRequestToUpdate
			assert.Equal(t, gitPullRequestTestID, *args.PullRequestId)
			out := gitPullRequestTestAPI()
			out.Description = converter.String("the body")
			out.IsDraft = converter.Bool(true)
			out.AutoCompleteSetBy = gitPullRequestTestIdentityRef(gitPullRequestTestIdentity, "me")
			squash := git.GitPullRequestMergeStrategyValues.Squash
			out.CompletionOptions = &git.GitPullRequestCompletionOptions{
				AutoCompleteIgnoreConfigIds: &[]int{7}, DeleteSourceBranch: converter.Bool(true), MergeCommitMessage: converter.String("msg"), MergeStrategy: &squash,
			}
			return out, nil
		},
	)

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: gitPullRequestTestRaw(t, plan)}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "refs/heads/feature", *created.SourceRefName)
	assert.Equal(t, "refs/heads/main", *created.TargetRefName)
	assert.Equal(t, "the body", *created.Description)
	assert.True(t, *created.IsDraft)
	assert.ElementsMatch(t, []string{"one", "two"}, labels)

	require.NotNil(t, patch)
	assert.Equal(t, gitPullRequestTestIdentity, *patch.AutoCompleteSetBy.Id)
	assert.Equal(t, []int{7}, *patch.CompletionOptions.AutoCompleteIgnoreConfigIds)
	assert.True(t, *patch.CompletionOptions.DeleteSourceBranch)
	assert.Equal(t, "msg", *patch.CompletionOptions.MergeCommitMessage)
	assert.Equal(t, git.GitPullRequestMergeStrategyValues.Squash, *patch.CompletionOptions.MergeStrategy)
	assert.Nil(t, patch.CompletionOptions.BypassPolicy, "an option the plan leaves open is not sent")
	assert.Nil(t, patch.Title, "an unchanged field is not sent")

	var state gitPullRequestModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, testRepoUUID.String()+"/42", state.ID.ValueString())
	assert.True(t, state.AutoComplete.ValueBool())
	assert.Equal(t, "aaaa", state.LastMergeCommitID.ValueString())
	assert.False(t, state.CommitIDs.IsUnknown())
	assert.False(t, state.CompletionOptions.IsUnknown())
	assert.Equal(t, 2, len(state.Labels.Elements()))
	assert.Equal(t, "feature", state.SourceBranch.ValueString(), "the configured spelling is kept")
}

func TestGitPullRequestCreate_aPlainPullRequestNeedsOnlyTheCreate(t *testing.T) {
	r, gitMock := newGitPullRequestTestResource(t)
	s := gitPullRequestTestSchema(t)
	gitMock.EXPECT().CreatePullRequest(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil)
	gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil).AnyTimes()

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: gitPullRequestTestRaw(t, gitPullRequestTestPlanModel())}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var state gitPullRequestModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, 0, len(state.Labels.Elements()))
	assert.True(t, state.CompletionOptions.IsNull())
	assert.True(t, state.ClosedBy.IsNull())
}

func TestGitPullRequestCreate_aFailedCreateStoresNothing(t *testing.T) {
	r, gitMock := newGitPullRequestTestResource(t)
	s := gitPullRequestTestSchema(t)
	gitMock.EXPECT().CreatePullRequest(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: gitPullRequestTestRaw(t, gitPullRequestTestPlanModel())}}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func TestGitPullRequestCreate_aStuckMergeIsAWarningNotAFailure(t *testing.T) {
	r, gitMock := newGitPullRequestTestResource(t)
	s := gitPullRequestTestSchema(t)
	queued := git.PullRequestAsyncStatusValues.Queued
	pr := gitPullRequestTestAPI()
	pr.MergeStatus, pr.LastMergeCommit = &queued, nil
	gitMock.EXPECT().CreatePullRequest(gomock.Any(), gomock.Any()).Return(pr, nil)
	gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(pr, nil).AnyTimes()

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: gitPullRequestTestRaw(t, gitPullRequestTestPlanModel())}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 1, resp.Diagnostics.WarningsCount())
	var state gitPullRequestModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.True(t, state.LastMergeCommitID.IsNull())
}

// A rename must show in the state even when the service still answers reads with the old title.
func TestGitPullRequestUpdate_aStaleReadAfterTheWriteDoesNotLoseTheChange(t *testing.T) {
	r, gitMock := newGitPullRequestTestResource(t)
	s := gitPullRequestTestSchema(t)

	state, _ := flattenGitPullRequest(context.Background(), gitPullRequestModel{}, gitPullRequestTestAPI(), false)
	state.Labels = types.SetValueMust(types.StringType, []attr.Value{})
	plan := state
	plan.Title = types.StringValue("Renamed")
	plan.CompletionOptions = types.ObjectUnknown(gitPullRequestCompletionAttrTypes)
	plan.LastMergeCommitID = types.StringUnknown()
	plan.CommitIDs = types.ListUnknown(types.StringType)
	plan.Labels = types.SetUnknown(types.StringType)

	fresh := gitPullRequestTestAPI()
	fresh.Title = converter.String("Renamed")
	gitMock.EXPECT().UpdatePullRequest(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.UpdatePullRequestArgs) (*git.GitPullRequest, error) {
			assert.Equal(t, "Renamed", *args.GitPullRequestToUpdate.Title)
			return gitPullRequestTestAPI(), nil // the write answered with the old object
		},
	)
	reads := 0
	gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ git.GetPullRequestArgs) (*git.GitPullRequest, error) {
			reads++
			if reads < 3 {
				return gitPullRequestTestAPI(), nil // stale
			}
			return fresh, nil
		},
	).AnyTimes()

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: gitPullRequestTestRaw(t, plan)},
		State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)},
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got gitPullRequestModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "Renamed", got.Title.ValueString())
	assert.GreaterOrEqual(t, reads, 3, "the read was repeated until it showed the write")
}

func TestGitPullRequestUpdate_aChangeThatNeverShowsIsAnError(t *testing.T) {
	r, gitMock := newGitPullRequestTestResource(t)
	s := gitPullRequestTestSchema(t)
	state, _ := flattenGitPullRequest(context.Background(), gitPullRequestModel{}, gitPullRequestTestAPI(), false)
	state.Labels = types.SetValueMust(types.StringType, []attr.Value{})
	plan := state
	plan.Title = types.StringValue("Renamed")
	plan.Labels = types.SetUnknown(types.StringType)

	gitMock.EXPECT().UpdatePullRequest(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil)
	gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil).AnyTimes()

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: gitPullRequestTestRaw(t, plan)},
		State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)},
	}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show the change")
}

func TestGitPullRequestUpdate_labelsAreSyncedAndAutoCompleteIsTurnedOff(t *testing.T) {
	r, gitMock := newGitPullRequestTestResource(t)
	s := gitPullRequestTestSchema(t)

	api := gitPullRequestTestAPI()
	api.AutoCompleteSetBy = gitPullRequestTestIdentityRef(gitPullRequestTestIdentity, "me")
	state, _ := flattenGitPullRequest(context.Background(), gitPullRequestModel{}, api, false)
	state.Labels = types.SetValueMust(types.StringType, []attr.Value{types.StringValue("old"), types.StringValue("keep")})
	plan := state
	plan.AutoComplete = types.BoolValue(false)
	plan.AutoCompleteSetBy = types.ObjectUnknown(gitPullRequestIdentityAttrTypes)
	plan.Labels = types.SetValueMust(types.StringType, []attr.Value{types.StringValue("keep"), types.StringValue("new")})

	gitMock.EXPECT().DeletePullRequestLabels(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.DeletePullRequestLabelsArgs) error {
			assert.Equal(t, "old", *args.LabelIdOrName)
			return nil
		},
	)
	gitMock.EXPECT().CreatePullRequestLabel(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.CreatePullRequestLabelArgs) (*core.WebApiTagDefinition, error) {
			assert.Equal(t, "new", *args.Label.Name)
			return &core.WebApiTagDefinition{Name: args.Label.Name}, nil
		},
	)
	gitMock.EXPECT().UpdatePullRequest(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.UpdatePullRequestArgs) (*git.GitPullRequest, error) {
			assert.Equal(t, gitPullRequestNoIdentity, *args.GitPullRequestToUpdate.AutoCompleteSetBy.Id)
			return gitPullRequestTestAPI(), nil
		},
	)
	gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil).AnyTimes()

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: gitPullRequestTestRaw(t, plan)},
		State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)},
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got gitPullRequestModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.AutoComplete.ValueBool())
	assert.True(t, got.AutoCompleteSetBy.IsNull())
	assert.Equal(t, plan.Labels, got.Labels)
}

func TestGitPullRequestUpdate_completingNeedsASucceededMergeAndSendsTheSourceCommit(t *testing.T) {
	state, _ := flattenGitPullRequest(context.Background(), gitPullRequestModel{}, gitPullRequestTestAPI(), false)
	state.Labels = types.SetValueMust(types.StringType, []attr.Value{})
	plan := state
	plan.Status = types.StringValue(gitPullRequestStatusCompleted)
	plan.Labels = types.SetUnknown(types.StringType)

	run := func(t *testing.T, mergeStatus git.PullRequestAsyncStatus) (*resource.UpdateResponse, *git.GitPullRequest) {
		r, gitMock := newGitPullRequestTestResource(t)
		s := gitPullRequestTestSchema(t)
		var sent *git.GitPullRequest
		current := gitPullRequestTestAPI()
		current.MergeStatus = &mergeStatus
		closed := gitPullRequestTestAPI()
		done := git.PullRequestStatusValues.Completed
		closed.Status = &done
		closed.ClosedDate = &azuredevops.Time{Time: time.Now()}
		closed.ClosedBy = gitPullRequestTestIdentityRef(gitPullRequestTestIdentity, "me")
		gitMock.EXPECT().UpdatePullRequest(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args git.UpdatePullRequestArgs) (*git.GitPullRequest, error) {
				sent = args.GitPullRequestToUpdate
				return gitPullRequestTestAPI(), nil // still queued for completion
			},
		).AnyTimes()
		reads := 0
		gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, _ git.GetPullRequestArgs) (*git.GitPullRequest, error) {
				if sent == nil {
					return current, nil
				}
				reads++
				if reads < 2 {
					return gitPullRequestTestAPI(), nil
				}
				return closed, nil
			},
		).AnyTimes()
		resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}
		r.Update(context.Background(), resource.UpdateRequest{
			Plan:  tfsdk.Plan{Schema: s, Raw: gitPullRequestTestRaw(t, plan)},
			State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)},
		}, resp)
		return resp, sent
	}

	t.Run("a succeeded merge completes", func(t *testing.T) {
		resp, sent := run(t, git.PullRequestAsyncStatusValues.Succeeded)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		require.NotNil(t, sent)
		assert.Equal(t, git.PullRequestStatusValues.Completed, *sent.Status)
		assert.Equal(t, "bbbb", *sent.LastMergeSourceCommit.CommitId)
		var got gitPullRequestModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "completed", got.Status.ValueString())
		assert.False(t, got.ClosedDate.IsNull())
		assert.Equal(t, gitPullRequestTestIdentity, got.ClosedBy.Attributes()["id"].(types.String).ValueString())
	})
	t.Run("a merge with conflicts does not", func(t *testing.T) {
		resp, sent := run(t, git.PullRequestAsyncStatusValues.Conflicts)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), `merge status is "conflicts"`)
		assert.Nil(t, sent)
	})
}

func TestGitPullRequestRead(t *testing.T) {
	s := gitPullRequestTestSchema(t)
	state, _ := flattenGitPullRequest(context.Background(), gitPullRequestModel{}, gitPullRequestTestAPI(), false)
	state.Labels = types.SetValueMust(types.StringType, []attr.Value{})

	t.Run("a pull request that is gone leaves the state", func(t *testing.T) {
		r, gitMock := newGitPullRequestTestResource(t)
		gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)})
		resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}
		r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}, resp)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("any other error is returned, not read as gone", func(t *testing.T) {
		r, gitMock := newGitPullRequestTestResource(t)
		gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(http.StatusForbidden)})
		resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}
		r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
	t.Run("the service's values replace the stored ones", func(t *testing.T) {
		r, gitMock := newGitPullRequestTestResource(t)
		changed := gitPullRequestTestAPI()
		changed.Title = converter.String("Edited in the portal")
		gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(changed, nil)
		gitMock.EXPECT().GetPullRequestLabels(gomock.Any(), gomock.Any()).Return(&[]core.WebApiTagDefinition{{Name: converter.String("from-service")}}, nil)
		resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}
		r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}, resp)
		require.False(t, resp.Diagnostics.HasError())
		var got gitPullRequestModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "Edited in the portal", got.Title.ValueString())
		assert.Equal(t, types.SetValueMust(types.StringType, []attr.Value{types.StringValue("from-service")}), got.Labels, "labels come from the labels route")
	})
	t.Run("a failed label read is an error", func(t *testing.T) {
		r, gitMock := newGitPullRequestTestResource(t)
		gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil)
		gitMock.EXPECT().GetPullRequestLabels(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}
		r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}, resp)
		require.True(t, resp.Diagnostics.HasError())
	})
	t.Run("a pull request without labels reads as an empty set", func(t *testing.T) {
		r, gitMock := newGitPullRequestTestResource(t)
		gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil)
		gitMock.EXPECT().GetPullRequestLabels(gomock.Any(), gomock.Any()).Return(nil, nil)
		resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}
		r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}, resp)
		require.False(t, resp.Diagnostics.HasError())
		var got gitPullRequestModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.False(t, got.Labels.IsNull())
		assert.Equal(t, 0, len(got.Labels.Elements()))
	})
}

func TestGitPullRequestDelete_abandonsAnActivePullRequestOnly(t *testing.T) {
	s := gitPullRequestTestSchema(t)
	state, _ := flattenGitPullRequest(context.Background(), gitPullRequestModel{}, gitPullRequestTestAPI(), false)
	state.Labels = types.SetValueMust(types.StringType, []attr.Value{})
	del := func(r *gitPullRequestResource) *resource.DeleteResponse {
		resp := &resource.DeleteResponse{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}
		r.Delete(context.Background(), resource.DeleteRequest{State: tfsdk.State{Schema: s, Raw: gitPullRequestTestRaw(t, state)}}, resp)
		return resp
	}

	t.Run("active is abandoned", func(t *testing.T) {
		r, gitMock := newGitPullRequestTestResource(t)
		gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil)
		gitMock.EXPECT().UpdatePullRequest(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args git.UpdatePullRequestArgs) (*git.GitPullRequest, error) {
				assert.Equal(t, git.PullRequestStatusValues.Abandoned, *args.GitPullRequestToUpdate.Status)
				assert.Nil(t, args.GitPullRequestToUpdate.Title)
				return gitPullRequestTestAPI(), nil
			},
		)
		assert.False(t, del(r).Diagnostics.HasError())
	})
	for _, closed := range []git.PullRequestStatus{git.PullRequestStatusValues.Abandoned, git.PullRequestStatusValues.Completed} {
		t.Run(string(closed)+" is left alone", func(t *testing.T) {
			r, gitMock := newGitPullRequestTestResource(t)
			pr := gitPullRequestTestAPI()
			pr.Status = &closed
			gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(pr, nil)
			assert.False(t, del(r).Diagnostics.HasError())
		})
	}
	t.Run("a pull request that is gone is deleted", func(t *testing.T) {
		r, gitMock := newGitPullRequestTestResource(t)
		gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)})
		assert.False(t, del(r).Diagnostics.HasError())
	})
	t.Run("a failed abandon is an error", func(t *testing.T) {
		r, gitMock := newGitPullRequestTestResource(t)
		gitMock.EXPECT().GetPullRequest(gomock.Any(), gomock.Any()).Return(gitPullRequestTestAPI(), nil)
		gitMock.EXPECT().UpdatePullRequest(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))
		assert.True(t, del(r).Diagnostics.HasError())
	})
}

func TestGitPullRequestImportState(t *testing.T) {
	r, _ := newGitPullRequestTestResource(t)
	s := gitPullRequestTestSchema(t)
	run := func(id string) (*resource.ImportStateResponse, gitPullRequestModel) {
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		var m gitPullRequestModel
		if !resp.Diagnostics.HasError() {
			var repoID string
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("repository_id"), &repoID).HasError())
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("pull_request_id"), &m.PullRequestID).HasError())
			m.RepositoryID = types.StringValue(repoID)
		}
		return resp, m
	}

	resp, m := run(testRepoUUID.String() + "/17")
	require.False(t, resp.Diagnostics.HasError())
	assert.Equal(t, testRepoUUID.String(), m.RepositoryID.ValueString())
	assert.Equal(t, int64(17), m.PullRequestID.ValueInt64())

	for _, bad := range []string{"", "17", "/17", testRepoUUID.String() + "/x", testRepoUUID.String() + "/0", testRepoUUID.String() + "/-3"} {
		resp, _ := run(bad)
		assert.True(t, resp.Diagnostics.HasError(), "import ID %q", bad)
	}
}

// ---------- patch building ---------------------------------------------------

func TestGitPullRequestCompletionChanged(t *testing.T) {
	obj := func(strategy string, deleteSource types.Bool) types.Object {
		return gitPullRequestTestObject(t, map[string]attr.Value{
			"auto_complete_ignore_config_ids": types.SetUnknown(types.Int64Type),
			"bypass_policy":                   types.BoolUnknown(),
			"bypass_reason":                   types.StringUnknown(),
			"delete_source_branch":            deleteSource,
			"merge_commit_message":            types.StringUnknown(),
			"merge_strategy":                  types.StringValue(strategy),
			"transition_work_items":           types.BoolUnknown(),
		})
	}
	stored := gitPullRequestTestObject(t, map[string]attr.Value{
		"auto_complete_ignore_config_ids": types.SetValueMust(types.Int64Type, []attr.Value{types.Int64Value(4)}),
		"bypass_policy":                   types.BoolValue(false),
		"bypass_reason":                   types.StringNull(),
		"delete_source_branch":            types.BoolValue(true),
		"merge_commit_message":            types.StringValue("stored message"),
		"merge_strategy":                  types.StringValue("squash"),
		"transition_work_items":           types.BoolValue(false),
	})

	t.Run("unchanged options are not sent", func(t *testing.T) {
		_, changed, diags := gitPullRequestCompletionChanged(context.Background(), obj("squash", types.BoolUnknown()), stored)
		require.False(t, diags.HasError())
		assert.False(t, changed)
	})
	t.Run("a changed option is sent with the stored values of the open ones", func(t *testing.T) {
		got, changed, diags := gitPullRequestCompletionChanged(context.Background(), obj("rebase", types.BoolUnknown()), stored)
		require.False(t, diags.HasError())
		require.True(t, changed)
		assert.Equal(t, git.GitPullRequestMergeStrategyValues.Rebase, *got.MergeStrategy)
		assert.True(t, *got.DeleteSourceBranch, "the stored value fills an open option")
		assert.Equal(t, "stored message", *got.MergeCommitMessage)
		assert.Equal(t, []int{4}, *got.AutoCompleteIgnoreConfigIds)
	})
	t.Run("an unknown object sends nothing", func(t *testing.T) {
		got, changed, _ := gitPullRequestCompletionChanged(context.Background(), types.ObjectUnknown(gitPullRequestCompletionAttrTypes), stored)
		assert.Nil(t, got)
		assert.False(t, changed)
	})
	t.Run("options on a pull request that has none are sent", func(t *testing.T) {
		_, changed, _ := gitPullRequestCompletionChanged(context.Background(), obj("squash", types.BoolValue(false)), types.ObjectNull(gitPullRequestCompletionAttrTypes))
		assert.True(t, changed)
	})
}

func TestGitPullRequestLabelDiff(t *testing.T) {
	add, remove := gitPullRequestLabelDiff([]string{"a", "b"}, []string{"b", "c"})
	assert.Equal(t, []string{"c"}, add)
	assert.Equal(t, []string{"a"}, remove)
	add, remove = gitPullRequestLabelDiff(nil, nil)
	assert.Empty(t, add)
	assert.Empty(t, remove)
}

func TestGitPullRequestMergeSettled(t *testing.T) {
	status := func(s git.PullRequestAsyncStatus) *git.GitPullRequest { return &git.GitPullRequest{MergeStatus: &s} }
	grace := time.Second
	assert.True(t, gitPullRequestMergeSettled(status(git.PullRequestAsyncStatusValues.Succeeded), 0, grace))
	assert.True(t, gitPullRequestMergeSettled(status(git.PullRequestAsyncStatusValues.Conflicts), 0, grace))
	assert.True(t, gitPullRequestMergeSettled(status(git.PullRequestAsyncStatusValues.Failure), 0, grace))
	assert.False(t, gitPullRequestMergeSettled(status(git.PullRequestAsyncStatusValues.Queued), time.Hour, grace), "queued never settles by waiting")
	assert.False(t, gitPullRequestMergeSettled(status(git.PullRequestAsyncStatusValues.NotSet), 0, grace))
	assert.True(t, gitPullRequestMergeSettled(status(git.PullRequestAsyncStatusValues.NotSet), 2*grace, grace))
	assert.False(t, gitPullRequestMergeSettled(&git.GitPullRequest{}, 0, grace))
	assert.True(t, gitPullRequestMergeSettled(&git.GitPullRequest{}, 2*grace, grace))
}

func TestGitPullRequestReflects(t *testing.T) {
	abandoned := git.PullRequestStatusValues.Abandoned
	got := gitPullRequestTestAPI()
	assert.True(t, gitPullRequestReflects(got, &git.GitPullRequest{Title: converter.String("A title")}))
	assert.False(t, gitPullRequestReflects(got, &git.GitPullRequest{Title: converter.String("other")}))
	assert.False(t, gitPullRequestReflects(got, &git.GitPullRequest{Status: &abandoned}))
	got.Status = &abandoned
	assert.False(t, gitPullRequestReflects(got, &git.GitPullRequest{Status: &abandoned}), "a closed pull request shows its close date")
	got.ClosedDate = &azuredevops.Time{Time: time.Now()}
	assert.True(t, gitPullRequestReflects(got, &git.GitPullRequest{Status: &abandoned}))

	on := &git.GitPullRequest{AutoCompleteSetBy: gitPullRequestAutoCompleteBy(gitPullRequestTestIdentity)}
	off := &git.GitPullRequest{AutoCompleteSetBy: gitPullRequestAutoCompleteBy("")}
	plain := gitPullRequestTestAPI()
	assert.False(t, gitPullRequestReflects(plain, on))
	assert.True(t, gitPullRequestReflects(plain, off))
	plain.AutoCompleteSetBy = gitPullRequestTestIdentityRef(uuid.NewString(), "someone")
	assert.False(t, gitPullRequestReflects(plain, on))
	assert.False(t, gitPullRequestReflects(plain, off))
	assert.False(t, gitPullRequestReflects(nil, off))
}

// gitPullRequestTestRejects reports whether any of the validators rejects the value.
func gitPullRequestTestRejects(t *testing.T, validators []validator.String, value string) bool {
	t.Helper()
	for _, v := range validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("x"), ConfigValue: types.StringValue(value)}, resp)
		if resp.Diagnostics.HasError() {
			return true
		}
	}
	return false
}
