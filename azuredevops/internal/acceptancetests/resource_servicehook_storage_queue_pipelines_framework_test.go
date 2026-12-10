//go:build (all || resource_servicehook_storage_queue_pipelines) && !exclude_resource_servicehook_storage_queue_pipelines

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const (
	sqpAccName    = "teststorageacc"
	sqpAccKey     = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	sqpAccNode    = "betterado_servicehook_storage_queue_pipelines.fw_test"
	sqpAccQueue   = "acctest-queue"
	sqpAccQueueUp = "acctest-queue-renamed"
)

// sqpImportStep imports the subscription by ID; account_key is write-only (the
// service never returns it), so it is the one attribute exempt from verification.
func sqpImportStep() resource.TestStep {
	return resource.TestStep{
		ResourceName:            sqpAccNode,
		ImportState:             true,
		ImportStateVerify:       true,
		ImportStateVerifyIgnore: []string{"account_key"},
	}
}

// sqpComputedChecks asserts every server-computed attribute is populated.
func sqpComputedChecks() resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttrSet(sqpAccNode, "id"),
		resource.TestCheckResourceAttrSet(sqpAccNode, "created_by"),
		resource.TestCheckResourceAttrSet(sqpAccNode, "created_date"),
		resource.TestCheckResourceAttrSet(sqpAccNode, "modified_by"),
		resource.TestCheckResourceAttrSet(sqpAccNode, "modified_date"),
		resource.TestCheckResourceAttrSet(sqpAccNode, "event_description"),
		resource.TestCheckResourceAttrSet(sqpAccNode, "action_description"),
		resource.TestCheckResourceAttrSet(sqpAccNode, "probation_retries"),
		resource.TestCheckResourceAttrSet(sqpAccNode, "resource_version"),
	)
}

func sqpHCL(projectID, extra, event string) string {
	return fmt.Sprintf(`
resource "betterado_servicehook_storage_queue_pipelines" "fw_test" {
  project_id   = %[1]q
  account_name = %[2]q
  account_key  = %[3]q
%[4]s
%[5]s
}
`, projectID, sqpAccName, sqpAccKey, extra, event)
}

func TestAccServicehookStorageQueuePipelinesFramework_basic(t *testing.T) {
	fixture := SharedReleaseFixture(t) // reuses betterado-standing-demo — no new project

	stageEvent := func(state, result string) string {
		resultLine := ""
		if result != "" {
			resultLine = fmt.Sprintf("    stage_result_filter = %q\n", result)
		}
		return fmt.Sprintf(`
  stage_state_changed_event {
    stage_state_filter  = %q
%s  }
`, state, resultLine)
	}
	base := func(queue string, ttl, visi int) string {
		return fmt.Sprintf("  queue_name   = %q\n  ttl          = %d\n  visi_timeout = %d\n", queue, ttl, visi)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookStorageQueuePipelinesFrameworkDestroyed,
		Steps: []resource.TestStep{
			// Step 1: create + assert read-back + capture evidence
			{
				Config: sqpHCL(fixture.ProjectID, base(sqpAccQueue, 3600, 30), stageEvent("Completed", "Succeeded")),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(sqpAccNode, "project_id", fixture.ProjectID),
					resource.TestCheckResourceAttr(sqpAccNode, "account_name", sqpAccName),
					resource.TestCheckResourceAttr(sqpAccNode, "queue_name", sqpAccQueue),
					resource.TestCheckResourceAttr(sqpAccNode, "account_key", sqpAccKey),
					resource.TestCheckResourceAttr(sqpAccNode, "ttl", "3600"),
					resource.TestCheckResourceAttr(sqpAccNode, "visi_timeout", "30"),
					resource.TestCheckResourceAttr(sqpAccNode, "status", "enabled"),
					resource.TestCheckResourceAttr(sqpAccNode, "resource_version", "5.1-preview.1"),
					resource.TestCheckResourceAttr(sqpAccNode, "probation_retries", "0"),
					resource.TestCheckResourceAttr(sqpAccNode, "stage_state_changed_event.0.stage_state_filter", "Completed"),
					resource.TestCheckResourceAttr(sqpAccNode, "stage_state_changed_event.0.stage_result_filter", "Succeeded"),
					sqpComputedChecks(),
					captureServicehookStorageQueueEvidence(sqpAccNode),
				),
			},
			// Step 2: idempotency
			{
				Config:             sqpHCL(fixture.ProjectID, base(sqpAccQueue, 3600, 30), stageEvent("Completed", "Succeeded")),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 3: update the queue, timings and the event filter in place
			{
				Config: sqpHCL(fixture.ProjectID, base(sqpAccQueueUp, 7200, 60), stageEvent("Running", "")),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(sqpAccNode, "queue_name", sqpAccQueueUp),
					resource.TestCheckResourceAttr(sqpAccNode, "ttl", "7200"),
					resource.TestCheckResourceAttr(sqpAccNode, "visi_timeout", "60"),
					resource.TestCheckResourceAttr(sqpAccNode, "stage_state_changed_event.0.stage_state_filter", "Running"),
					resource.TestCheckNoResourceAttr(sqpAccNode, "stage_state_changed_event.0.stage_result_filter"),
					sqpComputedChecks(),
				),
			},
			{
				Config:             sqpHCL(fixture.ProjectID, base(sqpAccQueueUp, 7200, 60), stageEvent("Running", "")),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 5: import
			sqpImportStep(),
		},
	})
}

// TestAccServicehookStorageQueuePipelinesFramework_runStateChanged exercises the
// run-state-changed event block with every filter set, then edits and imports it.
func TestAccServicehookStorageQueuePipelinesFramework_runStateChanged(t *testing.T) {
	fixture := SharedReleaseFixture(t)

	queue := fmt.Sprintf("  queue_name = %q\n", sqpAccQueue)
	run := func(state, result string) string {
		return fmt.Sprintf(`
  run_state_changed_event {
    run_state_filter  = %q
    run_result_filter = %q
  }
`, state, result)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookStorageQueuePipelinesFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: sqpHCL(fixture.ProjectID, queue, run("Completed", "Failed")),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(sqpAccNode, "run_state_changed_event.0.run_state_filter", "Completed"),
					resource.TestCheckResourceAttr(sqpAccNode, "run_state_changed_event.0.run_result_filter", "Failed"),
					resource.TestCheckResourceAttr(sqpAccNode, "stage_state_changed_event.#", "0"),
					sqpComputedChecks(),
				),
			},
			{
				Config:             sqpHCL(fixture.ProjectID, queue, run("Completed", "Failed")),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: sqpHCL(fixture.ProjectID, queue, run("Completed", "Succeeded")),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(sqpAccNode, "run_state_changed_event.0.run_result_filter", "Succeeded"),
				),
			},
			sqpImportStep(),
		},
	})
}

// TestAccServicehookStorageQueuePipelinesFramework_writableFields sets every
// writable attribute added beyond the original schema to a non-default value,
// then changes them in an update step.
func TestAccServicehookStorageQueuePipelinesFramework_writableFields(t *testing.T) {
	fixture := SharedReleaseFixture(t)

	event := "  run_state_changed_event {\n    run_state_filter = \"Completed\"\n  }\n"
	extra := func(status, details, messages, detailed, justification, version string) string {
		versionLine := ""
		if version != "" {
			versionLine = fmt.Sprintf("  resource_version          = %q\n", version)
		}
		identityID := fixture.ApproverID // a real project-group identity: the service resolves both inputs
		return fmt.Sprintf(`
  queue_name                = %q
  status                    = %q
  resource_details_to_send  = %q
  messages_to_send          = %q
  detailed_messages_to_send = %q
  business_justification    = %q
  team_id                   = %q
  subscriber_id             = %q
%s`, sqpAccQueue, status, details, messages, detailed, justification, identityID, identityID, versionLine)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookStorageQueuePipelinesFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: sqpHCL(fixture.ProjectID, extra("disabledByUser", "minimal", "markdown", "none", "audit trail", "1.0-preview.1"), event),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(sqpAccNode, "status", "disabledByUser"),
					resource.TestCheckResourceAttr(sqpAccNode, "resource_version", "1.0-preview.1"),
					resource.TestCheckResourceAttr(sqpAccNode, "resource_details_to_send", "minimal"),
					resource.TestCheckResourceAttr(sqpAccNode, "messages_to_send", "markdown"),
					resource.TestCheckResourceAttr(sqpAccNode, "detailed_messages_to_send", "none"),
					resource.TestCheckResourceAttr(sqpAccNode, "business_justification", "audit trail"),
					resource.TestCheckResourceAttr(sqpAccNode, "team_id", fixture.ApproverID),
					resource.TestCheckResourceAttr(sqpAccNode, "subscriber_id", fixture.ApproverID),
					captureServicehookStorageQueueEvidence(sqpAccNode),
					sqpComputedChecks(),
				),
			},
			{
				Config:             sqpHCL(fixture.ProjectID, extra("disabledByUser", "minimal", "markdown", "none", "audit trail", "1.0-preview.1"), event),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: sqpHCL(fixture.ProjectID, extra("enabled", "none", "html", "text", "revised", "5.1-preview.1"), event),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(sqpAccNode, "status", "enabled"),
					resource.TestCheckResourceAttr(sqpAccNode, "resource_version", "5.1-preview.1"),
					resource.TestCheckResourceAttr(sqpAccNode, "resource_details_to_send", "none"),
					resource.TestCheckResourceAttr(sqpAccNode, "messages_to_send", "html"),
					resource.TestCheckResourceAttr(sqpAccNode, "detailed_messages_to_send", "text"),
					resource.TestCheckResourceAttr(sqpAccNode, "business_justification", "revised"),
				),
			},
			// Back to the service defaults: "all" is the default for every payload option.
			{
				Config: sqpHCL(fixture.ProjectID, extra("enabled", "all", "all", "all", "revised", ""), event),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(sqpAccNode, "resource_details_to_send", "all"),
					resource.TestCheckResourceAttr(sqpAccNode, "messages_to_send", "all"),
					resource.TestCheckResourceAttr(sqpAccNode, "detailed_messages_to_send", "all"),
				),
			},
			sqpImportStep(),
		},
	})
}

// TestAccServicehookStorageQueuePipelinesFramework_events walks one subscription
// through the event types the basic tests do not cover and rejects a config with
// no event block.
func TestAccServicehookStorageQueuePipelinesFramework_events(t *testing.T) {
	fixture := SharedReleaseFixture(t)

	queue := fmt.Sprintf("  queue_name = %q\n", sqpAccQueue)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookStorageQueuePipelinesFrameworkDestroyed,
		Steps: []resource.TestStep{
			{
				Config:      sqpHCL(fixture.ProjectID, queue, ""),
				ExpectError: regexp.MustCompile(`Invalid event configuration`),
			},
			{
				Config: sqpHCL(fixture.ProjectID, queue, `
  job_state_changed_event {
    job_state_filter  = "Completed"
    job_result_filter = "Failed"
  }
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(sqpAccNode, "job_state_changed_event.0.job_state_filter", "Completed"),
					resource.TestCheckResourceAttr(sqpAccNode, "job_state_changed_event.0.job_result_filter", "Failed"),
					resource.TestCheckResourceAttr(sqpAccNode, "resource_version", "5.1-preview.1"),
					sqpComputedChecks(),
				),
			},
			{
				Config: sqpHCL(fixture.ProjectID, queue, `
  job_state_changed_event {
    job_state_filter  = "Completed"
    job_result_filter = "Failed"
  }
`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			sqpImportStep(),
			{
				Config: sqpHCL(fixture.ProjectID, queue, `
  approval_pending_event {
    environment_name = "production"
  }
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(sqpAccNode, "approval_pending_event.0.environment_name", "production"),
					resource.TestCheckResourceAttr(sqpAccNode, "job_state_changed_event.#", "0"),
					sqpComputedChecks(),
				),
			},
			sqpImportStep(),
			{
				Config: sqpHCL(fixture.ProjectID, queue, `
  approval_completed_event {
    environment_name = "production"
  }
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(sqpAccNode, "approval_completed_event.0.environment_name", "production"),
					resource.TestCheckResourceAttr(sqpAccNode, "approval_pending_event.#", "0"),
					sqpComputedChecks(),
				),
			},
			sqpImportStep(),
			{
				Config: sqpHCL(fixture.ProjectID, queue, `
  check_updated_event {
    resource_type = "environment"
  }
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(sqpAccNode, "check_updated_event.0.resource_type", "environment"),
					resource.TestCheckResourceAttr(sqpAccNode, "resource_version", "1.0-preview.1"),
					resource.TestCheckResourceAttr(sqpAccNode, "approval_completed_event.#", "0"),
					sqpComputedChecks(),
				),
			},
			{
				Config: sqpHCL(fixture.ProjectID, queue, `
  check_updated_event {
    resource_type = "environment"
  }
`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			sqpImportStep(),
		},
	})
}

// checkServicehookStorageQueuePipelinesFrameworkDestroyed verifies the subscription
// is gone after destroy. Uses getDirectClient (defined in resource_task_group_test.go)
// because the provider the test harness starts runs in another process.
func checkServicehookStorageQueuePipelinesFrameworkDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("checkServicehookStorageQueuePipelinesFrameworkDestroyed: build client: %w", err)
	}

	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_servicehook_storage_queue_pipelines" {
			continue
		}
		subID, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("invalid subscription ID %q: %w", res.Primary.ID, err)
		}
		if err := testutils.EventuallyGone(func() error {
			_, err := clients.ServiceHooksClient.GetSubscription(context.Background(), servicehooks.GetSubscriptionArgs{
				SubscriptionId: &subID,
			})
			if err == nil {
				return fmt.Errorf("servicehook subscription %s still exists after destroy", res.Primary.ID)
			}
			if !utils.ResponseWasNotFound(err) {
				return fmt.Errorf("looking up servicehook subscription %s: %w", res.Primary.ID, err)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// captureServicehookStorageQueueEvidence performs a live ADO REST GET of the
// created subscription and persists it as forge demo live-evidence (before destroy).
// Best-effort: a capture failure never fails the acceptance test.
func captureServicehookStorageQueueEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		subID, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return nil
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil // best-effort; do not fail the test
		}
		subscription, err := clients.ServiceHooksClient.GetSubscription(context.Background(), servicehooks.GetSubscriptionArgs{
			SubscriptionId: &subID,
		})
		if err != nil || subscription == nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		apiURL := fmt.Sprintf("%s/_apis/hooks/subscriptions/%s?api-version=7.1", orgURL, subID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-storage-queue", apiURL, subscription)
		return nil
	}
}
