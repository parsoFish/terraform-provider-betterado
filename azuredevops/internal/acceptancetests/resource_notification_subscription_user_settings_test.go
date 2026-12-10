//go:build (all || resource_notification_subscription_user_settings) && !exclude_resource_notification_subscription_user_settings

package acceptancetests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const notificationUserSettingsAccNode = "betterado_notification_subscription_user_settings.test"

// notificationUserSettingsAccCaller returns the identity id the provider authenticates as.
func notificationUserSettingsAccCaller(t *testing.T, clients *client.AggregatedClient) string {
	t.Helper()
	url := strings.TrimRight(clients.OrganizationURL, "/") + "/_apis/connectionData"
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatalf("building the connectionData request: %v", err)
	}
	req.Header.Set("Authorization", clients.BasicAuth)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET connectionData: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET connectionData: HTTP %d", resp.StatusCode)
	}
	var body struct {
		AuthenticatedUser struct {
			ID string `json:"id"`
		} `json:"authenticatedUser"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decoding connectionData: %v", err)
	}
	if _, err := uuid.Parse(body.AuthenticatedUser.ID); err != nil {
		t.Fatalf("connectionData carries no user id: %q", body.AuthenticatedUser.ID)
	}
	return body.AuthenticatedUser.ID
}

// notificationUserSettingsAccOptedOutOf reads a user's opted-out value of a subscription from the
// subscription list of that user: a GET of the subscription serves the default view, never one
// user's choice. It returns nil when the list holds no such subscription or it has no settings.
func notificationUserSettingsAccOptedOutOf(clients *client.AggregatedClient, subscriptionID, userID string) (*bool, error) {
	user, err := uuid.Parse(userID)
	if err != nil {
		return nil, err
	}
	subs, err := clients.NotificationClient.ListSubscriptions(context.Background(), notificationapi.ListSubscriptionsArgs{TargetId: &user})
	if err != nil {
		return nil, err
	}
	if subs == nil {
		return nil, nil
	}
	for _, sub := range *subs {
		if sub.Id != nil && *sub.Id == subscriptionID && sub.UserSettings != nil {
			return sub.UserSettings.OptedOut, nil
		}
	}
	return nil, nil
}

// notificationUserSettingsAccPick returns a shared subscription the caller can opt out of
// and is opted in to now, with the opted-out value found (the one destroy must put back, as the
// test sets the other). The value found is restored on cleanup regardless, as a safety net.
func notificationUserSettingsAccPick(t *testing.T, clients *client.AggregatedClient, caller string) (string, bool) {
	t.Helper()
	user := uuid.MustParse(caller)
	subs, err := clients.NotificationClient.ListSubscriptions(context.Background(), notificationapi.ListSubscriptionsArgs{TargetId: &user})
	if err != nil {
		t.Fatalf("listing subscriptions: %v", err)
	}
	if subs != nil {
		for _, sub := range *subs {
			if sub.Id == nil || sub.UserSettings == nil || sub.UserSettings.OptedOut == nil || *sub.UserSettings.OptedOut {
				continue
			}
			subscriptionID, prior := *sub.Id, *sub.UserSettings.OptedOut
			t.Cleanup(func() {
				restore := prior
				_, restoreErr := clients.NotificationClient.UpdateSubscriptionUserSettings(context.Background(), notificationapi.UpdateSubscriptionUserSettingsArgs{
					SubscriptionId: &subscriptionID,
					UserId:         &user,
					UserSettings:   &notificationapi.SubscriptionUserSettings{OptedOut: &restore},
				})
				if restoreErr != nil {
					t.Errorf("restoring the user settings of %s: %v", subscriptionID, restoreErr)
				}
			})
			return subscriptionID, prior
		}
	}
	t.Skip("no shared subscription the caller can opt out of and is opted in to")
	return "", false
}

func hclNotificationSubscriptionUserSettings(subscriptionID, userID string, optedOut bool) string {
	return fmt.Sprintf(`
resource "betterado_notification_subscription_user_settings" "test" {
  subscription_id = %[1]q
  user_id         = %[2]q
  opted_out       = %[3]t
}
`, subscriptionID, userID, optedOut)
}

// notificationUserSettingsAccOptedOut asserts, through the API, the user's opted-out value.
func notificationUserSettingsAccOptedOut(subscriptionID, userID string, want bool) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		// The service can serve the old value for a moment after a write.
		return testutils.EventuallyGone(func() error {
			got, err := notificationUserSettingsAccOptedOutOf(clients, subscriptionID, userID)
			if err != nil {
				return fmt.Errorf("listing the subscriptions of %s: %w", userID, err)
			}
			if got == nil {
				return fmt.Errorf("subscription %s returned no user settings for %s", subscriptionID, userID)
			}
			if *got != want {
				return fmt.Errorf("subscription %s: API optedOut = %t, want %t", subscriptionID, *got, want)
			}
			orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
			_ = testutils.CaptureLiveEvidence("acceptance-resource-notification-subscription-user-settings",
				fmt.Sprintf("%s/_apis/notification/subscriptions?targetId=%s&api-version=7.1-preview.1", orgURL, userID), got)
			return nil
		})
	}
}

// TestAccNotificationSubscriptionUserSettings_basic opts the authenticated user out of a
// default (shared) subscription, changes it back, imports it, and checks destroy puts back the
// choice the user had when the resource adopted it (read back through the API). The prior choice
// is also restored on cleanup, as a safety net.
func TestAccNotificationSubscriptionUserSettings_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building the client: %v", err)
	}
	caller := notificationUserSettingsAccCaller(t, clients)
	subscriptionID, prior := notificationUserSettingsAccPick(t, clients, caller)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             notificationUserSettingsAccCheckDestroyed(subscriptionID, caller, prior),
		Steps: []resource.TestStep{
			// Step 1: opt out (the non-default value) and read it back through the API.
			{
				Config: hclNotificationSubscriptionUserSettings(subscriptionID, caller, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(notificationUserSettingsAccNode, "id", subscriptionID+"/"+caller),
					resource.TestCheckResourceAttr(notificationUserSettingsAccNode, "subscription_id", subscriptionID),
					resource.TestCheckResourceAttr(notificationUserSettingsAccNode, "user_id", caller),
					resource.TestCheckResourceAttr(notificationUserSettingsAccNode, "opted_out", "true"),
					notificationUserSettingsAccOptedOut(subscriptionID, caller, true),
				),
			},
			// Step 2: idempotency.
			{
				Config:             hclNotificationSubscriptionUserSettings(subscriptionID, caller, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 3: update, opting back in.
			{
				Config: hclNotificationSubscriptionUserSettings(subscriptionID, caller, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(notificationUserSettingsAccNode, "opted_out", "false"),
					notificationUserSettingsAccOptedOut(subscriptionID, caller, false),
				),
			},
			// Step 4: update again, opting out, so the import step sees a non-default value.
			{
				Config: hclNotificationSubscriptionUserSettings(subscriptionID, caller, true),
				Check:  notificationUserSettingsAccOptedOut(subscriptionID, caller, true),
			},
			// Step 5: import.
			{
				ResourceName:      notificationUserSettingsAccNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// notificationUserSettingsAccCheckDestroyed asserts destroy put back the choice the user had
// before the resource adopted it, reading it through the API.
func notificationUserSettingsAccCheckDestroyed(subscriptionID, userID string, prior bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		managed := false
		for _, rs := range s.RootModule().Resources {
			if rs.Type == "betterado_notification_subscription_user_settings" {
				managed = true
			}
		}
		if !managed {
			return nil
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		return testutils.EventuallyGone(func() error {
			got, err := notificationUserSettingsAccOptedOutOf(clients, subscriptionID, userID)
			if err != nil {
				return fmt.Errorf("listing the subscriptions of %s after destroy: %w", userID, err)
			}
			if got == nil {
				return fmt.Errorf("subscription %s returned no user settings for %s after destroy", subscriptionID, userID)
			}
			if *got != prior {
				return fmt.Errorf("subscription %s: optedOut is %t after destroy, it was %t before the resource adopted it", subscriptionID, *got, prior)
			}
			return nil
		})
	}
}
