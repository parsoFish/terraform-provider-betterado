package build

// resource_build_definition_framework.go — terraform-plugin-framework implementation of
// betterado_build_definition.
//
// The SDKv2 ResourceBuildDefinition() in resource_build_definition.go remains in place
// but its "betterado_build_definition" entry is removed from provider.go ResourcesMap
// (commented with a migration note) to avoid "Invalid Provider Server Combination".
// The framework resource is registered in framework_provider.go Resources().
//
// No build tag on this production file — only _test.go files carry //go:build.
//
// Not migrated as such: features (top-level list) — skip_first_run is promoted to a top-level
// bool attribute here.

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                   = &BuildDefinitionResource{}
	_ resource.ResourceWithImportState    = &BuildDefinitionResource{}
	_ resource.ResourceWithConfigure      = &BuildDefinitionResource{}
	_ resource.ResourceWithValidateConfig = &BuildDefinitionResource{}
)

// BuildDefinitionResource is the framework resource for betterado_build_definition.
type BuildDefinitionResource struct {
	client *client.AggregatedClient
}

// NewBuildDefinitionResource returns a new framework resource.Resource for betterado_build_definition.
func NewBuildDefinitionResource() resource.Resource {
	return &BuildDefinitionResource{}
}

// ── Models ───────────────────────────────────────────────────────────────────

type buildDefinitionRepositoryModel struct {
	YmlPath             types.String `tfsdk:"yml_path"`
	RepoID              types.String `tfsdk:"repo_id"`
	RepoType            types.String `tfsdk:"repo_type"`
	BranchName          types.String `tfsdk:"branch_name"`
	ServiceConnectionID types.String `tfsdk:"service_connection_id"`
	GithubEnterpriseURL types.String `tfsdk:"github_enterprise_url"`
	URL                 types.String `tfsdk:"url"`
	ReportBuildStatus   types.Bool   `tfsdk:"report_build_status"`
	Name                types.String `tfsdk:"name"`
	CheckoutSubmodules  types.Bool   `tfsdk:"checkout_submodules"`
	Clean               types.String `tfsdk:"clean"`
	RootFolder          types.String `tfsdk:"root_folder"`
	Properties          types.Map    `tfsdk:"properties"`
}

type buildDefinitionVariableModel struct {
	Name          types.String `tfsdk:"name"`
	Value         types.String `tfsdk:"value"`
	SecretValue   types.String `tfsdk:"secret_value"`
	IsSecret      types.Bool   `tfsdk:"is_secret"`
	AllowOverride types.Bool   `tfsdk:"allow_override"`
}

type buildDefinitionCITriggerModel struct {
	UseYAML  types.Bool `tfsdk:"use_yaml"`
	Override types.List `tfsdk:"override"`
}

type buildDefinitionCIOverrideModel struct {
	Batch                        types.Bool   `tfsdk:"batch"`
	MaxConcurrentBuildsPerBranch types.Int64  `tfsdk:"max_concurrent_builds_per_branch"`
	PollingInterval              types.Int64  `tfsdk:"polling_interval"`
	PollingJobID                 types.String `tfsdk:"polling_job_id"`
	BranchFilter                 types.List   `tfsdk:"branch_filter"`
	PathFilter                   types.List   `tfsdk:"path_filter"`
}

type buildDefinitionFilterModel struct {
	Include types.List `tfsdk:"include"`
	Exclude types.List `tfsdk:"exclude"`
}

type buildDefinitionPRTriggerModel struct {
	UseYAML         types.Bool   `tfsdk:"use_yaml"`
	InitialBranch   types.String `tfsdk:"initial_branch"`
	CommentRequired types.String `tfsdk:"comment_required"`
	Override        types.List   `tfsdk:"override"`
	Forks           types.List   `tfsdk:"forks"`
}

type buildDefinitionPROverrideModel struct {
	AutoCancel   types.Bool `tfsdk:"auto_cancel"`
	BranchFilter types.List `tfsdk:"branch_filter"`
	PathFilter   types.List `tfsdk:"path_filter"`
}

type buildDefinitionForksModel struct {
	Enabled              types.Bool `tfsdk:"enabled"`
	ShareSecrets         types.Bool `tfsdk:"share_secrets"`
	AllowFullAccessToken types.Bool `tfsdk:"allow_full_access_token"`
}

type buildDefinitionModel struct {
	ID                    types.String `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	ProjectID             types.String `tfsdk:"project_id"`
	Revision              types.Int64  `tfsdk:"revision"`
	Path                  types.String `tfsdk:"path"`
	AgentPoolName         types.String `tfsdk:"agent_pool_name"`
	AgentSpecification    types.String `tfsdk:"agent_specification"`
	JobAuthorizationScope types.String `tfsdk:"job_authorization_scope"`
	QueueStatus           types.String `tfsdk:"queue_status"`
	SkipFirstRun          types.Bool   `tfsdk:"skip_first_run"`
	Variable              types.Set    `tfsdk:"variable"`
	Repository            types.List   `tfsdk:"repository"`
	CITrigger             types.List   `tfsdk:"ci_trigger"`
	PullRequestTrigger    types.List   `tfsdk:"pull_request_trigger"`

	Jobs                      types.List   `tfsdk:"jobs"`
	LatestBuild               types.Object `tfsdk:"latest_build"`
	Description               types.String `tfsdk:"description"`
	BuildNumberFormat         types.String `tfsdk:"build_number_format"`
	BadgeEnabled              types.Bool   `tfsdk:"badge_enabled"`
	JobTimeoutInMinutes       types.Int64  `tfsdk:"job_timeout_in_minutes"`
	JobCancelTimeoutInMinutes types.Int64  `tfsdk:"job_cancel_timeout_in_minutes"`
	Comment                   types.String `tfsdk:"comment"`
	Demands                   types.List   `tfsdk:"demands"`
	DropLocation              types.String `tfsdk:"drop_location"`
	AgentPoolID               types.Int64  `tfsdk:"agent_pool_id"`
	AgentPoolIsHosted         types.Bool   `tfsdk:"agent_pool_is_hosted"`
	AuthoredBy                types.Object `tfsdk:"authored_by"`
	CreatedDate               types.String `tfsdk:"created_date"`
	DraftOf                   types.Object `tfsdk:"draft_of"`
	Drafts                    types.List   `tfsdk:"drafts"`
	BuildCompletionTrigger    types.List   `tfsdk:"build_completion_trigger"`
	GatedCheckInTrigger       types.List   `tfsdk:"gated_check_in_trigger"`

	Quality              types.String `tfsdk:"quality"`
	QueueID              types.Int64  `tfsdk:"queue_id"`
	ProcessType          types.Int64  `tfsdk:"process_type"`
	ProcessResources     types.Object `tfsdk:"process_resources"`
	LatestCompletedBuild types.Object `tfsdk:"latest_completed_build"`
	Properties           types.Map    `tfsdk:"properties"`
	Option               types.List   `tfsdk:"option"`
	RetentionRule        types.List   `tfsdk:"retention_rule"`
	ProcessParameters    types.List   `tfsdk:"process_parameters"`

	Schedules      types.List   `tfsdk:"schedules"`
	Tags           types.Set    `tfsdk:"tags"`
	VariableGroups types.Set    `tfsdk:"variable_groups"`
	URI            types.String `tfsdk:"uri"`
	Type           types.String `tfsdk:"type"`
	WebURL         types.String `tfsdk:"web_url"`
	YamlErrors     types.List   `tfsdk:"yaml_errors"`
}

type buildDefinitionCompletionTriggerModel struct {
	DefinitionID            types.Int64 `tfsdk:"definition_id"`
	RequiresSuccessfulBuild types.Bool  `tfsdk:"requires_successful_build"`
	BranchFilter            types.List  `tfsdk:"branch_filter"`
}

type buildDefinitionGatedTriggerModel struct {
	RunContinuousIntegration types.Bool `tfsdk:"run_continuous_integration"`
	UseWorkspaceMappings     types.Bool `tfsdk:"use_workspace_mappings"`
	PathFilter               types.List `tfsdk:"path_filter"`
}

// ── Metadata ─────────────────────────────────────────────────────────────────

func (r *BuildDefinitionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_definition"
}

// ── Provider data injection ───────────────────────────────────────────────────

func (r *BuildDefinitionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("betterado_build_definition: expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	r.client = c
}

// ── ValidateConfig ────────────────────────────────────────────────────────────

// ValidateConfig enforces cross-attribute constraints that cannot be expressed
// as individual attribute validators (ConflictsWith-equivalent).
func (r *BuildDefinitionResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var jobs types.List
	var ymlPath types.String
	if d := req.Config.GetAttribute(ctx, path.Root("jobs"), &jobs); !d.HasError() {
		// A configuration without a repository block leaves ymlPath null; the repository block's own
		// validator reports the missing block.
		if d := req.Config.GetAttribute(ctx, path.Root("repository").AtListIndex(0).AtName("yml_path"), &ymlPath); d.HasError() {
			ymlPath = types.StringNull()
		}
		resp.Diagnostics.Append(bdFwValidateJobs(ctx, jobs, ymlPath)...)
		resp.Diagnostics.Append(r.validateProcessShape(ctx, req, jobs)...)
	}

	// AC3: repository.github_enterprise_url and repository.url are mutually exclusive.
	// Fetch both values from the nested repository block.
	var gheURL types.String
	gheURLDiag := req.Config.GetAttribute(ctx, path.Root("repository").AtListIndex(0).AtName("github_enterprise_url"), &gheURL)
	if gheURLDiag.HasError() {
		// Block may not be present yet (unknown/null); skip validation.
		return
	}

	var repoURL types.String
	repoURLDiag := req.Config.GetAttribute(ctx, path.Root("repository").AtListIndex(0).AtName("url"), &repoURL)
	if repoURLDiag.HasError() {
		return
	}

	// Only report conflict if both are non-null, non-unknown, and non-empty.
	gheSet := !gheURL.IsNull() && !gheURL.IsUnknown() && gheURL.ValueString() != ""
	urlSet := !repoURL.IsNull() && !repoURL.IsUnknown() && repoURL.ValueString() != ""
	if gheSet && urlSet {
		resp.Diagnostics.AddAttributeError(
			path.Root("repository").AtListIndex(0).AtName("github_enterprise_url"),
			"Conflicting repository attributes",
			"repository.github_enterprise_url and repository.url are mutually exclusive. "+
				"Set only one of these attributes.",
		)
	}
}

// ── Create ───────────────────────────────────────────────────────────────────

func (r *BuildDefinitionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_definition Create: provider client not configured")
		return
	}

	var model buildDefinitionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()

	def, err := r.expandBuildDefinitionFw(ctx, model, "")
	if err != nil {
		resp.Diagnostics.AddError("Expand error", err.Error())
		return
	}

	created, apiErr := r.client.BuildClient.CreateDefinition(r.client.Ctx, build.CreateDefinitionArgs{
		Definition: def,
		Project:    &projectID,
	})
	if apiErr != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("creating build definition: %s", apiErr))
		return
	}

	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Create error", "the service returned no build definition id")
		return
	}

	// State comes from the write's own response, never from a read straight after it: the service
	// is eventually consistent and a read can still return the previous revision.
	plannedTags := model.Tags
	if flattenErr := flattenBdFwDefinition(ctx, created, projectID, &model); flattenErr != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("reading the created build definition: %s", flattenErr))
		return
	}
	tagErr := r.applyBdFwTags(ctx, projectID, *created.Id, created.Tags, plannedTags, &model)
	// A new definition has no builds; the next refresh reports any the first run queues.
	model.LatestBuild = types.ObjectNull(bdFwLatestBuildObjType.AttrTypes)
	model.LatestCompletedBuild = types.ObjectNull(bdFwLatestBuildObjType.AttrTypes)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if tagErr != nil {
		// The definition exists and is saved in state, so the failed tag write taints it instead of orphaning it.
		resp.Diagnostics.AddError("Create error", tagErr.Error())
		return
	}

	// When skip_first_run = false (opt-in), trigger the first pipeline run. Default is true (skip).
	if !model.SkipFirstRun.ValueBool() {
		// Extract branch name from repository block.
		branchName := "master"
		if !model.Repository.IsNull() && !model.Repository.IsUnknown() {
			var repos []buildDefinitionRepositoryModel
			if diags := model.Repository.ElementsAs(ctx, &repos, false); !diags.HasError() && len(repos) > 0 {
				branchName = repos[0].BranchName.ValueString()
			}
		}
		branchName = strings.TrimPrefix(branchName, "refs/heads/")

		_, runErr := r.client.PipelinesClient.RunPipeline(r.client.Ctx, pipelines.RunPipelineArgs{
			Project:    converter.String(projectID),
			PipelineId: created.Id,
			RunParameters: &pipelines.RunPipelineParameters{
				Resources: &pipelines.RunResourcesParameters{
					Repositories: &map[string]pipelines.RepositoryResourceParameters{
						"self": {
							RefName: converter.String("refs/heads/" + branchName),
						},
					},
				},
			},
		})
		if runErr != nil {
			// Warn but do not fail — pipeline may not have a valid YAML file yet.
			resp.Diagnostics.AddWarning(
				"First pipeline run failed",
				fmt.Sprintf("First run of build definition failed: %s. "+
					"Try initializing the repository with a valid build definition file.", runErr),
			)
		}
	}
}

// applyBdFwTags reconciles the tags of a just-written definition with the planned ones and
// stores the resulting tags on the model.
func (r *BuildDefinitionResource) applyBdFwTags(ctx context.Context, projectID string, defID int, written *[]string, planned types.Set, model *buildDefinitionModel) error {
	desired, err := bdFwDesiredTags(ctx, planned)
	if err != nil {
		return err
	}
	tags, err := syncBdFwTags(ctx, r.client.BuildClient, projectID, defID, written, desired)
	if err != nil {
		return err
	}
	model.Tags = bdFwOptionalStringSetFromAPI(&tags, planned)
	return nil
}

// ── Read ─────────────────────────────────────────────────────────────────────

func (r *BuildDefinitionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_definition Read: provider client not configured")
		return
	}

	var model buildDefinitionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	defIDStr := model.ID.ValueString()

	if readErr := r.readIntoModel(ctx, defIDStr, projectID, &model, resp.State.RemoveResource); readErr != nil {
		resp.Diagnostics.AddError("Read error", readErr.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Update ───────────────────────────────────────────────────────────────────

func (r *BuildDefinitionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_definition Update: provider client not configured")
		return
	}

	var plan buildDefinitionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state buildDefinitionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := plan.ProjectID.ValueString()
	defIDStr := state.ID.ValueString()
	defID, err := strconv.Atoi(defIDStr)
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", fmt.Sprintf("betterado_build_definition: invalid ID %q: %s", defIDStr, err))
		return
	}

	// A state written by 2.0.2 spells out every default of a variable block; when that is all the
	// plan changes, state takes the configured spelling and the service is not written to.
	if bdFwOnlyVariableSpellingChanged(req.Plan.Raw, req.State.Raw) {
		state.Variable = plan.Variable
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		return
	}

	// Submit against the revision held in state; a stale one is retried by updateBdFwDefinition.
	plan.Revision = state.Revision
	def, expandErr := r.expandBuildDefinitionFw(ctx, plan, defIDStr)
	if expandErr != nil {
		resp.Diagnostics.AddError("Expand error", expandErr.Error())
		return
	}

	updated, updateErr := updateBdFwDefinition(r.client.Ctx, r.client.BuildClient, projectID, defID, def)
	if updateErr != nil {
		resp.Diagnostics.AddError("Update error", updateErr.Error())
		return
	}

	// State comes from the write's own response, never from a read straight after it: the service
	// is eventually consistent and a read can still return the previous revision.
	plan.ID = state.ID
	plannedTags := plan.Tags
	if flattenErr := flattenBdFwDefinition(ctx, updated, projectID, &plan); flattenErr != nil {
		resp.Diagnostics.AddError("Update error", fmt.Sprintf("reading the updated build definition: %s", flattenErr))
		return
	}
	if tagErr := r.applyBdFwTags(ctx, projectID, defID, updated.Tags, plannedTags, &plan); tagErr != nil {
		resp.Diagnostics.AddError("Update error", tagErr.Error())
		return
	}
	// latest_build is only returned by a read; an update does not change it.
	plan.LatestBuild = state.LatestBuild
	plan.LatestCompletedBuild = state.LatestCompletedBuild
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ── Delete ───────────────────────────────────────────────────────────────────

func (r *BuildDefinitionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_definition Delete: provider client not configured")
		return
	}

	var model buildDefinitionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	defIDStr := model.ID.ValueString()
	defID, err := strconv.Atoi(defIDStr)
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", fmt.Sprintf("betterado_build_definition: invalid ID %q: %s", defIDStr, err))
		return
	}

	if apiErr := r.client.BuildClient.DeleteDefinition(r.client.Ctx, build.DeleteDefinitionArgs{
		Project:      &projectID,
		DefinitionId: &defID,
	}); apiErr != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("deleting build definition (id: %s): %s", defIDStr, apiErr))
	}
}

// ── ImportState ───────────────────────────────────────────────────────────────

// ImportState supports `terraform import betterado_build_definition.x "<project_id>/<definition_id>"`.
// Only the identifying attributes are set here; the Read that follows populates the rest.
func (r *BuildDefinitionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, defIDStr, err := parseBuildDefinitionImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), defIDStr)...)
}

// parseBuildDefinitionImportID splits "<project_id>/<definition_id>" and validates both parts.
func parseBuildDefinitionImportID(id string) (projectID, defID string, err error) {
	parts := strings.Split(id, "/")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", "", fmt.Errorf("expected format '<project_id>/<definition_id>', got %q", id)
	}
	if _, convErr := strconv.Atoi(parts[1]); convErr != nil {
		return "", "", fmt.Errorf("definition id %q in import ID %q is not a number", parts[1], id)
	}
	return parts[0], parts[1], nil
}

// staleDefinitionTypeKey is the TypeKey Azure DevOps returns when an update carries an
// out-of-date definition revision.
const staleDefinitionTypeKey = "CannotUpdateStaleDefinitionException"

// isStaleDefinitionError reports whether err is the service's stale-revision rejection.
// It matches on the structured TypeKey, never on message text or a status code: the
// service reports this condition as HTTP 500, and genuine 400 validation errors must not retry.
func isStaleDefinitionError(err error) bool {
	var wrapped azuredevops.WrappedError
	if errors.As(err, &wrapped) {
		return wrapped.TypeKey != nil && *wrapped.TypeKey == staleDefinitionTypeKey
	}
	var wrappedPtr *azuredevops.WrappedError
	if errors.As(err, &wrappedPtr) && wrappedPtr != nil {
		return wrappedPtr.TypeKey != nil && *wrappedPtr.TypeKey == staleDefinitionTypeKey
	}
	return false
}

// updateBdFwDefinition submits the definition. A stale revision is the one error worth retrying:
// it re-reads the current revision and resubmits once. Every other error (validation,
// permissions) is returned untouched.
//
// It returns the definition the service reports for the write.
func updateBdFwDefinition(ctx context.Context, c build.Client, projectID string, defID int, def *build.BuildDefinition) (*build.BuildDefinition, error) {
	updated, err := c.UpdateDefinition(ctx, build.UpdateDefinitionArgs{Definition: def, Project: &projectID, DefinitionId: &defID})
	if err == nil {
		return checkBdFwWriteResponse(updated)
	}
	if !isStaleDefinitionError(err) {
		return nil, fmt.Errorf("updating build definition: %w", err)
	}
	current, readErr := c.GetDefinition(ctx, build.GetDefinitionArgs{Project: &projectID, DefinitionId: &defID})
	if readErr != nil {
		return nil, fmt.Errorf("re-reading for stale-revision retry: %w", readErr)
	}
	if current.Revision != nil {
		def.Revision = current.Revision
	}
	updated, retryErr := c.UpdateDefinition(ctx, build.UpdateDefinitionArgs{Definition: def, Project: &projectID, DefinitionId: &defID})
	if retryErr != nil {
		return nil, fmt.Errorf("updating build definition after revision refresh: %w", retryErr)
	}
	return checkBdFwWriteResponse(updated)
}

// checkBdFwWriteResponse rejects a write that returned no definition to build state from.
func checkBdFwWriteResponse(def *build.BuildDefinition) (*build.BuildDefinition, error) {
	if def == nil || def.Id == nil {
		return nil, fmt.Errorf("the service returned no build definition for the update")
	}
	return def, nil
}
