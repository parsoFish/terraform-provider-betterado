package git

import (
	"context"
	"fmt"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Defaults of the waits that follow a pull request write.
const (
	gitPullRequestPollInterval  = 2 * time.Second
	gitPullRequestMergeTimeout  = 2 * time.Minute
	gitPullRequestNotSetGrace   = 10 * time.Second
	gitPullRequestSettleTimeout = 2 * time.Minute
)

// gitPullRequestRef addresses one pull request.
type gitPullRequestRef struct {
	project string
	repo    string
	id      int
}

func (ref gitPullRequestRef) String() string { return fmt.Sprintf("%s/%d", ref.repo, ref.id) }

func (r *gitPullRequestResource) getPullRequest(ctx context.Context, ref gitPullRequestRef) (*git.GitPullRequest, error) {
	args := git.GetPullRequestArgs{
		RepositoryId:   converter.String(ref.repo),
		PullRequestId:  converter.Int(ref.id),
		IncludeCommits: converter.Bool(true),
	}
	if ref.project != "" {
		args.Project = converter.String(ref.project)
	}
	return r.clients.GitReposClient.GetPullRequest(ctx, args)
}

// gitPullRequestMergeSettled reports whether the merge job of the pull request has finished. A
// merge status that stays unset is given a grace period: some pull requests never queue a merge.
func gitPullRequestMergeSettled(pr *git.GitPullRequest, waited, notSetGrace time.Duration) bool {
	if pr.MergeStatus == nil {
		return waited >= notSetGrace
	}
	switch *pr.MergeStatus {
	case git.PullRequestAsyncStatusValues.Succeeded,
		git.PullRequestAsyncStatusValues.Conflicts,
		git.PullRequestAsyncStatusValues.RejectedByPolicy,
		git.PullRequestAsyncStatusValues.Failure:
		return true
	case git.PullRequestAsyncStatusValues.NotSet:
		return waited >= notSetGrace
	default:
		return false
	}
}

// pollPullRequest reads the pull request until done accepts it, the timeout passes or the context
// ends. It returns the last pull request read and whether done accepted it. A failed read is returned.
func (r *gitPullRequestResource) pollPullRequest(
	ctx context.Context, ref gitPullRequestRef, timeout time.Duration, done func(pr *git.GitPullRequest, waited time.Duration) bool,
) (*git.GitPullRequest, bool, error) {
	start := time.Now()
	for {
		pr, err := r.getPullRequest(ctx, ref)
		if err != nil {
			return nil, false, fmt.Errorf("reading pull request %s: %w", ref, err)
		}
		waited := time.Since(start)
		if done(pr, waited) {
			return pr, true, nil
		}
		if waited >= timeout {
			return pr, false, nil
		}
		timer := time.NewTimer(r.pollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return pr, false, fmt.Errorf("waiting for pull request %s: %w", ref, ctx.Err())
		case <-timer.C:
		}
	}
}

// waitForMerge waits for the merge job of a new pull request. The returned pull request is the last
// one read; settled says whether the merge job had finished.
func (r *gitPullRequestResource) waitForMerge(ctx context.Context, ref gitPullRequestRef) (*git.GitPullRequest, bool, error) {
	return r.pollPullRequest(ctx, ref, r.mergeTimeout, func(pr *git.GitPullRequest, waited time.Duration) bool {
		return gitPullRequestMergeSettled(pr, waited, r.notSetGrace)
	})
}

// waitForReflect waits until the pull request read shows what a write asked for.
func (r *gitPullRequestResource) waitForReflect(ctx context.Context, ref gitPullRequestRef, want *git.GitPullRequest) (*git.GitPullRequest, error) {
	pr, ok, err := r.pollPullRequest(ctx, ref, r.settleTimeout, func(pr *git.GitPullRequest, _ time.Duration) bool {
		return gitPullRequestReflects(pr, want)
	})
	if err != nil {
		return nil, err
	}
	if !ok {
		detail := ""
		if pr.MergeFailureMessage != nil {
			detail = ": " + *pr.MergeFailureMessage
		}
		return nil, fmt.Errorf("pull request %s did not show the change within %s%s", ref, r.settleTimeout, detail)
	}
	return pr, nil
}

// getPullRequestLabels reads the labels of the pull request: the pull request itself does not carry them.
func (r *gitPullRequestResource) getPullRequestLabels(ctx context.Context, ref gitPullRequestRef) (*[]core.WebApiTagDefinition, error) {
	args := git.GetPullRequestLabelsArgs{
		RepositoryId:  converter.String(ref.repo),
		PullRequestId: converter.Int(ref.id),
	}
	if ref.project != "" {
		args.Project = converter.String(ref.project)
	}
	labels, err := r.clients.GitReposClient.GetPullRequestLabels(ctx, args)
	if err != nil {
		return nil, fmt.Errorf("reading the labels of pull request %s: %w", ref, err)
	}
	if labels == nil {
		labels = &[]core.WebApiTagDefinition{}
	}
	return labels, nil
}

// attachPullRequestParts reads what a pull request holds behind routes of its own and sets the
// labels and the work item references on pr. It returns the properties, which pr has no field for.
func (r *gitPullRequestResource) attachPullRequestParts(ctx context.Context, ref gitPullRequestRef, pr *git.GitPullRequest) (map[string]string, error) {
	var err error
	if pr.Labels, err = r.getPullRequestLabels(ctx, ref); err != nil {
		return nil, err
	}
	if pr.WorkItemRefs, err = r.getPullRequestWorkItemRefs(ctx, ref); err != nil {
		return nil, err
	}
	return r.getPullRequestProperties(ctx, ref)
}
