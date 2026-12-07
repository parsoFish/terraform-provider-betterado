//go:build (all || resource_branch_policy_proof_of_presence) && !exclude_resource_branch_policy_proof_of_presence

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccBranchPolicyProofOfPresence_attributes creates the policy with a
// non-blocking scope on a branch, changes every writable attribute, and imports it.
func TestAccBranchPolicyProofOfPresence_attributes(t *testing.T) {
	proofOfPresenceSkipUnlessEntra(t)
	projectID := SharedFixtureProjectID(t)
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             proofOfPresenceAcc.destroyed,
		Steps:                    proofOfPresenceAcc.attributesSteps(projectID, repoName),
	})
}
