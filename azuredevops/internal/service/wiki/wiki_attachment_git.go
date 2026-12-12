package wiki

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// The attachments API has no read or delete endpoint, so both go through the
// git repository that backs the wiki.

var (
	// attachmentPushRetryDelay is the pause before retrying a push that lost a race.
	attachmentPushRetryDelay time.Duration // zero: the retry package's default
	// attachmentPushDeadline bounds the retries of a push; the zero value is the retry package's default.
	attachmentPushDeadline = 2 * time.Minute
)

const pushRaceMessage = "has already been updated by another client"

// wikiAttachmentBlob is the stored attachment.
type wikiAttachmentBlob struct {
	content  []byte
	objectID string
}

func attachmentGitPath(p string) string {
	return "/" + strings.TrimPrefix(p, "/")
}

func branchDescriptor(branch string) *git.GitVersionDescriptor {
	return &git.GitVersionDescriptor{
		Version:     converter.String(strings.TrimPrefix(branch, "refs/heads/")),
		VersionType: &git.GitVersionTypeValues.Branch,
	}
}

// readWikiAttachmentBlob reads the file at path from the branch of the wiki repository.
func readWikiAttachmentBlob(ctx context.Context, c *client.AggregatedClient, repoID, filePath, branch string) (*wikiAttachmentBlob, error) {
	gitPath := attachmentGitPath(filePath)
	item, err := c.GitReposClient.GetItem(ctx, git.GetItemArgs{
		RepositoryId:      &repoID,
		Path:              &gitPath,
		VersionDescriptor: branchDescriptor(branch),
	})
	if err != nil {
		return nil, err
	}
	stream, err := c.GitReposClient.GetItemContent(ctx, git.GetItemContentArgs{
		RepositoryId:      &repoID,
		Path:              &gitPath,
		VersionDescriptor: branchDescriptor(branch),
		Download:          converter.Bool(true),
	})
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	data, err := io.ReadAll(stream)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", gitPath, err)
	}
	return &wikiAttachmentBlob{content: data, objectID: converter.ToString(item.ObjectId, "")}, nil
}

// deleteWikiAttachmentFile commits the removal of the file on the branch. A
// file or branch that is already gone is success. A push that loses a race with
// another writer is retried until attachmentPushDeadline.
func deleteWikiAttachmentFile(ctx context.Context, c *client.AggregatedClient, repoID, filePath, branch string) error {
	gitPath := attachmentGitPath(filePath)
	short := strings.TrimPrefix(branch, "refs/heads/")

	err := retry.Retry(ctx, retry.Options{
		What:      fmt.Sprintf("the removal of %s from branch %q to win its race", gitPath, short),
		Timeout:   attachmentPushDeadline,
		Interval:  attachmentPushRetryDelay,
		Retryable: func(err error) bool { return utils.ResponseContainsStatusMessage(err, pushRaceMessage) },
	}, func(ctx context.Context) error {
		refs, err := c.GitReposClient.GetRefs(ctx, git.GetRefsArgs{
			RepositoryId: &repoID,
			Filter:       converter.String("heads/" + short),
		})
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				return nil
			}
			return fmt.Errorf("reading branch %q: %w", short, err)
		}
		var tip string
		if refs != nil {
			for _, ref := range refs.Value {
				if ref.Name != nil && strings.EqualFold(strings.TrimPrefix(*ref.Name, "refs/heads/"), short) && ref.ObjectId != nil {
					tip = *ref.ObjectId
					break
				}
			}
		}
		if tip == "" {
			return nil
		}

		if _, err := c.GitReposClient.GetItem(ctx, git.GetItemArgs{
			RepositoryId:      &repoID,
			Path:              &gitPath,
			VersionDescriptor: branchDescriptor(branch),
		}); err != nil {
			if utils.ResponseWasNotFound(err) {
				return nil
			}
			return fmt.Errorf("reading %s: %w", gitPath, err)
		}

		message := "Delete " + gitPath
		_, err = c.GitReposClient.CreatePush(ctx, git.CreatePushArgs{
			RepositoryId: &repoID,
			Push: &git.GitPush{
				RefUpdates: &[]git.GitRefUpdate{{Name: converter.String("refs/heads/" + short), OldObjectId: &tip}},
				Commits: &[]git.GitCommitRef{{
					Comment: &message,
					Changes: &[]interface{}{git.GitChange{
						ChangeType: &git.VersionControlChangeTypeValues.Delete,
						Item:       git.GitItem{Path: &gitPath},
					}},
				}},
			},
		})
		return err
	})
	if err != nil {
		var timeout *retry.TimeoutError
		if errors.As(err, &timeout) && timeout.LastError != nil && !timeout.ByContext {
			return fmt.Errorf("removing %s from branch %q: %w", gitPath, short, timeout.LastError)
		}
		if retry.ContextEnded(err) || ctx.Err() != nil {
			return err
		}
		return fmt.Errorf("removing %s from branch %q: %w", gitPath, short, err)
	}
	return nil
}

// ── validators ───────────────────────────────────────────────────────────────

// wikiAttachmentNameValidator rejects names that are not a single file name.
type wikiAttachmentNameValidator struct{}

func (wikiAttachmentNameValidator) Description(_ context.Context) string {
	return "value must be a non-empty file name without a path separator"
}

func (v wikiAttachmentNameValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (wikiAttachmentNameValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	name := req.ConfigValue.ValueString()
	if strings.TrimSpace(name) == "" || strings.ContainsAny(name, `/\`) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid attachment name",
			fmt.Sprintf("%q must be a non-empty file name without a path separator.", name))
	}
}

// wikiAttachmentContentValidator requires the content to be valid base64.
type wikiAttachmentContentValidator struct{}

func (wikiAttachmentContentValidator) Description(_ context.Context) string {
	return "value must be base64-encoded"
}

func (v wikiAttachmentContentValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (wikiAttachmentContentValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := base64.StdEncoding.DecodeString(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid attachment content",
			"content must be base64-encoded (for example with the base64encode or filebase64 functions): "+err.Error())
	}
}
