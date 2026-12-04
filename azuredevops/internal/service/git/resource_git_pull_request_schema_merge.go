package git

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// gitPullRequestMergeOptionsAttrTypes is the shape of the merge_options object.
var gitPullRequestMergeOptionsAttrTypes = map[string]attr.Type{
	"conflict_authorship_commits":   types.BoolType,
	"detect_rename_false_positives": types.BoolType,
	"disable_renames":               types.BoolType,
}

// gitPullRequestReviewerAttrTypes is the shape of one entry of the reviewers list.
var gitPullRequestReviewerAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"display_name": types.StringType,
	"unique_name":  types.StringType,
	"vote":         types.Int64Type,
	"is_required":  types.BoolType,
	"has_declined": types.BoolType,
	"is_flagged":   types.BoolType,
}

// gitPullRequestMergeAttributes returns the attributes of base together with the ones that describe
// the merge of the pull request, its properties, its work items and its reviewers.
func gitPullRequestMergeAttributes(base map[string]schema.Attribute) map[string]schema.Attribute {
	out := make(map[string]schema.Attribute, len(base)+12)
	for name, a := range base {
		out[name] = a
	}

	out["source_repository_id"] = schema.StringAttribute{
		Optional: true,
		Description: "The ID of the repository that holds the source branch, for a pull request from a fork to its " +
			"upstream. Leave it unset when the source branch is in `repository_id`.",
		Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
	}
	out["merge_options"] = schema.SingleNestedAttribute{
		Optional:    true,
		Computed:    true,
		Description: "Options of the merge the service runs every time the source branch changes.",
		Attributes: map[string]schema.Attribute{
			"conflict_authorship_commits": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Whether conflict resolutions made during the merge are kept in separate commits to preserve authorship.",
			},
			"detect_rename_false_positives": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Whether the merge guards against false positives of rename detection.",
			},
			"disable_renames": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Whether rename detection is switched off during the merge.",
			},
		},
	}
	out["properties"] = schema.MapAttribute{
		Optional:    true,
		Computed:    true,
		ElementType: types.StringType,
		Description: "External key/value properties of the pull request. When unset, properties are not managed.",
		Validators: []validator.Map{
			mapvalidator.KeysAre(stringvalidator.LengthAtLeast(1)),
		},
	}
	out["work_item_ids"] = schema.SetAttribute{
		Optional:    true,
		Computed:    true,
		ElementType: types.Int64Type,
		Description: "The IDs of the work items linked to the pull request. When unset, links are not managed.",
	}
	out["reviewers"] = schema.ListNestedAttribute{
		Computed: true,
		Description: "The reviewers of the pull request and their votes, including those a branch policy added. " +
			"Reviewers are managed outside this resource.",
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"id":           schema.StringAttribute{Computed: true, Description: "The identity ID of the reviewer."},
				"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the reviewer."},
				"unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name of the reviewer."},
				"vote": schema.Int64Attribute{
					Computed:    true,
					Description: "The vote: 10 approved, 5 approved with suggestions, 0 no vote, -5 waiting for the author, -10 rejected.",
				},
				"is_required":  schema.BoolAttribute{Computed: true, Description: "Whether the reviewer is required."},
				"has_declined": schema.BoolAttribute{Computed: true, Description: "Whether the reviewer declined to review."},
				"is_flagged":   schema.BoolAttribute{Computed: true, Description: "Whether the reviewer is flagged for attention."},
			},
		},
	}
	out["last_merge_source_commit_id"] = schema.StringAttribute{
		Computed:    true,
		Description: "The ID of the commit at the head of the source branch at the time of the last merge.",
	}
	out["last_merge_target_commit_id"] = schema.StringAttribute{
		Computed:    true,
		Description: "The ID of the commit at the head of the target branch at the time of the last merge.",
	}
	out["merge_failure_message"] = schema.StringAttribute{
		Computed:    true,
		Description: "Why the last merge failed; null when it did not.",
	}
	out["merge_failure_type"] = schema.StringAttribute{
		Computed:    true,
		Description: "The kind of failure of the last merge: `none`, `unknown`, `caseSensitive` or `objectTooLarge`.",
	}
	out["merge_status"] = schema.StringAttribute{
		Computed: true,
		Description: "The status of the last merge: `notSet`, `queued`, `conflicts`, `succeeded`, `rejectedByPolicy` or " +
			"`failure`. The merge runs asynchronously.",
	}
	out["supports_iterations"] = schema.BoolAttribute{
		Computed:    true,
		Description: "Whether the pull request supports iterations: pushes to the source branch reviewed one by one.",
	}
	return out
}
