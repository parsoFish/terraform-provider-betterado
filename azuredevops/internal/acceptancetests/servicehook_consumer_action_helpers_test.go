//go:build all || resource_servicehook_appveyor_trigger_build || resource_servicehook_azuqua_post_event_to_flo || resource_servicehook_azure_app_service_deploy_web_app || resource_servicehook_azure_service_bus_service_bus_notification_hub_send || resource_servicehook_azure_service_bus_service_bus_queue_send || resource_servicehook_azure_service_bus_service_bus_topic_send || resource_servicehook_bamboo_queue_build || resource_servicehook_slack_post_message_to_channel || resource_servicehook_office365_post_message_to_group || resource_servicehook_teams_post_message_to_team || resource_servicehook_trello_create_card || data_servicehook_subscriptions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	// servicehookServiceBusConnectionEnv optionally names the SAS connection string of a real
	// Azure Service Bus namespace. The service stores a subscription without
	// connecting to the namespace, so the tests run against a placeholder
	// connection string when it is unset; set it to see the subscription deliver.
	servicehookServiceBusConnectionEnv = "AZDO_TEST_SERVICEBUS_CONNECTION_STRING"
	// servicehookServiceBusNotificationHubEnv optionally names a notification hub that exists
	// in the namespace of that connection string.
	servicehookServiceBusNotificationHubEnv = "AZDO_TEST_SERVICEBUS_NOTIFICATION_HUB"
)

// servicehookConsumerActionServiceBusConnection returns the connection string the Service Bus tests
// use: the operator's, or a placeholder shaped like a SAS connection string
// that points at no namespace.
func servicehookConsumerActionServiceBusConnection(name string) string {
	if v := os.Getenv(servicehookServiceBusConnectionEnv); v != "" {
		return v
	}
	return "Endpoint=sb://" + name + ".servicebus.windows.net/;SharedAccessKeyName=placeholder;SharedAccessKey=placeholder"
}

// servicehookConsumerActionSubscription reads a subscription from the service, through the host that serves its publisher.
func servicehookConsumerActionSubscription(id, publisher string) (*servicehooks.Subscription, error) {
	clients, err := getDirectClient()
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
	return hooks.GetSubscription(context.Background(), servicehooks.GetSubscriptionArgs{SubscriptionId: &subID})
}

// checkServicehookConsumerActionDestroyed asserts, against the service, that every
// subscription of the given resource type is gone. The service can keep
// returning a deleted subscription for a few seconds, so each lookup is retried.
func checkServicehookConsumerActionDestroyed(resourceType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, res := range s.RootModule().Resources {
			if res.Type != resourceType {
				continue
			}
			id, publisher := res.Primary.ID, res.Primary.Attributes["publisher_id"]
			if err := testutils.EventuallyGone(func() error {
				if _, err := servicehookConsumerActionSubscription(id, publisher); err == nil {
					return fmt.Errorf("%s %s still exists after destroy", resourceType, id)
				}
				return nil
			}); err != nil {
				return err
			}
		}
		return nil
	}
}

// checkServicehookConsumerActionOnService reads the subscription back from the service and
// compares it with what the test configured, so the check does not rest on state alone.
func checkServicehookConsumerActionOnService(tfNode, consumer, action, eventType string, status servicehooks.SubscriptionStatus, wantInputs map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		sub, err := servicehookConsumerActionSubscription(res.Primary.ID, res.Primary.Attributes["publisher_id"])
		if err != nil {
			return fmt.Errorf("reading subscription %s from the service: %w", res.Primary.ID, err)
		}
		if got := servicehookConsumerActionValue(sub.ConsumerId) + "/" + servicehookConsumerActionValue(sub.ConsumerActionId); got != consumer+"/"+action {
			return fmt.Errorf("service has consumer %s, want %s/%s", got, consumer, action)
		}
		if got := servicehookConsumerActionValue(sub.EventType); got != eventType {
			return fmt.Errorf("service has event type %q, want %q", got, eventType)
		}
		if sub.Status == nil || *sub.Status != status {
			return fmt.Errorf("service has status %v, want %s", sub.Status, status)
		}
		for k, want := range wantInputs {
			if sub.ConsumerInputs == nil || (*sub.ConsumerInputs)[k] != want {
				return fmt.Errorf("service has consumer input %s=%v, want %s", k, sub.ConsumerInputs, want)
			}
		}
		return nil
	}
}

// captureServicehookConsumerActionEvidence stores the service's own view of the
// subscription as live evidence. Best effort: a capture failure never fails the test.
func captureServicehookConsumerActionEvidence(label, tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		sub, err := servicehookConsumerActionSubscription(res.Primary.ID, res.Primary.Attributes["publisher_id"])
		if err == nil && sub != nil {
			orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
			apiURL := fmt.Sprintf("%s/_apis/hooks/subscriptions/%s?api-version=7.1", orgURL, res.Primary.ID)
			_ = testutils.CaptureLiveEvidence(label, apiURL, sub)
		}
		return nil
	}
}

// servicehookConsumerActionImportStep imports the resource and checks that the service's
// inputs come back. The secrets are never returned, and publisher_inputs holds
// every input the service returns, defaults included, so neither is compared
// with the state.
func servicehookConsumerActionImportStep(tfNode string, wantKeys []string, ignore ...string) resource.TestStep {
	return resource.TestStep{
		ResourceName:            tfNode,
		ImportState:             true,
		ImportStateVerify:       true,
		ImportStateVerifyIgnore: append([]string{"publisher_inputs"}, ignore...),
		ImportStateCheck: func(states []*terraform.InstanceState) error {
			if len(states) != 1 {
				return fmt.Errorf("imported %d resources, want 1", len(states))
			}
			attrs := states[0].Attributes
			if attrs["publisher_id"] == "" || attrs["publisher_inputs.projectId"] == "" {
				return fmt.Errorf("import did not read the publisher and its inputs: %v", attrs)
			}
			for _, k := range wantKeys {
				if attrs[k] == "" {
					return fmt.Errorf("import did not read %s: %v", k, attrs)
				}
			}
			return nil
		},
	}
}

// servicehookConsumerActionTest is the shared body of the lifecycle test of one consumer
// action: create, read back from the service, idempotency, update, idempotency,
// import, destroy. configA and configB differ in every attribute they set.
type servicehookConsumerActionTest struct {
	resourceType string
	node         string
	consumer     string
	action       string
	eventType    string
	evidence     string
	configA      string
	configB      string
	checksA      []resource.TestCheckFunc
	checksB      []resource.TestCheckFunc
	serviceA     map[string]string // consumer inputs the service must hold after step A
	serviceB     map[string]string
	importKeys   []string
	importIgnore []string
	// noActionDescription is set for an action the service gives no description
	// of: the attribute is then null, not set.
	noActionDescription bool
}

// actionDescriptionCheck asserts that action_description is set, or that it is
// absent for an action the service describes with nothing.
func (c servicehookConsumerActionTest) actionDescriptionCheck() resource.TestCheckFunc {
	if c.noActionDescription {
		return resource.TestCheckNoResourceAttr(c.node, "action_description")
	}
	return resource.TestCheckResourceAttrSet(c.node, "action_description")
}

func (c servicehookConsumerActionTest) run(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookConsumerActionDestroyed(c.resourceType),
		Steps: []resource.TestStep{
			{
				Config: c.configA,
				Check: resource.ComposeTestCheckFunc(append(
					c.checksA,
					resource.TestCheckResourceAttrSet(c.node, "id"),
					resource.TestCheckResourceAttr(c.node, "event_type", c.eventType),
					resource.TestCheckResourceAttr(c.node, "status", "enabled"),
					resource.TestCheckResourceAttrSet(c.node, "event_description"),
					c.actionDescriptionCheck(),
					checkServicehookConsumerActionOnService(c.node, c.consumer, c.action, c.eventType, servicehooks.SubscriptionStatusValues.Enabled, c.serviceA),
					captureServicehookConsumerActionEvidence(c.evidence, c.node),
				)...),
			},
			{Config: c.configA, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: c.configB,
				Check: resource.ComposeTestCheckFunc(append(
					c.checksB,
					resource.TestCheckResourceAttr(c.node, "status", "disabledByUser"),
					checkServicehookConsumerActionOnService(c.node, c.consumer, c.action, c.eventType, servicehooks.SubscriptionStatusValues.DisabledByUser, c.serviceB),
				)...),
			},
			{Config: c.configB, PlanOnly: true, ExpectNonEmptyPlan: false},
			servicehookConsumerActionImportStep(c.node, c.importKeys, c.importIgnore...),
		},
	})
}

func servicehookConsumerActionValue(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
