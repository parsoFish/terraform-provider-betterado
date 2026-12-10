package git

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                   = &gitPullRequestResource{}
	_ resource.ResourceWithConfigure      = &gitPullRequestResource{}
	_ resource.ResourceWithImportState    = &gitPullRequestResource{}
	_ resource.ResourceWithValidateConfig = &gitPullRequestResource{}
)

// NewGitPullRequestResource is the factory function registered with the framework provider.
func NewGitPullRequestResource() resource.Resource {
	r := &gitPullRequestResource{
		pollInterval:  gitPullRequestPollInterval,
		mergeTimeout:  gitPullRequestMergeTimeout,
		notSetGrace:   gitPullRequestNotSetGrace,
		settleTimeout: gitPullRequestSettleTimeout,
	}
	r.currentIdentityID = func(ctx context.Context) (string, error) {
		return gitPullRequestCurrentIdentityID(ctx, r.clients)
	}
	return r
}

// gitPullRequestResource implements resource.Resource for betterado_git_pull_request.
type gitPullRequestResource struct {
	clients           *client.AggregatedClient
	currentIdentityID func(ctx context.Context) (string, error)
	pollInterval      time.Duration
	mergeTimeout      time.Duration
	notSetGrace       time.Duration
	settleTimeout     time.Duration
}

func (r *gitPullRequestResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_pull_request"
}

func (r *gitPullRequestResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	clients, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.clients = clients
}

// ValidateConfig rejects combinations the service ignores or refuses.
func (r *gitPullRequestResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg gitPullRequestModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if cfg.AutoComplete.ValueBool() && gitPullRequestKnown(cfg.Status) && cfg.Status.ValueString() != gitPullRequestStatusActive {
		resp.Diagnostics.AddAttributeError(path.Root("auto_complete"), "Invalid configuration",
			"auto_complete can only be enabled on an active pull request.")
	}

	if gitPullRequestKnown(cfg.Properties) {
		for key := range cfg.Properties.Elements() {
			if strings.HasPrefix(key, gitPullRequestSystemPropertyPrefix) {
				resp.Diagnostics.AddAttributeError(path.Root("properties").AtMapKey(key), "Invalid configuration",
					fmt.Sprintf("The property key %q is reserved: the service keeps the keys that start with %q itself.", key, gitPullRequestSystemPropertyPrefix))
			}
		}
	}

	if !gitPullRequestKnown(cfg.CompletionOptions) {
		return
	}
	var opts gitPullRequestCompletionModel
	resp.Diagnostics.Append(cfg.CompletionOptions.As(ctx, &opts, basetypes.ObjectAsOptions{})...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The service stores the reason only when the policies are bypassed.
	if gitPullRequestKnown(opts.BypassReason) && opts.BypassReason.ValueString() != "" &&
		!opts.BypassPolicy.IsUnknown() && !opts.BypassPolicy.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root("completion_options").AtName("bypass_reason"), "Invalid configuration",
			"bypass_reason requires completion_options.bypass_policy = true: the service stores a reason only when policies are bypassed.")
	}
}

// ---------- Create -----------------------------------------------------------

func (r *gitPullRequestResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan gitPullRequestModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	toCreate := &git.GitPullRequest{
		SourceRefName: converter.String(gitPullRequestRefName(plan.SourceBranch.ValueString())),
		TargetRefName: converter.String(gitPullRequestRefName(plan.TargetBranch.ValueString())),
		Title:         converter.String(plan.Title.ValueString()),
		IsDraft:       converter.Bool(plan.IsDraft.ValueBool()),
	}
	if gitPullRequestKnown(plan.Description) {
		toCreate.Description = converter.String(plan.Description.ValueString())
	}
	if gitPullRequestKnown(plan.SourceRepositoryID) {
		forkRepo, err := gitPullRequestRepositoryRef(plan.SourceRepositoryID.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("source_repository_id"), "Invalid source repository", err.Error())
			return
		}
		toCreate.ForkSource = &git.GitForkRef{Repository: forkRepo}
	}
	mergeOptions, diags := expandGitPullRequestMergeOptions(ctx, plan.MergeOptions)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	toCreate.MergeOptions = mergeOptions
	created, err := r.clients.GitReposClient.CreatePullRequest(ctx, git.CreatePullRequestArgs{
		GitPullRequestToCreate: toCreate,
		RepositoryId:           converter.String(plan.RepositoryID.ValueString()),
		Project:                converter.String(plan.ProjectID.ValueString()),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating pull request", err.Error())
		return
	}
	if created == nil || created.PullRequestId == nil {
		resp.Diagnostics.AddError("Error creating pull request", "the service returned no pull request ID")
		return
	}

	// What exists now is what the create returned. It is stored at once: when a later step fails the
	// pull request is tracked (and replaced or abandoned) instead of left behind.
	unwritten := plan
	unwritten.CompletionOptions = types.ObjectUnknown(gitPullRequestCompletionAttrTypes)
	unwritten.Labels = types.SetUnknown(types.StringType)
	unwritten.Properties = types.MapUnknown(types.StringType)
	unwritten.WorkItemIDs = types.SetUnknown(types.Int64Type)
	base, diags := flattenGitPullRequest(ctx, unwritten, created, true)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &base)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ref := gitPullRequestRef{project: plan.ProjectID.ValueString(), repo: plan.RepositoryID.ValueString(), id: *created.PullRequestId}

	// The merge runs asynchronously; wait for it so the merge fields are filled in.
	current, settled, err := r.waitForMerge(ctx, ref)
	if err != nil {
		resp.Diagnostics.AddError("Error waiting for the pull request merge", err.Error())
		return
	}
	if !settled {
		resp.Diagnostics.AddWarning("Pull request merge not finished",
			fmt.Sprintf("The merge of pull request %s had not finished after %s; last_merge_commit_id and commit_ids fill in on the next refresh.", ref, r.mergeTimeout))
	}

	state, diags := r.applyChanges(ctx, ref, base, plan, current)
	resp.Diagnostics.Append(diags...)
	if state != nil {
		resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	}
}

// ---------- Read -------------------------------------------------------------

func (r *gitPullRequestResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state gitPullRequestModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ref, err := gitPullRequestRefFromModel(state)
	if err != nil {
		resp.Diagnostics.AddError("Error reading pull request", err.Error())
		return
	}
	pr, err := r.getPullRequest(ctx, ref)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading pull request", fmt.Sprintf("Reading pull request %s: %v", ref, err))
		return
	}

	props, err := r.attachPullRequestParts(ctx, ref, pr)
	if err != nil {
		resp.Diagnostics.AddError("Error reading pull request", err.Error())
		return
	}
	next, diags := flattenGitPullRequest(ctx, state, pr, false)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	next.Properties = gitPullRequestPropertyValue(props)
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
}

// ---------- Update -----------------------------------------------------------

func (r *gitPullRequestResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state gitPullRequestModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ref, err := gitPullRequestRefFromModel(state)
	if err != nil {
		resp.Diagnostics.AddError("Error updating pull request", err.Error())
		return
	}
	next, diags := r.applyChanges(ctx, ref, state, plan, nil)
	resp.Diagnostics.Append(diags...)
	if next != nil {
		resp.Diagnostics.Append(resp.State.Set(ctx, next)...)
	}
}

// ---------- Delete -----------------------------------------------------------

// Delete abandons the pull request: the service cannot delete one.
func (r *gitPullRequestResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state gitPullRequestModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ref, err := gitPullRequestRefFromModel(state)
	if err != nil {
		resp.Diagnostics.AddError("Error deleting pull request", err.Error())
		return
	}
	pr, err := r.getPullRequest(ctx, ref)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error deleting pull request", fmt.Sprintf("Reading pull request %s: %v", ref, err))
		return
	}
	if pr.Status != nil && *pr.Status != git.PullRequestStatusValues.Active {
		return // abandoned or completed already: nothing left to close
	}

	abandoned := git.PullRequestStatusValues.Abandoned
	if _, err := r.updatePullRequest(ctx, ref, &git.GitPullRequest{Status: &abandoned}); err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error abandoning pull request", fmt.Sprintf("Abandoning pull request %s: %v", ref, err))
	}
}

// ---------- ImportState ------------------------------------------------------

func (r *gitPullRequestResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	repo, idText, ok := strings.Cut(req.ID, "/")
	prID, err := strconv.Atoi(idText)
	if !ok || repo == "" || err != nil || prID <= 0 {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected format '<repository_id>/<pull_request_id>', got: %q", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("repository_id"), repo)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("pull_request_id"), int64(prID))...)
}

// ---------- Write path -------------------------------------------------------

func gitPullRequestRefFromModel(m gitPullRequestModel) (gitPullRequestRef, error) {
	if !gitPullRequestKnown(m.RepositoryID) || !gitPullRequestKnown(m.PullRequestID) {
		return gitPullRequestRef{}, fmt.Errorf("the state has no repository_id or pull_request_id")
	}
	ref := gitPullRequestRef{repo: m.RepositoryID.ValueString(), id: int(m.PullRequestID.ValueInt64())}
	if gitPullRequestKnown(m.ProjectID) {
		ref.project = m.ProjectID.ValueString()
	}
	return ref, nil
}

func (r *gitPullRequestResource) updatePullRequest(ctx context.Context, ref gitPullRequestRef, body *git.GitPullRequest) (*git.GitPullRequest, error) {
	args := git.UpdatePullRequestArgs{
		GitPullRequestToUpdate: body,
		RepositoryId:           converter.String(ref.repo),
		PullRequestId:          converter.Int(ref.id),
	}
	if ref.project != "" {
		args.Project = converter.String(ref.project)
	}
	return r.clients.GitReposClient.UpdatePullRequest(ctx, args)
}

// buildPatch is the update that turns the pull request as stored into the planned one; nil when
// they do not differ.
func (r *gitPullRequestResource) buildPatch(ctx context.Context, stored, plan gitPullRequestModel) (*git.GitPullRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	body := &git.GitPullRequest{}
	changed := false

	if gitPullRequestKnown(plan.Title) && plan.Title.ValueString() != stored.Title.ValueString() {
		body.Title, changed = converter.String(plan.Title.ValueString()), true
	}
	if plan.Description.ValueString() != stored.Description.ValueString() && !plan.Description.IsUnknown() {
		body.Description, changed = converter.String(plan.Description.ValueString()), true
	}
	if gitPullRequestKnown(plan.IsDraft) && plan.IsDraft.ValueBool() != stored.IsDraft.ValueBool() {
		body.IsDraft, changed = converter.Bool(plan.IsDraft.ValueBool()), true
	}
	if gitPullRequestKnown(plan.Status) && plan.Status.ValueString() != stored.Status.ValueString() {
		status := git.PullRequestStatus(plan.Status.ValueString())
		body.Status, changed = &status, true
	}
	if gitPullRequestKnown(plan.AutoComplete) && plan.AutoComplete.ValueBool() != stored.AutoComplete.ValueBool() {
		identityID := ""
		if plan.AutoComplete.ValueBool() {
			id, err := r.currentIdentityID(ctx)
			if err != nil {
				diags.AddError("Error enabling auto-complete", err.Error())
				return nil, diags
			}
			identityID = id
		}
		body.AutoCompleteSetBy, changed = gitPullRequestAutoCompleteBy(identityID), true
	}
	options, optionsChanged, d := gitPullRequestCompletionChanged(ctx, plan.CompletionOptions, stored.CompletionOptions)
	diags.Append(d...)
	if optionsChanged {
		body.CompletionOptions, changed = options, true
	}
	if gitPullRequestKnown(plan.TargetBranch) && !gitPullRequestSameBranch(plan.TargetBranch.ValueString(), stored.TargetBranch.ValueString()) {
		body.TargetRefName, changed = converter.String(gitPullRequestRefName(plan.TargetBranch.ValueString())), true
	}
	mergeOptions, mergeChanged, d := gitPullRequestMergeOptionsChanged(ctx, plan.MergeOptions, stored.MergeOptions)
	diags.Append(d...)
	if mergeChanged {
		body.MergeOptions, changed = mergeOptions, true
	}
	if !changed {
		return nil, diags
	}
	return body, diags
}

// applyChanges writes the difference between stored and plan, then returns the state that results.
// current is the pull request as last read, when the caller has just read it. The state is built from
// what the writes returned; the service can still answer a read with the earlier object for a moment
// after a write, so a response that does not show the change is read again until it does.
func (r *gitPullRequestResource) applyChanges(
	ctx context.Context, ref gitPullRequestRef, stored, plan gitPullRequestModel, current *git.GitPullRequest,
) (*gitPullRequestModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	body, d := r.buildPatch(ctx, stored, plan)
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags
	}

	// Labels have routes of their own and are written first, while the pull request is still open.
	wantLabels, d := gitPullRequestLabelNames(ctx, plan.Labels)
	diags.Append(d...)
	haveLabels, d := gitPullRequestLabelNames(ctx, stored.Labels)
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags
	}
	labelsKnown := gitPullRequestKnown(plan.Labels)
	if labelsKnown {
		if err := r.syncLabels(ctx, ref, haveLabels, wantLabels); err != nil {
			diags.AddError("Error writing pull request labels", err.Error())
			return nil, diags
		}
	}

	// Properties have a route of their own as well.
	wantProps, d := gitPullRequestPropertyMap(ctx, plan.Properties)
	diags.Append(d...)
	haveProps, d := gitPullRequestPropertyMap(ctx, stored.Properties)
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags
	}
	propertiesKnown := gitPullRequestKnown(plan.Properties)
	if propertiesKnown {
		if err := r.syncProperties(ctx, ref, haveProps, wantProps); err != nil {
			diags.AddError("Error writing pull request properties", err.Error())
			return nil, diags
		}
	}

	// So do the links to work items: they are relations of the work items, not part of the update.
	if err := r.syncWorkItemLinks(ctx, ref, stored, plan); err != nil {
		diags.AddError("Error linking work items", err.Error())
		return nil, diags
	}

	written := current
	if body != nil {
		if body.Status != nil && *body.Status == git.PullRequestStatusValues.Completed {
			if err := r.prepareCompletion(ctx, ref, body); err != nil {
				diags.AddError("Error completing pull request", err.Error())
				return nil, diags
			}
		}
		response, err := r.updatePullRequest(ctx, ref, body)
		if err != nil {
			diags.AddError("Error updating pull request", fmt.Sprintf("Updating pull request %s: %v", ref, err))
			return nil, diags
		}
		written = response
		if !gitPullRequestReflects(written, body) {
			polled, err := r.waitForReflect(ctx, ref, body)
			if err != nil {
				diags.AddError("Error updating pull request", err.Error())
				return nil, diags
			}
			written = polled
		}
	}
	if written == nil {
		// Nothing was written: the pull request is as stored.
		pr, err := r.getPullRequest(ctx, ref)
		if err != nil {
			diags.AddError("Error reading pull request", fmt.Sprintf("Reading pull request %s: %v", ref, err))
			return nil, diags
		}
		written = pr
	}

	next, d := flattenGitPullRequest(ctx, plan, written, true)
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags
	}
	if labelsKnown {
		next.Labels = plan.Labels
	} else if gitPullRequestKnown(stored.Labels) {
		next.Labels = stored.Labels
	}
	next, d = r.settleLinked(ctx, ref, next, plan, propertiesKnown)
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags
	}

	// The commits and the merge are not part of a write response: take them from a read. They are
	// computed, so a read that is slightly behind still holds a valid value.
	var latest *git.GitPullRequest
	var err error
	if body != nil && (body.TargetRefName != nil || body.MergeOptions != nil) {
		// A new target branch or new merge options queue a new merge: wait for it, so the merge fields
		// that are stored are the ones the next refresh reads.
		var settled bool
		if latest, settled, err = r.waitForMerge(ctx, ref); err == nil && !settled {
			diags.AddWarning("Pull request merge not finished",
				fmt.Sprintf("The merge of pull request %s had not finished after %s; the merge fields fill in on the next refresh.", ref, r.mergeTimeout))
		}
	} else {
		latest, err = r.getPullRequest(ctx, ref)
	}
	if err != nil {
		diags.AddError("Error reading pull request", fmt.Sprintf("Reading pull request %s: %v", ref, err))
		return &next, diags
	}
	next = gitPullRequestWithMergeState(next, latest)
	return &next, diags
}

// prepareCompletion adds what completing needs to the update: the source commit the merge was made
// from, which the service takes only once the merge has succeeded.
func (r *gitPullRequestResource) prepareCompletion(ctx context.Context, ref gitPullRequestRef, body *git.GitPullRequest) error {
	merged, settled, err := r.waitForMerge(ctx, ref)
	if err != nil {
		return err
	}
	if !settled || merged.MergeStatus == nil || *merged.MergeStatus != git.PullRequestAsyncStatusValues.Succeeded {
		status := "unset"
		if merged != nil && merged.MergeStatus != nil {
			status = string(*merged.MergeStatus)
		}
		detail := ""
		if merged != nil && merged.MergeFailureMessage != nil {
			detail = ": " + *merged.MergeFailureMessage
		}
		return fmt.Errorf("pull request %s cannot be completed, its merge status is %q%s", ref, status, detail)
	}
	if merged.LastMergeSourceCommit == nil || merged.LastMergeSourceCommit.CommitId == nil {
		return fmt.Errorf("pull request %s reports no merge source commit", ref)
	}
	body.LastMergeSourceCommit = &git.GitCommitRef{CommitId: merged.LastMergeSourceCommit.CommitId}
	return nil
}
