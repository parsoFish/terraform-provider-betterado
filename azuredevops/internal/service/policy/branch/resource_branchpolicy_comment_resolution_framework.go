package branch

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// commentResolutionSpec describes betterado_branch_policy_comment_resolution:
// a policy whose only setting is its scope.
var commentResolutionSpec = policybase.Spec{
	TypeSuffix:      "_branch_policy_comment_resolution",
	TypeID:          CommentResolution,
	Subject:         "branch policy comment resolution",
	Layout:          branchSettingsLayout,
	Data:            branchDataText,
	DataDescription: "Reads one Comment requirements branch policy configuration.",
	Noun:            "comment requirements",
}

// NewCommentResolutionResource returns the betterado_branch_policy_comment_resolution resource.
func NewCommentResolutionResource() resource.Resource {
	return policybase.NewResource(commentResolutionSpec)
}

// NewCommentResolutionDataSource returns the betterado_branch_policy_comment_resolution data source.
func NewCommentResolutionDataSource() datasource.DataSource {
	return policybase.NewDataSource(commentResolutionSpec)
}
