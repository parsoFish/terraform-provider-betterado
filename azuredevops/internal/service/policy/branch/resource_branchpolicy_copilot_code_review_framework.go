package branch

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// copilotCodeReviewSpec describes the "Automatic Copilot code review" branch
// policy: it requests a Copilot code review when a pull request is created
// against a branch in scope.
var copilotCodeReviewSpec = scopeOnlySpec("_branch_policy_copilot_code_review", CopilotCodeReview, "Automatic Copilot code review")

// NewCopilotCodeReviewResource returns the betterado_branch_policy_copilot_code_review resource.
func NewCopilotCodeReviewResource() resource.Resource {
	return policybase.NewResource(copilotCodeReviewSpec)
}

// NewCopilotCodeReviewDataSource returns the betterado_branch_policy_copilot_code_review data source.
func NewCopilotCodeReviewDataSource() datasource.DataSource {
	return policybase.NewDataSource(copilotCodeReviewSpec)
}
