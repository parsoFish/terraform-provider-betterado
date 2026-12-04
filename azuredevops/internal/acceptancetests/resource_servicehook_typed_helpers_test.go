//go:build all || resource_servicehook_bamboo_queue_build || resource_servicehook_azure_service_bus_service_bus_topic_send

package acceptancetests

import (
	"fmt"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// hooksTypedGet reads a subscription through the host that serves its publisher.
func hooksTypedGet(id, publisher string) (*servicehooks.Subscription, error) {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return nil, fmt.Errorf("build client: %w", err)
	}
	subID, err := uuid.Parse(id)
	if err != nil {
		return nil, fmt.Errorf("invalid subscription ID %q: %w", id, err)
	}
	hooks := clients.ServiceHooksClient
	switch publisher {
	case "rm", "azurecontainerregistry", "dockerhub":
		hooks = clients.ServiceHooksReleaseClient
	}
	return hooks.GetSubscription(clients.Ctx, servicehooks.GetSubscriptionArgs{SubscriptionId: &subID})
}

// hooksTypedDestroyed returns a CheckDestroy that asks the service whether
// every subscription of a resource type is gone. The service can keep
// returning a deleted subscription for a few seconds, so each lookup is retried.
func hooksTypedDestroyed(resourceType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, res := range s.RootModule().Resources {
			if res.Type != resourceType {
				continue
			}
			id, publisher := res.Primary.ID, res.Primary.Attributes["publisher_id"]
			if err := testutils.EventuallyGone(func() error {
				if _, err := hooksTypedGet(id, publisher); err == nil {
					return fmt.Errorf("servicehook subscription %s still exists after destroy", id)
				}
				return nil
			}); err != nil {
				return err
			}
		}
		return nil
	}
}

// hooksTypedOnService reads the subscription back from the service and compares
// it with what the test configured, so the check does not rest on state alone.
// wantInputs are the consumer inputs that must be exactly as given; secretInput
// is the one input that must be present on the service, masked.
func hooksTypedOnService(node, evidenceLabel, consumer, action, eventType string, wantInputs map[string]string, secretInput, secretValue string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		sub, err := hooksTypedGet(res.Primary.ID, res.Primary.Attributes["publisher_id"])
		if err != nil {
			return fmt.Errorf("reading subscription %s from the service: %w", res.Primary.ID, err)
		}
		url := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/") + "/_apis/hooks/subscriptions/" + res.Primary.ID + "?api-version=7.1"
		_ = testutils.CaptureLiveEvidence(evidenceLabel, url, sub)

		if got := hooksTypedDeref(sub.ConsumerId); got != consumer {
			return fmt.Errorf("consumerId = %q, want %q", got, consumer)
		}
		if got := hooksTypedDeref(sub.ConsumerActionId); got != action {
			return fmt.Errorf("consumerActionId = %q, want %q", got, action)
		}
		if got := hooksTypedDeref(sub.EventType); got != eventType {
			return fmt.Errorf("eventType = %q, want %q", got, eventType)
		}
		if sub.ConsumerInputs == nil {
			return fmt.Errorf("the service returned no consumer inputs")
		}
		got := *sub.ConsumerInputs
		for k, want := range wantInputs {
			if got[k] != want {
				return fmt.Errorf("consumer input %s = %q on the service, want %q", k, got[k], want)
			}
		}
		if _, present := got[secretInput]; !present {
			return fmt.Errorf("the service holds no consumer input %s", secretInput)
		}
		if got[secretInput] == secretValue {
			return fmt.Errorf("the service returned the secret %s in clear", secretInput)
		}
		return nil
	}
}

// hooksTypedAbsentOnService asserts that none of the named consumer inputs is
// set on the service (an option that was unset, or removed by an update).
func hooksTypedAbsentOnService(node string, keys ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		sub, err := hooksTypedGet(res.Primary.ID, res.Primary.Attributes["publisher_id"])
		if err != nil {
			return err
		}
		for _, k := range keys {
			if v := (*sub.ConsumerInputs)[k]; v != "" {
				return fmt.Errorf("consumer input %s = %q on the service, want it unset", k, v)
			}
		}
		return nil
	}
}

func hooksTypedDeref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// hooksTypedImportStep imports the resource by id and compares it with state,
// except for what the service never returns (the secrets).
func hooksTypedImportStep(node string, ignore ...string) resource.TestStep {
	return resource.TestStep{
		ResourceName:            node,
		ImportState:             true,
		ImportStateVerify:       true,
		ImportStateVerifyIgnore: ignore,
	}
}
