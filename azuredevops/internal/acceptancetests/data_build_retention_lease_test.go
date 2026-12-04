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

const buildRetentionLeaseDSRunVar = "build03_leaseds_run"

// buildRetentionLeaseLookup is the selectors of the data source, each an HCL expression (`null` when unset).
type buildRetentionLeaseLookup struct {
	leaseID, buildID, ownerID, definitionID, runID string
}

func hclBuildRetentionLeaseDataSource(pipelineName, owner string, lookup buildRetentionLeaseLookup) string {
	return build03AccRunHCL(pipelineName, buildRetentionLeaseDSRunVar) + fmt.Sprintf(`
resource "betterado_build_retention_lease" "test" {
  project_id       = data.betterado_project.fixture.id
  run_id           = var.build03_leaseds_run
  definition_id    = betterado_build_definition.run.id
  owner_id         = %q
  days_valid       = 30
  protect_pipeline = false
}

data "betterado_build_retention_lease" "test" {
  project_id    = data.betterado_project.fixture.id
  lease_id      = %s
  build_id      = %s
  owner_id      = %s
  definition_id = %s
  run_id        = %s

  depends_on = [betterado_build_retention_lease.test]
}
`, owner, lookup.leaseID, lookup.buildID, lookup.ownerID, lookup.definitionID, lookup.runID)
}

func hclBuildRetentionLeaseDataSourceMissing(pipelineName string) string {
	return build03AccRunHCL(pipelineName, buildRetentionLeaseDSRunVar) + `
data "betterado_build_retention_lease" "test" {
  project_id = data.betterado_project.fixture.id
  lease_id   = 2147483000
}
`
}

// TestAccBuildRetentionLeaseDataSource_lookups creates a lease on a run of a pipeline the test
// creates and finds it again by lease ID, by run (build), by owner, and by owner narrowed to the
// pipeline and run; a lease ID that does not exist is an error. The by-user lookup needs the ID of
// a user who owns a lease, which only a signed-in person has, so it is covered by unit tests
// against the mocked client.
func TestAccBuildRetentionLeaseDataSource_lookups(t *testing.T) {
	build03AccFixtureEnabled(t)
	pipeline := testutils.GenerateResourceName()
	owner := testutils.GenerateResourceName()
	var run build03AccRun
	tf := "data.betterado_build_retention_lease.test"
	lease := "betterado_build_retention_lease.test"
	none := "null"
	owned := func() string { return fmt.Sprintf("%q", owner) }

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
		CheckDestroy: func(s *terraform.State) error {
			if err := checkBuildRetentionLeaseDestroyed(s); err != nil {
				return err
			}
			return checkBuild03AccPipelinesDestroyed(s)
		},
		Steps: []resource.TestStep{
			{
				Config: build03AccRunHCL(pipeline, buildRetentionLeaseDSRunVar),
				Check:  build03AccAwaitRun(t, buildRetentionLeaseDSRunVar, &run),
			},
			{
				Config: hclBuildRetentionLeaseDataSource(pipeline, owner, buildRetentionLeaseLookup{
					leaseID: "betterado_build_retention_lease.test.id", buildID: none, ownerID: none, definitionID: none, runID: none,
				}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "leases.#", "1"),
					resource.TestCheckResourceAttrPair(tf, "leases.0.lease_id", lease, "id"),
					resource.TestCheckResourceAttr(tf, "leases.0.owner_id", owner),
					resource.TestCheckResourceAttrPtr(tf, "leases.0.run_id", &run.BuildIDText),
					resource.TestCheckResourceAttrPair(tf, "leases.0.definition_id", "betterado_build_definition.run", "id"),
					resource.TestCheckResourceAttr(tf, "leases.0.protect_pipeline", "false"),
					resource.TestCheckResourceAttrPair(tf, "leases.0.valid_until", lease, "valid_until"),
				),
			},
			{
				Config: hclBuildRetentionLeaseDataSource(pipeline, owner, buildRetentionLeaseLookup{
					leaseID: none, buildID: "var.build03_leaseds_run", ownerID: none, definitionID: none, runID: none,
				}),
				Check: foundOurLease,
			},
			{
				Config: hclBuildRetentionLeaseDataSource(pipeline, owner, buildRetentionLeaseLookup{
					leaseID: none, buildID: none, ownerID: owned(), definitionID: none, runID: none,
				}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "leases.#", "1"),
					foundOurLease,
				),
			},
			{
				Config: hclBuildRetentionLeaseDataSource(pipeline, owner, buildRetentionLeaseLookup{
					leaseID: none, buildID: none, ownerID: owned(),
					definitionID: "betterado_build_definition.run.id", runID: "var.build03_leaseds_run",
				}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "leases.#", "1"),
					foundOurLease,
				),
			},
			{
				Config: hclBuildRetentionLeaseDataSource(pipeline, owner, buildRetentionLeaseLookup{
					leaseID: none, buildID: none, ownerID: fmt.Sprintf("%q", owner+"-other"),
					definitionID: "betterado_build_definition.run.id", runID: "var.build03_leaseds_run",
				}),
				Check: resource.TestCheckResourceAttr(tf, "leases.#", "0"),
			},
			{
				Config:      hclBuildRetentionLeaseDataSourceMissing(pipeline),
				ExpectError: regexp.MustCompile(`(?s)has no retention lease\s+2147483000`),
			},
		},
	})
}
