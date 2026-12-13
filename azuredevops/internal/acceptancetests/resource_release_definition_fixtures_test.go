package acceptancetests

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccReleaseDefinition_providerHCLConfig proves that the framework provider
// builds its Azure DevOps client from the HCL provider block
// (org_service_url + personal_access_token), not only from environment variables.
// Before v1.0.1 the framework provider read credentials exclusively from env vars
// and ignored req.Config, so configuring the provider purely via HCL (e.g. a PAT
// sourced from a data source) left the client nil and every framework-resource
// apply failed with "Client not configured".
//
// To prove the credential flows from config and not the environment, the PAT env
// var is cleared for this test; the resource can therefore only succeed if the
// provider reads personal_access_token from the HCL block. Uses resource.Test
// (not ParallelTest) because t.Setenv is incompatible with t.Parallel.
func TestAccReleaseDefinition_providerHCLConfig(t *testing.T) {
	testutils.LockSharedObjects(t)
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	if orgURL == "" || pat == "" {
		t.Skip("AZDO_ORG_SERVICE_URL and AZDO_PERSONAL_ACCESS_TOKEN must be set for this acceptance test")
	}

	// Build the shared fixture while the env credentials are still present.
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()
	tfNode := "betterado_release_definition.test"

	// Clear the PAT env var so the provider can ONLY succeed by reading the
	// credential from the HCL provider block below (the provider-client wiring).
	t.Setenv("AZDO_PERSONAL_ACCESS_TOKEN", "")

	providerBlock := fmt.Sprintf(`
provider "betterado" {
  org_service_url       = %[1]q
  personal_access_token = %[2]q
}
`, orgURL, pat)

	resource.Test(t, resource.TestCase{
		// Custom pre-check: the PAT is supplied via HCL, not the environment, so
		// don't require the PAT env var (testutils.PreCheck would).
		PreCheck: func() {
			if os.Getenv("TF_ACC") == "" {
				t.Skip("TF_ACC must be set for acceptance tests")
			}
		},
		ProtoV6ProviderFactories: testutils.GetMuxProviderFactories(),
		// No CheckDestroy / out-of-band existence check here: those shared helpers
		// build their verification client from the PAT env var, which this test
		// deliberately clears. The proof is that apply + an idempotent re-plan
		// succeed at all — they only can if the provider built its client from the
		// HCL block. terraform still destroys the resource via that same provider
		// at the end of the test.
		Steps: []resource.TestStep{
			{
				Config: providerBlock + hclReleaseDefinitionBasicArraySyntax(name, fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "revision"),
				),
			},
			// Idempotency — re-plan with the HCL-configured provider must be empty.
			{
				Config:             providerBlock + hclReleaseDefinitionBasicArraySyntax(name, fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// hclReleaseDefinitionBasicFixture creates a minimal release definition with one stage,
// referencing a fixture-supplied project ID directly (no inline betterado_project block).
// The fixture (from SharedReleaseFixture) owns and cleans up the project, repo,
// and build definition — this HCL only creates the betterado_release_definition itself.
//
// project_id is the fixture-supplied UUID; no betterado_project resource is emitted here.
// retention_policy + pre/post approvals satisfy VS402982 / VS402877.
func hclReleaseDefinitionBasicFixture(name string, fixture SharedFixtureResult) string {
	return fmt.Sprintf(`
resource "betterado_release_definition" "test" {
  name       = %[1]q
  project_id = %[2]q

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"
    }]

    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
    }]

    pre_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    # ADO requires BOTH pre- and post-deploy approvals (VS402877).
    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]
  }]
}
`, name, fixture.ProjectID)
}

// hclReleaseDefinitionBlockSyntax creates a minimal release definition using
// attribute syntax (stages = [{…}], deploy_phase = [{…}], etc.).
// This is the fixture for TestAccReleaseDefinition_blockSyntax.
func hclReleaseDefinitionBlockSyntax(name string, fixture SharedFixtureResult) string {
	return fmt.Sprintf(`
resource "betterado_release_definition" "test" {
  name       = %[1]q
  project_id = %[2]q

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"
    }]

    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
    }]

    pre_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]
  }]
}
`, name, fixture.ProjectID)
}

// hclReleaseDefinitionBasic creates a minimal release definition with one stage,
// referencing the shared fixture project (no inline betterado_project resource).
// Uses the default agent queue (queue_id omitted from deployment_input since it is optional).
// retention_policy and pre_deploy_approval are included because ADO REST 7.2 requires them
// (VS402982 / VS402877). The schema fields remain Optional — only the test HCL is updated.
func hclReleaseDefinitionBasic(name string, fixture SharedFixtureResult) string {
	return fmt.Sprintf(`
resource "betterado_release_definition" "test" {
  name       = %[1]q
  project_id = %[2]q

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"
    }]

    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
    }]

    pre_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    # ADO requires BOTH pre- and post-deploy approvals to be non-empty on a
    # stage, else create fails with VS402877 ("Pre-approvals or post-approvals
    # … are empty"). The exhaustive _complete test always carried both; the
    # minimal fixtures carried only pre and were never live-run (only _complete
    # was run live), so the gap surfaced when every test was finally
    # run with TF_ACC.
    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]
  }]
}
`, name, fixture.ProjectID)
}

// hclReleaseDefinitionWithDeploymentInput uses data source to get a queue ID for deployment_input.
// Falls back to the "Azure Pipelines" hosted pool (queue 4 is the default in most orgs).
// retention_policy and pre_deploy_approval are included to satisfy ADO REST 7.2 (VS402982/VS402877).
// Uses the shared fixture project — no inline betterado_project resource.
func hclReleaseDefinitionWithDeploymentInput(name string, fixture SharedFixtureResult) string {
	return fmt.Sprintf(`
data "betterado_agent_queue" "test" {
  name       = "Azure Pipelines"
  project_id = %[2]q
}

resource "betterado_release_definition" "test" {
  name       = %[1]q
  project_id = %[2]q

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"

      deployment_input = [{
        queue_id                      = data.betterado_agent_queue.test.id
        timeout_in_minutes            = 0
        job_cancel_timeout_in_minutes = 1
        condition                     = "succeeded()"
      }]
    }]

    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
    }]

    pre_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    # ADO requires BOTH pre- and post-deploy approvals to be non-empty on a
    # stage, else create fails with VS402877 ("Pre-approvals or post-approvals
    # … are empty"). The exhaustive _complete test always carried both; the
    # minimal fixtures carried only pre and were never live-run (only _complete
    # was run live), so the gap surfaced when every test was finally
    # run with TF_ACC.
    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]
  }]
}
`, name, fixture.ProjectID)
}
