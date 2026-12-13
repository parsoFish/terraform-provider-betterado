package branch

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// autoReviewerPolicySettings is the shape of the service's settings object.
type autoReviewerPolicySettings struct {
	SubmitterCanVote     bool     `json:"creatorVoteCounts"`
	AutoReviewerIds      []string `json:"requiredReviewerIds"`
	PathFilters          []string `json:"filenamePatterns"`
	DisplayMessage       string   `json:"message"`
	MinimumApproverCount int      `json:"minimumApproverCount"`
}

// autoReviewersSpec describes betterado_branch_policy_auto_reviewers.
var autoReviewersSpec = policybase.Spec{
	TypeSuffix:      "_branch_policy_auto_reviewers",
	TypeID:          AutoReviewers,
	Subject:         "branch policy auto reviewers",
	Layout:          branchSettingsLayout,
	Data:            branchDataText,
	DataDescription: "Reads one Required reviewers branch policy configuration.",
	Noun:            "required reviewers",
	Wire:            func() any { return &autoReviewerPolicySettings{} },
	Fields: []policybase.Field{
		{
			Attr: "auto_reviewer_ids", Key: "requiredReviewerIds",
			Schema: rschema.ListAttribute{ElementType: types.StringType, Required: true},
		},
		{Attr: "path_filters", Key: "filenamePatterns", Schema: stringListSetting()},
		{
			Attr: "message", Key: "message",
			Schema: rschema.StringAttribute{Optional: true, Computed: true, Default: policybase.StaticString("")},
		},
		{Attr: "submitter_can_vote", Key: "creatorVoteCounts", Schema: boolSetting(false)},
		{
			Attr: "minimum_number_of_reviewers", Key: "minimumApproverCount",
			Schema: rschema.Int64Attribute{Optional: true, Computed: true, Default: policybase.StaticInt64(1)},
		},
	},
}

// NewAutoReviewersResource returns the betterado_branch_policy_auto_reviewers resource.
func NewAutoReviewersResource() resource.Resource { return policybase.NewResource(autoReviewersSpec) }

// NewAutoReviewersDataSource returns the betterado_branch_policy_auto_reviewers data source.
func NewAutoReviewersDataSource() datasource.DataSource {
	return policybase.NewDataSource(autoReviewersSpec)
}
