//go:build (all || resource_build_retention_lease) && !exclude_resource_build_retention_lease

package acceptancetests

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func hclBuildRetentionLease(run build03AccRun, owner string, days int, protect bool) string {
	return build03AccProjectHCL() + fmt.Sprintf(`
resource "betterado_build_retention_lease" "test" {
  project_id       = data.betterado_project.fixture.id
  run_id           = %d
  definition_id    = %d
  owner_id         = %q
  days_valid       = %d
  protect_pipeline = %t
}
`, run.BuildID, run.DefinitionID, owner, days, protect)
}

// TestAccBuildRetentionLease_basic leases the fixture project's persistent run under an owner of
// its own, then changes the lease's duration and pipeline protection, imports it, and checks each
// state against the API. The lease is removed on destroy.
func TestAccBuildRetentionLease_basic(t *testing.T) {
	run := build03AccFixtureRun(t)
	owner := testutils.GenerateResourceName()
	tf := "betterado_build_retention_lease.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildRetentionLeaseDestroyed(run.BuildID),
		Steps: []resource.TestStep{
			{
				Config: hclBuildRetentionLease(run, owner, 30, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttr(tf, "run_id", fmt.Sprint(run.BuildID)),
					resource.TestCheckResourceAttr(tf, "definition_id", fmt.Sprint(run.DefinitionID)),
					resource.TestCheckResourceAttr(tf, "owner_id", owner),
					resource.TestCheckResourceAttr(tf, "days_valid", "30"),
					resource.TestCheckResourceAttr(tf, "protect_pipeline", "false"),
					resource.TestCheckResourceAttrSet(tf, "created_on"),
					resource.TestCheckResourceAttrSet(tf, "valid_until"),
					checkBuildRetentionLeaseLive(tf, owner, 30, false),
				),
			},
			{
				Config:             hclBuildRetentionLease(run, owner, 30, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: a longer lease that also protects the pipeline.
			{
				Config: hclBuildRetentionLease(run, owner, 90, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "days_valid", "90"),
					resource.TestCheckResourceAttr(tf, "protect_pipeline", "true"),
					checkBuildRetentionLeaseLive(tf, owner, 90, true),
				),
			},
			{
				Config:             hclBuildRetentionLease(run, owner, 90, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					id, err := build03AccAttr(s, tf, "id")
					if err != nil {
						return "", err
					}
					project, err := build03AccAttr(s, tf, "project_id")
					return project + "/" + id, err
				},
			},
		},
	})
}

// checkBuildRetentionLeaseLive reads the lease behind a resource node from the API and compares it
// with what Terraform holds and with the expectation.
func checkBuildRetentionLeaseLive(tfNode, owner string, days int, protect bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		idText, err := build03AccAttr(s, tfNode, "id")
		if err != nil {
			return err
		}
		id, err := strconv.Atoi(idText)
		if err != nil {
			return fmt.Errorf("lease id %q is not a number", idText)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		lease, err := clients.BuildClient.GetRetentionLease(clients.Ctx, build.GetRetentionLeaseArgs{
			Project: converter.String(SharedFixtureProjectName),
			LeaseId: converter.Int(id),
		})
		if err != nil {
			return fmt.Errorf("reading lease %d: %w", id, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-build-retention-lease",
			fmt.Sprintf("%s/%s/_apis/build/retention/leases/%d?api-version=7.1-preview.2", build03AccOrgURL(), SharedFixtureProjectName, id), lease)

		if lease.OwnerId == nil || *lease.OwnerId != owner {
			return fmt.Errorf("lease owner is %v, want %s", lease.OwnerId, owner)
		}
		if lease.ProtectPipeline == nil || *lease.ProtectPipeline != protect {
			return fmt.Errorf("lease protectPipeline is %v, want %t", lease.ProtectPipeline, protect)
		}
		if lease.CreatedOn == nil || lease.ValidUntil == nil {
			return fmt.Errorf("lease has no dates: %+v", lease)
		}
		// The service reports the last valid day, so the span is the requested days to within a day.
		span := lease.ValidUntil.Time.Sub(lease.CreatedOn.Time)
		want := time.Duration(days) * 24 * time.Hour
		if span < want-24*time.Hour || span > want+24*time.Hour {
			return fmt.Errorf("lease is valid for %s, want %d days", span, days)
		}
		return nil
	}
}

// checkBuildRetentionLeaseDestroyed asserts the lease is no longer listed among the leases of the run.
func checkBuildRetentionLeaseDestroyed(runID int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		for _, res := range s.RootModule().Resources {
			if res.Type != "betterado_build_retention_lease" {
				continue
			}
			id := res.Primary.ID
			err := testutils.EventuallyGone(func() error {
				list, listErr := clients.BuildClient.GetRetentionLeasesForBuild(clients.Ctx, build.GetRetentionLeasesForBuildArgs{
					Project: converter.String(SharedFixtureProjectName),
					BuildId: converter.Int(runID),
				})
				if listErr != nil {
					return listErr
				}
				for _, l := range *list {
					if l.LeaseId != nil && strconv.Itoa(*l.LeaseId) == id {
						return fmt.Errorf("lease %s still exists", id)
					}
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
		return nil
	}
}
