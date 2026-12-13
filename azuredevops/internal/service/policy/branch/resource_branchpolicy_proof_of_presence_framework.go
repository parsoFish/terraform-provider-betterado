package branch

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// proofOfPresenceSpec describes the "Proof Of Presence" branch policy: it
// requires a successful proof of presence for a pull request against a branch
// in scope. The service accepts it only in an organization connected to an
// Entra tenant ("Proof of presence no tenants configured" otherwise).
var proofOfPresenceSpec = scopeOnlySpec("_branch_policy_proof_of_presence", ProofOfPresence, "Proof Of Presence")

// NewProofOfPresenceResource returns the betterado_branch_policy_proof_of_presence resource.
func NewProofOfPresenceResource() resource.Resource {
	return policybase.NewResource(proofOfPresenceSpec)
}

// NewProofOfPresenceDataSource returns the betterado_branch_policy_proof_of_presence data source.
func NewProofOfPresenceDataSource() datasource.DataSource {
	return policybase.NewDataSource(proofOfPresenceSpec)
}
