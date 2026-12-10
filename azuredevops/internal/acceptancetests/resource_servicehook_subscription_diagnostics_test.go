//go:build (all || resource_servicehook_subscription_diagnostics) && !exclude_resource_servicehook_subscription_diagnostics

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const diagnosticsNode = "betterado_servicehook_subscription_diagnostics.test"

func TestAccServicehookSubscriptionDiagnostics_basic(t *testing.T) {
	fixture := SharedReleaseFixture(t) // reuses betterado-standing-demo, no new project
	url := "https://example.com/" + testutils.GenerateResourceName()

	on := hclServicehookDiagnostics(fixture.ProjectID, url, true, false)
	updated := hclServicehookDiagnostics(fixture.ProjectID, url, false, true)
	subscription := hclServicehookDiagnosticsSubscription(fixture.ProjectID, url)
	subscriptionNode := "betterado_servicehook_webhook_tfs.test"
	var prior map[string]bool

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookDiagnosticsDestroyed,
		Steps: []resource.TestStep{
			// Step 0: the subscription alone; the switches the diagnostics resource will adopt are recorded.
			{Config: subscription, Check: servicehookDiagnosticsRecordPrior(subscriptionNode, &prior)},
			// Step 1: non-default values, read back from the API.
			{
				Config: on,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(diagnosticsNode, "id", "betterado_servicehook_webhook_tfs.test", "id"),
					// delivery_results is read-only: the service keeps it on and rejects writes.
					resource.TestCheckResourceAttr(diagnosticsNode, "delivery_results.enabled", "true"),
					resource.TestCheckResourceAttrSet(diagnosticsNode, "delivery_results.end_date"),
					resource.TestCheckResourceAttrSet(diagnosticsNode, "delivery_results.max_traced_entries"),
					resource.TestCheckResourceAttr(diagnosticsNode, "delivery_tracing.enabled", "true"),
					resource.TestCheckResourceAttrSet(diagnosticsNode, "delivery_tracing.start_date"),
					resource.TestCheckResourceAttrSet(diagnosticsNode, "delivery_tracing.end_date"),
					resource.TestCheckResourceAttrSet(diagnosticsNode, "delivery_tracing.max_traced_entries"),
					resource.TestCheckResourceAttr(diagnosticsNode, "evaluation_tracing.enabled", "false"),
					checkServicehookDiagnosticsLive(diagnosticsNode, map[string]bool{"deliveryTracing": true, "evaluationTracing": false}),
					checkServicehookDiagnosticsStateMatchesAPI(diagnosticsNode),
				),
			},
			// Step 2: idempotency.
			{Config: on, PlanOnly: true, ExpectNonEmptyPlan: false},
			// Step 3: update flips every flag.
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(diagnosticsNode, "delivery_tracing.enabled", "false"),
					resource.TestCheckResourceAttr(diagnosticsNode, "evaluation_tracing.enabled", "true"),
					resource.TestCheckResourceAttrSet(diagnosticsNode, "evaluation_tracing.start_date"),
					resource.TestCheckResourceAttrSet(diagnosticsNode, "evaluation_tracing.end_date"),
					resource.TestCheckResourceAttrSet(diagnosticsNode, "evaluation_tracing.max_traced_entries"),
					checkServicehookDiagnosticsLive(diagnosticsNode, map[string]bool{"deliveryTracing": false, "evaluationTracing": true}),
					checkServicehookDiagnosticsStateMatchesAPI(diagnosticsNode),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			// Step 4: import by subscription id.
			{
				ResourceName:      diagnosticsNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Step 5: destroying the diagnostics resource (the subscription stays) puts the recorded switches back.
			{Config: subscription, Check: servicehookDiagnosticsCheckRestored(subscriptionNode, &prior)},
		},
	})
}

func hclServicehookDiagnostics(projectID, url string, delivery, evaluation bool) string {
	return hclServicehookDiagnosticsSubscription(projectID, url) + fmt.Sprintf(`
resource "betterado_servicehook_subscription_diagnostics" "test" {
  subscription_id = betterado_servicehook_webhook_tfs.test.id
  delivery_tracing = {
    enabled = %[1]t
  }
  evaluation_tracing = {
    enabled = %[2]t
  }
}
`, delivery, evaluation)
}

// hclServicehookDiagnosticsSubscription is the web hook subscription alone: the config before the
// diagnostics are adopted and after they are destroyed.
func hclServicehookDiagnosticsSubscription(projectID, url string) string {
	return fmt.Sprintf(`
resource "betterado_servicehook_webhook_tfs" "test" {
  project_id = %[1]q
  url        = %[2]q
  git_push {}
}
`, projectID, url)
}

// servicehookDiagnosticsRecordPrior stores the tracing switches the subscription has before the
// diagnostics resource adopts them.
func servicehookDiagnosticsRecordPrior(subscriptionNode string, prior *map[string]bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[subscriptionNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", subscriptionNode)
		}
		flags, err := diagnosticsEnabledFlags(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("reading diagnostics of subscription %s: %w", res.Primary.ID, err)
		}
		*prior = flags
		return nil
	}
}

// servicehookDiagnosticsCheckRestored asserts, through the API, that destroying the diagnostics
// resource put the tracing switches the subscription had before it adopted them back. It runs in a
// step whose config still holds the subscription.
func servicehookDiagnosticsCheckRestored(subscriptionNode string, prior *map[string]bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[subscriptionNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", subscriptionNode)
		}
		return testutils.EventuallyGone(func() error {
			got, err := diagnosticsEnabledFlags(res.Primary.ID)
			if err != nil {
				return fmt.Errorf("reading diagnostics of subscription %s: %w", res.Primary.ID, err)
			}
			for _, name := range []string{"deliveryTracing", "evaluationTracing"} {
				if got[name] != (*prior)[name] {
					return fmt.Errorf("%s is %t after destroy, it was %t before the resource adopted the diagnostics", name, got[name], (*prior)[name])
				}
			}
			return nil
		})
	}
}

// diagnosticsEnabledFlags reads the diagnostics of a subscription from the
// API, keyed by the REST property name.
func diagnosticsEnabledFlags(subscriptionID string) (map[string]bool, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, err
	}
	d, err := clients.ServiceHooksClient.GetSubscriptionDiagnostics(context.Background(), servicehooks.GetSubscriptionDiagnosticsArgs{SubscriptionId: &subscriptionID})
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	if d.DeliveryResults != nil && d.DeliveryResults.Enabled != nil {
		out["deliveryResults"] = *d.DeliveryResults.Enabled
	}
	if d.DeliveryTracing != nil && d.DeliveryTracing.Enabled != nil {
		out["deliveryTracing"] = *d.DeliveryTracing.Enabled
	}
	if d.EvaluationTracing != nil && d.EvaluationTracing.Enabled != nil {
		out["evaluationTracing"] = *d.EvaluationTracing.Enabled
	}
	return out, nil
}

// checkServicehookDiagnosticsLive compares the API's flags with the expected
// ones and captures the live response as evidence.
func checkServicehookDiagnosticsLive(node string, want map[string]bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("resource %s not found in state", node)
		}
		id := res.Primary.ID
		got, err := diagnosticsEnabledFlags(id)
		if err != nil {
			return fmt.Errorf("reading diagnostics of subscription %s: %w", id, err)
		}
		for name, enabled := range want {
			if got[name] != enabled {
				return fmt.Errorf("API reports %s=%t for subscription %s, want %t", name, got[name], id, enabled)
			}
		}
		clients, err := getDirectClient()
		if err == nil {
			if d, getErr := clients.ServiceHooksClient.GetSubscriptionDiagnostics(context.Background(), servicehooks.GetSubscriptionDiagnosticsArgs{SubscriptionId: &id}); getErr == nil {
				orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
				url := fmt.Sprintf("%s/_apis/hooks/subscriptions/%s/diagnostics?api-version=7.1-preview.1", orgURL, id)
				_ = testutils.CaptureLiveEvidence("acceptance-resource-servicehook-subscription-diagnostics", url, d)
			}
		}
		return nil
	}
}

// checkServicehookDiagnosticsDestroyed passes once the settings are off or the
// subscription (and with it the settings) is gone.
func checkServicehookDiagnosticsDestroyed(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_servicehook_subscription_diagnostics" {
			continue
		}
		id := res.Primary.ID
		err := testutils.EventuallyGone(func() error {
			flags, err := diagnosticsEnabledFlags(id)
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("reading diagnostics of subscription %s: %w", id, err)
			}
			for name, enabled := range flags {
				if enabled {
					return fmt.Errorf("diagnostics setting %s of subscription %s is still on after destroy", name, id)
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

// TestAccServicehookSubscriptionDiagnostics_storageQueue runs the resource against
// a second consumer type (azureStorageQueue). The service reports delivery
// results as always on there too and rejects a write to them, so delivery_results
// stays read-only; the tracing settings are written and every attribute in
// state is compared with what the service reports.
func TestAccServicehookSubscriptionDiagnostics_storageQueue(t *testing.T) {
	fixture := SharedReleaseFixture(t) // reuses betterado-standing-demo, no new project

	on := hclServicehookDiagnosticsStorageQueue(fixture.ProjectID, true, false)
	updated := hclServicehookDiagnosticsStorageQueue(fixture.ProjectID, false, true)
	subscription := hclServicehookDiagnosticsStorageQueueSubscription(fixture.ProjectID)
	subscriptionNode := "betterado_servicehook_storage_queue_pipelines.test"
	var prior map[string]bool

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookDiagnosticsDestroyed,
		Steps: []resource.TestStep{
			{Config: subscription, Check: servicehookDiagnosticsRecordPrior(subscriptionNode, &prior)},
			{
				Config: on,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(diagnosticsNode, "id", "betterado_servicehook_storage_queue_pipelines.test", "id"),
					resource.TestCheckResourceAttr(diagnosticsNode, "delivery_results.enabled", "true"),
					resource.TestCheckResourceAttr(diagnosticsNode, "delivery_tracing.enabled", "true"),
					resource.TestCheckResourceAttrSet(diagnosticsNode, "delivery_tracing.max_traced_entries"),
					resource.TestCheckResourceAttr(diagnosticsNode, "evaluation_tracing.enabled", "false"),
					checkServicehookDiagnosticsLive(diagnosticsNode, map[string]bool{"deliveryTracing": true, "evaluationTracing": false}),
					checkServicehookDiagnosticsStateMatchesAPI(diagnosticsNode),
				),
			},
			{Config: on, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(diagnosticsNode, "delivery_tracing.enabled", "false"),
					resource.TestCheckResourceAttr(diagnosticsNode, "evaluation_tracing.enabled", "true"),
					checkServicehookDiagnosticsLive(diagnosticsNode, map[string]bool{"deliveryTracing": false, "evaluationTracing": true}),
					checkServicehookDiagnosticsStateMatchesAPI(diagnosticsNode),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      diagnosticsNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{Config: subscription, Check: servicehookDiagnosticsCheckRestored(subscriptionNode, &prior)},
		},
	})
}

func hclServicehookDiagnosticsStorageQueue(projectID string, delivery, evaluation bool) string {
	return hclServicehookDiagnosticsStorageQueueSubscription(projectID) + fmt.Sprintf(`
resource "betterado_servicehook_subscription_diagnostics" "test" {
  subscription_id = betterado_servicehook_storage_queue_pipelines.test.id
  delivery_tracing = {
    enabled = %[1]t
  }
  evaluation_tracing = {
    enabled = %[2]t
  }
}
`, delivery, evaluation)
}

// hclServicehookDiagnosticsStorageQueueSubscription is the storage queue subscription alone.
func hclServicehookDiagnosticsStorageQueueSubscription(projectID string) string {
	return fmt.Sprintf(`
resource "betterado_servicehook_storage_queue_pipelines" "test" {
  project_id   = %[1]q
  account_name = "teststorageacc"
  account_key  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
  queue_name   = "acctest-queue"

  stage_state_changed_event {
    stage_state_filter  = "Completed"
    stage_result_filter = "Succeeded"
  }
}
`, projectID)
}

// checkServicehookDiagnosticsStateMatchesAPI asserts that every attribute of the
// three settings in state equals what the API reports: the value when the
// service reports one, unset when it does not.
func checkServicehookDiagnosticsStateMatchesAPI(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("resource %s not found in state", node)
		}
		id := res.Primary.ID
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		d, err := clients.ServiceHooksClient.GetSubscriptionDiagnostics(context.Background(), servicehooks.GetSubscriptionDiagnosticsArgs{SubscriptionId: &id})
		if err != nil {
			return fmt.Errorf("reading diagnostics of subscription %s: %w", id, err)
		}
		attrs := res.Primary.Attributes
		check := func(setting string, api *notification.SubscriptionTracing) error {
			if api == nil {
				api = &notification.SubscriptionTracing{}
			}
			want := map[string]string{}
			if api.StartDate != nil && !api.StartDate.Time.IsZero() {
				want["start_date"] = api.StartDate.Time.UTC().Format(time.RFC3339Nano)
			}
			if api.EndDate != nil && !api.EndDate.Time.IsZero() {
				want["end_date"] = api.EndDate.Time.UTC().Format(time.RFC3339Nano)
			}
			if api.MaxTracedEntries != nil {
				want["max_traced_entries"] = strconv.Itoa(*api.MaxTracedEntries)
			}
			if api.TracedEntries != nil {
				want["traced_entries"] = strconv.Itoa(*api.TracedEntries)
			}
			for _, name := range []string{"start_date", "end_date", "max_traced_entries", "traced_entries"} {
				got, set := attrs[setting+"."+name]
				if w, reported := want[name]; reported {
					if !set || got != w {
						return fmt.Errorf("%s.%s is %q in state, the API reports %q", setting, name, got, w)
					}
				} else if set {
					return fmt.Errorf("%s.%s is %q in state, the API reports none", setting, name, got)
				}
			}
			return nil
		}
		for setting, api := range map[string]*notification.SubscriptionTracing{
			"delivery_results":   d.DeliveryResults,
			"delivery_tracing":   d.DeliveryTracing,
			"evaluation_tracing": d.EvaluationTracing,
		} {
			if err := check(setting, api); err != nil {
				return err
			}
		}
		return nil
	}
}
