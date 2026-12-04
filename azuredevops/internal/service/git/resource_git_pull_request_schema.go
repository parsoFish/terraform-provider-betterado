package git

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
)

// Limits the service enforces on a pull request.
const (
	gitPullRequestMaxTitleLength       = 400
	gitPullRequestMaxDescriptionLength = 4000
)

// Values of the status attribute.
const (
	gitPullRequestStatusActive    = "active"
	gitPullRequestStatusAbandoned = "abandoned"
	gitPullRequestStatusCompleted = "completed"
)

// gitPullRequestModel is the Terraform state model of betterado_git_pull_request.
type gitPullRequestModel struct {
	ID                    types.String `tfsdk:"id"`
	ProjectID             types.String `tfsdk:"project_id"`
	RepositoryID          types.String `tfsdk:"repository_id"`
	PullRequestID         types.Int64  `tfsdk:"pull_request_id"`
	SourceBranch          types.String `tfsdk:"source_branch"`
	TargetBranch          types.String `tfsdk:"target_branch"`
	Title                 types.String `tfsdk:"title"`
	Description           types.String `tfsdk:"description"`
	IsDraft               types.Bool   `tfsdk:"is_draft"`
	Status                types.String `tfsdk:"status"`
	AutoComplete          types.Bool   `tfsdk:"auto_complete"`
	CompletionOptions     types.Object `tfsdk:"completion_options"`
	Labels                types.Set    `tfsdk:"labels"`
	ArtifactID            types.String `tfsdk:"artifact_id"`
	AutoCompleteSetBy     types.Object `tfsdk:"auto_complete_set_by"`
	CreatedBy             types.Object `tfsdk:"created_by"`
	CreationDate          types.String `tfsdk:"creation_date"`
	ClosedBy              types.Object `tfsdk:"closed_by"`
	ClosedDate            types.String `tfsdk:"closed_date"`
	CommitIDs             types.List   `tfsdk:"commit_ids"`
	HasMultipleMergeBases types.Bool   `tfsdk:"has_multiple_merge_bases"`
	LastMergeCommitID     types.String `tfsdk:"last_merge_commit_id"`

	SourceRepositoryID      types.String `tfsdk:"source_repository_id"`
	MergeOptions            types.Object `tfsdk:"merge_options"`
	Properties              types.Map    `tfsdk:"properties"`
	WorkItemIDs             types.Set    `tfsdk:"work_item_ids"`
	Reviewers               types.List   `tfsdk:"reviewers"`
	LastMergeSourceCommitID types.String `tfsdk:"last_merge_source_commit_id"`
	LastMergeTargetCommitID types.String `tfsdk:"last_merge_target_commit_id"`
	MergeFailureMessage     types.String `tfsdk:"merge_failure_message"`
	MergeFailureType        types.String `tfsdk:"merge_failure_type"`
	MergeStatus             types.String `tfsdk:"merge_status"`
	SupportsIterations      types.Bool   `tfsdk:"supports_iterations"`
}

// gitPullRequestIdentityAttrTypes is the shape of the identity objects (created_by, closed_by,
// auto_complete_set_by).
var gitPullRequestIdentityAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"display_name": types.StringType,
	"unique_name":  types.StringType,
}

// gitPullRequestCompletionAttrTypes is the shape of the completion_options object.
var gitPullRequestCompletionAttrTypes = map[string]attr.Type{
	"auto_complete_ignore_config_ids": types.SetType{ElemType: types.Int64Type},
	"bypass_policy":                   types.BoolType,
	"bypass_reason":                   types.StringType,
	"delete_source_branch":            types.BoolType,
	"merge_commit_message":            types.StringType,
	"merge_strategy":                  types.StringType,
	"transition_work_items":           types.BoolType,
}

var gitPullRequestMergeStrategies = []string{
	string(git.GitPullRequestMergeStrategyValues.NoFastForward),
	string(git.GitPullRequestMergeStrategyValues.Squash),
	string(git.GitPullRequestMergeStrategyValues.Rebase),
	string(git.GitPullRequestMergeStrategyValues.RebaseMerge),
}

// gitPullRequestIdentitySchema is a computed identity object. stable marks one that never changes
// after creation, so the planned value may be carried over from state.
func gitPullRequestIdentitySchema(description string, stable bool) schema.SingleNestedAttribute {
	a := schema.SingleNestedAttribute{
		Computed:    true,
		Description: description,
		Attributes: map[string]schema.Attribute{
			"id":           schema.StringAttribute{Computed: true, Description: "The identity ID."},
			"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the identity."},
			"unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name (sign-in address) of the identity."},
		},
	}
	if stable {
		a.PlanModifiers = []planmodifier.Object{objectplanmodifier.UseStateForUnknown()}
	}
	return a
}

// Schema defines betterado_git_pull_request.
func (r *gitPullRequestResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a pull request of an Azure DevOps Git repository. A pull request cannot be deleted: " +
			"destroying the resource abandons it.",
		Attributes: gitPullRequestMergeAttributes(map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The resource ID, `<repository_id>/<pull_request_id>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project that holds the repository.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"repository_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the repository that holds the target branch.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"pull_request_id": schema.Int64Attribute{
				Computed:      true,
				Description:   "The numeric ID of the pull request.",
				PlanModifiers: []planmodifier.Int64{gitStateInt64()},
			},
			"source_branch": schema.StringAttribute{
				Required:      true,
				Description:   "The branch to merge from, short name or `refs/heads/<name>`.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{gitPullRequestBranchRequiresReplace()},
			},
			"target_branch": schema.StringAttribute{
				Required:    true,
				Description: "The branch to merge into, short name or `refs/heads/<name>`. Changing it retargets the pull request.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"title": schema.StringAttribute{
				Required:    true,
				Description: "The title of the pull request.",
				Validators:  []validator.String{stringvalidator.LengthBetween(1, gitPullRequestMaxTitleLength)},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Description: "The description of the pull request.",
				Validators:  []validator.String{stringvalidator.LengthAtMost(gitPullRequestMaxDescriptionLength)},
			},
			"is_draft": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Whether the pull request is a draft. Defaults to `false`.",
			},
			"status": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString(gitPullRequestStatusActive),
				Description: "The status: `active`, `abandoned` or `completed`. Defaults to `active`. Setting `completed` " +
					"completes the pull request once its merge has succeeded; a completed pull request cannot change status again.",
				Validators: []validator.String{stringvalidator.OneOf(
					gitPullRequestStatusActive, gitPullRequestStatusAbandoned, gitPullRequestStatusCompleted,
				)},
			},
			"auto_complete": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
				Description: "Whether auto-complete is enabled, set by the identity running Terraform. The service completes " +
					"the pull request as soon as its policies pass, after which this reads `false`. Defaults to `false`.",
			},
			"completion_options": schema.SingleNestedAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Options that apply when the pull request completes.",
				Attributes: map[string]schema.Attribute{
					"auto_complete_ignore_config_ids": schema.SetAttribute{
						Optional:    true,
						Computed:    true,
						ElementType: types.Int64Type,
						Description: "IDs of optional (non-blocking) policy configurations that auto-complete does not wait for.",
					},
					"bypass_policy": schema.BoolAttribute{
						Optional: true,
						Computed: true,
						Description: "Whether policies are bypassed when the pull request completes. Needs the \"Bypass policies " +
							"when completing pull requests\" permission.",
					},
					"bypass_reason": schema.StringAttribute{
						Optional:    true,
						Computed:    true,
						Description: "The reason recorded when policies are bypassed. Requires `bypass_policy = true`.",
					},
					"delete_source_branch": schema.BoolAttribute{
						Optional:    true,
						Computed:    true,
						Description: "Whether the source branch is deleted after completion.",
					},
					"merge_commit_message": schema.StringAttribute{
						Optional:    true,
						Computed:    true,
						Description: "The message of the merge commit.",
					},
					"merge_strategy": schema.StringAttribute{
						Optional:    true,
						Computed:    true,
						Description: "How the pull request is merged: `noFastForward`, `squash`, `rebase` or `rebaseMerge`.",
						Validators:  []validator.String{stringvalidator.OneOf(gitPullRequestMergeStrategies...)},
					},
					"transition_work_items": schema.BoolAttribute{
						Optional:    true,
						Computed:    true,
						Description: "Whether linked work items move to their next state on completion.",
					},
				},
			},
			"labels": schema.SetAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Description: "The label names on the pull request. When unset, labels are not managed.",
			},
			"artifact_id": schema.StringAttribute{
				Computed:      true,
				Description:   "The unique artifact ID of the pull request.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"auto_complete_set_by": gitPullRequestIdentitySchema("The identity that enabled auto-complete; null when it is off.", false),
			"created_by":           gitPullRequestIdentitySchema("The identity that created the pull request.", true),
			"creation_date": schema.StringAttribute{
				Computed:      true,
				Description:   "When the pull request was created (RFC 3339).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"closed_by":   gitPullRequestIdentitySchema("The identity that closed the pull request. The service reports it for a completed pull request, not for an abandoned one.", false),
			"closed_date": schema.StringAttribute{Computed: true, Description: "When the pull request was closed (RFC 3339); null while it is active."},
			"commit_ids": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The IDs of the commits the pull request contains.",
			},
			"has_multiple_merge_bases": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the source and target branches have more than one merge base.",
			},
			"last_merge_commit_id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the commit of the most recent merge; null while the merge is queued or when it failed.",
			},
		}),
	}
}
