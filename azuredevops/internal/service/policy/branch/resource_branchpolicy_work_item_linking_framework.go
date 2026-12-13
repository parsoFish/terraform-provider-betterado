package branch

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// workItemLinkingSpec describes betterado_branch_policy_work_item_linking: a
// policy whose only setting is its scope.
var workItemLinkingSpec = policybase.Spec{
	TypeSuffix:      "_branch_policy_work_item_linking",
	TypeID:          WorkItemLinking,
	Subject:         "branch policy work item linking",
	Layout:          branchSettingsLayout,
	Data:            branchDataText,
	DataDescription: "Reads one Work item linking branch policy configuration.",
	Noun:            "work item linking",
}

// NewWorkItemLinkingResource returns the betterado_branch_policy_work_item_linking resource.
func NewWorkItemLinkingResource() resource.Resource {
	return policybase.NewResource(workItemLinkingSpec)
}

// NewWorkItemLinkingDataSource returns the betterado_branch_policy_work_item_linking data source.
func NewWorkItemLinkingDataSource() datasource.DataSource {
	return policybase.NewDataSource(workItemLinkingSpec)
}
