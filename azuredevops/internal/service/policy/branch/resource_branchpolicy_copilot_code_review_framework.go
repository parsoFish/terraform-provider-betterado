package branch

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// copilotCodeReviewKind describes the "Automatic Copilot code review" branch
// policy: it requests a Copilot code review when a pull request is created
// against a branch in scope.
var copilotCodeReviewKind = scopeOnlyBranchPolicyKind{
	resourceSuffix: "_branch_policy_copilot_code_review",
	typeID:         CopilotCodeReview,
	label:          "Automatic Copilot code review",
}

// NewCopilotCodeReviewResource returns the betterado_branch_policy_copilot_code_review resource.
func NewCopilotCodeReviewResource() resource.Resource {
	return &scopeOnlyBranchPolicyResource{kind: copilotCodeReviewKind}
}

// NewCopilotCodeReviewDataSource returns the betterado_branch_policy_copilot_code_review data source.
func NewCopilotCodeReviewDataSource() datasource.DataSource {
	return &scopeOnlyBranchPolicyDataSource{kind: copilotCodeReviewKind}
}
