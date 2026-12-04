//go:build (all || data_branch_policy_proof_of_presence) && !exclude_data_branch_policy_proof_of_presence

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccBranchPolicyProofOfPresenceDataSource_basic(t *testing.T) {
	proofOfPresenceSkipUnlessEntra(t)
	projectID := SharedFixtureProjectID(t)
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             proofOfPresenceAcc.destroyed,
		Steps:                    proofOfPresenceAcc.dataSourceSteps(projectID, repoName),
	})
}

// The not-found path needs no tenant: the data source only reads.
func TestAccBranchPolicyProofOfPresenceDataSource_notFound(t *testing.T) {
	projectID := SharedFixtureProjectID(t)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_branch_policy_proof_of_presence" "test" {
  project_id = %q
  id         = "2147483000"
}
`, projectID),
				ExpectError: regexp.MustCompile(`(?s)Policy configuration not found`),
			},
		},
	})
}
