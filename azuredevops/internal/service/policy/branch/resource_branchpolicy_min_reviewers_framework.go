package branch

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/boolvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// minReviewersSpec describes betterado_branch_policy_min_reviewers.
var minReviewersSpec = policybase.Spec{
	TypeSuffix:      "_branch_policy_min_reviewers",
	TypeID:          MinReviewerCount,
	Subject:         "branch policy min reviewers",
	Layout:          branchSettingsLayout,
	Data:            branchDataText,
	DataDescription: "Reads one Minimum number of reviewers branch policy configuration.",
	Noun:            "minimum number of reviewers",
	Fields: []policybase.Field{
		{
			Attr: "reviewer_count", Key: "minimumApproverCount",
			Schema: rschema.Int64Attribute{
				Optional:   true,
				Computed:   true,
				Default:    policybase.StaticInt64(1),
				Validators: []validator.Int64{int64validator.AtLeast(1)},
			},
		},
		{Attr: "submitter_can_vote", Key: "creatorVoteCounts", Schema: boolSetting(false)},
		{Attr: "allow_completion_with_rejects_or_waits", Key: "allowDownvotes", Schema: boolSetting(false)},
		{
			Attr: "on_last_iteration_require_vote", Key: "requireVoteOnLastIteration",
			Schema: boolSetting(false,
				boolvalidator.ConflictsWith(path.MatchRelative().AtParent().AtName("on_push_reset_approved_votes")),
				boolvalidator.ConflictsWith(path.MatchRelative().AtParent().AtName("on_push_reset_all_votes"))),
		},
		{Attr: "on_each_iteration_require_vote", Key: "requireVoteOnEachIteration", Schema: boolSetting(false)},
		{
			// "Reset approved votes" is the service's resetOnSourcePush; "reset
			// all votes" sets it together with resetRejectionsOnSourcePush. The
			// two attributes conflict in the schema, so this one reads back true
			// only when approvals alone are reset.
			Attr: "on_push_reset_approved_votes", Key: "resetOnSourcePush",
			Schema: boolSetting(false,
				boolvalidator.ConflictsWith(path.MatchRelative().AtParent().AtName("on_push_reset_all_votes")),
				boolvalidator.ConflictsWith(path.MatchRelative().AtParent().AtName("on_last_iteration_require_vote"))),
			Encode: func(_ context.Context, in policybase.Values, out map[string]any) diag.Diagnostics {
				out["resetOnSourcePush"] = in.Bool("on_push_reset_approved_votes").ValueBool() || in.Bool("on_push_reset_all_votes").ValueBool()
				return nil
			},
			Decode: func(_ context.Context, _ *policy.PolicyConfiguration, raw map[string]any) (attr.Value, diag.Diagnostics) {
				resetAll := policybase.BoolCoerce(raw["resetRejectionsOnSourcePush"])
				return types.BoolValue(policybase.BoolCoerce(raw["resetOnSourcePush"]) && !resetAll), nil
			},
		},
		{
			Attr: "on_push_reset_all_votes", Key: "resetRejectionsOnSourcePush",
			Schema: boolSetting(false,
				boolvalidator.ConflictsWith(path.MatchRelative().AtParent().AtName("on_push_reset_approved_votes")),
				boolvalidator.ConflictsWith(path.MatchRelative().AtParent().AtName("on_last_iteration_require_vote"))),
		},
		{Attr: "last_pusher_cannot_approve", Key: "blockLastPusherVote", Schema: boolSetting(false)},
	},
}

// NewMinReviewersResource returns the betterado_branch_policy_min_reviewers resource.
func NewMinReviewersResource() resource.Resource { return policybase.NewResource(minReviewersSpec) }

// NewMinReviewersDataSource returns the betterado_branch_policy_min_reviewers data source.
func NewMinReviewersDataSource() datasource.DataSource {
	return policybase.NewDataSource(minReviewersSpec)
}
