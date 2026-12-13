package branch

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// mergeTypePolicySettings is the shape of the service's settings object.
type mergeTypePolicySettings struct {
	AllowSquash        bool `json:"allowSquash"`
	AllowRebase        bool `json:"allowRebase"`
	AllowNoFastForward bool `json:"allowNoFastForward"`
	AllowRebaseMerge   bool `json:"allowRebaseMerge"`
}

// mergeTypesSpec describes betterado_branch_policy_merge_types.
var mergeTypesSpec = policybase.Spec{
	TypeSuffix:      "_branch_policy_merge_types",
	TypeID:          MergeTypes,
	Subject:         "branch policy merge types",
	Layout:          branchSettingsLayout,
	Data:            branchDataText,
	DataDescription: "Reads one Require a merge strategy branch policy configuration.",
	Noun:            "merge types",
	Wire:            func() any { return &mergeTypePolicySettings{} },
	Fields: []policybase.Field{
		{Attr: "allow_squash", Key: "allowSquash", Schema: boolSetting(false)},
		{Attr: "allow_rebase_and_fast_forward", Key: "allowRebase", Schema: boolSetting(false)},
		{Attr: "allow_basic_no_fast_forward", Key: "allowNoFastForward", Schema: boolSetting(false)},
		{Attr: "allow_rebase_with_merge", Key: "allowRebaseMerge", Schema: boolSetting(false)},
	},
}

// NewMergeTypesResource returns the betterado_branch_policy_merge_types resource.
func NewMergeTypesResource() resource.Resource { return policybase.NewResource(mergeTypesSpec) }

// NewMergeTypesDataSource returns the betterado_branch_policy_merge_types data source.
func NewMergeTypesDataSource() datasource.DataSource {
	return policybase.NewDataSource(mergeTypesSpec)
}
