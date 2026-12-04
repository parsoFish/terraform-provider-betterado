//go:build (all || data_build_retention_lease) && !exclude_data_build_retention_lease

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// buildRetentionLeaseLookup is the selectors of the data source, each an HCL expression (`null` when unset).
type buildRetentionLeaseLookup struct {
	leaseID, buildID, ownerID, definitionID, runID string
}

func hclBuildRetentionLeaseDataSource(run build03AccRun, owner string, lookup buildRetentionLeaseLookup) string {
	return hclBuildRetentionLease(run, owner, 30, false) + fmt.Sprintf(`
data "betterado_build_retention_lease" "test" {
  project_id    = data.betterado_project.fixture.id
  lease_id      = %s
  build_id      = %s
  owner_id      = %s
  definition_id = %s
  run_id        = %s

  depends_on = [betterado_build_retention_lease.test]
}
`, lookup.leaseID, lookup.buildID, lookup.ownerID, lookup.definitionID, lookup.runID)
}

// TestAccBuildRetentionLeaseDataSource_lookups creates a lease and finds it again by lease ID, by
// run (build), by owner, and by owner narrowed to the pipeline and run; a lease ID that does not
// exist is an error. The by-user lookup needs the ID of a user who owns a lease, which only a
// signed-in person has, so it is covered by unit tests against the mocked client.
func TestAccBuildRetentionLeaseDataSource_lookups(t *testing.T) {
	run := build03AccFixtureRun(t)
	owner := testutils.GenerateResourceName()
	tf := "data.betterado_build_retention_lease.test"
	lease := "betterado_build_retention_lease.test"

	foundOurLease := func(s *terraform.State) error {
		leaseID, err := build03AccAttr(s, lease, "id")
		if err != nil {
			return err
		}
		count, err := build03AccAttr(s, tf, "leases.#")
		if err != nil {
			return err
		}
		for i := 0; ; i++ {
			got, err := build03AccAttr(s, tf, fmt.Sprintf("leases.%d.lease_id", i))
			if err != nil {
				return err
			}
			if got == "" {
				return fmt.Errorf("lease %s is not among the %s leases found", leaseID, count)
			}
			if got == leaseID {
				ownerGot, _ := build03AccAttr(s, tf, fmt.Sprintf("leases.%d.owner_id", i))
				if ownerGot != owner {
					return fmt.Errorf("lease %s has owner %q, want %q", leaseID, ownerGot, owner)
				}
				return nil
			}
		}
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildRetentionLeaseDestroyed(run.BuildID),
		Steps: []resource.TestStep{
			{
				Config: hclBuildRetentionLeaseDataSource(run, owner, buildRetentionLeaseLookup{leaseID: "betterado_build_retention_lease.test.id", buildID: "null", ownerID: "null", definitionID: "null", runID: "null"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "leases.#", "1"),
					resource.TestCheckResourceAttrPair(tf, "leases.0.lease_id", lease, "id"),
					resource.TestCheckResourceAttr(tf, "leases.0.owner_id", owner),
					resource.TestCheckResourceAttr(tf, "leases.0.run_id", fmt.Sprint(run.BuildID)),
					resource.TestCheckResourceAttr(tf, "leases.0.definition_id", fmt.Sprint(run.DefinitionID)),
					resource.TestCheckResourceAttr(tf, "leases.0.protect_pipeline", "false"),
					resource.TestCheckResourceAttrPair(tf, "leases.0.valid_until", lease, "valid_until"),
				),
			},
			{
				Config: hclBuildRetentionLeaseDataSource(run, owner, buildRetentionLeaseLookup{leaseID: "null", buildID: fmt.Sprint(run.BuildID), ownerID: "null", definitionID: "null", runID: "null"}),
				Check:  foundOurLease,
			},
			{
				Config: hclBuildRetentionLeaseDataSource(run, owner, buildRetentionLeaseLookup{leaseID: "null", buildID: "null", ownerID: fmt.Sprintf("%q", owner), definitionID: "null", runID: "null"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "leases.#", "1"),
					foundOurLease,
				),
			},
			{
				Config: hclBuildRetentionLeaseDataSource(run, owner, buildRetentionLeaseLookup{leaseID: "null", buildID: "null", ownerID: fmt.Sprintf("%q", owner), definitionID: fmt.Sprint(run.DefinitionID), runID: fmt.Sprint(run.BuildID)}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "leases.#", "1"),
					foundOurLease,
				),
			},
			{
				Config: hclBuildRetentionLeaseDataSource(run, owner, buildRetentionLeaseLookup{leaseID: "null", buildID: "null", ownerID: fmt.Sprintf("%q", owner+"-other"), definitionID: fmt.Sprint(run.DefinitionID), runID: fmt.Sprint(run.BuildID)}),
				Check:  resource.TestCheckResourceAttr(tf, "leases.#", "0"),
			},
			{
				Config:      build03AccProjectHCL() + "data \"betterado_build_retention_lease\" \"test\" {\n  project_id = data.betterado_project.fixture.id\n  lease_id   = 2147483000\n}\n",
				ExpectError: regexp.MustCompile(`has no retention lease 2147483000`),
			},
		},
	})
}
