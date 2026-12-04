package git

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = &gitRepositoryTagResource{}
	_ resource.ResourceWithConfigure   = &gitRepositoryTagResource{}
	_ resource.ResourceWithImportState = &gitRepositoryTagResource{}
)

// NewGitRepositoryTagResource is the factory function registered with the framework provider.
func NewGitRepositoryTagResource() resource.Resource {
	return &gitRepositoryTagResource{}
}

// gitRepositoryTagResource implements resource.Resource for betterado_git_repository_tag.
type gitRepositoryTagResource struct {
	clients *client.AggregatedClient
}

func (r *gitRepositoryTagResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func gitTagID(repoID, name string) string { return repoID + ":" + name }

// gitTagParseID splits "<repository_id>:<name>". Git ref names cannot contain ':', so the first one separates.
func gitTagParseID(id string) (repoID, name string, err error) {
	repoID, name, ok := strings.Cut(id, ":")
	if !ok || repoID == "" || name == "" {
		return "", "", fmt.Errorf("expected format '<repository_id>:<tag_name>', got: %q", id)
	}
	if msg := gitTagNameProblem(name); msg != "" {
		return "", "", errors.New(msg)
	}
	return repoID, name, nil
}

// ---------- Create -----------------------------------------------------------

// Create makes the tag and builds state from the write's own response: the created tag object for an annotated
// tag (which also creates the ref), the target commit for a lightweight tag (a ref update). No read is issued after the write, so a stale read cannot reach state.
func (r *gitRepositoryTagResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan gitRepositoryTagModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	repoID := plan.RepositoryID.ValueString()
	name := plan.Name.ValueString()
	target := plan.TargetCommitID.ValueString()

	snap := &gitTagSnapshot{ObjectID: target, PeeledObjectID: target}
	if !plan.AnnotatedTag.IsNull() {
		var annotated gitTagAnnotatedModel
		resp.Diagnostics.Append(plan.AnnotatedTag.As(ctx, &annotated, basetypes.ObjectAsOptions{})...)
		if resp.Diagnostics.HasError() {
			return
		}
		projectID, err := gitTagProjectID(r.clients, repoID)
		if err != nil {
			resp.Diagnostics.AddError("Error resolving the project of the repository", err.Error())
			return
		}
		tag, err := r.clients.GitReposClient.CreateAnnotatedTag(ctx, git.CreateAnnotatedTagArgs{
			Project:      converter.String(projectID),
			RepositoryId: converter.String(repoID),
			TagObject:    gitTagExpandAnnotated(name, target, annotated),
		})
		if err != nil {
			resp.Diagnostics.AddError("Error creating annotated tag", fmt.Sprintf("Creating annotated tag %q: %v", name, err))
			return
		}
		if tag == nil || tag.ObjectId == nil || *tag.ObjectId == "" {
			resp.Diagnostics.AddError("Error creating annotated tag", fmt.Sprintf("The service returned no object id for annotated tag %q", name))
			return
		}
		snap.ObjectID = *tag.ObjectId
		snap.Annotated = tag
	}

	// Creating an annotated tag creates refs/tags/<name> as well (a second ref update fails with staleOldObjectId);
	// only a lightweight tag needs the ref written here.
	if plan.AnnotatedTag.IsNull() {
		if err := updateRefsFramework(r.clients, git.UpdateRefsArgs{
			RefUpdates: &[]git.GitRefUpdate{{
				Name:        converter.String(REF_TAG_PREFIX + name),
				NewObjectId: converter.String(snap.ObjectID),
				OldObjectId: converter.String(gitTagZeroObjectID),
			}},
			RepositoryId: converter.String(repoID),
		}); err != nil {
			resp.Diagnostics.AddError("Error creating tag", fmt.Sprintf("Creating tag %q: %v", name, err))
			return
		}
	}

	plan.ID = types.StringValue(gitTagID(repoID, name))
	plan.AnnotatedTag, plan.ObjectID, plan.PeeledObjectID, plan.TaggedDate = gitTagFlattenInto(snap, gitTagMessageOf(plan.AnnotatedTag))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// gitTagExpandAnnotated builds the annotated tag object to create.
func gitTagExpandAnnotated(name, target string, a gitTagAnnotatedModel) *git.GitAnnotatedTag {
	commit := git.GitObjectTypeValues.Commit
	tag := &git.GitAnnotatedTag{
		Name:         converter.String(name),
		Message:      converter.String(a.Message.ValueString()),
		TaggedObject: &git.GitObject{ObjectId: converter.String(target), ObjectType: &commit},
	}
	taggerName, taggerEmail := a.TaggerName, a.TaggerEmail
	hasName := !taggerName.IsNull() && !taggerName.IsUnknown()
	hasEmail := !taggerEmail.IsNull() && !taggerEmail.IsUnknown()
	if hasName || hasEmail {
		tag.TaggedBy = &git.GitUserDate{}
		if hasName {
			tag.TaggedBy.Name = converter.String(taggerName.ValueString())
		}
		if hasEmail {
			tag.TaggedBy.Email = converter.String(taggerEmail.ValueString())
		}
	}
	return tag
}

// ---------- Read -------------------------------------------------------------

func (r *gitRepositoryTagResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state gitRepositoryTagModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	repoID, name, err := gitTagParseID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error parsing resource ID", err.Error())
		return
	}

	snap, err := gitTagLookup(r.clients, repoID, name)
	if err != nil {
		if errors.Is(err, gitTagNotFound) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading tag", fmt.Sprintf("Reading tag %q: %v", name, err))
		return
	}

	state.RepositoryID = types.StringValue(repoID)
	state.Name = types.StringValue(name)
	state.TargetCommitID = types.StringValue(snap.PeeledObjectID)
	state.AnnotatedTag, state.ObjectID, state.PeeledObjectID, state.TaggedDate = gitTagFlattenInto(snap, gitTagMessageOf(state.AnnotatedTag))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ---------- Update -----------------------------------------------------------

// Update is not supported: every argument forces replacement, so Terraform never calls it.
func (r *gitRepositoryTagResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Update not supported",
		"betterado_git_repository_tag does not support in-place updates; all attributes require replacement.")
}

// ---------- Delete -----------------------------------------------------------

// Delete removes the tag ref. The annotated tag object, if any, stays in the repository.
func (r *gitRepositoryTagResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state gitRepositoryTagModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	repoID, name, err := gitTagParseID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error parsing resource ID", err.Error())
		return
	}

	snap, err := gitTagLookup(r.clients, repoID, name)
	if err != nil {
		if errors.Is(err, gitTagNotFound) {
			return
		}
		resp.Diagnostics.AddError("Error getting tag for delete", fmt.Sprintf("Reading tag %q: %v", name, err))
		return
	}

	if err := updateRefsFramework(r.clients, git.UpdateRefsArgs{
		RefUpdates: &[]git.GitRefUpdate{{
			Name:        converter.String(REF_TAG_PREFIX + name),
			OldObjectId: converter.String(snap.ObjectID),
			NewObjectId: converter.String(gitTagZeroObjectID),
		}},
		RepositoryId: converter.String(repoID),
	}); err != nil {
		resp.Diagnostics.AddError("Error deleting tag", fmt.Sprintf("Deleting tag %q: %v", name, err))
	}
}

// ---------- ImportState ------------------------------------------------------

// ImportState takes "<repository_id>:<tag_name>"; the Read that follows fills every other attribute.
func (r *gitRepositoryTagResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	repoID, name, err := gitTagParseID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected format '<repository_id>:<tag_name>', got: %q. Error: %v", req.ID, err))
		return
	}
	state := gitRepositoryTagModel{
		ID:             types.StringValue(gitTagID(repoID, name)),
		RepositoryID:   types.StringValue(repoID),
		Name:           types.StringValue(name),
		TargetCommitID: types.StringNull(),
		AnnotatedTag:   types.ObjectNull(gitTagAnnotatedAttrTypes),
		ObjectID:       types.StringNull(),
		PeeledObjectID: types.StringNull(),
		TaggedDate:     types.StringNull(),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
