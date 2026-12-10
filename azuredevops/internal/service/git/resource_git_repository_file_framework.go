package git

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = &gitRepositoryFileResource{}
	_ resource.ResourceWithConfigure   = &gitRepositoryFileResource{}
	_ resource.ResourceWithImportState = &gitRepositoryFileResource{}
)

// NewGitRepositoryFileResource is the factory registered with the framework provider.
func NewGitRepositoryFileResource() resource.Resource {
	return &gitRepositoryFileResource{}
}

// gitRepositoryFileResource implements resource.Resource for betterado_git_repository_file.
type gitRepositoryFileResource struct {
	clients *client.AggregatedClient
}

// ---------- Metadata / Schema ------------------------------------------------

func (r *gitRepositoryFileResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_repository_file"
}

// ---------- Configure --------------------------------------------------------

func (r *gitRepositoryFileResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	clients, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	r.clients = clients
}

// ---------- Create -----------------------------------------------------------

func (r *gitRepositoryFileResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.clients == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}

	var plan gitRepositoryFileModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	repoID := plan.RepositoryID.ValueString()
	file := plan.File.ValueString()
	branch := plan.Branch.ValueString()
	overwriteOnCreate := plan.OverwriteOnCreate.ValueBool()

	ref, err := checkRepositoryBranchExists(ctx, r.clients, repoID, branch)
	if err != nil {
		resp.Diagnostics.AddError("Error checking branch", err.Error())
		return
	}
	if ref == nil {
		resp.Diagnostics.AddError("Branch not found", fmt.Sprintf("Creating Git file. Branch not found. Name: %s.", branch))
		return
	}

	version := shortBranchName(branch)
	repoItem, err := r.clients.GitReposClient.GetItem(ctx, git.GetItemArgs{
		RepositoryId: &repoID,
		Path:         &file,
		VersionDescriptor: &git.GitVersionDescriptor{
			Version:     &version,
			VersionType: &git.GitVersionTypeValues.Branch,
		},
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error checking file existence",
			fmt.Sprintf("Repository branch not found, repositoryID: %s, branch: %s. Error: %+v", repoID, branch, err))
		return
	}

	changeType := git.VersionControlChangeTypeValues.Add
	if repoItem != nil {
		if !overwriteOnCreate {
			resp.Diagnostics.AddError("File already exists",
				"Refusing to overwrite existing file. Configure `overwrite_on_create` to `true` to override.")
			return
		}
		changeType = git.VersionControlChangeTypeValues.Edit
	}

	push, _, err := r.pushWithRetry(ctx, repoID, branch, nil, func(objectID string) git.CreatePushArgs {
		args := r.buildPushArgs(plan, objectID, changeType)
		commits := *args.Push.Commits
		if commits[0].Comment == nil {
			m := fmt.Sprintf("Add %s", file)
			commits[0].Comment = &m
			args.Push.Commits = &commits
		}
		return *args
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating repository file",
			fmt.Sprintf("Create repository file failed, repositoryID: %s, branch: %s, file: %s. Error: %+v", repoID, branch, file, err))
		return
	}

	plan.ID = types.StringValue(fmt.Sprintf("%s/%s", repoID, file))
	r.settleAfterWrite(ctx, &plan, gitRepositoryFilePushedCommit(push), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ---------- Read -------------------------------------------------------------

func (r *gitRepositoryFileResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.clients == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}

	var state gitRepositoryFileModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	gone := false
	diags := &resp.Diagnostics
	r.readIntoModelCheckGone(ctx, &state, diags, &gone)
	if resp.Diagnostics.HasError() {
		return
	}
	if gone {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ---------- Update -----------------------------------------------------------

func (r *gitRepositoryFileResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.clients == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}

	var plan gitRepositoryFileModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Carry over the stable ID from prior state.
	var state gitRepositoryFileModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID

	repoID := plan.RepositoryID.ValueString()
	file := plan.File.ValueString()
	branch := plan.Branch.ValueString()

	_, err := checkRepositoryBranchExists(ctx, r.clients, repoID, branch)
	if err != nil {
		resp.Diagnostics.AddError("Error checking branch",
			fmt.Sprintf("Updating Git file. Failed to get repository branch. Repository ID: %s. Branch Name: %s. Error: %+v", repoID, branch, err))
		return
	}

	if gitRepositoryFileModeOf(&plan) == gitRepositoryFileModeTemplate {
		// A template-created file has no content of its own to push: a changed
		// commit message or identity cannot be applied to the existing commit.
		resp.Diagnostics.AddWarning("Nothing to push",
			"The file was created from content_template, so a change to its commit message or author/committer is not pushed. Change content_template to replace the file.")
		r.settleAfterWrite(ctx, &plan, "", &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		return
	}

	push, _, err := r.pushWithRetry(ctx, repoID, branch, nil, func(objectID string) git.CreatePushArgs {
		args := r.buildPushArgs(plan, objectID, git.VersionControlChangeTypeValues.Edit)
		commits := *args.Push.Commits
		if commits[0].Comment == nil {
			m := fmt.Sprintf("Update %s", file)
			commits[0].Comment = &m
			args.Push.Commits = &commits
		}
		return *args
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating repository file",
			fmt.Sprintf("Update repository file failed, repositoryID: %s, branch: %s, file: %s. Error: %+v", repoID, branch, file, err))
		return
	}

	r.settleAfterWrite(ctx, &plan, gitRepositoryFilePushedCommit(push), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ---------- Delete -----------------------------------------------------------

func (r *gitRepositoryFileResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.clients == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}

	var state gitRepositoryFileModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	repoID := state.RepositoryID.ValueString()
	file := state.File.ValueString()
	branch := state.Branch.ValueString()
	message := fmt.Sprintf("Delete %s", file)

	// A repository, branch or file already removed outside Terraform is a
	// deleted file: nothing to push.
	_, _, err := r.pushWithRetry(ctx, repoID, branch,
		func() (bool, error) {
			return gitRepositoryFileGone(ctx, r.clients, repoID, file, branch)
		},
		func(objectID string) git.CreatePushArgs {
			change := &git.GitChange{
				ChangeType: &git.VersionControlChangeTypeValues.Delete,
				Item: git.GitItem{
					Path: &file,
				},
			}
			return git.CreatePushArgs{
				RepositoryId: &repoID,
				Push: &git.GitPush{
					RefUpdates: &[]git.GitRefUpdate{
						{
							Name:        &branch,
							OldObjectId: &objectID,
						},
					},
					Commits: &[]git.GitCommitRef{
						{
							Author: &git.GitUserDate{
								Name:  converter.String(state.AuthorName.ValueString()),
								Email: converter.String(state.AuthorEmail.ValueString()),
							},
							Comment: &message,
							Changes: &[]interface{}{change},
						},
					},
				},
			}
		})
	if err != nil {
		resp.Diagnostics.AddError("Error deleting repository file",
			fmt.Sprintf("Failed to destroy the repository file, repository ID: %s, branch: %s. file %s. Error %+v", repoID, branch, file, err))
	}
}

// ---------- ImportState ------------------------------------------------------

func (r *gitRepositoryFileResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Import ID format: "<repository_id>/<file_path>" or "<repository_id>/<file_path>:<branch>"
	parts := strings.Split(req.ID, ":")
	branch := "refs/heads/master"

	if len(parts) > 2 {
		resp.Diagnostics.AddError("Invalid import ID",
			`Invalid ID specified. Supplied ID must be written as <repository>/<file path> (when branch is "master") or <repository>/<file path>:<branch>`)
		return
	}
	if len(parts) == 2 {
		branch = parts[1]
	}

	repoID, file := splitRepoFilePath(parts[0])

	if err := checkRepositoryFileExists(ctx, r.clients, repoID, file, branch); err != nil {
		resp.Diagnostics.AddError("File not found",
			fmt.Sprintf("Repository not found, repository ID: %s, branch: %s, file: %s. Error: %+v", repoID, branch, file, err))
		return
	}

	// Content stays null: Read holds it as text or base64 by the item's binary flag.
	state := gitRepositoryFileModel{
		ID:                types.StringValue(fmt.Sprintf("%s/%s", repoID, file)),
		RepositoryID:      types.StringValue(repoID),
		File:              types.StringValue(file),
		Branch:            types.StringValue(branch),
		OverwriteOnCreate: types.BoolValue(false),
		Content:           types.StringNull(),
		ContentBase64:     types.StringNull(),
		ContentTemplate:   types.ObjectNull(gitRepositoryFileTemplateAttrTypes),
		ContentMetadata:   types.ObjectNull(gitRepositoryFileMetadataAttrTypes),
		// Computed fields default to empty strings; Read will populate them
		CommitMessage:  types.StringValue(""),
		CommitterName:  types.StringValue(""),
		CommitterEmail: types.StringValue(""),
		AuthorName:     types.StringValue(""),
		AuthorEmail:    types.StringValue(""),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ---------- Helpers ----------------------------------------------------------

// readIntoModelCheckGone reads the file at the branch head into m; sets *gone=true
// when the resource no longer exists (repository/branch/file deleted externally).
func (r *gitRepositoryFileResource) readIntoModelCheckGone(ctx context.Context, m *gitRepositoryFileModel, diags *diag.Diagnostics, gone *bool) {
	repoID, file := splitRepoFilePath(m.ID.ValueString())
	branch := m.Branch.ValueString()

	_, err := r.clients.GitReposClient.GetRepository(ctx, git.GetRepositoryArgs{
		RepositoryId: &repoID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			*gone = true
			return
		}
		diags.AddError("Error reading repository",
			fmt.Sprintf("Get Git file. Repository not found, repositoryID: %s. Error: %+v", repoID, err))
		return
	}

	ref, err := checkRepositoryBranchExists(ctx, r.clients, repoID, branch)
	if err != nil {
		diags.AddError("Error checking branch",
			fmt.Sprintf("Get Git file. Failed to get repository branch. Repository ID: %s. Branch Name: %s. Error: %+v", repoID, branch, err))
		return
	}
	if ref == nil {
		*gone = true
		return
	}

	found, err := r.readFile(ctx, m, repoID, file, git.GitVersionDescriptor{
		Version:     converter.String(shortBranchName(branch)),
		VersionType: &git.GitVersionTypeValues.Branch,
	}, "")
	if err != nil {
		diags.AddError("Error reading file",
			fmt.Sprintf("Query repository item failed, repositoryID: %s, branch: %s, file: %s. Error: %+v", repoID, branch, file, err))
		return
	}
	if !found {
		*gone = true
	}
}

// buildPushArgs constructs the CreatePushArgs from the model.
func (r *gitRepositoryFileResource) buildPushArgs(m gitRepositoryFileModel, objectID string, changeType git.VersionControlChangeType) *git.CreatePushArgs {
	repoID := m.RepositoryID.ValueString()
	file := m.File.ValueString()
	branch := m.Branch.ValueString()

	var message *string
	if !m.CommitMessage.IsNull() && !m.CommitMessage.IsUnknown() && m.CommitMessage.ValueString() != "" {
		s := m.CommitMessage.ValueString()
		message = &s
	}

	change := git.GitChange{
		ChangeType: &changeType,
		Item: git.GitItem{
			Path: &file,
		},
	}
	switch gitRepositoryFileModeOf(&m) {
	case gitRepositoryFileModeBase64:
		content := m.ContentBase64.ValueString()
		change.NewContent = &git.ItemContent{
			Content:     &content,
			ContentType: &git.ItemContentTypeValues.Base64Encoded,
		}
	case gitRepositoryFileModeTemplate:
		attrs := m.ContentTemplate.Attributes()
		name, _ := attrs["name"].(types.String)
		kind, _ := attrs["type"].(types.String)
		change.NewContentTemplate = &git.GitTemplate{
			Name: converter.String(name.ValueString()),
			Type: converter.String(kind.ValueString()),
		}
	default:
		content := m.Content.ValueString()
		change.NewContent = &git.ItemContent{
			Content:     &content,
			ContentType: &git.ItemContentTypeValues.RawText,
		}
	}

	return &git.CreatePushArgs{
		RepositoryId: &repoID,
		Push: &git.GitPush{
			RefUpdates: &[]git.GitRefUpdate{
				{
					Name:        &branch,
					OldObjectId: &objectID,
				},
			},
			Commits: &[]git.GitCommitRef{
				{
					Author: &git.GitUserDate{
						Name:  converter.String(m.AuthorName.ValueString()),
						Email: converter.String(m.AuthorEmail.ValueString()),
					},
					Committer: &git.GitUserDate{
						Name:  converter.String(m.CommitterName.ValueString()),
						Email: converter.String(m.CommitterEmail.ValueString()),
					},
					Comment: message,
					Changes: &[]interface{}{change},
				},
			},
		},
	}
}
