package git

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// gitBranchPollInterval and gitBranchPollTimeout bound how long a write waits for the
// service to serve the branch the way it was just written (the service is eventually
// consistent after a write). They are variables so the unit tests can shorten them.
var (
	gitBranchPollInterval time.Duration // zero: the retry package's default
	gitBranchPollTimeout  = 2 * time.Minute
)

// gitBranchZeroObjectID is the all-zero object id the service uses for "no object" in a
// ref update (create: the old id, delete: the new id).
const gitBranchZeroObjectID = "0000000000000000000000000000000000000000"

// errGitBranchRefMissing reports that the branch statistics were served but no ref of
// that exact name was listed.
var errGitBranchRefMissing = errors.New("branch ref is not listed")

// gitBranchUserAttrTypes is the shape of last_commit_author and last_commit_committer.
var gitBranchUserAttrTypes = map[string]attr.Type{
	"name":  types.StringType,
	"email": types.StringType,
	"date":  types.StringType,
}

// gitBranchStatusAttrTypes is the shape of one element of statuses.
var gitBranchStatusAttrTypes = map[string]attr.Type{
	"context_name":  types.StringType,
	"context_genre": types.StringType,
	"state":         types.StringType,
	"description":   types.StringType,
	"target_url":    types.StringType,
	"created_by":    types.StringType,
	"creation_date": types.StringType,
	"updated_date":  types.StringType,
}

// gitBranchObservation is everything the service reports about one branch, already in
// the shapes the resource and the data source store.
type gitBranchObservation struct {
	CommitID  string
	Comment   string
	Author    types.Object
	Committer types.Object
	IsLocked  bool
	LockedBy  string
	Creator   string
	Statuses  types.List
}

// gitBranchObserve reads one branch: the tip commit from the branch statistics, and the
// lock state, creator and statuses from the ref listing.
func gitBranchObserve(ctx context.Context, c *client.AggregatedClient, repoID, name string) (gitBranchObservation, error) {
	stats, err := c.GitReposClient.GetBranch(ctx, git.GetBranchArgs{
		RepositoryId: &repoID,
		Name:         &name,
	})
	if err != nil {
		return gitBranchObservation{}, err
	}
	if stats == nil || stats.Commit == nil || stats.Commit.CommitId == nil {
		return gitBranchObservation{}, fmt.Errorf("the statistics of branch %q carry no tip commit", name)
	}

	refSpec := REF_BRANCH_PREFIX + name
	refs, err := c.GitReposClient.GetRefs(ctx, git.GetRefsArgs{
		RepositoryId:       converter.String(repoID),
		Filter:             converter.String("heads/" + name),
		IncludeStatuses:    converter.Bool(true),
		LatestStatusesOnly: converter.Bool(true),
		Top:                converter.Int(1),
	})
	if err != nil {
		return gitBranchObservation{}, fmt.Errorf("getting the ref of branch %q: %w", name, err)
	}
	var ref *git.GitRef
	if refs != nil {
		for i := range refs.Value {
			if refs.Value[i].Name != nil && *refs.Value[i].Name == refSpec {
				ref = &refs.Value[i]
				break
			}
		}
	}
	if ref == nil {
		return gitBranchObservation{}, fmt.Errorf("%w: %s", errGitBranchRefMissing, refSpec)
	}

	obs := gitBranchObservation{
		CommitID:  *stats.Commit.CommitId,
		Comment:   gitBranchString(stats.Commit.Comment),
		Author:    gitBranchUserObject(stats.Commit.Author),
		Committer: gitBranchUserObject(stats.Commit.Committer),
		IsLocked:  ref.IsLocked != nil && *ref.IsLocked,
		LockedBy:  gitBranchIdentity(ref.IsLockedBy),
		Creator:   gitBranchIdentity(ref.Creator),
	}
	statuses, diags := gitBranchStatusList(ref.Statuses)
	if diags.HasError() {
		return gitBranchObservation{}, fmt.Errorf("flattening the statuses of branch %q: %v", name, diags)
	}
	obs.Statuses = statuses
	return obs, nil
}

// gitBranchIsGone reports whether err means the branch does not exist (any more).
func gitBranchIsGone(err error, repoID, name string) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errGitBranchRefMissing) || utils.ResponseWasNotFound(err) {
		return true
	}
	var branchErr azuredevops.WrappedError
	if errors.As(err, &branchErr) && branchErr.Message != nil {
		re := regexp.MustCompile(fmt.Sprintf(`Branch "%s" does not exist in the %s repository.`, regexp.QuoteMeta(name), regexp.QuoteMeta(repoID)))
		return re.MatchString(*branchErr.Message)
	}
	return false
}

// gitBranchWaitFor polls the branch until ready accepts what the service serves. A
// branch that is not served yet is retried, any other error is returned at once, and
// running out of time returns an error saying what was last seen.
func gitBranchWaitFor(ctx context.Context, c *client.AggregatedClient, repoID, name string, ready func(gitBranchObservation) bool) (gitBranchObservation, error) {
	var last string
	obs, err := retry.UntilValue(ctx, retry.Options{
		What:      fmt.Sprintf("branch %q to reflect the write", name),
		Timeout:   gitBranchPollTimeout,
		Interval:  gitBranchPollInterval,
		Retryable: func(err error) bool { return gitBranchIsGone(err, repoID, name) },
	}, func(context.Context) (gitBranchObservation, bool, error) {
		obs, err := gitBranchObserve(ctx, c, repoID, name)
		switch {
		case err != nil:
			last = "branch not served yet"
			return obs, false, err
		case ready(obs):
			return obs, true, nil
		}
		last = fmt.Sprintf("tip %s, is_locked %t", obs.CommitID, obs.IsLocked)
		return obs, false, nil
	})
	if err != nil {
		return gitBranchObservation{}, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("timed out after %s waiting for branch %q to reflect the write; last seen: %s", t.Timeout, name, last)
		})
	}
	return obs, nil
}

// gitBranchSetLock locks or unlocks a branch.
func gitBranchSetLock(ctx context.Context, c *client.AggregatedClient, repoID, name string, locked bool) error {
	if _, err := c.GitReposClient.UpdateRef(ctx, git.UpdateRefArgs{
		NewRefInfo:   &git.GitRefUpdate{IsLocked: &locked},
		RepositoryId: &repoID,
		Filter:       converter.String("heads/" + name),
	}); err != nil {
		verb := "locking"
		if !locked {
			verb = "unlocking"
		}
		return fmt.Errorf("%s branch %q: %w", verb, name, err)
	}
	return nil
}

func gitBranchString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func gitBranchIdentity(id *webapi.IdentityRef) string {
	if id == nil {
		return ""
	}
	return gitBranchString(id.DisplayName)
}

func gitBranchTime(t *azuredevops.Time) string {
	if t == nil || t.Time.IsZero() {
		return ""
	}
	return t.Time.UTC().Format(time.RFC3339)
}

// gitBranchUserObject builds the author or committer object; a missing user is an
// object of empty strings so the attribute is never null.
func gitBranchUserObject(u *git.GitUserDate) types.Object {
	vals := map[string]attr.Value{
		"name":  types.StringValue(""),
		"email": types.StringValue(""),
		"date":  types.StringValue(""),
	}
	if u != nil {
		vals["name"] = types.StringValue(gitBranchString(u.Name))
		vals["email"] = types.StringValue(gitBranchString(u.Email))
		vals["date"] = types.StringValue(gitBranchTime(u.Date))
	}
	return types.ObjectValueMust(gitBranchUserAttrTypes, vals)
}

// gitBranchStatusList flattens the statuses of a ref; none is an empty list.
func gitBranchStatusList(statuses *[]git.GitStatus) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: gitBranchStatusAttrTypes}
	items := []attr.Value{}
	if statuses != nil {
		for _, s := range *statuses {
			item := map[string]attr.Value{
				"context_name":  types.StringValue(""),
				"context_genre": types.StringValue(""),
				"state":         types.StringValue(""),
				"description":   types.StringValue(gitBranchString(s.Description)),
				"target_url":    types.StringValue(gitBranchString(s.TargetUrl)),
				"created_by":    types.StringValue(gitBranchIdentity(s.CreatedBy)),
				"creation_date": types.StringValue(gitBranchTime(s.CreationDate)),
				"updated_date":  types.StringValue(gitBranchTime(s.UpdatedDate)),
			}
			if s.Context != nil {
				item["context_name"] = types.StringValue(gitBranchString(s.Context.Name))
				item["context_genre"] = types.StringValue(gitBranchString(s.Context.Genre))
			}
			if s.State != nil {
				item["state"] = types.StringValue(string(*s.State))
			}
			items = append(items, types.ObjectValueMust(gitBranchStatusAttrTypes, item))
		}
	}
	return types.ListValue(elemType, items)
}
