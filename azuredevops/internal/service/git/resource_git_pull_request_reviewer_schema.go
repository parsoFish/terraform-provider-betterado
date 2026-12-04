package git

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// gitPullRequestReviewerModel is the Terraform state model of betterado_git_pull_request_reviewer.
type gitPullRequestReviewerModel struct {
	ID                types.String `tfsdk:"id"`
	ProjectID         types.String `tfsdk:"project_id"`
	RepositoryID      types.String `tfsdk:"repository_id"`
	PullRequestID     types.Int64  `tfsdk:"pull_request_id"`
	ReviewerID        types.String `tfsdk:"reviewer_id"`
	IsRequired        types.Bool   `tfsdk:"is_required"`
	IsFlagged         types.Bool   `tfsdk:"is_flagged"`
	HasDeclined       types.Bool   `tfsdk:"has_declined"`
	Vote              types.Int64  `tfsdk:"vote"`
	VotedFor          types.List   `tfsdk:"voted_for"`
	DisplayName       types.String `tfsdk:"display_name"`
	Descriptor        types.String `tfsdk:"descriptor"`
	IsDeletedInOrigin types.Bool   `tfsdk:"is_deleted_in_origin"`
}

// gitPullRequestReviewerVotedForAttrTypes is the shape of one voted_for entry: a group or team the
// reviewer voted for.
var gitPullRequestReviewerVotedForAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"display_name": types.StringType,
	"unique_name":  types.StringType,
	"vote":         types.Int64Type,
}

// gitPullRequestReviewerUUIDValidator rejects a reviewer ID that is not an identity GUID.
type gitPullRequestReviewerUUIDValidator struct{}

func (gitPullRequestReviewerUUIDValidator) Description(_ context.Context) string {
	return "value must be an identity ID (a GUID)"
}

func (v gitPullRequestReviewerUUIDValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (gitPullRequestReviewerUUIDValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := uuid.Parse(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid reviewer ID",
			fmt.Sprintf("reviewer_id must be the ID (a GUID) of a user or group identity, got %q.", req.ConfigValue.ValueString()))
	}
}

// Schema defines betterado_git_pull_request_reviewer.
func (r *gitPullRequestReviewerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages one reviewer of an Azure DevOps pull request: whether the reviewer is required, " +
			"flagged for attention or has declined. Casting a vote is the reviewer's own action and is not " +
			"managed here: `vote` is read-only. Destroying the resource removes the reviewer from the pull request.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The resource ID, `<project_id>/<repository_id>/<pull_request_id>/<reviewer_id>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project that holds the repository.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"repository_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the repository that holds the target branch of the pull request.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"pull_request_id": schema.Int64Attribute{
				Required:      true,
				Description:   "The numeric ID of the pull request.",
				Validators:    []validator.Int64{int64validator.AtLeast(1)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"reviewer_id": schema.StringAttribute{
				Required: true,
				Description: "The ID of the identity that reviews: a user, or a group or team. A group or team " +
					"cannot vote directly; a vote of one of its members is rolled up into it.",
				Validators:    []validator.String{gitPullRequestReviewerUUIDValidator{}},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"is_required": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Whether the reviewer is required. A reviewer the service made required through a branch policy stays required.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"is_flagged": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Whether the reviewer is flagged for attention on the pull request.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"has_declined": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Description: "Whether the reviewer has declined to review the pull request. The service accepts the " +
					"change only from the reviewer, so only the identity running Terraform can decline for itself.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"vote": schema.Int64Attribute{
				Computed: true,
				Description: "The vote the reviewer holds: `10` approved, `5` approved with suggestions, `0` no vote, " +
					"`-5` waiting for the author, `-10` rejected. Read-only: only the reviewer can vote.",
			},
			"voted_for": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The groups or teams the reviewer's vote was rolled up into.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":           schema.StringAttribute{Computed: true, Description: "The ID of the group or team."},
						"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the group or team."},
						"unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name of the group or team."},
						"vote":         schema.Int64Attribute{Computed: true, Description: "The vote the group or team holds."},
					},
				},
			},
			"display_name": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the reviewer.",
			},
			"descriptor": schema.StringAttribute{
				Computed:      true,
				Description:   "The graph descriptor of the reviewer.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"is_deleted_in_origin": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the identity of the reviewer was deleted from the directory it came from.",
			},
		},
	}
}
