//go:build all || git

package git

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	gitBranchTestRepo   = "11111111-1111-1111-1111-111111111111"
	gitBranchTestName   = "feature"
	gitBranchTestID     = gitBranchTestRepo + ":" + gitBranchTestName
	gitBranchTestOld    = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	gitBranchTestSource = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func gitBranchTestResource(t *testing.T) (*gitRepositoryBranchResource, *azdosdkmocks.MockGitClient) {
	t.Helper()
	gitBranchPollInterval = time.Millisecond
	gitBranchPollTimeout = 200 * time.Millisecond
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	r, ok := NewGitRepositoryBranchResource().(*gitRepositoryBranchResource)
	require.True(t, ok)
	r.clients = &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}
	return r, gitMock
}

func gitBranchTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewGitRepositoryBranchResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

// gitBranchNullModel is a model with every attribute null.
func gitBranchNullModel() gitRepositoryBranchModel {
	return gitRepositoryBranchModel{
		ID: types.StringNull(), Name: types.StringNull(), RepositoryID: types.StringNull(),
		RefBranch: types.StringNull(), RefTag: types.StringNull(), RefCommitID: types.StringNull(),
		LastCommitID: types.StringNull(), IsLocked: types.BoolNull(), LockedBy: types.StringNull(),
		Creator: types.StringNull(), LastCommitComment: types.StringNull(),
		Statuses:         types.ListNull(types.ObjectType{AttrTypes: gitBranchStatusAttrTypes}),
		LastCommitAuthor: types.ObjectNull(gitBranchUserAttrTypes), LastCommitCommitter: types.ObjectNull(gitBranchUserAttrTypes),
	}
}

// gitBranchStoredModel is a branch as the state holds it after a create from a branch.
func gitBranchStoredModel(locked bool) gitRepositoryBranchModel {
	m := gitBranchNullModel()
	m.ID = types.StringValue(gitBranchTestID)
	m.Name = types.StringValue(gitBranchTestName)
	m.RepositoryID = types.StringValue(gitBranchTestRepo)
	m.RefBranch = types.StringValue("main")
	applyObservation(&m, gitBranchTestObservation(gitBranchTestSource, locked))
	return m
}

func gitBranchTestObservation(commit string, locked bool) gitBranchObservation {
	obs := gitBranchObservation{
		CommitID:  commit,
		Comment:   "initial",
		Author:    gitBranchUserObject(&git.GitUserDate{Name: converter.String("Ann"), Email: converter.String("ann@example.test")}),
		Committer: gitBranchUserObject(nil),
		IsLocked:  locked,
		Creator:   "Ann",
	}
	if locked {
		obs.LockedBy = "Ann"
	}
	obs.Statuses, _ = gitBranchStatusList(nil)
	return obs
}

func gitBranchTestState(t *testing.T, m gitRepositoryBranchModel) tfsdk.State {
	t.Helper()
	s := gitBranchTestSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func gitBranchTestPlan(t *testing.T, m gitRepositoryBranchModel) tfsdk.Plan {
	t.Helper()
	st := gitBranchTestState(t, m)
	return tfsdk.Plan{Schema: st.Schema, Raw: st.Raw}
}

func gitBranchTestStats(commit string) *git.GitBranchStats {
	return &git.GitBranchStats{
		Name: converter.String(gitBranchTestName),
		Commit: &git.GitCommitRef{
			CommitId: converter.String(commit),
			Comment:  converter.String("initial"),
			Author:   &git.GitUserDate{Name: converter.String("Ann"), Email: converter.String("ann@example.test"), Date: &azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}},
		},
	}
}

func gitBranchTestRefs(locked bool, statuses ...git.GitStatus) *git.GetRefsResponseValue {
	ref := git.GitRef{
		Name:    converter.String(REF_BRANCH_PREFIX + gitBranchTestName),
		Creator: &webapi.IdentityRef{DisplayName: converter.String("Ann")},
	}
	if locked {
		ref.IsLocked = converter.Bool(true)
		ref.IsLockedBy = &webapi.IdentityRef{DisplayName: converter.String("Ann")}
	}
	if len(statuses) > 0 {
		ref.Statuses = &statuses
	}
	return &git.GetRefsResponseValue{Value: []git.GitRef{ref}}
}

func gitBranchTestStatus(code int) error {
	return azuredevops.WrappedError{StatusCode: &code}
}

func gitBranchTestUpdateRefsOK() *[]git.GitRefUpdateResult {
	return &[]git.GitRefUpdateResult{{Success: converter.Bool(true)}}
}

func TestGitRepositoryBranch_observeFlattensTipLockCreatorAndStatuses(t *testing.T) {
	_, gitMock := gitBranchTestResource(t)
	gitMock.EXPECT().GetBranch(gomock.Any(), gomock.Any()).Return(gitBranchTestStats(gitBranchTestSource), nil)
	state := git.GitStatusStateValues.Succeeded
	gitMock.EXPECT().GetRefs(gomock.Any(), git.GetRefsArgs{
		RepositoryId:       converter.String(gitBranchTestRepo),
		Filter:             converter.String("heads/" + gitBranchTestName),
		IncludeStatuses:    converter.Bool(true),
		LatestStatusesOnly: converter.Bool(true),
		Top:                converter.Int(1),
	}).Return(gitBranchTestRefs(true, git.GitStatus{
		Context:      &git.GitStatusContext{Name: converter.String("ci"), Genre: converter.String("build")},
		State:        &state,
		Description:  converter.String("green"),
		TargetUrl:    converter.String("https://example.test/run/1"),
		CreatedBy:    &webapi.IdentityRef{DisplayName: converter.String("Bot")},
		CreationDate: &azuredevops.Time{Time: time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)},
	}), nil)

	obs, err := gitBranchObserve(&client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}, gitBranchTestRepo, gitBranchTestName)
	require.NoError(t, err)

	assert.Equal(t, gitBranchTestSource, obs.CommitID)
	assert.Equal(t, "initial", obs.Comment)
	assert.True(t, obs.IsLocked)
	assert.Equal(t, "Ann", obs.LockedBy)
	assert.Equal(t, "Ann", obs.Creator)
	assert.Equal(t, "Ann", obs.Author.Attributes()["name"].(types.String).ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", obs.Author.Attributes()["date"].(types.String).ValueString())
	assert.Equal(t, "", obs.Committer.Attributes()["name"].(types.String).ValueString(), "a missing committer is empty strings, never null")

	require.Len(t, obs.Statuses.Elements(), 1)
	st := obs.Statuses.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, "ci", st["context_name"].(types.String).ValueString())
	assert.Equal(t, "build", st["context_genre"].(types.String).ValueString())
	assert.Equal(t, "succeeded", st["state"].(types.String).ValueString())
	assert.Equal(t, "Bot", st["created_by"].(types.String).ValueString())
	assert.Equal(t, "2026-02-03T04:05:06Z", st["creation_date"].(types.String).ValueString())
	assert.Equal(t, "", st["updated_date"].(types.String).ValueString())
}

func TestGitRepositoryBranch_observeWithoutAnExactRefIsGone(t *testing.T) {
	_, gitMock := gitBranchTestResource(t)
	gitMock.EXPECT().GetBranch(gomock.Any(), gomock.Any()).Return(gitBranchTestStats(gitBranchTestSource), nil)
	other := gitBranchTestRefs(false)
	other.Value[0].Name = converter.String(REF_BRANCH_PREFIX + gitBranchTestName + "-other")
	gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(other, nil)

	_, err := gitBranchObserve(&client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}, gitBranchTestRepo, gitBranchTestName)
	require.Error(t, err)
	assert.True(t, gitBranchIsGone(err, gitBranchTestRepo, gitBranchTestName))
}

func TestGitRepositoryBranch_isGone(t *testing.T) {
	assert.False(t, gitBranchIsGone(nil, "r", "b"))
	assert.True(t, gitBranchIsGone(gitBranchTestStatus(http.StatusNotFound), "r", "b"))
	assert.False(t, gitBranchIsGone(gitBranchTestStatus(http.StatusInternalServerError), "r", "b"))
	msg := `Branch "b" does not exist in the r repository.`
	assert.True(t, gitBranchIsGone(azuredevops.WrappedError{Message: &msg}, "r", "b"))
	assert.False(t, gitBranchIsGone(azuredevops.WrappedError{Message: converter.String("nope")}, "r", "b"))
}

// createPlan is the plan of a create from the branch "main".
func gitBranchCreatePlan(locked bool) gitRepositoryBranchModel {
	m := gitBranchNullModel()
	m.ID = types.StringUnknown()
	m.Name = types.StringValue(gitBranchTestName)
	m.RepositoryID = types.StringValue(gitBranchTestRepo)
	m.RefBranch = types.StringValue("main")
	m.IsLocked = types.BoolValue(locked)
	m.LastCommitID, m.LockedBy, m.Creator, m.LastCommitComment = types.StringUnknown(), types.StringUnknown(), types.StringUnknown(), types.StringUnknown()
	m.Statuses = types.ListUnknown(types.ObjectType{AttrTypes: gitBranchStatusAttrTypes})
	m.LastCommitAuthor, m.LastCommitCommitter = types.ObjectUnknown(gitBranchUserAttrTypes), types.ObjectUnknown(gitBranchUserAttrTypes)
	return m
}

func gitBranchRunCreate(t *testing.T, r *gitRepositoryBranchResource, plan gitRepositoryBranchModel) (*resource.CreateResponse, gitRepositoryBranchModel) {
	t.Helper()
	st := gitBranchTestState(t, gitBranchNullModel())
	resp := &resource.CreateResponse{State: st}
	r.Create(context.Background(), resource.CreateRequest{Plan: gitBranchTestPlan(t, plan)}, resp)
	var got gitRepositoryBranchModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

// expectResolveMain expects the lookup of the source branch "main".
func gitBranchExpectResolveMain(gitMock *azdosdkmocks.MockGitClient) {
	gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args git.GetRefsArgs) (*git.GetRefsResponseValue, error) {
		return &git.GetRefsResponseValue{Value: []git.GitRef{{
			Name: converter.String(REF_BRANCH_PREFIX + "main"), ObjectId: converter.String(gitBranchTestSource),
		}}}, nil
	}).Times(1)
}

func TestGitRepositoryBranch_createBuildsStateFromAServedBranchEvenWhenTheFirstReadsAreStale(t *testing.T) {
	r, gitMock := gitBranchTestResource(t)
	gitBranchExpectResolveMain(gitMock)
	gitMock.EXPECT().UpdateRefs(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args git.UpdateRefsArgs) (*[]git.GitRefUpdateResult, error) {
		upd := (*args.RefUpdates)[0]
		assert.Equal(t, REF_BRANCH_PREFIX+gitBranchTestName, *upd.Name)
		assert.Equal(t, gitBranchTestSource, *upd.NewObjectId)
		assert.Equal(t, gitBranchZeroObjectID, *upd.OldObjectId)
		return gitBranchTestUpdateRefsOK(), nil
	})
	// First read: the branch is not served yet; second: served at an older tip; third: right.
	gomock.InOrder(
		gitMock.EXPECT().GetBranch(gomock.Any(), gomock.Any()).Return(nil, gitBranchTestStatus(http.StatusNotFound)),
		gitMock.EXPECT().GetBranch(gomock.Any(), gomock.Any()).Return(gitBranchTestStats(gitBranchTestOld), nil),
		gitMock.EXPECT().GetBranch(gomock.Any(), gomock.Any()).Return(gitBranchTestStats(gitBranchTestSource), nil),
	)
	gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(gitBranchTestRefs(false), nil).Times(2)

	resp, got := gitBranchRunCreate(t, r, gitBranchCreatePlan(false))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, gitBranchTestID, got.ID.ValueString())
	assert.Equal(t, gitBranchTestSource, got.LastCommitID.ValueString())
	assert.Equal(t, "initial", got.LastCommitComment.ValueString())
	assert.Equal(t, "Ann", got.Creator.ValueString())
	assert.False(t, got.IsLocked.ValueBool())
	assert.Equal(t, "", got.LockedBy.ValueString())
	assert.Equal(t, "main", got.RefBranch.ValueString())
}

func TestGitRepositoryBranch_createLockedWaitsForTheLockToBeServed(t *testing.T) {
	r, gitMock := gitBranchTestResource(t)
	gitBranchExpectResolveMain(gitMock)
	gitMock.EXPECT().UpdateRefs(gomock.Any(), gomock.Any()).Return(gitBranchTestUpdateRefsOK(), nil)
	gitMock.EXPECT().UpdateRef(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args git.UpdateRefArgs) (*git.GitRef, error) {
		assert.Equal(t, "heads/"+gitBranchTestName, *args.Filter)
		assert.True(t, *args.NewRefInfo.IsLocked)
		return &git.GitRef{}, nil
	})
	gitMock.EXPECT().GetBranch(gomock.Any(), gomock.Any()).Return(gitBranchTestStats(gitBranchTestSource), nil).Times(2)
	// The first listing still says unlocked, the second serves the lock.
	gomock.InOrder(
		gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(gitBranchTestRefs(false), nil),
		gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(gitBranchTestRefs(true), nil),
	)

	resp, got := gitBranchRunCreate(t, r, gitBranchCreatePlan(true))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.IsLocked.ValueBool())
	assert.Equal(t, "Ann", got.LockedBy.ValueString())
}

func TestGitRepositoryBranch_createLockFailureRemovesTheNewBranch(t *testing.T) {
	r, gitMock := gitBranchTestResource(t)
	gitBranchExpectResolveMain(gitMock)
	gomock.InOrder(
		gitMock.EXPECT().UpdateRefs(gomock.Any(), gomock.Any()).Return(gitBranchTestUpdateRefsOK(), nil),
		gitMock.EXPECT().UpdateRefs(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args git.UpdateRefsArgs) (*[]git.GitRefUpdateResult, error) {
			upd := (*args.RefUpdates)[0]
			assert.Equal(t, gitBranchTestSource, *upd.OldObjectId)
			assert.Equal(t, gitBranchZeroObjectID, *upd.NewObjectId)
			return gitBranchTestUpdateRefsOK(), nil
		}),
	)
	gitMock.EXPECT().UpdateRef(gomock.Any(), gomock.Any()).Return(nil, gitBranchTestStatus(http.StatusForbidden))

	resp, _ := gitBranchRunCreate(t, r, gitBranchCreatePlan(true))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "locking branch")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "removed again")
}

func TestGitRepositoryBranch_createTimesOutWithAClearError(t *testing.T) {
	r, gitMock := gitBranchTestResource(t)
	gitBranchExpectResolveMain(gitMock)
	gitMock.EXPECT().UpdateRefs(gomock.Any(), gomock.Any()).Return(gitBranchTestUpdateRefsOK(), nil)
	gitMock.EXPECT().GetBranch(gomock.Any(), gomock.Any()).Return(nil, gitBranchTestStatus(http.StatusNotFound)).MinTimes(1)

	resp, _ := gitBranchRunCreate(t, r, gitBranchCreatePlan(false))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestGitRepositoryBranch_readRefreshesTheNewAttributesAndGoneRemoves(t *testing.T) {
	r, gitMock := gitBranchTestResource(t)
	gitMock.EXPECT().GetBranch(gomock.Any(), gomock.Any()).Return(gitBranchTestStats(gitBranchTestOld), nil)
	gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(gitBranchTestRefs(true), nil)

	imported := gitBranchNullModel()
	imported.ID = types.StringValue(gitBranchTestID)
	resp := &resource.ReadResponse{State: gitBranchTestState(t, imported)}
	r.Read(context.Background(), resource.ReadRequest{State: resp.State}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got gitRepositoryBranchModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, gitBranchTestName, got.Name.ValueString())
	assert.Equal(t, gitBranchTestOld, got.LastCommitID.ValueString())
	assert.True(t, got.IsLocked.ValueBool())
	assert.True(t, got.RefBranch.IsNull(), "an imported branch has no stored ref_*")

	t.Run("404 removes", func(t *testing.T) {
		r, gitMock := gitBranchTestResource(t)
		gitMock.EXPECT().GetBranch(gomock.Any(), gomock.Any()).Return(nil, gitBranchTestStatus(http.StatusNotFound))
		resp := &resource.ReadResponse{State: gitBranchTestState(t, gitBranchStoredModel(false))}
		r.Read(context.Background(), resource.ReadRequest{State: resp.State}, resp)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("another error is reported and the state kept", func(t *testing.T) {
		r, gitMock := gitBranchTestResource(t)
		gitMock.EXPECT().GetBranch(gomock.Any(), gomock.Any()).Return(nil, gitBranchTestStatus(http.StatusInternalServerError))
		resp := &resource.ReadResponse{State: gitBranchTestState(t, gitBranchStoredModel(false))}
		r.Read(context.Background(), resource.ReadRequest{State: resp.State}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func gitBranchRunUpdate(t *testing.T, r *gitRepositoryBranchResource, state, plan gitRepositoryBranchModel) (*resource.UpdateResponse, gitRepositoryBranchModel) {
	t.Helper()
	resp := &resource.UpdateResponse{State: gitBranchTestState(t, state)}
	r.Update(context.Background(), resource.UpdateRequest{State: gitBranchTestState(t, state), Plan: gitBranchTestPlan(t, plan)}, resp)
	var got gitRepositoryBranchModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

// gitBranchUpdatePlan is the plan of an update of stored: computed values carried over,
// locked_by unknown as the framework marks it on a diff.
func gitBranchUpdatePlan(stored gitRepositoryBranchModel, locked bool) gitRepositoryBranchModel {
	plan := stored
	plan.IsLocked = types.BoolValue(locked)
	plan.LockedBy = types.StringUnknown()
	return plan
}

func TestGitRepositoryBranch_updateChangesTheLockAndWaitsForIt(t *testing.T) {
	t.Run("lock", func(t *testing.T) {
		r, gitMock := gitBranchTestResource(t)
		gitMock.EXPECT().UpdateRef(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args git.UpdateRefArgs) (*git.GitRef, error) {
			assert.True(t, *args.NewRefInfo.IsLocked)
			return &git.GitRef{}, nil
		})
		gitMock.EXPECT().GetBranch(gomock.Any(), gomock.Any()).Return(gitBranchTestStats(gitBranchTestSource), nil).Times(2)
		gomock.InOrder(
			gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(gitBranchTestRefs(false), nil),
			gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(gitBranchTestRefs(true), nil),
		)
		stored := gitBranchStoredModel(false)
		resp, got := gitBranchRunUpdate(t, r, stored, gitBranchUpdatePlan(stored, true))
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, got.IsLocked.ValueBool())
		assert.Equal(t, "Ann", got.LockedBy.ValueString())
		assert.Equal(t, stored.LastCommitID, got.LastCommitID, "computed attributes the plan carried over stay as stored")
	})
	t.Run("unlock", func(t *testing.T) {
		r, gitMock := gitBranchTestResource(t)
		gitMock.EXPECT().UpdateRef(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args git.UpdateRefArgs) (*git.GitRef, error) {
			assert.False(t, *args.NewRefInfo.IsLocked)
			return &git.GitRef{}, nil
		})
		gitMock.EXPECT().GetBranch(gomock.Any(), gomock.Any()).Return(gitBranchTestStats(gitBranchTestSource), nil)
		gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(gitBranchTestRefs(false), nil)
		stored := gitBranchStoredModel(true)
		resp, got := gitBranchRunUpdate(t, r, stored, gitBranchUpdatePlan(stored, false))
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.False(t, got.IsLocked.ValueBool())
		assert.Equal(t, "", got.LockedBy.ValueString())
	})
	t.Run("a refused lock is an error", func(t *testing.T) {
		r, gitMock := gitBranchTestResource(t)
		gitMock.EXPECT().UpdateRef(gomock.Any(), gomock.Any()).Return(nil, gitBranchTestStatus(http.StatusForbidden))
		stored := gitBranchStoredModel(false)
		resp, _ := gitBranchRunUpdate(t, r, stored, gitBranchUpdatePlan(stored, true))
		require.True(t, resp.Diagnostics.HasError())
	})
}

// TestGitRepositoryBranch_updateAdoptsARefStoredAsNullAfterImport covers the defect: the
// plan after an import is an update (the stored ref_* is null), and Update used to fail
// with "Update not supported". It now records the ref and calls nothing.
func TestGitRepositoryBranch_updateAdoptsARefStoredAsNullAfterImport(t *testing.T) {
	r, _ := gitBranchTestResource(t) // a mock with no expectations: any API call fails the test
	stored := gitBranchStoredModel(false)
	stored.RefBranch = types.StringNull()
	plan := stored
	plan.RefBranch = types.StringValue("main")
	plan.LockedBy = types.StringUnknown()

	resp, got := gitBranchRunUpdate(t, r, stored, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "main", got.RefBranch.ValueString())
	assert.Equal(t, stored.LastCommitID, got.LastCommitID)
	assert.Equal(t, stored.LockedBy, got.LockedBy)
}

func TestGitRepositoryBranch_refChangeBetweenTwoValuesStillReplaces(t *testing.T) {
	run := func(state, plan types.String) bool {
		resp := &planmodifier.StringResponse{}
		gitRequiresReplace().PlanModifyString(context.Background(), planmodifier.StringRequest{StateValue: state, PlanValue: plan}, resp)
		return resp.RequiresReplace
	}
	assert.True(t, run(types.StringValue("a"), types.StringValue("b")))
	assert.False(t, run(types.StringNull(), types.StringValue("b")), "a ref stored as null is adopted, not replaced")
	assert.False(t, run(types.StringValue("a"), types.StringValue("a")))
}

func TestGitRepositoryBranch_deleteUnlocksALockedBranchFirst(t *testing.T) {
	r, gitMock := gitBranchTestResource(t)
	gitMock.EXPECT().GetBranch(gomock.Any(), gomock.Any()).Return(gitBranchTestStats(gitBranchTestSource), nil).Times(2)
	gomock.InOrder(
		gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(gitBranchTestRefs(true), nil),
		gitMock.EXPECT().UpdateRef(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args git.UpdateRefArgs) (*git.GitRef, error) {
			assert.False(t, *args.NewRefInfo.IsLocked)
			return &git.GitRef{}, nil
		}),
		gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(gitBranchTestRefs(false), nil),
		gitMock.EXPECT().UpdateRefs(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args git.UpdateRefsArgs) (*[]git.GitRefUpdateResult, error) {
			upd := (*args.RefUpdates)[0]
			assert.Equal(t, gitBranchTestSource, *upd.OldObjectId)
			assert.Equal(t, gitBranchZeroObjectID, *upd.NewObjectId)
			return gitBranchTestUpdateRefsOK(), nil
		}),
	)
	resp := &resource.DeleteResponse{State: gitBranchTestState(t, gitBranchStoredModel(true))}
	r.Delete(context.Background(), resource.DeleteRequest{State: resp.State}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestGitRepositoryBranch_deleteOfAnUnlockedOrGoneBranch(t *testing.T) {
	t.Run("unlocked is deleted without an unlock", func(t *testing.T) {
		r, gitMock := gitBranchTestResource(t)
		gitMock.EXPECT().GetBranch(gomock.Any(), gomock.Any()).Return(gitBranchTestStats(gitBranchTestSource), nil)
		gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(gitBranchTestRefs(false), nil)
		gitMock.EXPECT().UpdateRefs(gomock.Any(), gomock.Any()).Return(gitBranchTestUpdateRefsOK(), nil)
		resp := &resource.DeleteResponse{State: gitBranchTestState(t, gitBranchStoredModel(false))}
		r.Delete(context.Background(), resource.DeleteRequest{State: resp.State}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})
	t.Run("already gone is not an error", func(t *testing.T) {
		r, gitMock := gitBranchTestResource(t)
		gitMock.EXPECT().GetBranch(gomock.Any(), gomock.Any()).Return(nil, gitBranchTestStatus(http.StatusNotFound))
		resp := &resource.DeleteResponse{State: gitBranchTestState(t, gitBranchStoredModel(false))}
		r.Delete(context.Background(), resource.DeleteRequest{State: resp.State}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})
	t.Run("another read error is reported", func(t *testing.T) {
		r, gitMock := gitBranchTestResource(t)
		gitMock.EXPECT().GetBranch(gomock.Any(), gomock.Any()).Return(nil, gitBranchTestStatus(http.StatusInternalServerError))
		resp := &resource.DeleteResponse{State: gitBranchTestState(t, gitBranchStoredModel(false))}
		r.Delete(context.Background(), resource.DeleteRequest{State: resp.State}, resp)
		require.True(t, resp.Diagnostics.HasError())
	})
}

func TestGitRepositoryBranch_importStateIsReadableAndCarriesNoRefs(t *testing.T) {
	r, _ := gitBranchTestResource(t)
	s := gitBranchTestSchema(t).Schema
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: gitBranchTestID}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got gitRepositoryBranchModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, gitBranchTestRepo, got.RepositoryID.ValueString())
	assert.Equal(t, gitBranchTestName, got.Name.ValueString())
	assert.True(t, got.RefBranch.IsNull())

	bad := &resource.ImportStateResponse{State: resp.State}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "nocolon"}, bad)
	assert.True(t, bad.Diagnostics.HasError())
}

// ---- plan-time validators ------------------------------------------------------

func gitBranchValidateRef(t *testing.T, attrName string, cfg gitRepositoryBranchModel) []string {
	t.Helper()
	s := gitBranchTestSchema(t).Schema
	st := gitBranchTestState(t, cfg)
	config := tfsdk.Config{Schema: s, Raw: st.Raw}
	attrCfg := map[string]types.String{"ref_branch": cfg.RefBranch, "ref_tag": cfg.RefTag, "ref_commit_id": cfg.RefCommitID, "name": cfg.Name}
	strAttr, ok := s.Attributes[attrName].(schema.StringAttribute)
	require.True(t, ok, attrName)
	var out []string
	for _, v := range strAttr.Validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(attrName), PathExpression: path.MatchRoot(attrName), Config: config, ConfigValue: attrCfg[attrName]}, resp)
		for _, d := range resp.Diagnostics.Errors() {
			out = append(out, d.Summary())
		}
	}
	return out
}

func TestGitRepositoryBranch_refAttributesAreMutuallyExclusiveAtPlanTime(t *testing.T) {
	both := gitBranchNullModel()
	both.RefBranch = types.StringValue("main")
	both.RefTag = types.StringValue("v1")
	assert.NotEmpty(t, gitBranchValidateRef(t, "ref_branch", both), "ref_branch conflicts with ref_tag")
	assert.NotEmpty(t, gitBranchValidateRef(t, "ref_tag", both), "ref_tag conflicts with ref_branch")

	commit := gitBranchNullModel()
	commit.RefBranch = types.StringValue("main")
	commit.RefCommitID = types.StringValue(gitBranchTestSource)
	assert.NotEmpty(t, gitBranchValidateRef(t, "ref_commit_id", commit))

	one := gitBranchNullModel()
	one.RefTag = types.StringValue("v1")
	assert.Empty(t, gitBranchValidateRef(t, "ref_tag", one))
	assert.Empty(t, gitBranchValidateRef(t, "ref_branch", one))
}

func TestGitRepositoryBranch_commitIDAndNameFormatAreValidatedAtPlanTime(t *testing.T) {
	for value, ok := range map[string]bool{
		gitBranchTestSource:                        true,
		"BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB": true,
		"abc123":                  false,
		gitBranchTestSource + "0": false,
		"zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz": false,
		"": false,
	} {
		m := gitBranchNullModel()
		m.RefCommitID = types.StringValue(value)
		errs := gitBranchValidateRef(t, "ref_commit_id", m)
		assert.Equal(t, ok, len(errs) == 0, "commit id %q: %v", value, errs)
	}

	for value, ok := range map[string]bool{
		"feature":             true,
		"feature/x":           true,
		"refs/heads/feature":  false,
		"refs/tags/feature":   true,
		"refs/headsfeature":   true,
		"xrefs/heads/feature": true,
	} {
		m := gitBranchNullModel()
		m.Name = types.StringValue(value)
		errs := gitBranchValidateRef(t, "name", m)
		assert.Equal(t, ok, len(errs) == 0, "name %q: %v", value, errs)
	}

	// Unknown and null values are left to apply time.
	for _, v := range []types.String{types.StringUnknown(), types.StringNull()} {
		m := gitBranchNullModel()
		m.RefCommitID, m.Name = v, v
		assert.Empty(t, gitBranchValidateRef(t, "ref_commit_id", m))
		assert.Empty(t, gitBranchValidateRef(t, "name", m))
	}
}

func TestGitRepositoryBranch_createStillRejectsConflictingRefsWithUnknownValues(t *testing.T) {
	r, _ := gitBranchTestResource(t)
	plan := gitBranchCreatePlan(false)
	plan.RefTag = types.StringValue("v1")
	resp, _ := gitBranchRunCreate(t, r, plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "only one of")
}

// ---- data source ---------------------------------------------------------------

func gitBranchRunDataSource(t *testing.T, gitMock *azdosdkmocks.MockGitClient, name string) (*datasource.ReadResponse, gitRepositoryBranchDataModel) {
	t.Helper()
	d, ok := NewGitRepositoryBranchDataSource().(*gitRepositoryBranchDataSource)
	require.True(t, ok)
	d.client = &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}
	var sresp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError(), "%v", sresp.Diagnostics)

	cfg := gitRepositoryBranchDataModel{
		ID: types.StringNull(), RepositoryID: types.StringValue(gitBranchTestRepo), Name: types.StringValue(name),
		LastCommitID: types.StringNull(), LastCommitComment: types.StringNull(), IsLocked: types.BoolNull(),
		LockedBy: types.StringNull(), Creator: types.StringNull(),
		Statuses:         types.ListNull(types.ObjectType{AttrTypes: gitBranchStatusAttrTypes}),
		LastCommitAuthor: types.ObjectNull(gitBranchUserAttrTypes), LastCommitCommitter: types.ObjectNull(gitBranchUserAttrTypes),
	}
	st := tfsdk.State{Schema: sresp.Schema, Raw: tftypes.NewValue(sresp.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &cfg).HasError())
	resp := &datasource.ReadResponse{State: st}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sresp.Schema, Raw: st.Raw}}, resp)
	var got gitRepositoryBranchDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestGitRepositoryBranchDataSource_readsOneBranch(t *testing.T) {
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	gitMock.EXPECT().GetBranch(gomock.Any(), gomock.Any()).Return(gitBranchTestStats(gitBranchTestSource), nil)
	gitMock.EXPECT().GetRefs(gomock.Any(), gomock.Any()).Return(gitBranchTestRefs(true), nil)

	resp, got := gitBranchRunDataSource(t, gitMock, gitBranchTestName)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, gitBranchTestID, got.ID.ValueString())
	assert.Equal(t, gitBranchTestSource, got.LastCommitID.ValueString())
	assert.Equal(t, "initial", got.LastCommitComment.ValueString())
	assert.True(t, got.IsLocked.ValueBool())
	assert.Equal(t, "Ann", got.LockedBy.ValueString())
	assert.Equal(t, "Ann", got.Creator.ValueString())
	assert.Equal(t, "ann@example.test", got.LastCommitAuthor.Attributes()["email"].(types.String).ValueString())
	assert.Empty(t, got.Statuses.Elements())
}

func TestGitRepositoryBranchDataSource_notFoundAndErrors(t *testing.T) {
	t.Run("404 is a clear error", func(t *testing.T) {
		gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
		gitMock.EXPECT().GetBranch(gomock.Any(), gomock.Any()).Return(nil, gitBranchTestStatus(http.StatusNotFound))
		resp, _ := gitBranchRunDataSource(t, gitMock, gitBranchTestName)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Branch not found")
	})
	t.Run("another error is returned", func(t *testing.T) {
		gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
		gitMock.EXPECT().GetBranch(gomock.Any(), gomock.Any()).Return(nil, gitBranchTestStatus(http.StatusInternalServerError))
		resp, _ := gitBranchRunDataSource(t, gitMock, gitBranchTestName)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Error reading branch")
	})
	t.Run("a full ref name is refused", func(t *testing.T) {
		gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
		resp, _ := gitBranchRunDataSource(t, gitMock, "refs/heads/x")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Invalid branch name")
	})
}
