package git

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                     = &gitRepositoryResource{}
	_ resource.ResourceWithConfigure        = &gitRepositoryResource{}
	_ resource.ResourceWithImportState      = &gitRepositoryResource{}
	_ resource.ResourceWithValidateConfig   = &gitRepositoryResource{}
	_ resource.ResourceWithConfigValidators = &gitRepositoryResource{}
)

// ---- gitRepositoryResource --------------------------------------------------

type gitRepositoryResource struct {
	client *client.AggregatedClient
}

func NewGitRepositoryResource() resource.Resource {
	return &gitRepositoryResource{}
}

// ---- Configure --------------------------------------------------------------

func (r *gitRepositoryResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = c
}

// ---- ImportState ------------------------------------------------------------

func (r *gitRepositoryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.SplitN(req.ID, "/", 2)
	var state gitRepositoryModel
	if len(parts) == 2 {
		state.ProjectID = types.StringValue(parts[0])
		state.ID = types.StringValue(parts[1])
	} else {
		state.ID = types.StringValue(req.ID)
		state.ProjectID = types.StringValue("")
	}
	state.Name = types.StringUnknown()
	state.DefaultBranch = types.StringUnknown()
	state.Disabled = types.BoolUnknown()
	state.IsFork = types.BoolUnknown()
	state.RemoteURL = types.StringUnknown()
	state.Size = types.Int64Unknown()
	state.SSHURL = types.StringUnknown()
	state.URL = types.StringUnknown()
	state.WebURL = types.StringUnknown()
	state.ParentRepositoryID = types.StringNull()
	state.ProjectName = types.StringUnknown()
	state.IsInMaintenance = types.BoolUnknown()
	state.ValidRemoteURLs = types.ListUnknown(types.StringType)
	state.ParentRepository = types.ObjectUnknown(parentRepositoryAttrTypes)
	state.Initialization = types.ListValueMust(types.ObjectType{AttrTypes: initializationAttrTypes}, []attr.Value{})
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ---- Create -----------------------------------------------------------------

func (r *gitRepositoryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var plan gitRepositoryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	initMeta, diags := expandInitialization(ctx, plan.Initialization)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The password is write-only: it is in the configuration, never in the plan.
	password, diags := configPassword(ctx, req.Config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	initMeta.password = password
	if !plan.DefaultBranch.IsNull() && !plan.DefaultBranch.IsUnknown() && plan.DefaultBranch.ValueString() != "" {
		if strings.EqualFold(initMeta.initType, string(RepoInitTypeValues.Uninitialized)) {
			resp.Diagnostics.AddError("Invalid configuration",
				"Repository 'initialization.init_type = Uninitialized', there will be no branches, 'default_branch' cannot be set.")
			return
		}
	}
	projectID, err := uuid.Parse(plan.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid project_id", err.Error())
		return
	}
	createArgs := git.CreateRepositoryArgs{
		GitRepositoryToCreate: &git.GitRepositoryCreateOptions{
			Name:    converter.String(plan.Name.ValueString()),
			Project: &core.TeamProjectReference{Id: &projectID},
		},
	}
	if strings.EqualFold(initMeta.initType, string(RepoInitTypeValues.Fork)) {
		if !plan.ParentRepositoryID.IsNull() && !plan.ParentRepositoryID.IsUnknown() {
			pID := plan.ParentRepositoryID.ValueString()
			parentRepo, err := gitRepositoryRead(ctx, r.client, pID, "", "")
			if err != nil {
				resp.Diagnostics.AddError("Failed to read parent repository", fmt.Sprintf("ID: %s, Error: %+v", pID, err))
				return
			}
			createArgs.GitRepositoryToCreate.ParentRepository = &git.GitRepositoryRef{
				Id:      parentRepo.Id,
				Name:    parentRepo.Name,
				Project: parentRepo.Project,
			}
			if initMeta.sourceRef != "" {
				createArgs.SourceRef = converter.String(initMeta.sourceRef)
			}
		}
	}
	createdRepo, err := r.client.GitReposClient.CreateRepository(ctx, createArgs)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create repository", err.Error())
		return
	}
	if !plan.DefaultBranch.IsNull() && !plan.DefaultBranch.IsUnknown() && plan.DefaultBranch.ValueString() != "" {
		createdRepo.DefaultBranch = converter.String(plan.DefaultBranch.ValueString())
	}
	if err = r.initializeRepository(ctx, initMeta, createdRepo, projectID.String()); err != nil {
		resp.Diagnostics.AddError("Failed to initialize repository", err.Error())
		return
	}
	defaultBranch := ""
	if !plan.DefaultBranch.IsNull() && !plan.DefaultBranch.IsUnknown() {
		defaultBranch = plan.DefaultBranch.ValueString()
	}
	switch {
	case initMeta.sourceRef != "":
		// A fork limited to one source branch has no default branch until one is chosen.
		if err = waitForRef(ctx, r.client, createdRepo.Id.String(), initMeta.sourceRef, 10*time.Minute); err != nil {
			resp.Diagnostics.AddError("Waiting for the fork source branch", err.Error())
			return
		}
		if defaultBranch == "" {
			defaultBranch = initMeta.sourceRef
		}
	case !strings.EqualFold(initMeta.initType, string(RepoInitTypeValues.Uninitialized)):
		if err = waitForBranch(ctx, r.client, createdRepo.Name, &projectID, 10*time.Minute); err != nil {
			resp.Diagnostics.AddError("Waiting for repository branch", err.Error())
			return
		}
	}
	if defaultBranch != "" {
		createdRepo.DefaultBranch = converter.String(defaultBranch)
		if _, err = updateGitRepository(ctx, r.client, createdRepo, &projectID); err != nil {
			resp.Diagnostics.AddError("Failed to set default branch", err.Error())
			return
		}
	}
	if !plan.Disabled.IsNull() && !plan.Disabled.IsUnknown() && plan.Disabled.ValueBool() {
		if _, err = updateIsDisabledGitRepository(ctx, r.client, createdRepo.Id.String(), projectID.String(), true); err != nil {
			resp.Diagnostics.AddError("Failed to disable repository", err.Error())
			return
		}
	}
	repo, err := gitRepositoryRead(ctx, r.client, createdRepo.Id.String(), plan.Name.ValueString(), projectID.String())
	if err != nil {
		resp.Diagnostics.AddError("Failed to read repository after create", err.Error())
		return
	}
	state := flattenGitRepositoryFramework(repo, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ---- Read -------------------------------------------------------------------

func (r *gitRepositoryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var state gitRepositoryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	repo, err := gitRepositoryRead(ctx, r.client, state.ID.ValueString(), state.Name.ValueString(), state.ProjectID.ValueString())
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			tflog.Warn(ctx, fmt.Sprintf("Git repository %s not found, removing from state", state.ID.ValueString()))
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read repository",
			fmt.Sprintf("ID: %s, Error: %v", state.ID.ValueString(), err))
		return
	}
	if repo == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	newState := flattenGitRepositoryFramework(repo, state)
	newState.ID = types.StringValue(repo.Id.String())
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

// ---- Update -----------------------------------------------------------------

func (r *gitRepositoryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var plan, state gitRepositoryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	initMeta, diags := expandInitialization(ctx, plan.Initialization)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, err := uuid.Parse(plan.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid project_id", err.Error())
		return
	}
	repoID, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid repository id", err.Error())
		return
	}
	disabled := plan.Disabled.ValueBool()
	repoExist, err := gitRepositoryRead(ctx, r.client, repoID.String(), plan.Name.ValueString(), projectID.String())
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read repository", err.Error())
		return
	}
	// Enable before update: Disabled -> Enabled
	if converter.ToBool(repoExist.IsDisabled, false) && !disabled {
		repoExist, err = updateIsDisabledGitRepository(ctx, r.client, repoID.String(), projectID.String(), false)
		if err != nil {
			resp.Diagnostics.AddError("Failed to enable repository", err.Error())
			return
		}
	}
	if converter.ToBool(repoExist.IsDisabled, false) {
		resp.Diagnostics.AddError("Cannot update disabled repository",
			fmt.Sprintf("Repository %s is disabled. Enable it before updating.", repoID))
		return
	}
	// Initialize if not yet initialized
	if (repoExist.DefaultBranch == nil || *repoExist.DefaultBranch == "") &&
		(repoExist.Size == nil || *repoExist.Size == 0) {
		repo := &git.GitRepository{
			Id:            &repoID,
			Name:          converter.String(plan.Name.ValueString()),
			DefaultBranch: converter.String(plan.DefaultBranch.ValueString()),
			Project:       repoExist.Project,
		}
		if err = r.initializeRepository(ctx, initMeta, repo, projectID.String()); err != nil {
			resp.Diagnostics.AddError("Failed to initialize repository", err.Error())
			return
		}
	}
	updateRepo := &git.GitRepository{
		Id:            &repoID,
		Name:          converter.String(plan.Name.ValueString()),
		DefaultBranch: converter.String(plan.DefaultBranch.ValueString()),
	}
	if _, err = updateGitRepository(ctx, r.client, updateRepo, &projectID); err != nil {
		resp.Diagnostics.AddError("Failed to update repository", err.Error())
		return
	}
	// Disable after update: Enabled -> Disabled
	if !converter.ToBool(repoExist.IsDisabled, false) && disabled {
		if _, err = updateIsDisabledGitRepository(ctx, r.client, repoID.String(), projectID.String(), true); err != nil {
			resp.Diagnostics.AddError("Failed to disable repository", err.Error())
			return
		}
	}
	repo, err := gitRepositoryRead(ctx, r.client, repoID.String(), plan.Name.ValueString(), projectID.String())
	if err != nil {
		resp.Diagnostics.AddError("Failed to read repository after update", err.Error())
		return
	}
	newState := flattenGitRepositoryFramework(repo, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

// ---- Delete -----------------------------------------------------------------

func (r *gitRepositoryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var state gitRepositoryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	repoActual, err := gitRepositoryRead(ctx, r.client, state.ID.ValueString(), state.Name.ValueString(), state.ProjectID.ValueString())
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Failed to read repository before delete", err.Error())
		return
	}
	if repoActual == nil {
		return
	}
	if converter.ToBool(repoActual.IsDisabled, false) {
		resp.Diagnostics.AddError("Cannot delete disabled repository",
			fmt.Sprintf("Repository %s is disabled. Enable it before deleting.", state.ID.ValueString()))
		return
	}
	repoUUID, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid repository ID",
			fmt.Sprintf("Cannot parse %s as UUID: %+v", state.ID.ValueString(), err))
		return
	}
	if err = r.client.GitReposClient.DeleteRepository(ctx, git.DeleteRepositoryArgs{
		RepositoryId: &repoUUID,
	}); err != nil {
		resp.Diagnostics.AddError("Failed to delete repository", err.Error())
	}
}
