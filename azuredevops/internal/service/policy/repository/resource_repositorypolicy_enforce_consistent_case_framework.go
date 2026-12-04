package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*EnforceConsistentCaseResource)(nil)
	_ resource.ResourceWithConfigure   = (*EnforceConsistentCaseResource)(nil)
	_ resource.ResourceWithImportState = (*EnforceConsistentCaseResource)(nil)
)

// EnforceConsistentCaseResource is the framework implementation of
// betterado_repository_policy_case_enforcement.
type EnforceConsistentCaseResource struct {
	client *client.AggregatedClient
}

// NewEnforceConsistentCaseResource returns a new resource.Resource.
func NewEnforceConsistentCaseResource() resource.Resource {
	return &EnforceConsistentCaseResource{}
}

func (r *EnforceConsistentCaseResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_repository_policy_case_enforcement"
}

func (r *EnforceConsistentCaseResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.client = agg
}

func (r *EnforceConsistentCaseResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed: true,
			PlanModifiers: []planmodifier.String{
				repoPolicyUseStateForUnknown(),
			},
		},
		"project_id": schema.StringAttribute{
			Required: true,
			PlanModifiers: []planmodifier.String{
				repoPolicyRequiresReplace(),
			},
		},
		"enabled": schema.BoolAttribute{
			Optional: true,
			Computed: true,
			Default:  staticRepoPolicyBool(true),
		},
		"blocking": schema.BoolAttribute{
			Optional: true,
			Computed: true,
			Default:  staticRepoPolicyBool(true),
		},
		"repository_ids": schema.ListAttribute{
			ElementType: types.StringType,
			Optional:    true,
			Computed:    true,
			Default:     emptyRepoPolicyList(),
		},
		"enforce_consistent_case": schema.BoolAttribute{
			Required: true,
		},
		"is_enterprise_managed": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Description: "Whether the policy requires the Manage Enterprise Policies permission to create, edit or delete. Unset keeps the service's value.",
			PlanModifiers: []planmodifier.Bool{
				boolplanmodifier.UseStateForUnknown(),
			},
		},
		"revision": schema.Int64Attribute{
			Computed:    true,
			Description: "The revision number of the policy configuration; the service increments it on every update.",
		},
		// The service stamps createdBy and createdDate afresh on every update
		// (they describe the current revision), so neither keeps its prior value.
		"created_by": schema.StringAttribute{
			Computed:    true,
			Description: "The display name of the identity that created the current revision of the policy.",
		},
		"created_date": schema.StringAttribute{
			Computed:    true,
			Description: "The time the current revision of the policy was created (RFC 3339, UTC).",
		},
	}
	for name, a := range caseEnforceResourceSettingsAttributes() {
		attrs[name] = a
	}
	resp.Schema = schema.Schema{
		Description: "Manages the Git repository settings policy (case enforcement) of a project or of chosen repositories.",
		Attributes:  attrs,
	}
}

// ── State model ───────────────────────────────────────────────────────────────

type enforceConsistentCaseModel struct {
	ID                    types.String `tfsdk:"id"`
	ProjectID             types.String `tfsdk:"project_id"`
	Enabled               types.Bool   `tfsdk:"enabled"`
	Blocking              types.Bool   `tfsdk:"blocking"`
	RepositoryIDs         types.List   `tfsdk:"repository_ids"`
	EnforceConsistentCase types.Bool   `tfsdk:"enforce_consistent_case"`

	IsEnterpriseManaged types.Bool   `tfsdk:"is_enterprise_managed"`
	Revision            types.Int64  `tfsdk:"revision"`
	CreatedBy           types.String `tfsdk:"created_by"`
	CreatedDate         types.String `tfsdk:"created_date"`

	// The other settings of the Git repository settings policy type; null is unset.
	AllowedForkTargets                   types.Int64 `tfsdk:"allowed_fork_targets"`
	BreadcrumbDays                       types.Int64 `tfsdk:"breadcrumb_days"`
	CopilotReviewEffortLevel             types.Int64 `tfsdk:"copilot_review_effort_level"`
	CopilotReviewerEnabled               types.Bool  `tfsdk:"copilot_reviewer_enabled"`
	DetectRenameFalsePositivesByDefault  types.Bool  `tfsdk:"detect_rename_false_positives_by_default"`
	GvfsAllowedVersionRanges             types.List  `tfsdk:"gvfs_allowed_version_ranges"`
	GvfsExemptUsers                      types.List  `tfsdk:"gvfs_exempt_users"`
	GvfsOnly                             types.Bool  `tfsdk:"gvfs_only"`
	InheritPullRequestCreationMode       types.Bool  `tfsdk:"inherit_pull_request_creation_mode"`
	OptimizedByDefault                   types.Bool  `tfsdk:"optimized_by_default"`
	RejectDotGit                         types.Bool  `tfsdk:"reject_dot_git"`
	RepoPullRequestAsDraftByDefault      types.Bool  `tfsdk:"repo_pull_request_as_draft_by_default"`
	RepoPullRequestAutoCompleteByDefault types.Bool  `tfsdk:"repo_pull_request_auto_complete_by_default"`
	RevertEnabled                        types.Bool  `tfsdk:"revert_enabled"`
	StrictVoteMode                       types.Bool  `tfsdk:"strict_vote_mode"`
}

// ── CRUD ─────────────────────────────────────────────────────────────────────

func (r *EnforceConsistentCaseResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model enforceConsistentCaseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	pc, projectID, diags := expandEnforceConsistentCase(ctx, &model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	created, err := r.client.PolicyClient.CreatePolicyConfiguration(r.client.Ctx, policy.CreatePolicyConfigurationArgs{
		Configuration: pc, Project: projectID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating repository policy case enforcement", err.Error())
		return
	}
	// State is built from the write's own response: the service can still serve
	// the previous object to a read issued straight after the write.
	resp.Diagnostics.Append(flattenEnforceConsistentCase(ctx, &model, created, projectID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *EnforceConsistentCaseResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model enforceConsistentCaseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.readIntoModel(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if model.ID.IsNull() || model.ID.ValueString() == "" {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *EnforceConsistentCaseResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan enforceConsistentCaseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var state enforceConsistentCaseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	pc, projectID, diags := expandEnforceConsistentCase(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if pc.Id == nil {
		resp.Diagnostics.AddError("Invalid policy ID",
			fmt.Sprintf("the policy configuration ID %q is not an integer", plan.ID.ValueString()))
		return
	}
	updated, err := r.client.PolicyClient.UpdatePolicyConfiguration(r.client.Ctx, policy.UpdatePolicyConfigurationArgs{
		ConfigurationId: pc.Id, Configuration: pc, Project: projectID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating repository policy case enforcement", err.Error())
		return
	}
	resp.Diagnostics.Append(flattenEnforceConsistentCase(ctx, &plan, updated, projectID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *EnforceConsistentCaseResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model enforceConsistentCaseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	policyID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid policy ID", err.Error())
		return
	}
	projectID := model.ProjectID.ValueString()
	err = r.client.PolicyClient.DeletePolicyConfiguration(r.client.Ctx, policy.DeletePolicyConfigurationArgs{
		ConfigurationId: &policyID, Project: &projectID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error deleting repository policy case enforcement", err.Error())
	}
}

func (r *EnforceConsistentCaseResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importRepoPolicyState(ctx, req, resp)
}

func (r *EnforceConsistentCaseResource) readIntoModel(ctx context.Context, model *enforceConsistentCaseModel) diag.Diagnostics {
	var diags diag.Diagnostics
	policyID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		diags.AddError("Invalid policy ID", err.Error())
		return diags
	}
	projectID := model.ProjectID.ValueString()
	pc, err := r.client.PolicyClient.GetPolicyConfiguration(r.client.Ctx, policy.GetPolicyConfigurationArgs{
		Project: &projectID, ConfigurationId: &policyID,
	})
	if utils.ResponseWasNotFound(err) || (pc != nil && pc.IsDeleted != nil && *pc.IsDeleted) {
		model.ID = types.StringNull()
		return diags
	}
	if err != nil {
		diags.AddError("Error reading repository policy case enforcement", err.Error())
		return diags
	}
	diags.Append(flattenEnforceConsistentCase(ctx, model, pc, &projectID)...)
	return diags
}

func expandEnforceConsistentCase(ctx context.Context, model *enforceConsistentCaseModel) (*policy.PolicyConfiguration, *string, diag.Diagnostics) {
	var diags diag.Diagnostics
	projectID := model.ProjectID.ValueString()

	scopes, d := expandRepositoryIDs(ctx, model.RepositoryIDs)
	diags.Append(d...)
	if diags.HasError() {
		return nil, nil, diags
	}

	typeID := CaseEnforcement
	policySettings := map[string]interface{}{
		"enforceConsistentCase": model.EnforceConsistentCase.ValueBool(),
		"scope":                 scopes,
	}

	diags.Append(expandEnforceConsistentCaseSettings(ctx, model, policySettings)...)
	if diags.HasError() {
		return nil, nil, diags
	}

	pc := &policy.PolicyConfiguration{
		IsEnabled:  boolPtr(model.Enabled.ValueBool()),
		IsBlocking: boolPtr(model.Blocking.ValueBool()),
		Type:       &policy.PolicyTypeRef{Id: &typeID},
		Settings:   policySettings,
	}
	if !model.IsEnterpriseManaged.IsNull() && !model.IsEnterpriseManaged.IsUnknown() {
		pc.IsEnterpriseManaged = boolPtr(model.IsEnterpriseManaged.ValueBool())
	}
	if !model.ID.IsNull() && !model.ID.IsUnknown() && model.ID.ValueString() != "" {
		id, err := strconv.Atoi(model.ID.ValueString())
		if err == nil {
			pc.Id = &id
		}
	}
	return pc, &projectID, diags
}

func flattenEnforceConsistentCase(ctx context.Context, model *enforceConsistentCaseModel, pc *policy.PolicyConfiguration, projectID *string) diag.Diagnostics {
	var diags diag.Diagnostics
	if pc == nil || pc.Id == nil {
		diags.AddError("Invalid policy configuration", "the service returned a policy configuration without an id")
		return diags
	}
	model.ProjectID = types.StringValue(*projectID)
	model.Enabled = types.BoolValue(pc.IsEnabled != nil && *pc.IsEnabled)
	model.Blocking = types.BoolValue(pc.IsBlocking != nil && *pc.IsBlocking)
	model.ID = types.StringValue(strconv.Itoa(*pc.Id))
	model.IsEnterpriseManaged = types.BoolValue(pc.IsEnterpriseManaged != nil && *pc.IsEnterpriseManaged)
	model.Revision = types.Int64Null()
	if pc.Revision != nil {
		model.Revision = types.Int64Value(int64(*pc.Revision))
	}
	model.CreatedBy = types.StringValue("")
	if pc.CreatedBy != nil && pc.CreatedBy.DisplayName != nil {
		model.CreatedBy = types.StringValue(*pc.CreatedBy.DisplayName)
	}
	model.CreatedDate = types.StringValue("")
	if pc.CreatedDate != nil {
		model.CreatedDate = types.StringValue(pc.CreatedDate.Time.UTC().Format(time.RFC3339Nano))
	}

	settingsJSON, err := json.Marshal(pc.Settings)
	if err != nil {
		diags.AddError("Failed to marshal policy settings", err.Error())
		return diags
	}
	var rawMap map[string]interface{}
	if err := json.Unmarshal(settingsJSON, &rawMap); err != nil {
		diags.AddError("Failed to unmarshal policy settings map", err.Error())
		return diags
	}

	repoIDs, d := flattenRepositoryIDs(ctx, rawMap)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	model.RepositoryIDs = repoIDs

	enforceCase := false
	if v, ok := rawMap["enforceConsistentCase"]; ok && v != nil {
		if b, ok := v.(bool); ok {
			enforceCase = b
		}
	}
	model.EnforceConsistentCase = types.BoolValue(enforceCase)

	diags.Append(flattenEnforceConsistentCaseSettings(ctx, model, rawMap)...)
	return diags
}
