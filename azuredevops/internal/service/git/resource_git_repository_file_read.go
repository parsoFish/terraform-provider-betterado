package git

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// Timing of the file resource's write and settle loops. Variables so the unit
// tests can shorten them.
var (
	gitRepositoryFileRetryDelay time.Duration // zero: the retry package's default
	// A push races other writers of the branch, so it is retried for longer than a read.
	gitRepositoryFilePushTimeout   = 10 * time.Minute
	gitRepositoryFileSettleTimeout time.Duration
)

// gitRepositoryFileContentMode says how the file's content is held in state.
type gitRepositoryFileContentMode int

const (
	gitRepositoryFileModeAuto gitRepositoryFileContentMode = iota // import: decided by the item's binary flag
	gitRepositoryFileModeText
	gitRepositoryFileModeBase64
	gitRepositoryFileModeTemplate
)

func gitRepositoryFileModeOf(m *gitRepositoryFileModel) gitRepositoryFileContentMode {
	switch {
	case !m.ContentBase64.IsNull() && !m.ContentBase64.IsUnknown():
		return gitRepositoryFileModeBase64
	case !m.Content.IsNull() && !m.Content.IsUnknown():
		return gitRepositoryFileModeText
	case !m.ContentTemplate.IsNull() && !m.ContentTemplate.IsUnknown():
		return gitRepositoryFileModeTemplate
	default:
		return gitRepositoryFileModeAuto
	}
}

// gitRepositoryFileBranchHead returns the commit the branch points at.
func gitRepositoryFileBranchHead(ctx context.Context, c *client.AggregatedClient, repoID, branch string) (string, error) {
	commits, err := c.GitReposClient.GetCommits(ctx, git.GetCommitsArgs{
		RepositoryId: &repoID,
		Top:          converter.Int(1),
		SearchCriteria: &git.GitQueryCommitsCriteria{
			ItemVersion: &git.GitVersionDescriptor{
				Version: converter.String(shortBranchName(branch)),
			},
		},
	})
	if err != nil {
		return "", err
	}
	if commits == nil || len(*commits) == 0 || (*commits)[0].CommitId == nil {
		return "", fmt.Errorf("branch %q has no commits", branch)
	}
	return *(*commits)[0].CommitId, nil
}

// gitRepositoryFileGone reports whether the repository, the branch or the file
// no longer exists. Any error other than not-found is returned.
func gitRepositoryFileGone(ctx context.Context, c *client.AggregatedClient, repoID, file, branch string) (bool, error) {
	if _, err := c.GitReposClient.GetRepository(ctx, git.GetRepositoryArgs{RepositoryId: &repoID}); err != nil {
		if utils.ResponseWasNotFound(err) {
			return true, nil
		}
		return false, fmt.Errorf("reading repository %s: %w", repoID, err)
	}
	ref, err := checkRepositoryBranchExists(c, repoID, branch)
	if err != nil {
		return false, err
	}
	if ref == nil {
		return true, nil
	}
	if _, err := c.GitReposClient.GetItem(ctx, git.GetItemArgs{
		RepositoryId: &repoID,
		Path:         &file,
		VersionDescriptor: &git.GitVersionDescriptor{
			Version:     converter.String(shortBranchName(branch)),
			VersionType: &git.GitVersionTypeValues.Branch,
		},
	}); err != nil {
		if utils.ResponseWasNotFound(err) {
			return true, nil
		}
		return false, fmt.Errorf("reading file %s: %w", file, err)
	}
	return false, nil
}

// gitRepositoryFilePushedCommit returns the id of the commit a push created.
func gitRepositoryFilePushedCommit(push *git.GitPush) string {
	if push == nil || push.Commits == nil || len(*push.Commits) == 0 {
		return ""
	}
	return converter.ToString((*push.Commits)[0].CommitId, "")
}

// pushWithRetry runs build/CreatePush until the branch head no longer moves
// under it. before, when set, runs ahead of every attempt; stop=true ends the
// loop without a push (nothing left to do).
func (r *gitRepositoryFileResource) pushWithRetry(
	ctx context.Context,
	repoID, branch string,
	before func() (stop bool, err error),
	build func(objectID string) git.CreatePushArgs,
) (push *git.GitPush, stopped bool, err error) {
	push, err = retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("branch %s of repository %s to stop moving", branch, repoID),
		Timeout:  gitRepositoryFilePushTimeout,
		Interval: gitRepositoryFileRetryDelay,
		Retryable: func(err error) bool {
			return utils.ResponseContainsStatusMessage(err, "has already been updated by another client")
		},
	}, func(ctx context.Context) (*git.GitPush, bool, error) {
		if before != nil {
			stop, err := before()
			if err != nil || stop {
				stopped = stop
				return nil, true, err
			}
		}
		objectID, err := gitRepositoryFileBranchHead(ctx, r.clients, repoID, branch)
		if err != nil {
			return nil, false, fmt.Errorf("getting last commit ID: %w", err)
		}
		push, err := r.clients.GitReposClient.CreatePush(ctx, build(objectID))
		return push, err == nil, err
	})
	if err != nil {
		if retry.IsTimeout(err) {
			return nil, false, retry.Describe(err, func(t *retry.TimeoutError) string {
				return fmt.Sprintf("branch kept moving until the retry window closed: %v", t.LastError)
			})
		}
		return nil, false, err
	}
	if stopped {
		return nil, true, nil
	}
	return push, false, nil
}

// gitRepositoryFileGet reads the item at the given version, including content
// metadata and the last-change record. A not-found item returns (nil, nil).
func (r *gitRepositoryFileResource) gitRepositoryFileGet(ctx context.Context, repoID, file string, desc git.GitVersionDescriptor) (*git.GitItem, error) {
	item, err := r.clients.GitReposClient.GetItem(ctx, git.GetItemArgs{
		RepositoryId:           &repoID,
		Path:                   &file,
		IncludeContent:         converter.Bool(true),
		IncludeContentMetadata: converter.Bool(true),
		LatestProcessedChange:  converter.Bool(true),
		VersionDescriptor:      &desc,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return item, nil
}

// gitRepositoryFileBytes reads the raw bytes of the item at the given version.
func (r *gitRepositoryFileResource) gitRepositoryFileBytes(ctx context.Context, repoID, file string, desc git.GitVersionDescriptor) ([]byte, error) {
	rc, err := r.clients.GitReposClient.GetItemContent(ctx, git.GetItemContentArgs{
		RepositoryId:      &repoID,
		Path:              &file,
		VersionDescriptor: &desc,
	})
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, rc); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// gitRepositoryFileCommit returns the commit that last changed the file. With
// wrote set it is the commit this provider just pushed (looked up by id, never
// through the branch, which may still show the previous head); otherwise the
// newest commit on the version's history of the file. The history lists commits
// without the author's avatar, so the commit itself is fetched by id.
// found=false means the service does not show the commit yet.
func (r *gitRepositoryFileResource) gitRepositoryFileCommit(ctx context.Context, repoID, file string, desc git.GitVersionDescriptor, wrote string, item *git.GitItem) (commit *git.GitCommitRef, found bool, err error) {
	commitID := wrote
	if commitID == "" {
		history, err := r.clients.GitReposClient.GetCommits(ctx, git.GetCommitsArgs{
			RepositoryId: &repoID,
			Top:          converter.Int(1),
			SearchCriteria: &git.GitQueryCommitsCriteria{
				ItemPath:    &file,
				ItemVersion: &desc,
			},
		})
		if err != nil {
			return nil, false, err
		}
		if history != nil && len(*history) > 0 {
			commitID = converter.ToString((*history)[0].CommitId, "")
		}
		// The history does not list the file yet: fall back to the commit the item was read at.
		if commitID == "" && item != nil {
			commitID = converter.ToString(item.CommitId, "")
		}
	}
	if commitID == "" {
		return nil, false, nil
	}
	c, err := r.clients.GitReposClient.GetCommit(ctx, git.GetCommitArgs{RepositoryId: &repoID, CommitId: &commitID})
	if err != nil {
		if wrote != "" && utils.ResponseWasNotFound(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if c == nil {
		return nil, false, nil
	}
	return gitRepositoryFileCommitRef(c), true, nil
}

// gitRepositoryFileCommitRef narrows a full commit to the fields the file uses.
func gitRepositoryFileCommitRef(c *git.GitCommit) *git.GitCommitRef {
	return &git.GitCommitRef{
		Author:    c.Author,
		Comment:   c.Comment,
		CommitId:  c.CommitId,
		Committer: c.Committer,
	}
}

// readFile reads the file at desc into m. found=false means the item (or, after
// a write, the commit just pushed) is not visible.
func (r *gitRepositoryFileResource) readFile(ctx context.Context, m *gitRepositoryFileModel, repoID, file string, desc git.GitVersionDescriptor, wrote string) (found bool, err error) {
	item, err := r.gitRepositoryFileGet(ctx, repoID, file, desc)
	if err != nil {
		return false, fmt.Errorf("query repository item failed, repositoryID: %s, file: %s: %w", repoID, file, err)
	}
	if item == nil {
		return false, nil
	}
	commit, ok, err := r.gitRepositoryFileCommit(ctx, repoID, file, desc, wrote, item)
	if err != nil {
		return false, fmt.Errorf("get repository file commit failed, repositoryID: %s, file: %s: %w", repoID, file, err)
	}
	if !ok {
		return false, nil
	}

	mode := gitRepositoryFileModeOf(m)
	if mode == gitRepositoryFileModeAuto {
		mode = gitRepositoryFileModeText
		if gitRepositoryFileIsBinary(item) {
			mode = gitRepositoryFileModeBase64
		}
	}
	switch mode {
	case gitRepositoryFileModeText:
		m.Content = types.StringValue(converter.ToString(item.Content, ""))
		m.ContentBase64 = types.StringNull()
	case gitRepositoryFileModeBase64:
		raw, err := r.gitRepositoryFileBytes(ctx, repoID, file, desc)
		if err != nil {
			return false, fmt.Errorf("read repository file content failed, repositoryID: %s, file: %s: %w", repoID, file, err)
		}
		m.ContentBase64 = gitRepositoryFileReconcileBase64(m.ContentBase64, raw)
		m.Content = types.StringNull()
	case gitRepositoryFileModeAuto, gitRepositoryFileModeTemplate:
		// A template-created file keeps no inline content in state.
	}

	facts := gitRepositoryFileItemFacts(item).withCommit(commit)
	facts.LastChangeCommitID = types.StringPointerValue(commit.CommitId)
	m.RepositoryID = types.StringValue(repoID)
	m.File = types.StringValue(file)
	m.applyFacts(facts)
	return true, nil
}

// applyFacts copies the read-only facts into the model. A commit identity the
// service does not report keeps the value already held (or null when unknown).
func (m *gitRepositoryFileModel) applyFacts(f gitRepositoryFileFacts) {
	m.CommitID = f.CommitID
	m.ObjectID = f.ObjectID
	m.OriginalObjectID = f.OriginalObjectID
	m.IsFolder = f.IsFolder
	m.IsSymlink = f.IsSymlink
	m.GitObjectType = f.GitObjectType
	m.ContentMetadata = f.ContentMetadata
	m.LastChangeCommitID = f.LastChangeCommitID
	m.AuthorDate = f.AuthorDate
	m.AuthorImageURL = f.AuthorImageURL
	m.CommitterDate = f.CommitterDate
	m.CommitterImageURL = f.CommitterImageURL
	m.AuthorName = gitRepositoryFileKeepOrSet(m.AuthorName, f.AuthorName)
	m.AuthorEmail = gitRepositoryFileKeepOrSet(m.AuthorEmail, f.AuthorEmail)
	m.CommitterName = gitRepositoryFileKeepOrSet(m.CommitterName, f.CommitterName)
	m.CommitterEmail = gitRepositoryFileKeepOrSet(m.CommitterEmail, f.CommitterEmail)
	m.CommitMessage = gitRepositoryFileKeepOrSet(m.CommitMessage, f.CommitMessage)
}

func gitRepositoryFileKeepOrSet(current, fact types.String) types.String {
	switch {
	case !fact.IsNull():
		return fact
	case current.IsUnknown():
		return types.StringNull()
	default:
		return current
	}
}

// gitRepositoryFileReconcileBase64 keeps the configured text when it encodes the
// same bytes (padding or line breaks may differ); otherwise it encodes the bytes.
func gitRepositoryFileReconcileBase64(configured types.String, stored []byte) types.String {
	if !configured.IsNull() && !configured.IsUnknown() {
		if decoded, err := base64.StdEncoding.DecodeString(configured.ValueString()); err == nil && bytes.Equal(decoded, stored) {
			return configured
		}
	}
	return types.StringValue(base64.StdEncoding.EncodeToString(stored))
}

// settleAfterWrite builds m from the commit a push just created, polling until
// the service shows it. Without a commit id it reads the branch head instead.
func (r *gitRepositoryFileResource) settleAfterWrite(ctx context.Context, m *gitRepositoryFileModel, commitID string, diags *diag.Diagnostics) {
	repoID := m.RepositoryID.ValueString()
	file := m.File.ValueString()
	branch := m.Branch.ValueString()

	desc := git.GitVersionDescriptor{
		Version:     converter.String(shortBranchName(branch)),
		VersionType: &git.GitVersionTypeValues.Branch,
	}
	if commitID != "" {
		desc = git.GitVersionDescriptor{Version: &commitID, VersionType: &git.GitVersionTypeValues.Commit}
	}

	err := retry.Until(ctx, retry.Options{
		What:     fmt.Sprintf("file %s of repository %s to be visible", file, repoID),
		Timeout:  gitRepositoryFileSettleTimeout,
		Interval: gitRepositoryFileRetryDelay,
	}, func(ctx context.Context) (bool, error) {
		return r.readFile(ctx, m, repoID, file, desc, commitID)
	})
	var timeout *retry.TimeoutError
	switch {
	case err == nil:
	case errors.As(err, &timeout) && !errors.Is(err, context.DeadlineExceeded):
		diags.AddError("Repository file not visible after write",
			fmt.Sprintf("The push succeeded but the service did not show the file after %s. repositoryID: %s, branch: %s, file: %s, commit: %s.",
				timeout.Timeout, repoID, branch, file, commitID))
	case ctx.Err() != nil:
		diags.AddError("Waiting for repository file", err.Error())
	default:
		diags.AddError("Error reading repository file after write", err.Error())
	}
}
