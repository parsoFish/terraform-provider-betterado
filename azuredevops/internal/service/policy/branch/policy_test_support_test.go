//go:build all || resource_branchpolicy_scope || resource_branchpolicy_auto_reviewers || resource_branchpolicy_build_validation || resource_branchpolicy_comment_resolution || resource_branchpolicy_merge_types || resource_branchpolicy_min_reviewers || branchpolicy_scope_only || resource_branchpolicy_status_check || resource_branchpolicy_work_item_linking

package branch

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// scopeModel is one scope entry as the tests write fixtures with it.
type scopeModel = policybase.ScopeModel

func scopeAttrTypes() map[string]attr.Type { return policybase.ScopeAttrTypes() }

// flattenScopesFramework reads the scope of a raw settings object.
var flattenScopesFramework = policybase.FlattenScopes

func boolPtr(b bool) *bool { return &b }
