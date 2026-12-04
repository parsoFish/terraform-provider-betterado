//go:build (all || resource_notification_subscription_sdk_wire) && !exclude_resource_notification_subscription_sdk_wire

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// TestAccNotificationSubscriptionSDKWire_filterAndChannel proves the SDK fork
// carries the polymorphic filter (criteria clauses) and the channel address on
// the wire, in both directions, against the live service: a subscription is
// created with an Expression filter and a custom e-mail address through the
// typed SDK models, read back, updated, read back again and deleted.
//
// The subscription is scoped to the shared fixture project, has the calling
// user as its subscriber, and its criteria can never match a work item, so no
// e-mail is ever sent. It removes exactly what it created.
func TestAccNotificationSubscriptionSDKWire_filterAndChannel(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}
	testutils.PreCheck(t, nil)

	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("build ADO client: %v", err)
	}
	project := resolveOrCreateFixtureProject(t, clients)
	if project.Id == nil {
		t.Fatalf("fixture project has no id")
	}

	marker := testutils.GenerateResourceName()
	eventType := "ms.vss-work.workitem-changed-event"
	filterType := "Expression"
	scopeType := "project"
	channelType := "EmailHtml"
	address1 := marker + "-a@example.invalid"
	address2 := marker + "-b@example.invalid"
	useCustom := true

	criteriaFor := func(value string) *notificationapi.ExpressionFilterModel {
		field, op, index := "Work Item Type", "=", 1
		return &notificationapi.ExpressionFilterModel{
			Clauses: &[]notificationapi.ExpressionFilterClause{{FieldName: &field, Operator: &op, Index: &index, Value: &value}},
		}
	}
	// The work item type never exists, so the subscription never fires.
	value1 := marker + "-type-one"
	value2 := marker + "-type-two"

	created, err := clients.NotificationClient.CreateSubscription(clients.Ctx, notificationapi.CreateSubscriptionArgs{
		CreateParameters: &notificationapi.NotificationSubscriptionCreateParameters{
			Filter:  &notificationapi.ISubscriptionFilter{EventType: &eventType, Type: &filterType, Criteria: criteriaFor(value1)},
			Channel: &notificationapi.ISubscriptionChannel{Type: &channelType, Address: &address1, UseCustomAddress: &useCustom},
			Scope:   &notificationapi.SubscriptionScope{Id: project.Id, Type: &scopeType},
		},
	})
	if err != nil {
		t.Fatalf("create subscription: %v", err)
	}
	if created == nil || created.Id == nil {
		t.Fatalf("create subscription returned no id: %+v", created)
	}
	subID := *created.Id
	t.Cleanup(func() {
		if delErr := clients.NotificationClient.DeleteSubscription(clients.Ctx, notificationapi.DeleteSubscriptionArgs{SubscriptionId: &subID}); delErr != nil && !utils.ResponseWasNotFound(delErr) {
			t.Errorf("delete subscription %s: %v", subID, delErr)
		}
		if goneErr := testutils.EventuallyGone(func() error { return notificationSDKWireGone(clients, subID) }); goneErr != nil {
			t.Errorf("subscription %s: %v", subID, goneErr)
		}
	})

	read := func(wantAddress, wantValue string) {
		t.Helper()
		var got *notificationapi.NotificationSubscription
		var readErr error
		// The service is eventually consistent after a write: poll until the read reflects it.
		pollErr := testutils.EventuallyGone(func() error {
			got, readErr = clients.NotificationClient.GetSubscription(clients.Ctx, notificationapi.GetSubscriptionArgs{SubscriptionId: &subID})
			if readErr != nil {
				return readErr
			}
			if mismatch := notificationSDKWireMismatch(got, wantAddress, wantValue); mismatch != "" {
				return fmt.Errorf("%s", mismatch)
			}
			return nil
		})
		if pollErr != nil {
			t.Fatalf("read back subscription %s: %v", subID, pollErr)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-resource-notification-subscription-sdk-wire",
			fmt.Sprintf("%s/_apis/notification/subscriptions/%s?api-version=7.1-preview.1", orgURL, subID), got)
	}

	// Step 1: what Create sent is what the service returns.
	read(address1, value1)

	// Step 2: idempotency: a second read is unchanged.
	read(address1, value1)

	// Step 3: update through the typed update parameters.
	_, err = clients.NotificationClient.UpdateSubscription(clients.Ctx, notificationapi.UpdateSubscriptionArgs{
		SubscriptionId: &subID,
		UpdateParameters: &notificationapi.NotificationSubscriptionUpdateParameters{
			Filter:  &notificationapi.ISubscriptionFilter{EventType: &eventType, Type: &filterType, Criteria: criteriaFor(value2)},
			Channel: &notificationapi.ISubscriptionChannel{Type: &channelType, Address: &address2, UseCustomAddress: &useCustom},
		},
	})
	if err != nil {
		t.Fatalf("update subscription %s: %v", subID, err)
	}
	read(address2, value2)
}

// notificationSDKWireMismatch returns "" when the subscription carries the
// wanted address and a single criteria clause with the wanted value.
func notificationSDKWireMismatch(sub *notificationapi.NotificationSubscription, wantAddress, wantValue string) string {
	if sub == nil || sub.Filter == nil || sub.Channel == nil {
		return "subscription has no filter or channel"
	}
	if sub.Filter.Criteria == nil || sub.Filter.Criteria.Clauses == nil || len(*sub.Filter.Criteria.Clauses) != 1 {
		return fmt.Sprintf("filter criteria not returned as one clause: %+v", sub.Filter.Criteria)
	}
	clause := (*sub.Filter.Criteria.Clauses)[0]
	if clause.Value == nil || *clause.Value != wantValue {
		return fmt.Sprintf("criteria clause value = %v, want %q", clause.Value, wantValue)
	}
	if sub.Channel.Address == nil || *sub.Channel.Address != wantAddress {
		return fmt.Sprintf("channel address = %v, want %q", sub.Channel.Address, wantAddress)
	}
	if sub.Channel.UseCustomAddress == nil || !*sub.Channel.UseCustomAddress {
		return fmt.Sprintf("channel useCustomAddress = %v, want true", sub.Channel.UseCustomAddress)
	}
	return ""
}

// notificationSDKWireGone returns nil when the subscription no longer exists
// (a 404, or the service's transient pendingDeletion status).
func notificationSDKWireGone(clients *client.AggregatedClient, subID string) error {
	if subID == "" {
		return fmt.Errorf("empty subscription id")
	}
	sub, err := clients.NotificationClient.GetSubscription(clients.Ctx, notificationapi.GetSubscriptionArgs{SubscriptionId: &subID})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil
		}
		return fmt.Errorf("reading subscription %s after delete: %w", subID, err)
	}
	if sub != nil && sub.Id != nil {
		if sub.Status != nil && *sub.Status == notificationapi.SubscriptionStatusValues.PendingDeletion {
			return nil
		}
		return fmt.Errorf("subscription %s still exists after delete", subID)
	}
	return nil
}
