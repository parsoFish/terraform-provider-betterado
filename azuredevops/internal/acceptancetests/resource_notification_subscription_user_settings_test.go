//go:build (all || resource_notification_subscription_user_settings) && !exclude_resource_notification_subscription_user_settings

package acceptancetests

import (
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
	req, err := http.NewRequestWithContext(clients.Ctx, http.MethodGet, url, nil)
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

// notificationUserSettingsAccUserSettings reads the caller's user settings of a subscription.
func notificationUserSettingsAccUserSettings(clients *client.AggregatedClient, subscriptionID string) (*notificationapi.NotificationSubscription, error) {
	return clients.NotificationClient.GetSubscription(clients.Ctx, notificationapi.GetSubscriptionArgs{SubscriptionId: &subscriptionID})
}

// notificationUserSettingsAccPick returns a shared subscription the caller can opt out of
// and is opted in to now, so that destroying the resource (which opts back in) returns the
// organisation to the state the test found. The state is restored on cleanup regardless.
func notificationUserSettingsAccPick(t *testing.T, clients *client.AggregatedClient, caller string) string {
	t.Helper()
	subs, err := clients.NotificationClient.ListSubscriptions(clients.Ctx, notificationapi.ListSubscriptionsArgs{})
	if err != nil {
		t.Fatalf("listing subscriptions: %v", err)
	}
	if subs != nil {
		for _, sub := range *subs {
			if sub.Id == nil || sub.UserSettings == nil || sub.UserSettings.OptedOut == nil || *sub.UserSettings.OptedOut {
				continue
			}
			subscriptionID := *sub.Id
			callerID := uuid.MustParse(caller)
			t.Cleanup(func() {
				restore := false
				_, restoreErr := clients.NotificationClient.UpdateSubscriptionUserSettings(clients.Ctx, notificationapi.UpdateSubscriptionUserSettingsArgs{
					SubscriptionId: &subscriptionID,
					UserId:         &callerID,
					UserSettings:   &notificationapi.SubscriptionUserSettings{OptedOut: &restore},
				})
				if restoreErr != nil {
					t.Errorf("restoring the user settings of %s: %v", subscriptionID, restoreErr)
				}
			})
			return subscriptionID
		}
	}
	t.Skip("no shared subscription the caller can opt out of and is opted in to")
	return ""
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

// notificationUserSettingsAccOptedOut asserts, through the API, the caller's opted-out value.
func notificationUserSettingsAccOptedOut(subscriptionID string, want bool) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		// The service can serve the old value for a few seconds after a write.
		return testutils.EventuallyGone(func() error {
			sub, err := notificationUserSettingsAccUserSettings(clients, subscriptionID)
			if err != nil {
				return fmt.Errorf("reading subscription %s: %w", subscriptionID, err)
			}
			if sub == nil || sub.UserSettings == nil || sub.UserSettings.OptedOut == nil {
				return fmt.Errorf("subscription %s returned no user settings", subscriptionID)
			}
			if *sub.UserSettings.OptedOut != want {
				return fmt.Errorf("subscription %s: API optedOut = %t, want %t", subscriptionID, *sub.UserSettings.OptedOut, want)
			}
			orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
			_ = testutils.CaptureLiveEvidence("acceptance-resource-notification-subscription-user-settings",
				fmt.Sprintf("%s/_apis/notification/subscriptions/%s?api-version=7.1-preview.1", orgURL, subscriptionID), sub)
			return nil
		})
	}
}

// TestAccNotificationSubscriptionUserSettings_basic opts the authenticated user out of a
// default (shared) subscription, changes it back, imports it, and checks destroy leaves the
// user opted in. The prior state is restored on cleanup.
func TestAccNotificationSubscriptionUserSettings_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building the client: %v", err)
	}
	caller := notificationUserSettingsAccCaller(t, clients)
	subscriptionID := notificationUserSettingsAccPick(t, clients, caller)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             notificationUserSettingsAccCheckDestroyed(subscriptionID),
		Steps: []resource.TestStep{
			// Step 1: opt out (the non-default value) and read it back through the API.
			{
				Config: hclNotificationSubscriptionUserSettings(subscriptionID, caller, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(notificationUserSettingsAccNode, "id", subscriptionID+"/"+caller),
					resource.TestCheckResourceAttr(notificationUserSettingsAccNode, "subscription_id", subscriptionID),
					resource.TestCheckResourceAttr(notificationUserSettingsAccNode, "user_id", caller),
					resource.TestCheckResourceAttr(notificationUserSettingsAccNode, "opted_out", "true"),
					notificationUserSettingsAccOptedOut(subscriptionID, true),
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
					notificationUserSettingsAccOptedOut(subscriptionID, false),
				),
			},
			// Step 4: update again, opting out, so the import step sees a non-default value.
			{
				Config: hclNotificationSubscriptionUserSettings(subscriptionID, caller, true),
				Check:  notificationUserSettingsAccOptedOut(subscriptionID, true),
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

// notificationUserSettingsAccCheckDestroyed asserts destroy opted the user back in.
func notificationUserSettingsAccCheckDestroyed(subscriptionID string) resource.TestCheckFunc {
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
			sub, err := notificationUserSettingsAccUserSettings(clients, subscriptionID)
			if err != nil {
				return fmt.Errorf("reading subscription %s after destroy: %w", subscriptionID, err)
			}
			if sub != nil && sub.UserSettings != nil && sub.UserSettings.OptedOut != nil && *sub.UserSettings.OptedOut {
				return fmt.Errorf("subscription %s: the user is still opted out after destroy", subscriptionID)
			}
			return nil
		})
	}
}
