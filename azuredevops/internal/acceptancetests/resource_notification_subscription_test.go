//go:build (all || resource_notification_subscription) && !exclude_resource_notification_subscription

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// TestAccNotificationSubscription_basic creates an ADO notification subscription with a
// description, a custom delivery address and expression criteria, asserts each by REST read-back,
// checks idempotency, updates the mutable fields, switches the custom address off, replaces the
// subscription by changing its subscriber, and finally detects a subscription deleted outside
// Terraform. The import step belongs to the resource's ImportState item.
//
// Requires: TF_ACC=1, AZDO_ORG_SERVICE_URL, AZDO_PERSONAL_ACCESS_TOKEN
// AZDO_TEST_AAD_USER_EMAIL is optional — if absent, a real user is auto-discovered.
func TestAccNotificationSubscription_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}

	email, subscriberID := resolveNotificationSubscriberDirect(t)
	groupID := resolveNotificationGroupIdentityDirect(t)

	tfNode := "betterado_notification_subscription.test"
	var replacedID string

	criteriaBug := `{"clauses":[{"fieldName":"System.WorkItemType","operator":"=","value":"Bug"}]}`
	criteriaTwo := `{"clauses":[{"fieldName":"System.WorkItemType","operator":"=","value":"Task"},` +
		`{"logicalOperator":"And","fieldName":"System.State","operator":"=","value":"Active"}]}`

	created := notificationSubscriptionAccArgs{
		SubscriberID: subscriberID, ChannelType: "EmailHtml", ChannelAddress: email,
		Description: "betterado acceptance description", FilterCriteria: criteriaBug,
	}
	updated := created
	updated.Description = "betterado acceptance description (updated)"
	updated.FilterCriteria = criteriaTwo
	customOff := notificationSubscriptionAccArgs{
		SubscriberID: subscriberID, ChannelType: "EmailHtml", UseCustomAddress: "false",
		Description: updated.Description, FilterCriteria: criteriaTwo,
	}
	replaced := customOff
	replaced.SubscriberID = groupID

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkNotificationSubscriptionDestroyed,
		Steps: []resource.TestStep{
			// Step 1: create + assert every attribute by read-back
			{
				Config: hclNotificationSubscription(created),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "subscription_type", "ms.vss-work.workitem-changed-event"),
					resource.TestCheckResourceAttr(tfNode, "channel_type", "EmailHtml"),
					resource.TestCheckResourceAttr(tfNode, "channel_address", email),
					resource.TestCheckResourceAttr(tfNode, "channel_use_custom_address", "true"),
					resource.TestCheckResourceAttr(tfNode, "description", created.Description),
					resource.TestCheckResourceAttr(tfNode, "filter_criteria", criteriaBug),
					resource.TestCheckResourceAttr(tfNode, "diagnostics.delivery_results_enabled", "false"),
					resource.TestCheckResourceAttr(tfNode, "diagnostics.delivery_tracing_enabled", "false"),
					resource.TestCheckResourceAttr(tfNode, "diagnostics.evaluation_tracing_enabled", "false"),
					resource.TestCheckNoResourceAttr(tfNode, "diagnostics.delivery_results_start_date"),
					resource.TestCheckNoResourceAttr(tfNode, "admin_settings.block_user_opt_out"),
					checkNotificationSubscriptionAPI(tfNode, func(sub *notificationapi.NotificationSubscription) error {
						switch {
						case sub.Description == nil || *sub.Description != created.Description:
							return fmt.Errorf("API description = %v, want %q", sub.Description, created.Description)
						case sub.Channel == nil || sub.Channel.Address == nil || !strings.EqualFold(*sub.Channel.Address, email):
							return fmt.Errorf("API channel address does not carry the configured address")
						case sub.Channel.UseCustomAddress == nil || !*sub.Channel.UseCustomAddress:
							return fmt.Errorf("API channel useCustomAddress is not true")
						case sub.Filter == nil || sub.Filter.Criteria == nil || !notificationSubscriptionAccCriteriaIs(sub, "Bug"):
							return fmt.Errorf("API filter criteria does not carry the configured clause")
						}
						return nil
					}),
					captureNotificationSubscriptionEvidence(tfNode),
				),
			},
			// Step 2: idempotency — no perpetual diff
			{
				Config:             hclNotificationSubscription(created),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 3: update description and criteria in place
			{
				Config: hclNotificationSubscription(updated),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(tfNode, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "description", updated.Description),
					resource.TestCheckResourceAttr(tfNode, "filter_criteria", criteriaTwo),
					resource.TestCheckResourceAttr(tfNode, "channel_address", email),
					checkNotificationSubscriptionAPI(tfNode, func(sub *notificationapi.NotificationSubscription) error {
						if sub.Description == nil || *sub.Description != updated.Description {
							return fmt.Errorf("API description = %v after update, want %q", sub.Description, updated.Description)
						}
						if sub.Filter == nil || sub.Filter.Criteria == nil || sub.Filter.Criteria.Clauses == nil || len(*sub.Filter.Criteria.Clauses) != 2 {
							return fmt.Errorf("API criteria does not carry the two updated clauses")
						}
						return nil
					}),
				),
			},
			{
				Config:             hclNotificationSubscription(updated),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 5: switch the custom address off; the service then returns no address
			{
				Config: hclNotificationSubscription(customOff),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "channel_use_custom_address", "false"),
					resource.TestCheckNoResourceAttr(tfNode, "channel_address"),
					checkNotificationSubscriptionAPI(tfNode, func(sub *notificationapi.NotificationSubscription) error {
						if sub.Channel == nil || (sub.Channel.UseCustomAddress != nil && *sub.Channel.UseCustomAddress) || sub.Channel.Address != nil {
							return fmt.Errorf("API channel still carries a custom address")
						}
						return nil
					}),
				),
			},
			{
				Config:             hclNotificationSubscription(customOff),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 7: the subscriber cannot change in place; it forces a replacement
			{
				Config: hclNotificationSubscription(replaced),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(tfNode, plancheck.ResourceActionReplace),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "subscriber_id", groupID),
					recordNotificationSubscriptionID(tfNode, &replacedID),
				),
			},
			// Step 8: deleted outside Terraform — the next plan proposes to create it again
			{
				PreConfig:          func() { deleteNotificationSubscriptionOutOfBand(t, replacedID) },
				Config:             hclNotificationSubscription(replaced),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// TestAccNotificationSubscription_groupAdminSettings subscribes a built-in project group and sets
// admin_settings.block_user_opt_out, which the service honours only for group subscribers.
func TestAccNotificationSubscription_groupAdminSettings(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}

	groupID := resolveNotificationGroupIdentityDirect(t)
	tfNode := "betterado_notification_subscription.test"

	blocked := notificationSubscriptionAccArgs{SubscriberID: groupID, ChannelType: "Group", BlockUserOptOut: "true"}
	open := blocked
	open.BlockUserOptOut = "false"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkNotificationSubscriptionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclNotificationSubscription(blocked),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "channel_type", "Group"),
					resource.TestCheckResourceAttr(tfNode, "admin_settings.block_user_opt_out", "true"),
					checkNotificationSubscriptionAPI(tfNode, func(sub *notificationapi.NotificationSubscription) error {
						if sub.AdminSettings == nil || sub.AdminSettings.BlockUserOptOut == nil || !*sub.AdminSettings.BlockUserOptOut {
							return fmt.Errorf("API adminSettings.blockUserOptOut is not true")
						}
						return nil
					}),
				),
			},
			{
				Config:             hclNotificationSubscription(blocked),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclNotificationSubscription(open),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "admin_settings.block_user_opt_out", "false"),
					checkNotificationSubscriptionAPI(tfNode, func(sub *notificationapi.NotificationSubscription) error {
						if sub.AdminSettings == nil || sub.AdminSettings.BlockUserOptOut == nil || *sub.AdminSettings.BlockUserOptOut {
							return fmt.Errorf("API adminSettings.blockUserOptOut is not false after update")
						}
						return nil
					}),
				),
			},
			{
				Config:             hclNotificationSubscription(open),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// resolveNotificationSubscriberDirect resolves a real ADO user for the notification
// subscription test without requiring AZDO_TEST_AAD_USER_EMAIL.
//
// Precedence:
//  1. AZDO_TEST_AAD_USER_EMAIL is set → use that email, look up the identity UUID.
//  2. Fall back: page through GraphClient.ListUsers and pick the first user with
//     a non-empty MailAddress; look up that user's identity UUID.
func resolveNotificationSubscriberDirect(t *testing.T) (email, identityUUID string) {
	t.Helper()

	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("resolveNotificationSubscriberDirect: getDirectClient: %v", err)
	}

	// ── 1. Prefer an explicitly-set email env var ─────────────────────────────
	if envEmail := os.Getenv("AZDO_TEST_AAD_USER_EMAIL"); envEmail != "" {
		uuid, resolveErr := resolveIdentityUUIDByEmailDirect(t, clients, envEmail)
		if resolveErr != nil || uuid == "" {
			t.Fatalf("resolveNotificationSubscriberDirect: could not resolve identity for AZDO_TEST_AAD_USER_EMAIL=%q: %v", envEmail, resolveErr)
		}
		return envEmail, uuid
	}

	// ── 2. Auto-discover via GraphClient.ListUsers ───────────────────────────
	// ContinuationToken in ListUsersArgs is *string; in the response it is *[]string.
	subjectTypes := []string{"aad", "msa"}
	var contToken string
	for {
		args := graph.ListUsersArgs{
			SubjectTypes: &subjectTypes,
		}
		if contToken != "" {
			args.ContinuationToken = &contToken
		}
		page, listErr := clients.GraphClient.ListUsers(clients.Ctx, args)
		if listErr != nil {
			t.Fatalf("resolveNotificationSubscriberDirect: GraphClient.ListUsers: %v", listErr)
		}
		if page == nil || page.GraphUsers == nil {
			break
		}
		for _, u := range *page.GraphUsers {
			if u.MailAddress == nil || *u.MailAddress == "" {
				continue
			}
			mail := *u.MailAddress
			uuid, resolveErr := resolveIdentityUUIDByEmailDirect(t, clients, mail)
			if resolveErr != nil || uuid == "" {
				continue // try next user
			}
			t.Logf("resolveNotificationSubscriberDirect: auto-discovered subscriber email=%q uuid=%q", mail, uuid)
			return mail, uuid
		}
		if page.ContinuationToken == nil || len(*page.ContinuationToken) == 0 || (*page.ContinuationToken)[0] == "" {
			break
		}
		contToken = (*page.ContinuationToken)[0]
	}

	t.Fatalf("resolveNotificationSubscriberDirect: no ADO user with a valid mail address and resolvable identity found")
	return "", ""
}

// resolveIdentityUUIDByEmailDirect returns the identity UUID (GUID) for a given email
// address by calling IdentityClient.ReadIdentities with SearchFilter="MailAddress".
// Returns ("", nil) if no identity is found (not an error — caller may skip).
func resolveIdentityUUIDByEmailDirect(t *testing.T, clients *client.AggregatedClient, email string) (string, error) {
	t.Helper()
	filter := "MailAddress"
	identities, err := clients.IdentityClient.ReadIdentities(clients.Ctx, identity.ReadIdentitiesArgs{
		SearchFilter: &filter,
		FilterValue:  &email,
	})
	if err != nil {
		return "", fmt.Errorf("IdentityClient.ReadIdentities(MailAddress=%q): %w", email, err)
	}
	if identities == nil || len(*identities) == 0 {
		return "", nil
	}
	for _, id := range *identities {
		if id.Id != nil {
			return id.Id.String(), nil
		}
	}
	return "", nil
}

// notificationSubscriptionAccArgs selects which optional attributes the acceptance HCL sets.
type notificationSubscriptionAccArgs struct {
	SubscriberID     string
	ChannelType      string
	ChannelAddress   string
	UseCustomAddress string // "true" / "false" / "" (unset)
	Description      string
	FilterCriteria   string
	BlockUserOptOut  string // "true" / "false" / "" (unset)
}

// hclNotificationSubscription returns HCL that creates a notification subscription.
// subscriber_id is passed as a literal UUID string so no identity data source lookup is needed.
func hclNotificationSubscription(a notificationSubscriptionAccArgs) string {
	var extra strings.Builder
	if a.ChannelAddress != "" {
		fmt.Fprintf(&extra, "  channel_address   = %q\n", a.ChannelAddress)
	}
	if a.UseCustomAddress != "" {
		fmt.Fprintf(&extra, "  channel_use_custom_address = %s\n", a.UseCustomAddress)
	}
	if a.Description != "" {
		fmt.Fprintf(&extra, "  description       = %q\n", a.Description)
	}
	if a.FilterCriteria != "" {
		fmt.Fprintf(&extra, "  filter_criteria   = %q\n", a.FilterCriteria)
	}
	if a.BlockUserOptOut != "" {
		fmt.Fprintf(&extra, "  admin_settings = {\n    block_user_opt_out = %s\n  }\n", a.BlockUserOptOut)
	}
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_notification_subscription" "test" {
  project_id        = data.betterado_project.test.id
  subscription_type = "ms.vss-work.workitem-changed-event"
  subscriber_id     = %[2]q
  channel_type      = %[3]q
  %[4]s
}
`, SharedFixtureProjectName, a.SubscriberID, a.ChannelType, strings.TrimSpace(extra.String()))
}

// resolveNotificationGroupIdentityDirect returns the identity ID of the Contributors group of the
// shared fixture project: a group subscriber needs no user and adds none to the organisation.
func resolveNotificationGroupIdentityDirect(t *testing.T) string {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("resolveNotificationGroupIdentityDirect: getDirectClient: %v", err)
	}
	filter := "General"
	name := fmt.Sprintf("[%s]\\Contributors", SharedFixtureProjectName)
	identities, err := clients.IdentityClient.ReadIdentities(clients.Ctx, identity.ReadIdentitiesArgs{
		SearchFilter: &filter,
		FilterValue:  &name,
	})
	if err != nil {
		t.Fatalf("resolveNotificationGroupIdentityDirect: ReadIdentities(%q): %v", name, err)
	}
	if identities != nil {
		for _, id := range *identities {
			if id.Id != nil {
				return id.Id.String()
			}
		}
	}
	t.Fatalf("resolveNotificationGroupIdentityDirect: no identity for group %q", name)
	return ""
}

// notificationSubscriptionAccCriteriaIs reports whether the subscription's first criteria clause carries value.
func notificationSubscriptionAccCriteriaIs(sub *notificationapi.NotificationSubscription, value string) bool {
	c := sub.Filter.Criteria
	if c == nil || c.Clauses == nil || len(*c.Clauses) == 0 {
		return false
	}
	first := (*c.Clauses)[0]
	return first.Value != nil && *first.Value == value
}

// recordNotificationSubscriptionID stores the id of the subscription behind tfNode in dst.
func recordNotificationSubscriptionID(tfNode string, dst *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		*dst = res.Primary.ID
		return nil
	}
}

// checkNotificationSubscriptionAPI reads the subscription from the API and runs check on it.
func checkNotificationSubscriptionAPI(tfNode string, check func(*notificationapi.NotificationSubscription) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building ADO client: %w", err)
		}
		subID := res.Primary.ID
		sub, err := clients.NotificationClient.GetSubscription(clients.Ctx, notificationapi.GetSubscriptionArgs{SubscriptionId: &subID})
		if err != nil {
			return fmt.Errorf("reading notification subscription %s: %w", subID, err)
		}
		if sub == nil {
			return fmt.Errorf("notification subscription %s: empty response", subID)
		}
		return check(sub)
	}
}

// deleteNotificationSubscriptionOutOfBand removes the subscription through the API, to
// exercise drift detection. The test's resource is still destroyed by Terraform afterwards.
func deleteNotificationSubscriptionOutOfBand(t *testing.T, subID string) {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("deleteNotificationSubscriptionOutOfBand: getDirectClient: %v", err)
	}
	if subID == "" {
		t.Fatalf("deleteNotificationSubscriptionOutOfBand: no subscription id was recorded")
	}
	if err := clients.NotificationClient.DeleteSubscription(clients.Ctx, notificationapi.DeleteSubscriptionArgs{SubscriptionId: &subID}); err != nil {
		t.Fatalf("deleteNotificationSubscriptionOutOfBand: DeleteSubscription(%s): %v", subID, err)
	}
}

// checkNotificationSubscriptionDestroyed verifies that all notification subscriptions
// in the Terraform state have been deleted from ADO.
//
// ADO's notification subscription DELETE is asynchronous: after the API call
// succeeds (HTTP 204) the subscription transitions to status "pendingDeletion"
// before it is fully removed. A subsequent GET still returns the subscription
// with that status. We therefore treat both a 404 response AND a subscription
// whose status is "pendingDeletion" as "effectively deleted".
func checkNotificationSubscriptionDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("checkNotificationSubscriptionDestroyed: failed to build ADO client: %v", err)
	}

	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_notification_subscription" {
			continue
		}

		subID := res.Primary.ID
		err := testutils.EventuallyGone(func() error {
			sub, err := clients.NotificationClient.GetSubscription(clients.Ctx, notificationapi.GetSubscriptionArgs{
				SubscriptionId: &subID,
			})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil // gone — expected
				}
				return fmt.Errorf("error reading notification subscription %s after destroy: %v", subID, err)
			}
			if sub != nil && sub.Id != nil {
				// ADO soft-deletes subscriptions: after DELETE the status transitions
				// to "pendingDeletion" before the record is removed. Treat that as
				// destroyed so the test does not report a false failure.
				if sub.Status != nil && *sub.Status == notificationapi.SubscriptionStatusValues.PendingDeletion {
					return nil
				}
				return fmt.Errorf("notification subscription %s still exists after destroy", subID)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}

	return nil
}

// captureNotificationSubscriptionEvidence performs a real live API GET of the created
// subscription and persists the response as forge demo live-evidence (before the
// resource is destroyed). Best-effort: a capture failure never fails the test.
func captureNotificationSubscriptionEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		subID := res.Primary.ID
		if subID == "" {
			return nil
		}

		clients, err := getDirectClient()
		if err != nil {
			return nil // best-effort: client build failure does not fail the test
		}

		sub, err := clients.NotificationClient.GetSubscription(clients.Ctx, notificationapi.GetSubscriptionArgs{
			SubscriptionId: &subID,
		})
		if err != nil || sub == nil {
			return nil // best-effort
		}

		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/notification/subscriptions/%s?api-version=7.1", orgURL, subID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-notification_subscription", url, sub)
		return nil
	}
}
