//go:build all || git

package git

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	gitPullRequestReviewerTestProject  = "11111111-1111-1111-1111-111111111111"
	gitPullRequestReviewerTestRepo     = "22222222-2222-2222-2222-222222222222"
	gitPullRequestReviewerTestIdentity = "33333333-3333-3333-3333-333333333333"
	gitPullRequestReviewerTestPR       = 42
)

func gitPullRequestReviewerTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	(&gitPullRequestReviewerResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	return resp
}

func newGitPullRequestReviewerTestResource(t *testing.T) (*gitPullRequestReviewerResource, *azdosdkmocks.MockGitClient) {
	t.Helper()
	r, gitMock, graphMock := newGitPullRequestReviewerTestResourceWithGraph(t)
	graphMock.EXPECT().GetDescriptor(gomock.Any(), gomock.Any()).Return(&graph.GraphDescriptorResult{Value: converter.String("aad.abc")}, nil).AnyTimes()
	return r, gitMock
}

func newGitPullRequestReviewerTestResourceWithGraph(t *testing.T) (*gitPullRequestReviewerResource, *azdosdkmocks.MockGitClient, *azdosdkmocks.MockGraphClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	graphMock := azdosdkmocks.NewMockGraphClient(ctrl)
	r, ok := NewGitPullRequestReviewerResource().(*gitPullRequestReviewerResource)
	require.True(t, ok)
	r.clients = &client.AggregatedClient{GitReposClient: gitMock, GraphClient: graphMock, Ctx: context.Background()}
	r.pollInterval = time.Millisecond
	r.settleTimeout = 50 * time.Millisecond
	return r, gitMock, graphMock
}

// gitPullRequestReviewerTestModel is a model as the plan or the state holds it.
func gitPullRequestReviewerTestModel(flags gitPullRequestReviewerFlags) gitPullRequestReviewerModel {
	return gitPullRequestReviewerModel{
		ID:                types.StringValue(gitPullRequestReviewerTestRef().String()),
		ProjectID:         types.StringValue(gitPullRequestReviewerTestProject),
		RepositoryID:      types.StringValue(gitPullRequestReviewerTestRepo),
		PullRequestID:     types.Int64Value(gitPullRequestReviewerTestPR),
		ReviewerID:        types.StringValue(gitPullRequestReviewerTestIdentity),
		IsRequired:        types.BoolValue(flags.isRequired),
		IsFlagged:         types.BoolValue(flags.isFlagged),
		HasDeclined:       types.BoolValue(flags.hasDeclined),
		Vote:              types.Int64Value(0),
		VotedFor:          types.ListValueMust(types.ObjectType{AttrTypes: gitPullRequestReviewerVotedForAttrTypes}, nil),
		DisplayName:       types.StringValue("Reviewer"),
		Descriptor:        types.StringValue("aad.abc"),
		IsDeletedInOrigin: types.BoolValue(false),
	}
}

func gitPullRequestReviewerTestRef() gitPullRequestReviewerRef {
	return gitPullRequestReviewerRef{
		project:       gitPullRequestReviewerTestProject,
		repo:          gitPullRequestReviewerTestRepo,
		pullRequestID: gitPullRequestReviewerTestPR,
		reviewerID:    gitPullRequestReviewerTestIdentity,
	}
}

// gitPullRequestReviewerTestPlan is a plan whose computed attributes are unknown, as for a create.
func gitPullRequestReviewerTestPlan(t *testing.T, flags gitPullRequestReviewerFlags) tfsdk.Plan {
	t.Helper()
	m := gitPullRequestReviewerTestModel(flags)
	m.ID, m.Vote, m.DisplayName, m.Descriptor = types.StringUnknown(), types.Int64Unknown(), types.StringUnknown(), types.StringUnknown()
	m.IsDeletedInOrigin = types.BoolUnknown()
	m.VotedFor = types.ListUnknown(types.ObjectType{AttrTypes: gitPullRequestReviewerVotedForAttrTypes})
	s := gitPullRequestReviewerTestSchema(t).Schema
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan
}

func gitPullRequestReviewerTestState(t *testing.T, m gitPullRequestReviewerModel) tfsdk.State {
	t.Helper()
	s := gitPullRequestReviewerTestSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func gitPullRequestReviewerAPI(flags gitPullRequestReviewerFlags) *git.IdentityRefWithVote {
	return &git.IdentityRefWithVote{
		Id:                converter.String(gitPullRequestReviewerTestIdentity),
		DisplayName:       converter.String("Reviewer"),
		IsRequired:        converter.Bool(flags.isRequired),
		IsFlagged:         converter.Bool(flags.isFlagged),
		HasDeclined:       converter.Bool(flags.hasDeclined),
		IsDeletedInOrigin: converter.Bool(false),
		Vote:              converter.Int(0),
	}
}

func gitPullRequestReviewerStatus(code int) error {
	return azuredevops.WrappedError{StatusCode: &code}
}

func TestGitPullRequestReviewerSchema_isValid(t *testing.T) {
	resp := gitPullRequestReviewerTestSchema(t)
	require.False(t, resp.Diagnostics.HasError())
	assert.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	for _, name := range []string{"vote", "voted_for", "display_name", "descriptor", "is_deleted_in_origin"} {
		attr := resp.Schema.Attributes[name]
		assert.True(t, attr.IsComputed() && !attr.IsOptional() && !attr.IsRequired(), "%s is read-only", name)
	}
	for _, name := range []string{"is_required", "is_flagged", "has_declined"} {
		attr := resp.Schema.Attributes[name]
		assert.True(t, attr.IsComputed() && attr.IsOptional(), "%s is optional and computed", name)
	}
}

func TestGitPullRequestReviewerUUIDValidator(t *testing.T) {
	run := func(value types.String) bool {
		resp := &validator.StringResponse{}
		gitPullRequestReviewerUUIDValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: value}, resp)
		return resp.Diagnostics.HasError()
	}
	assert.False(t, run(types.StringValue(gitPullRequestReviewerTestIdentity)))
	assert.False(t, run(types.StringUnknown()))
	assert.False(t, run(types.StringNull()))
	assert.True(t, run(types.StringValue("not-a-guid")))
	assert.True(t, run(types.StringValue("")))
	assert.True(t, run(types.StringValue("someone@example.test")))
}

func TestParseGitPullRequestReviewerImportID(t *testing.T) {
	good := gitPullRequestReviewerTestProject + "/" + gitPullRequestReviewerTestRepo + "/42/" + gitPullRequestReviewerTestIdentity
	ref, err := parseGitPullRequestReviewerImportID(good)
	require.NoError(t, err)
	assert.Equal(t, gitPullRequestReviewerTestRef(), ref)
	assert.Equal(t, good, ref.String())

	for _, bad := range []string{
		"", "a/b/c", "p/r/42", "p/r/42/" + gitPullRequestReviewerTestIdentity + "/extra",
		"p/r/x/" + gitPullRequestReviewerTestIdentity, "p/r/0/" + gitPullRequestReviewerTestIdentity,
		"p/r/-1/" + gitPullRequestReviewerTestIdentity, "/r/42/" + gitPullRequestReviewerTestIdentity,
		"p//42/" + gitPullRequestReviewerTestIdentity, "p/r/42/not-a-guid",
	} {
		_, err := parseGitPullRequestReviewerImportID(bad)
		assert.Error(t, err, "%q", bad)
	}
}

func TestImportState_gitPullRequestReviewerSetsTheAddressingAttributes(t *testing.T) {
	r, _ := newGitPullRequestReviewerTestResource(t)
	s := gitPullRequestReviewerTestSchema(t).Schema
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: gitPullRequestReviewerTestRef().String()}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got gitPullRequestReviewerModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, gitPullRequestReviewerTestProject, got.ProjectID.ValueString())
	assert.Equal(t, gitPullRequestReviewerTestRepo, got.RepositoryID.ValueString())
	assert.EqualValues(t, gitPullRequestReviewerTestPR, got.PullRequestID.ValueInt64())
	assert.Equal(t, gitPullRequestReviewerTestIdentity, got.ReviewerID.ValueString())

	bad := &resource.ImportStateResponse{State: resp.State}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "nope"}, bad)
	assert.True(t, bad.Diagnostics.HasError())
}

func TestFlattenGitPullRequestReviewer_carriesEveryServerField(t *testing.T) {
	api := gitPullRequestReviewerAPI(gitPullRequestReviewerFlags{isRequired: true, isFlagged: true, hasDeclined: true})
	api.Descriptor = converter.String("aad.abc")
	api.Vote = converter.Int(-5)
	api.IsDeletedInOrigin = converter.Bool(true)
	api.VotedFor = &[]git.IdentityRefWithVote{{
		Id: converter.String("group-1"), DisplayName: converter.String("Group"), UniqueName: converter.String("[p]\\Group"), Vote: converter.Int(10),
	}}

	got, diags := flattenGitPullRequestReviewer(gitPullRequestReviewerModel{ProjectID: types.StringValue("keep")}, api)
	require.False(t, diags.HasError())
	assert.Equal(t, "keep", got.ProjectID.ValueString())
	assert.True(t, got.IsRequired.ValueBool() && got.IsFlagged.ValueBool() && got.HasDeclined.ValueBool())
	assert.EqualValues(t, -5, got.Vote.ValueInt64())
	assert.Equal(t, "Reviewer", got.DisplayName.ValueString())
	assert.Equal(t, "aad.abc", got.Descriptor.ValueString())
	assert.True(t, got.IsDeletedInOrigin.ValueBool())
	require.Len(t, got.VotedFor.Elements(), 1)
	entry := got.VotedFor.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("group-1"), entry["id"])
	assert.Equal(t, types.StringValue("Group"), entry["display_name"])
	assert.Equal(t, types.StringValue("[p]\\Group"), entry["unique_name"])
	assert.Equal(t, types.Int64Value(10), entry["vote"])
}

func TestFlattenGitPullRequestReviewer_unreportedFieldsAreZeroValues(t *testing.T) {
	got, diags := flattenGitPullRequestReviewer(gitPullRequestReviewerModel{}, &git.IdentityRefWithVote{Id: converter.String(gitPullRequestReviewerTestIdentity)})
	require.False(t, diags.HasError())
	assert.False(t, got.IsRequired.ValueBool() || got.IsFlagged.ValueBool() || got.HasDeclined.ValueBool())
	assert.EqualValues(t, 0, got.Vote.ValueInt64())
	assert.False(t, got.VotedFor.IsNull())
	assert.Empty(t, got.VotedFor.Elements())
	assert.False(t, got.IsDeletedInOrigin.IsNull())
	assert.False(t, got.DisplayName.IsNull())
}

func TestCreate_gitPullRequestReviewerSendsNoVoteAndPatchesTheFlags(t *testing.T) {
	r, gitMock := newGitPullRequestReviewerTestResource(t)
	want := gitPullRequestReviewerFlags{isRequired: true, isFlagged: true}

	gitMock.EXPECT().CreatePullRequestReviewer(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.CreatePullRequestReviewerArgs) (*git.IdentityRefWithVote, error) {
			assert.Equal(t, gitPullRequestReviewerTestIdentity, *args.ReviewerId)
			assert.Equal(t, gitPullRequestReviewerTestIdentity, *args.Reviewer.Id)
			assert.True(t, *args.Reviewer.IsRequired)
			assert.Nil(t, args.Reviewer.Vote, "a vote sent here would be the reviewer's own vote")
			assert.Equal(t, gitPullRequestReviewerTestPR, *args.PullRequestId)
			return gitPullRequestReviewerAPI(gitPullRequestReviewerFlags{isRequired: true}), nil
		},
	)
	gitMock.EXPECT().UpdatePullRequestReviewer(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.UpdatePullRequestReviewerArgs) (*git.IdentityRefWithVote, error) {
			assert.True(t, *args.Reviewer.IsFlagged)
			assert.False(t, *args.Reviewer.HasDeclined)
			assert.Nil(t, args.Reviewer.Vote)
			return gitPullRequestReviewerAPI(want), nil
		},
	)

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: gitPullRequestReviewerTestSchema(t).Schema}}
	r.Create(context.Background(), resource.CreateRequest{Plan: gitPullRequestReviewerTestPlan(t, want)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got gitPullRequestReviewerModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, gitPullRequestReviewerTestRef().String(), got.ID.ValueString())
	assert.True(t, got.IsRequired.ValueBool())
	assert.True(t, got.IsFlagged.ValueBool())
	assert.False(t, got.HasDeclined.ValueBool())
	assert.Equal(t, "Reviewer", got.DisplayName.ValueString())
}

func TestCreate_gitPullRequestReviewerWithoutFlagsIsOnePut(t *testing.T) {
	r, gitMock := newGitPullRequestReviewerTestResource(t)
	gitMock.EXPECT().CreatePullRequestReviewer(gomock.Any(), gomock.Any()).Return(gitPullRequestReviewerAPI(gitPullRequestReviewerFlags{}), nil)

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: gitPullRequestReviewerTestSchema(t).Schema}}
	r.Create(context.Background(), resource.CreateRequest{Plan: gitPullRequestReviewerTestPlan(t, gitPullRequestReviewerFlags{})}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

// The service can answer a read straight after a write with the reviewer as it was: the create waits
// for the flags it wrote instead of storing what that read says.
func TestCreate_gitPullRequestReviewerWaitsForAStaleRead(t *testing.T) {
	r, gitMock := newGitPullRequestReviewerTestResource(t)
	want := gitPullRequestReviewerFlags{isFlagged: true}
	stale := gitPullRequestReviewerAPI(gitPullRequestReviewerFlags{})

	gitMock.EXPECT().CreatePullRequestReviewer(gomock.Any(), gomock.Any()).Return(stale, nil)
	gitMock.EXPECT().UpdatePullRequestReviewer(gomock.Any(), gomock.Any()).Return(stale, nil)
	gomock.InOrder(
		gitMock.EXPECT().GetPullRequestReviewer(gomock.Any(), gomock.Any()).Return(nil, gitPullRequestReviewerStatus(http.StatusNotFound)),
		gitMock.EXPECT().GetPullRequestReviewer(gomock.Any(), gomock.Any()).Return(stale, nil),
		gitMock.EXPECT().GetPullRequestReviewer(gomock.Any(), gomock.Any()).Return(gitPullRequestReviewerAPI(want), nil),
	)

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: gitPullRequestReviewerTestSchema(t).Schema}}
	r.Create(context.Background(), resource.CreateRequest{Plan: gitPullRequestReviewerTestPlan(t, want)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got gitPullRequestReviewerModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.IsFlagged.ValueBool(), "the state shows the flag that was written, not the stale read")
}

func TestCreate_gitPullRequestReviewerTimeoutKeepsTheReviewerTrackedAndSaysSo(t *testing.T) {
	r, gitMock := newGitPullRequestReviewerTestResource(t)
	want := gitPullRequestReviewerFlags{isFlagged: true}
	stale := gitPullRequestReviewerAPI(gitPullRequestReviewerFlags{})
	gitMock.EXPECT().CreatePullRequestReviewer(gomock.Any(), gomock.Any()).Return(stale, nil)
	gitMock.EXPECT().UpdatePullRequestReviewer(gomock.Any(), gomock.Any()).Return(stale, nil)
	gitMock.EXPECT().GetPullRequestReviewer(gomock.Any(), gomock.Any()).Return(stale, nil).MinTimes(1)

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: gitPullRequestReviewerTestSchema(t).Schema}}
	r.Create(context.Background(), resource.CreateRequest{Plan: gitPullRequestReviewerTestPlan(t, want)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show")
	assert.False(t, resp.State.Raw.IsNull(), "the reviewer that was added is tracked so a later apply replaces it")
}

func TestCreate_gitPullRequestReviewerReportsAFailedWrite(t *testing.T) {
	r, gitMock := newGitPullRequestReviewerTestResource(t)
	gitMock.EXPECT().CreatePullRequestReviewer(gomock.Any(), gomock.Any()).Return(nil, gitPullRequestReviewerStatus(http.StatusForbidden))

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: gitPullRequestReviewerTestSchema(t).Schema}}
	r.Create(context.Background(), resource.CreateRequest{Plan: gitPullRequestReviewerTestPlan(t, gitPullRequestReviewerFlags{})}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func TestRead_gitPullRequestReviewerNotFoundRemovesAndOtherErrorsAreReported(t *testing.T) {
	prev := gitPullRequestReviewerTestModel(gitPullRequestReviewerFlags{})

	t.Run("404 removes the resource", func(t *testing.T) {
		r, gitMock := newGitPullRequestReviewerTestResource(t)
		gitMock.EXPECT().GetPullRequestReviewer(gomock.Any(), gomock.Any()).Return(nil, gitPullRequestReviewerStatus(http.StatusNotFound))
		resp := &resource.ReadResponse{State: gitPullRequestReviewerTestState(t, prev)}
		r.Read(context.Background(), resource.ReadRequest{State: resp.State}, resp)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("an empty answer removes the resource", func(t *testing.T) {
		r, gitMock := newGitPullRequestReviewerTestResource(t)
		gitMock.EXPECT().GetPullRequestReviewer(gomock.Any(), gomock.Any()).Return(&git.IdentityRefWithVote{}, nil)
		resp := &resource.ReadResponse{State: gitPullRequestReviewerTestState(t, prev)}
		r.Read(context.Background(), resource.ReadRequest{State: resp.State}, resp)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("another error is returned and the state is kept", func(t *testing.T) {
		r, gitMock := newGitPullRequestReviewerTestResource(t)
		gitMock.EXPECT().GetPullRequestReviewer(gomock.Any(), gomock.Any()).Return(nil, gitPullRequestReviewerStatus(http.StatusInternalServerError))
		resp := &resource.ReadResponse{State: gitPullRequestReviewerTestState(t, prev)}
		r.Read(context.Background(), resource.ReadRequest{State: resp.State}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})

	t.Run("drift is read back", func(t *testing.T) {
		r, gitMock := newGitPullRequestReviewerTestResource(t)
		api := gitPullRequestReviewerAPI(gitPullRequestReviewerFlags{isFlagged: true})
		api.Vote = converter.Int(10)
		gitMock.EXPECT().GetPullRequestReviewer(gomock.Any(), gomock.Any()).Return(api, nil)
		resp := &resource.ReadResponse{State: gitPullRequestReviewerTestState(t, prev)}
		r.Read(context.Background(), resource.ReadRequest{State: resp.State}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got gitPullRequestReviewerModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.True(t, got.IsFlagged.ValueBool())
		assert.EqualValues(t, 10, got.Vote.ValueInt64())
	})
}

func TestUpdate_gitPullRequestReviewerCallsOnlyWhatChanged(t *testing.T) {
	prev := gitPullRequestReviewerTestModel(gitPullRequestReviewerFlags{})

	t.Run("a flag change is a patch", func(t *testing.T) {
		r, gitMock := newGitPullRequestReviewerTestResource(t)
		want := gitPullRequestReviewerFlags{hasDeclined: true}
		gitMock.EXPECT().UpdatePullRequestReviewer(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args git.UpdatePullRequestReviewerArgs) (*git.IdentityRefWithVote, error) {
				assert.True(t, *args.Reviewer.HasDeclined)
				assert.False(t, *args.Reviewer.IsFlagged)
				return gitPullRequestReviewerAPI(want), nil
			},
		)
		resp := &resource.UpdateResponse{State: gitPullRequestReviewerTestState(t, prev)}
		plan := gitPullRequestReviewerTestPlan(t, want)
		r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: gitPullRequestReviewerTestState(t, prev)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got gitPullRequestReviewerModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.True(t, got.HasDeclined.ValueBool())
	})

	t.Run("is_required is a put without a vote", func(t *testing.T) {
		r, gitMock := newGitPullRequestReviewerTestResource(t)
		want := gitPullRequestReviewerFlags{isRequired: true}
		gitMock.EXPECT().CreatePullRequestReviewer(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args git.CreatePullRequestReviewerArgs) (*git.IdentityRefWithVote, error) {
				assert.True(t, *args.Reviewer.IsRequired)
				assert.Nil(t, args.Reviewer.Vote, "a re-sent vote would reset the vote the reviewer cast")
				return gitPullRequestReviewerAPI(want), nil
			},
		)
		resp := &resource.UpdateResponse{State: gitPullRequestReviewerTestState(t, prev)}
		r.Update(context.Background(), resource.UpdateRequest{Plan: gitPullRequestReviewerTestPlan(t, want), State: gitPullRequestReviewerTestState(t, prev)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})

	t.Run("a stale read after the patch is waited out", func(t *testing.T) {
		r, gitMock := newGitPullRequestReviewerTestResource(t)
		want := gitPullRequestReviewerFlags{isFlagged: true}
		gitMock.EXPECT().UpdatePullRequestReviewer(gomock.Any(), gomock.Any()).Return(gitPullRequestReviewerAPI(gitPullRequestReviewerFlags{}), nil)
		gomock.InOrder(
			gitMock.EXPECT().GetPullRequestReviewer(gomock.Any(), gomock.Any()).Return(gitPullRequestReviewerAPI(gitPullRequestReviewerFlags{}), nil),
			gitMock.EXPECT().GetPullRequestReviewer(gomock.Any(), gomock.Any()).Return(gitPullRequestReviewerAPI(want), nil),
		)
		resp := &resource.UpdateResponse{State: gitPullRequestReviewerTestState(t, prev)}
		r.Update(context.Background(), resource.UpdateRequest{Plan: gitPullRequestReviewerTestPlan(t, want), State: gitPullRequestReviewerTestState(t, prev)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got gitPullRequestReviewerModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.True(t, got.IsFlagged.ValueBool())
	})

	t.Run("a failed read while waiting is returned, not retried forever", func(t *testing.T) {
		r, gitMock := newGitPullRequestReviewerTestResource(t)
		want := gitPullRequestReviewerFlags{isFlagged: true}
		gitMock.EXPECT().UpdatePullRequestReviewer(gomock.Any(), gomock.Any()).Return(gitPullRequestReviewerAPI(gitPullRequestReviewerFlags{}), nil)
		gitMock.EXPECT().GetPullRequestReviewer(gomock.Any(), gomock.Any()).Return(nil, gitPullRequestReviewerStatus(http.StatusInternalServerError))
		resp := &resource.UpdateResponse{State: gitPullRequestReviewerTestState(t, prev)}
		r.Update(context.Background(), resource.UpdateRequest{Plan: gitPullRequestReviewerTestPlan(t, want), State: gitPullRequestReviewerTestState(t, prev)}, resp)
		require.True(t, resp.Diagnostics.HasError())
	})
}

func TestSettle_gitPullRequestReviewerStopsWithTheContext(t *testing.T) {
	r, gitMock := newGitPullRequestReviewerTestResource(t)
	r.settleTimeout = time.Minute
	r.pollInterval = time.Hour
	gitMock.EXPECT().GetPullRequestReviewer(gomock.Any(), gomock.Any()).Return(gitPullRequestReviewerAPI(gitPullRequestReviewerFlags{}), nil)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := r.settle(ctx, gitPullRequestReviewerTestRef(), nil, gitPullRequestReviewerFlags{isFlagged: true})
	require.Error(t, err)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestDelete_gitPullRequestReviewer(t *testing.T) {
	prev := gitPullRequestReviewerTestModel(gitPullRequestReviewerFlags{})

	for name, tc := range map[string]struct {
		err     error
		wantErr bool
	}{
		"removed":                 {err: nil},
		"already gone is success": {err: gitPullRequestReviewerStatus(http.StatusNotFound)},
		"another error fails":     {err: gitPullRequestReviewerStatus(http.StatusForbidden), wantErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			r, gitMock := newGitPullRequestReviewerTestResource(t)
			gitMock.EXPECT().DeletePullRequestReviewer(gomock.Any(), git.DeletePullRequestReviewerArgs{
				Project:       converter.String(gitPullRequestReviewerTestProject),
				RepositoryId:  converter.String(gitPullRequestReviewerTestRepo),
				PullRequestId: converter.Int(gitPullRequestReviewerTestPR),
				ReviewerId:    converter.String(gitPullRequestReviewerTestIdentity),
			}).Return(tc.err)
			resp := &resource.DeleteResponse{}
			r.Delete(context.Background(), resource.DeleteRequest{State: gitPullRequestReviewerTestState(t, prev)}, resp)
			assert.Equal(t, tc.wantErr, resp.Diagnostics.HasError())
		})
	}
}

// The reviewer routes report no descriptor: it is resolved from the identity ID once and then kept.
func TestFlattenReviewer_gitPullRequestReviewerDescriptor(t *testing.T) {
	ctx := context.Background()
	ref := gitPullRequestReviewerTestRef()
	api := func() *git.IdentityRefWithVote { return gitPullRequestReviewerAPI(gitPullRequestReviewerFlags{}) }

	t.Run("resolved from the identity ID", func(t *testing.T) {
		r, _, graphMock := newGitPullRequestReviewerTestResourceWithGraph(t)
		graphMock.EXPECT().GetDescriptor(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args graph.GetDescriptorArgs) (*graph.GraphDescriptorResult, error) {
				assert.Equal(t, gitPullRequestReviewerTestIdentity, args.StorageKey.String())
				return &graph.GraphDescriptorResult{Value: converter.String("msa.xyz")}, nil
			},
		)
		got, diags := r.flattenReviewer(ctx, ref, gitPullRequestReviewerModel{Descriptor: types.StringUnknown()}, api())
		require.False(t, diags.HasError())
		assert.Equal(t, "msa.xyz", got.Descriptor.ValueString())
	})

	t.Run("kept from the state without another call", func(t *testing.T) {
		r, _, _ := newGitPullRequestReviewerTestResourceWithGraph(t)
		got, diags := r.flattenReviewer(ctx, ref, gitPullRequestReviewerModel{Descriptor: types.StringValue("kept")}, api())
		require.False(t, diags.HasError())
		assert.Equal(t, "kept", got.Descriptor.ValueString())
	})

	t.Run("reported by the service wins", func(t *testing.T) {
		r, _, _ := newGitPullRequestReviewerTestResourceWithGraph(t)
		rv := api()
		rv.Descriptor = converter.String("reported")
		got, diags := r.flattenReviewer(ctx, ref, gitPullRequestReviewerModel{Descriptor: types.StringValue("old")}, rv)
		require.False(t, diags.HasError())
		assert.Equal(t, "reported", got.Descriptor.ValueString())
	})

	t.Run("an identity without a graph subject has no descriptor", func(t *testing.T) {
		r, _, graphMock := newGitPullRequestReviewerTestResourceWithGraph(t)
		graphMock.EXPECT().GetDescriptor(gomock.Any(), gomock.Any()).Return(nil, gitPullRequestReviewerStatus(http.StatusNotFound))
		got, diags := r.flattenReviewer(ctx, ref, gitPullRequestReviewerModel{Descriptor: types.StringUnknown()}, api())
		require.False(t, diags.HasError())
		assert.Equal(t, "", got.Descriptor.ValueString())
		assert.False(t, got.Descriptor.IsNull())
	})

	t.Run("another error is returned", func(t *testing.T) {
		r, _, graphMock := newGitPullRequestReviewerTestResourceWithGraph(t)
		graphMock.EXPECT().GetDescriptor(gomock.Any(), gomock.Any()).Return(nil, gitPullRequestReviewerStatus(http.StatusInternalServerError))
		_, diags := r.flattenReviewer(ctx, ref, gitPullRequestReviewerModel{Descriptor: types.StringUnknown()}, api())
		assert.True(t, diags.HasError())
	})
}
