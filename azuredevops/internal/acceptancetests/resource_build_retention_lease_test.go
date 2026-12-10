//go:build (all || resource_build_retention_lease) && !exclude_resource_build_retention_lease

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const buildRetentionLeaseRunVar = "build03_lease_run"

func hclBuildRetentionLease(pipelineName, owner string, days int, protect bool) string {
	return build03AccRunHCL(pipelineName, buildRetentionLeaseRunVar) + fmt.Sprintf(`
resource "betterado_build_retention_lease" "test" {
  project_id       = data.betterado_project.fixture.id
  run_id           = var.build03_lease_run
  definition_id    = betterado_build_definition.run.id
  owner_id         = %q
  days_valid       = %d
  protect_pipeline = %t
}
`, owner, days, protect)
}

// TestAccBuildRetentionLease_basic leases a run of a pipeline the test creates (a pipeline that
// queues a run when created, on the fixture project's repository) under an owner of its own, then
// changes the lease's duration and pipeline protection, imports it, and checks each state against
// the API. The lease is removed on destroy, before the pipeline.
func TestAccBuildRetentionLease_basic(t *testing.T) {
	build03AccFixtureEnabled(t)
	pipeline := testutils.GenerateResourceName()
	owner := testutils.GenerateResourceName()
	var run build03AccRun
	tf := "betterado_build_retention_lease.test"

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
				Config: build03AccRunHCL(pipeline, buildRetentionLeaseRunVar),
				Check:  build03AccAwaitRun(t, buildRetentionLeaseRunVar, &run),
			},
			{
				Config: hclBuildRetentionLease(pipeline, owner, 30, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrPtr(tf, "run_id", &run.BuildIDText),
					resource.TestCheckResourceAttrPair(tf, "definition_id", "betterado_build_definition.run", "id"),
					resource.TestCheckResourceAttr(tf, "owner_id", owner),
					resource.TestCheckResourceAttr(tf, "days_valid", "30"),
					resource.TestCheckResourceAttr(tf, "protect_pipeline", "false"),
					resource.TestCheckResourceAttrSet(tf, "created_on"),
					resource.TestCheckResourceAttrSet(tf, "valid_until"),
					checkBuildRetentionLeaseLive(tf, owner, 30, false),
				),
			},
			{
				Config:             hclBuildRetentionLease(pipeline, owner, 30, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: a longer lease that also protects the pipeline.
			{
				Config: hclBuildRetentionLease(pipeline, owner, 90, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "days_valid", "90"),
					resource.TestCheckResourceAttr(tf, "protect_pipeline", "true"),
					checkBuildRetentionLeaseLive(tf, owner, 90, true),
				),
			},
			{
				Config:             hclBuildRetentionLease(pipeline, owner, 90, true),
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
		lease, err := clients.BuildClient.GetRetentionLease(context.Background(), build.GetRetentionLeaseArgs{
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

// checkBuildRetentionLeaseDestroyed asserts the leases of the state are gone from the service. The
// service answers a lease it does not have with HTTP 404, or with a 500 NullReferenceException.
func checkBuildRetentionLeaseDestroyed(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return err
	}
	for address, res := range s.RootModule().Resources {
		if res.Type != "betterado_build_retention_lease" || strings.HasPrefix(address, "data.") {
			continue
		}
		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("lease id %q is not a number", res.Primary.ID)
		}
		err = testutils.EventuallyGone(func() error {
			_, getErr := clients.BuildClient.GetRetentionLease(context.Background(), build.GetRetentionLeaseArgs{
				Project: converter.String(SharedFixtureProjectName),
				LeaseId: converter.Int(id),
			})
			if getErr == nil {
				return fmt.Errorf("lease %d still exists", id)
			}
			if utils.ResponseWasNotFound(getErr) ||
				(utils.ResponseWasStatusCode(getErr, 500) && utils.ResponseWasTypeKey(getErr, "NullReferenceException")) {
				return nil
			}
			return getErr
		})
		if err != nil {
			return err
		}
	}
	return nil
}
