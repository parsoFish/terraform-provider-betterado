package git

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/tfhelper"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = &gitRepositoryBranchResource{}
	_ resource.ResourceWithConfigure   = &gitRepositoryBranchResource{}
	_ resource.ResourceWithImportState = &gitRepositoryBranchResource{}
)

// NewGitRepositoryBranchResource is the factory function registered with the framework provider.
func NewGitRepositoryBranchResource() resource.Resource {
	return &gitRepositoryBranchResource{}
}

// gitRepositoryBranchResource implements resource.Resource for betterado_git_repository_branch.
type gitRepositoryBranchResource struct {
	clients *client.AggregatedClient
}

// gitRepositoryBranchModel is the Terraform state model.
type gitRepositoryBranchModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	RepositoryID types.String `tfsdk:"repository_id"`
	RefBranch    types.String `tfsdk:"ref_branch"`
	RefTag       types.String `tfsdk:"ref_tag"`
	RefCommitID  types.String `tfsdk:"ref_commit_id"`
	LastCommitID types.String `tfsdk:"last_commit_id"`

	IsLocked            types.Bool   `tfsdk:"is_locked"`
	LockedBy            types.String `tfsdk:"locked_by"`
	Creator             types.String `tfsdk:"creator"`
	Statuses            types.List   `tfsdk:"statuses"`
	LastCommitComment   types.String `tfsdk:"last_commit_comment"`
	LastCommitAuthor    types.Object `tfsdk:"last_commit_author"`
	LastCommitCommitter types.Object `tfsdk:"last_commit_committer"`
}

// ---------- Metadata / Schema ------------------------------------------------

func (r *gitRepositoryBranchResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_repository_branch"
}

func (r *gitRepositoryBranchResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	refPaths := func(self string) []path.Expression {
		out := []path.Expression{}
		for _, p := range []string{"ref_branch", "ref_tag", "ref_commit_id"} {
			if p != self {
				out = append(out, path.MatchRoot(p))
			}
		}
		return out
	}
	resp.Schema = schema.Schema{
		Description: "Manages a Git repository branch in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					gitStateString(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the branch (short format, without refs/heads/ prefix).",
				PlanModifiers: []planmodifier.String{
					gitRequiresReplace(),
				},
				Validators: []validator.String{
					gitBranchShortName(),
				},
			},
			"repository_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the Git repository.",
				PlanModifiers: []planmodifier.String{
					gitRequiresReplace(),
				},
			},
			"ref_branch": schema.StringAttribute{
				Optional:    true,
				Description: "The branch name to branch from (mutually exclusive with ref_tag and ref_commit_id). Only used when the branch is created; a branch brought under management with `terraform import` has none stored, and setting it afterwards records it without touching the branch.",
				PlanModifiers: []planmodifier.String{
					gitRequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.ConflictsWith(refPaths("ref_branch")...),
				},
			},
			"ref_tag": schema.StringAttribute{
				Optional:    true,
				Description: "The tag name to branch from (mutually exclusive with ref_branch and ref_commit_id). Only used when the branch is created.",
				PlanModifiers: []planmodifier.String{
					gitRequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.ConflictsWith(refPaths("ref_tag")...),
				},
			},
			"ref_commit_id": schema.StringAttribute{
				Optional:    true,
				Description: "The commit ID to branch from (mutually exclusive with ref_branch and ref_tag): the 40 character SHA-1. Only used when the branch is created.",
				PlanModifiers: []planmodifier.String{
					gitRequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.ConflictsWith(refPaths("ref_commit_id")...),
					gitBranchCommitID(),
				},
			},
			"last_commit_id": schema.StringAttribute{
				Computed:    true,
				Description: "The commit ID of the last commit on this branch.",
				PlanModifiers: []planmodifier.String{
					gitStateString(),
				},
			},
			"is_locked": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     gitDefaultBool(false),
				Description: "Whether the branch is locked against pushes. Defaults to false. A locked branch is unlocked before it is deleted. Changing the lock needs the Force push permission.",
			},
			"locked_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that locked the branch; empty when the branch is not locked.",
			},
			"creator": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that created the branch.",
				PlanModifiers: []planmodifier.String{
					gitStateString(),
				},
			},
			"last_commit_comment": schema.StringAttribute{
				Computed:    true,
				Description: "The message of the last commit on this branch.",
				PlanModifiers: []planmodifier.String{
					gitStateString(),
				},
			},
			"last_commit_author": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The author of the last commit on this branch.",
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.UseStateForUnknown(),
				},
				Attributes: map[string]schema.Attribute{
					"name":  schema.StringAttribute{Computed: true, Description: "The name of the user."},
					"email": schema.StringAttribute{Computed: true, Description: "The e-mail address of the user."},
					"date":  schema.StringAttribute{Computed: true, Description: "The date and time of the operation (RFC 3339)."},
				},
			},
			"last_commit_committer": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The committer of the last commit on this branch.",
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.UseStateForUnknown(),
				},
				Attributes: map[string]schema.Attribute{
					"name":  schema.StringAttribute{Computed: true, Description: "The name of the user."},
					"email": schema.StringAttribute{Computed: true, Description: "The e-mail address of the user."},
					"date":  schema.StringAttribute{Computed: true, Description: "The date and time of the operation (RFC 3339)."},
				},
			},
			"statuses": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The latest commit statuses posted against the tip of the branch.",
				PlanModifiers: []planmodifier.List{
					listplanmodifier.UseStateForUnknown(),
				},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"context_name":  schema.StringAttribute{Computed: true, Description: "The name of the status context."},
						"context_genre": schema.StringAttribute{Computed: true, Description: "The genre of the status context, typically the tool that posted it."},
						"state":         schema.StringAttribute{Computed: true, Description: "The state of the status (notSet, pending, succeeded, failed, error, notApplicable)."},
						"description":   schema.StringAttribute{Computed: true, Description: "The description of the status."},
						"target_url":    schema.StringAttribute{Computed: true, Description: "The URL with the details of the status."},
						"created_by":    schema.StringAttribute{Computed: true, Description: "The display name of the identity that posted the status."},
						"creation_date": schema.StringAttribute{Computed: true, Description: "When the status was created (RFC 3339)."},
						"updated_date":  schema.StringAttribute{Computed: true, Description: "When the status was last updated (RFC 3339)."},
					},
				},
			},
		},
	}
}

// ---------- Configure --------------------------------------------------------

func (r *gitRepositoryBranchResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *gitRepositoryBranchResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan gitRepositoryBranchModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Validate mutual exclusion of ref_* attributes (plan-time validators skip unknown values).
	if err := validateRefMutualExclusion(plan); err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}

	branchName := plan.Name.ValueString()
	if strings.HasPrefix(branchName, REF_BRANCH_PREFIX) {
		resp.Diagnostics.AddError("Invalid branch name",
			fmt.Sprintf("Branch name must be in short format without refs/heads/ prefix, got: %q", branchName))
		return
	}

	repoID := plan.RepositoryID.ValueString()

	newObjectID, err := r.resolveRefToCommitID(ctx, repoID, plan)
	if err != nil {
		resp.Diagnostics.AddError("Error resolving ref", err.Error())
		return
	}

	if err := updateRefsFramework(ctx, r.clients, git.UpdateRefsArgs{
		RefUpdates: &[]git.GitRefUpdate{{
			Name:        converter.String(REF_BRANCH_PREFIX + branchName),
			NewObjectId: &newObjectID,
			OldObjectId: converter.String(gitBranchZeroObjectID),
		}},
		RepositoryId: converter.String(repoID),
	}); err != nil {
		resp.Diagnostics.AddError("Error creating branch", fmt.Sprintf("Creating branch %q: %v", branchName, err))
		return
	}

	wantLocked := plan.IsLocked.ValueBool()
	if wantLocked {
		if err := gitBranchSetLock(ctx, r.clients, repoID, branchName, true); err != nil {
			detail := fmt.Sprintf("%v. The new branch was removed again.", err)
			if rbErr := r.removeBranch(ctx, repoID, branchName, newObjectID); rbErr != nil {
				detail = fmt.Sprintf("%v. Removing the new branch again also failed, delete it by hand: %v", err, rbErr)
			}
			resp.Diagnostics.AddError("Error locking branch after create", detail)
			return
		}
	}

	// The service can serve the branch a moment late, or without the lock just written:
	// wait until it reflects both before building the state from it.
	obs, err := gitBranchWaitFor(ctx, r.clients, repoID, branchName, func(o gitBranchObservation) bool {
		return o.CommitID == newObjectID && o.IsLocked == wantLocked
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading branch after create", err.Error())
		return
	}

	plan.ID = types.StringValue(fmt.Sprintf("%s:%s", repoID, branchName))
	applyObservation(&plan, obs)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ---------- Read -------------------------------------------------------------

func (r *gitRepositoryBranchResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state gitRepositoryBranchModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	repoID, branchName, err := tfhelper.ParseGitRepoBranchID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error parsing resource ID", err.Error())
		return
	}

	if strings.HasPrefix(branchName, REF_BRANCH_PREFIX) {
		resp.Diagnostics.AddError("Invalid branch name in state",
			fmt.Sprintf("Branch name must be in short format without refs/heads/ prefix, got: %q", branchName))
		return
	}

	obs, err := gitBranchObserve(ctx, r.clients, repoID, branchName)
	if err != nil {
		if gitBranchIsGone(err, repoID, branchName) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading branch", fmt.Sprintf("Reading branch %q: %v", branchName, err))
		return
	}

	state.Name = types.StringValue(branchName)
	state.RepositoryID = types.StringValue(repoID)
	applyObservation(&state, obs)

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ---------- Update -----------------------------------------------------------

// Update changes the lock. Every other attribute is either replaced (name, repository_id,
// and a ref_* that changes between two values) or only recorded: a ref_* that was never
// stored (the branch was imported) is adopted into the state without touching the branch,
// so the plan after an import is an update that does nothing on the service.
func (r *gitRepositoryBranchResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state gitRepositoryBranchModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	repoID, branchName, err := tfhelper.ParseGitRepoBranchID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error parsing resource ID", err.Error())
		return
	}

	// Everything the service computes stays as stored: the plan carried it forward.
	next := state
	next.RefBranch, next.RefTag, next.RefCommitID = plan.RefBranch, plan.RefTag, plan.RefCommitID
	next.IsLocked = plan.IsLocked

	if plan.IsLocked.ValueBool() != state.IsLocked.ValueBool() {
		wantLocked := plan.IsLocked.ValueBool()
		if err := gitBranchSetLock(ctx, r.clients, repoID, branchName, wantLocked); err != nil {
			resp.Diagnostics.AddError("Error changing the lock of the branch", err.Error())
			return
		}
		obs, err := gitBranchWaitFor(ctx, r.clients, repoID, branchName, func(o gitBranchObservation) bool {
			return o.IsLocked == wantLocked
		})
		if err != nil {
			resp.Diagnostics.AddError("Error reading branch after the lock change", err.Error())
			return
		}
		next.LockedBy = types.StringValue(obs.LockedBy)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
}

// ---------- Delete -----------------------------------------------------------

func (r *gitRepositoryBranchResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state gitRepositoryBranchModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	repoID, branchName, err := tfhelper.ParseGitRepoBranchID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error parsing resource ID", err.Error())
		return
	}

	if strings.HasPrefix(branchName, REF_BRANCH_PREFIX) {
		resp.Diagnostics.AddError("Invalid branch name in state",
			fmt.Sprintf("Branch name must be in short format without refs/heads/ prefix, got: %q", branchName))
		return
	}

	obs, err := gitBranchObserve(ctx, r.clients, repoID, branchName)
	if err != nil {
		if gitBranchIsGone(err, repoID, branchName) {
			return
		}
		resp.Diagnostics.AddError("Error getting branch for delete", fmt.Sprintf("Getting latest commit of %q: %v", branchName, err))
		return
	}

	// A locked ref cannot be deleted: unlock it first.
	if obs.IsLocked {
		if err := gitBranchSetLock(ctx, r.clients, repoID, branchName, false); err != nil {
			resp.Diagnostics.AddError("Error unlocking branch for delete", err.Error())
			return
		}
		if _, err := gitBranchWaitFor(ctx, r.clients, repoID, branchName, func(o gitBranchObservation) bool {
			return !o.IsLocked
		}); err != nil {
			resp.Diagnostics.AddError("Error reading branch after unlocking it for delete", err.Error())
			return
		}
	}

	if err := r.removeBranch(ctx, repoID, branchName, obs.CommitID); err != nil {
		resp.Diagnostics.AddError("Error deleting branch", fmt.Sprintf("Deleting branch %q: %v", branchName, err))
		return
	}
}

// removeBranch deletes the ref of a branch that sits at commitID.
func (r *gitRepositoryBranchResource) removeBranch(ctx context.Context, repoID, branchName, commitID string) error {
	return updateRefsFramework(ctx, r.clients, git.UpdateRefsArgs{
		RefUpdates: &[]git.GitRefUpdate{{
			Name:        converter.String(REF_BRANCH_PREFIX + branchName),
			OldObjectId: converter.String(commitID),
			NewObjectId: converter.String(gitBranchZeroObjectID),
		}},
		RepositoryId: converter.String(repoID),
	})
}

// ---------- ImportState ------------------------------------------------------

func (r *gitRepositoryBranchResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Import ID format: "<repository_id>:<branch_name>"
	repoID, branchName, err := tfhelper.ParseGitRepoBranchID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected format '<repository_id>:<branch_name>', got: %q. Error: %v", req.ID, err))
		return
	}

	// The computed attributes are filled by the Read that follows the import.
	state := gitRepositoryBranchModel{
		ID:                  types.StringValue(req.ID),
		Name:                types.StringValue(branchName),
		RepositoryID:        types.StringValue(repoID),
		RefBranch:           types.StringNull(),
		RefTag:              types.StringNull(),
		RefCommitID:         types.StringNull(),
		LastCommitID:        types.StringNull(),
		IsLocked:            types.BoolNull(),
		LockedBy:            types.StringNull(),
		Creator:             types.StringNull(),
		Statuses:            types.ListNull(types.ObjectType{AttrTypes: gitBranchStatusAttrTypes}),
		LastCommitComment:   types.StringNull(),
		LastCommitAuthor:    types.ObjectNull(gitBranchUserAttrTypes),
		LastCommitCommitter: types.ObjectNull(gitBranchUserAttrTypes),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ---------- Helpers ----------------------------------------------------------

// applyObservation stores what the service reports about the branch into the model.
func applyObservation(m *gitRepositoryBranchModel, obs gitBranchObservation) {
	m.LastCommitID = types.StringValue(obs.CommitID)
	m.LastCommitComment = types.StringValue(obs.Comment)
	m.LastCommitAuthor = obs.Author
	m.LastCommitCommitter = obs.Committer
	m.IsLocked = types.BoolValue(obs.IsLocked)
	m.LockedBy = types.StringValue(obs.LockedBy)
	m.Creator = types.StringValue(obs.Creator)
	m.Statuses = obs.Statuses
}

// validateRefMutualExclusion ensures at most one of ref_branch, ref_tag, ref_commit_id is set.
func validateRefMutualExclusion(m gitRepositoryBranchModel) error {
	count := 0
	if !m.RefBranch.IsNull() && !m.RefBranch.IsUnknown() && m.RefBranch.ValueString() != "" {
		count++
	}
	if !m.RefTag.IsNull() && !m.RefTag.IsUnknown() && m.RefTag.ValueString() != "" {
		count++
	}
	if !m.RefCommitID.IsNull() && !m.RefCommitID.IsUnknown() && m.RefCommitID.ValueString() != "" {
		count++
	}
	if count > 1 {
		return fmt.Errorf("only one of ref_branch, ref_tag, or ref_commit_id may be specified")
	}
	return nil
}

// resolveRefToCommitID resolves whichever ref_* attribute is set to a commit ID.
func (r *gitRepositoryBranchResource) resolveRefToCommitID(ctx context.Context, repoID string, m gitRepositoryBranchModel) (string, error) {
	// ref_commit_id is already a commit ID — use directly.
	if !m.RefCommitID.IsNull() && !m.RefCommitID.IsUnknown() && m.RefCommitID.ValueString() != "" {
		return m.RefCommitID.ValueString(), nil
	}

	var refSpec string
	switch {
	case !m.RefBranch.IsNull() && !m.RefBranch.IsUnknown() && m.RefBranch.ValueString() != "":
		refSpec = withPrefix(REF_BRANCH_PREFIX, m.RefBranch.ValueString())
	case !m.RefTag.IsNull() && !m.RefTag.IsUnknown() && m.RefTag.ValueString() != "":
		refSpec = withPrefix(REF_TAG_PREFIX, m.RefTag.ValueString())
	default:
		return "", fmt.Errorf("one of ref_branch, ref_tag, or ref_commit_id must be specified")
	}

	filter := strings.TrimPrefix(refSpec, "refs/")
	gotRefs, err := r.clients.GitReposClient.GetRefs(ctx, git.GetRefsArgs{
		RepositoryId: converter.String(repoID),
		Filter:       converter.String(filter),
		Top:          converter.Int(1),
		PeelTags:     converter.Bool(true),
	})
	if err != nil {
		return "", fmt.Errorf("getting refs matching %q: %w", filter, err)
	}
	if len(gotRefs.Value) == 0 {
		return "", fmt.Errorf("No refs found that match ref %q.", refSpec)
	}

	gotRef := gotRefs.Value[0]
	if gotRef.Name == nil {
		return "", fmt.Errorf("got unexpected GetRefs response, a ref without a name was returned")
	}
	// Require complete match to avoid prefix collisions.
	if *gotRef.Name != refSpec {
		return "", fmt.Errorf("ref %q not found, closest match is %q", filter, *gotRef.Name)
	}

	switch {
	case gotRef.PeeledObjectId != nil:
		return *gotRef.PeeledObjectId, nil
	case gotRef.ObjectId != nil:
		return *gotRef.ObjectId, nil
	default:
		return "", fmt.Errorf("GetRefs response doesn't have a valid commit id")
	}
}

// updateRefsFramework updates the refs of a repository and returns the first failed result as an error.
func updateRefsFramework(ctx context.Context, clients *client.AggregatedClient, args git.UpdateRefsArgs) error {
	updateRefResults, err := clients.GitReposClient.UpdateRefs(ctx, args)
	if err != nil {
		return fmt.Errorf("updating refs: %w", err)
	}
	for _, refUpdate := range *updateRefResults {
		if !*refUpdate.Success {
			return fmt.Errorf("Update refs failed. Update Status: %s", *refUpdate.UpdateStatus)
		}
	}
	return nil
}
