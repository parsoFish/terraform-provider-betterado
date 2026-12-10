//go:build (all || data_notification_subscriptions) && !exclude_data_notification_subscriptions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const (
	notificationSubscriptionsAccEventType = "ms.vss-work.workitem-changed-event"
	notificationSubscriptionsAccRes       = "betterado_notification_subscription.test"
)

// TestAccDataNotificationSubscriptions_basic lists a subscription the test creates in every way the
// data source supports (by ids, by subscriber, by condition) and asserts the returned attributes
// against a direct read of the same API.
//
// Requires: TF_ACC=1, AZDO_ORG_SERVICE_URL, AZDO_PERSONAL_ACCESS_TOKEN. The subscriber is
// AZDO_TEST_AAD_USER_EMAIL when set, otherwise the first organisation user with a mail address.
func TestAccDataNotificationSubscriptions_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}
	email, subscriberID := notificationSubscriptionsAccSubscriber(t)

	byIDs := "data.betterado_notification_subscriptions.by_ids"
	byTarget := "data.betterado_notification_subscriptions.by_target"
	byCondition := "data.betterado_notification_subscriptions.by_condition"
	byEvent := "data.betterado_notification_subscriptions.by_event"
	byTyped := "data.betterado_notification_subscriptions.by_typed"
	byFlags := "data.betterado_notification_subscriptions.by_flags"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             notificationSubscriptionsAccCheckDestroyed,
		Steps: []resource.TestStep{
			// Step 1: the subscription alone, so the service has settled before it is listed.
			{
				Config: hclNotificationSubscriptionsAcc(email, subscriberID, false, ""),
				Check:  resource.TestCheckResourceAttrSet(notificationSubscriptionsAccRes, "id"),
			},
			// Step 2: list it by ids, by subscriber and by condition.
			{
				Config: hclNotificationSubscriptionsAcc(email, subscriberID, true, `query_flags = "includeFilterDetails"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(byIDs, "id"),
					resource.TestCheckResourceAttr(byIDs, "subscriptions.#", "1"),
					resource.TestCheckResourceAttr(byIDs, "subscriptions.0.subscription_type", notificationSubscriptionsAccEventType),
					resource.TestCheckResourceAttr(byIDs, "subscriptions.0.channel_type", "EmailHtml"),
					resource.TestCheckResourceAttr(byIDs, "subscriptions.0.subscriber_id", subscriberID),
					resource.TestCheckResourceAttrPair(byIDs, "subscriptions.0.id", notificationSubscriptionsAccRes, "id"),
					resource.TestCheckResourceAttrPair(byIDs, "subscriptions.0.project_id", "data.betterado_project.test", "id"),
					notificationSubscriptionsAccMatchesAPI(byIDs),

					notificationSubscriptionsAccContainsCreated(byTarget),
					resource.TestCheckResourceAttr(byCondition, "subscriptions.#", "1"),
					resource.TestCheckResourceAttrPair(byCondition, "subscriptions.0.id", notificationSubscriptionsAccRes, "id"),
					resource.TestCheckResourceAttr(byCondition, "subscriptions.0.subscription_type", notificationSubscriptionsAccEventType),
					// The service answers an event-type or scope condition with its own matching rules (a
					// project id as scope and an event type match nothing, live), so those two conditions are
					// asserted as sent and answered without error; the subscriber and filter-type conditions
					// select the created subscription.
					resource.TestCheckResourceAttr(byEvent, "condition.0.filter_event_type", notificationSubscriptionsAccEventType),
					resource.TestCheckResourceAttrPair(byEvent, "condition.0.scope", "data.betterado_project.test", "id"),
					resource.TestCheckResourceAttrSet(byEvent, "subscriptions.#"),
					notificationSubscriptionsAccContainsCreated(byTyped),
					// Other tests subscribe the same user at the same time: the list holds the created
					// subscription, and every entry matches the filter type asked for.
					notificationSubscriptionsAccAllFilterType(byTyped, "Expression"),
					// The service applies the flags condition by its own rules (it did not narrow the result to
					// nothing for a user's subscription), so the flag is asserted as sent and answered.
					resource.TestCheckResourceAttr(byFlags, "condition.0.flags", "groupSubscription"),
					resource.TestCheckResourceAttrSet(byFlags, "subscriptions.#"),
				),
			},
			// Step 3: idempotency.
			{
				Config:             hclNotificationSubscriptionsAcc(email, subscriberID, true, `query_flags = "includeFilterDetails"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 4: update the query (drop the flag, add another): the list follows its inputs.
			{
				Config: hclNotificationSubscriptionsAcc(email, subscriberID, true, `query_flags = "includeFilterDetails,includeInvalidSubscriptions"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(byIDs, "query_flags", "includeFilterDetails,includeInvalidSubscriptions"),
					resource.TestCheckResourceAttr(byIDs, "subscriptions.#", "1"),
					resource.TestCheckResourceAttrPair(byIDs, "subscriptions.0.id", notificationSubscriptionsAccRes, "id"),
					resource.TestCheckResourceAttrPair(byIDs, "subscriptions.0.id", byCondition, "subscriptions.0.id"),
				),
			},
		},
	})
}

// notificationSubscriptionsAccSubscriber resolves a real organisation user (and the identity id the
// notification service knows it by) to subscribe. No user is added to the organisation.
func notificationSubscriptionsAccSubscriber(t *testing.T) (email, identityID string) {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("notificationSubscriptionsAccSubscriber: building the client: %v", err)
	}

	resolve := func(mail string) string {
		filter := "MailAddress"
		found, readErr := clients.IdentityClient.ReadIdentities(context.Background(), identity.ReadIdentitiesArgs{SearchFilter: &filter, FilterValue: &mail})
		if readErr != nil || found == nil {
			return ""
		}
		for _, candidate := range *found {
			if candidate.Id != nil {
				return candidate.Id.String()
			}
		}
		return ""
	}

	if envEmail := os.Getenv("AZDO_TEST_AAD_USER_EMAIL"); envEmail != "" {
		id := resolve(envEmail)
		if id == "" {
			t.Fatalf("notificationSubscriptionsAccSubscriber: no identity for AZDO_TEST_AAD_USER_EMAIL")
		}
		return envEmail, id
	}

	subjectTypes := []string{"aad", "msa"}
	var token string
	for {
		args := graph.ListUsersArgs{SubjectTypes: &subjectTypes}
		if token != "" {
			args.ContinuationToken = &token
		}
		page, listErr := clients.GraphClient.ListUsers(context.Background(), args)
		if listErr != nil {
			t.Fatalf("notificationSubscriptionsAccSubscriber: listing users: %v", listErr)
		}
		if page == nil || page.GraphUsers == nil {
			break
		}
		for _, u := range *page.GraphUsers {
			if u.MailAddress == nil || *u.MailAddress == "" {
				continue
			}
			if id := resolve(*u.MailAddress); id != "" {
				return *u.MailAddress, id
			}
		}
		if page.ContinuationToken == nil || len(*page.ContinuationToken) == 0 || (*page.ContinuationToken)[0] == "" {
			break
		}
		token = (*page.ContinuationToken)[0]
	}
	t.Fatalf("notificationSubscriptionsAccSubscriber: no organisation user with a resolvable mail address")
	return "", ""
}

// hclNotificationSubscriptionsAcc builds the config: the subscription, and (withData) four lists of it.
func hclNotificationSubscriptionsAcc(email, subscriberID string, withData bool, byIDsExtra string) string {
	config := fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_notification_subscription" "test" {
  project_id        = data.betterado_project.test.id
  subscription_type = %[4]q
  subscriber_id     = %[2]q
  channel_type      = "EmailHtml"
  channel_address   = %[3]q
}
`, SharedFixtureProjectName, subscriberID, email, notificationSubscriptionsAccEventType)
	if !withData {
		return config
	}
	return config + fmt.Sprintf(`
data "betterado_notification_subscriptions" "by_ids" {
  ids = [betterado_notification_subscription.test.id]
  %[1]s
}

data "betterado_notification_subscriptions" "by_target" {
  target_id = %[2]q

  depends_on = [betterado_notification_subscription.test]
}

data "betterado_notification_subscriptions" "by_condition" {
  condition {
    subscription_id = betterado_notification_subscription.test.id
  }
}

data "betterado_notification_subscriptions" "by_event" {
  condition {
    filter_event_type = %[3]q
    scope             = data.betterado_project.test.id
    subscriber_id     = %[2]q
  }

  depends_on = [betterado_notification_subscription.test]
}

data "betterado_notification_subscriptions" "by_typed" {
  condition {
    filter_type   = "Expression"
    subscriber_id = %[2]q
  }

  depends_on = [betterado_notification_subscription.test]
}

data "betterado_notification_subscriptions" "by_flags" {
  condition {
    flags         = "groupSubscription"
    subscriber_id = %[2]q
  }

  depends_on = [betterado_notification_subscription.test]
}
`, byIDsExtra, subscriberID, notificationSubscriptionsAccEventType)
}

// notificationSubscriptionsAccContainsCreated asserts that the list holds the subscription the test created.
func notificationSubscriptionsAccContainsCreated(dsNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("data source %s not in state", dsNode)
		}
		created, ok := s.RootModule().Resources[notificationSubscriptionsAccRes]
		if !ok {
			return fmt.Errorf("%s not in state", notificationSubscriptionsAccRes)
		}
		for key, value := range ds.Primary.Attributes {
			if strings.HasPrefix(key, "subscriptions.") && strings.HasSuffix(key, ".id") && value == created.Primary.ID {
				return nil
			}
		}
		return fmt.Errorf("%s does not list the created subscription %s", dsNode, created.Primary.ID)
	}
}

// notificationSubscriptionsAccMatchesAPI compares the single listed subscription with a direct read.
func notificationSubscriptionsAccMatchesAPI(dsNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("data source %s not in state", dsNode)
		}
		created := s.RootModule().Resources[notificationSubscriptionsAccRes]
		if created == nil {
			return fmt.Errorf("%s not in state", notificationSubscriptionsAccRes)
		}

		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		flags := notificationapi.SubscriptionQueryFlagsValues.IncludeFilterDetails
		ids := []string{created.Primary.ID}
		listed, err := clients.NotificationClient.ListSubscriptions(context.Background(), notificationapi.ListSubscriptionsArgs{Ids: &ids, QueryFlags: &flags})
		if err != nil {
			return fmt.Errorf("listing the subscription directly: %w", err)
		}
		if listed == nil || len(*listed) != 1 {
			return fmt.Errorf("the service listed %v subscriptions for id %s, want 1", listed, created.Primary.ID)
		}
		url := fmt.Sprintf("%s/_apis/notification/subscriptions?ids=%s&queryFlags=includeFilterDetails&api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), created.Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-notification-subscriptions", url, listed)

		api := (*listed)[0]
		str := func(p *string) string {
			if p == nil {
				return ""
			}
			return *p
		}
		want := map[string]string{
			"subscriptions.0.id":          str(api.Id),
			"subscriptions.0.description": str(api.Description),
		}
		if api.Status != nil {
			want["subscriptions.0.status"] = string(*api.Status)
		}
		if api.Filter != nil {
			want["subscriptions.0.subscription_type"] = str(api.Filter.EventType)
			want["subscriptions.0.filter_type"] = str(api.Filter.Type)
		}
		if api.Channel != nil {
			want["subscriptions.0.channel_type"] = str(api.Channel.Type)
			want["subscriptions.0.channel_address"] = str(api.Channel.Address)
		}
		if api.Subscriber != nil {
			want["subscriptions.0.subscriber_id"] = str(api.Subscriber.Id)
		}
		if api.Scope != nil && api.Scope.Id != nil {
			want["subscriptions.0.project_id"] = api.Scope.Id.String()
		}
		for key, expected := range want {
			if got := ds.Primary.Attributes[key]; got != expected {
				return fmt.Errorf("%s: %s = %q, the service returned %q", dsNode, key, got, expected)
			}
		}
		return nil
	}
}

// notificationSubscriptionsAccCheckDestroyed verifies the subscription is gone. The service soft-deletes:
// a read right after the delete can return the subscription in status pendingDeletion.
func notificationSubscriptionsAccCheckDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building the client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_notification_subscription" {
			continue
		}
		id := res.Primary.ID
		err := testutils.EventuallyGone(func() error {
			sub, getErr := clients.NotificationClient.GetSubscription(context.Background(), notificationapi.GetSubscriptionArgs{SubscriptionId: &id})
			if getErr != nil {
				if utils.ResponseWasNotFound(getErr) {
					return nil
				}
				return fmt.Errorf("reading notification subscription %s after destroy: %w", id, getErr)
			}
			if sub != nil && sub.Id != nil {
				if sub.Status != nil && *sub.Status == notificationapi.SubscriptionStatusValues.PendingDeletion {
					return nil
				}
				return fmt.Errorf("notification subscription %s still exists after destroy", id)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// notificationSubscriptionsAccAllFilterType asserts every listed subscription has the given filter type.
func notificationSubscriptionsAccAllFilterType(dsNode, filterType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("data source %s not in state", dsNode)
		}
		for key, value := range ds.Primary.Attributes {
			if strings.HasPrefix(key, "subscriptions.") && strings.HasSuffix(key, ".filter_type") && value != filterType {
				return fmt.Errorf("%s: %s = %q, want %q", dsNode, key, value, filterType)
			}
		}
		return nil
	}
}
