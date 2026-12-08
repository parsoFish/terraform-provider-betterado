//go:build (all || resource_notification_subscription) && !exclude_resource_notification_subscription

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccNotificationSubscription_basic creates an ADO notification subscription with a
// description, a custom delivery address and expression criteria, asserts each by REST read-back,
// checks idempotency, updates the mutable fields, switches the custom address off, disables and
// re-enables the subscription with a status message, imports it, replaces the subscription by
// changing its subscriber, and finally detects a subscription deleted outside Terraform. Every
// computed attribute is compared with the REST read-back.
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
	paused := customOff
	paused.Status, paused.StatusMessage = "disabled", "paused by the betterado acceptance test"
	resumed := customOff
	resumed.Status, resumed.StatusMessage = "enabled", "resumed by the betterado acceptance test"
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
					resource.TestCheckNoResourceAttr(tfNode, "diagnostics.evaluation_tracing_start_date"),
					resource.TestCheckNoResourceAttr(tfNode, "diagnostics.evaluation_tracing_end_date"),
					resource.TestCheckNoResourceAttr(tfNode, "diagnostics.evaluation_tracing_max_traced_entries"),
					resource.TestCheckNoResourceAttr(tfNode, "diagnostics.evaluation_tracing_traced_entries"),
					resource.TestCheckResourceAttr(tfNode, "status", "enabled"),
					resource.TestCheckResourceAttr(tfNode, "filter_type", "Expression"),
					resource.TestCheckResourceAttr(tfNode, "flags", "none"),
					resource.TestCheckNoResourceAttr(tfNode, "user_settings.opted_out"),
					resource.TestCheckResourceAttrSet(tfNode, "permissions"),
					resource.TestCheckResourceAttrSet(tfNode, "modified_date"),
					resource.TestCheckResourceAttrSet(tfNode, "last_modified_by_id"),
					resource.TestCheckResourceAttrSet(tfNode, "last_modified_by_display_name"),
					resource.TestCheckResourceAttrSet(tfNode, "subscriber_display_name"),
					resource.TestCheckResourceAttrPair(tfNode, "project_id", "data.betterado_project.test", "id"),
					checkNotificationSubscriptionComputedMatchesAPI(tfNode),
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
			// Step 7: disable the subscription with an explanation; the service keeps it, switched off
			{
				Config: hclNotificationSubscription(paused),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(tfNode, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "status", "disabled"),
					resource.TestCheckResourceAttr(tfNode, "status_message", paused.StatusMessage),
					checkNotificationSubscriptionAPI(tfNode, func(sub *notificationapi.NotificationSubscription) error {
						switch {
						case sub.Status == nil || *sub.Status != notificationapi.SubscriptionStatusValues.Disabled:
							return fmt.Errorf("API status = %v, want disabled", sub.Status)
						case sub.StatusMessage == nil || *sub.StatusMessage != paused.StatusMessage:
							return fmt.Errorf("API statusMessage = %v, want %q", sub.StatusMessage, paused.StatusMessage)
						}
						return nil
					}),
					checkNotificationSubscriptionComputedMatchesAPI(tfNode),
				),
			},
			{
				Config:             hclNotificationSubscription(paused),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 9: enable it again with a new message
			{
				Config: hclNotificationSubscription(resumed),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "status", "enabled"),
					resource.TestCheckResourceAttr(tfNode, "status_message", resumed.StatusMessage),
					checkNotificationSubscriptionAPI(tfNode, func(sub *notificationapi.NotificationSubscription) error {
						if sub.Status == nil || *sub.Status != notificationapi.SubscriptionStatusValues.Enabled {
							return fmt.Errorf("API status = %v, want enabled", sub.Status)
						}
						return nil
					}),
					checkNotificationSubscriptionComputedMatchesAPI(tfNode),
				),
			},
			{
				Config:             hclNotificationSubscription(resumed),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 11: import by id. filter_criteria keeps the configured spelling in state while an
			// import reads the service's canonical JSON, so it is the one attribute left out.
			{
				Config:                  hclNotificationSubscription(resumed),
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"filter_criteria"},
			},
			// Step 12: the subscriber cannot change in place; it forces a replacement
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
			// Step 13: deleted outside Terraform — the next plan proposes to create it again
			{
				PreConfig:          func() { deleteNotificationSubscriptionOutOfBand(t, replacedID) },
				Config:             hclNotificationSubscription(replaced),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}
