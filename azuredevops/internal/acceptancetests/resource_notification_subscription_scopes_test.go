//go:build (all || resource_notification_subscription) && !exclude_resource_notification_subscription

package acceptancetests

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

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
					resource.TestCheckResourceAttr(tfNode, "flags", "groupSubscription, canOptOut"),
					// user settings exist only on a subscription shared with a group
					resource.TestCheckResourceAttr(tfNode, "user_settings.opted_out", "false"),
					checkNotificationSubscriptionAPI(tfNode, func(sub *notificationapi.NotificationSubscription) error {
						if sub.UserSettings == nil || sub.UserSettings.OptedOut == nil || *sub.UserSettings.OptedOut {
							return fmt.Errorf("API userSettings = %+v, want optedOut false", sub.UserSettings)
						}
						return nil
					}),
					checkNotificationSubscriptionComputedMatchesAPI(tfNode),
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
			// No criteria are configured here, so state holds the service's own default and an
			// import must reproduce every attribute.
			{
				Config:            hclNotificationSubscription(open),
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccNotificationSubscription_organizationScope omits project_id, which scopes the
// subscription to the whole organization: the service reports a collection marker, not a project,
// so project_id stays null. It updates the criteria in place (the service needs the scope on that
// call), imports the subscription, reads it through the data source, and finally scopes it to a
// project, which replaces it.
func TestAccNotificationSubscription_organizationScope(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}

	_, subscriberID := resolveNotificationSubscriberDirect(t)
	tfNode := "betterado_notification_subscription.test"
	dsNode := "data.betterado_notification_subscription.by_id"

	criteriaBug := `{"clauses":[{"fieldName":"System.WorkItemType","operator":"=","value":"Bug"}]}`
	criteriaTask := `{"clauses":[{"fieldName":"System.WorkItemType","operator":"=","value":"Task"}]}`
	created := notificationSubscriptionAccArgs{
		SubscriberID: subscriberID, ChannelType: "EmailHtml", OmitProject: true, WithDataSource: true,
		Description: "betterado organization scope", FilterCriteria: criteriaBug,
	}
	updated := created
	updated.Description = "betterado organization scope (updated)"
	updated.FilterCriteria = criteriaTask
	scoped := updated
	scoped.OmitProject = false

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkNotificationSubscriptionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclNotificationSubscription(created),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckNoResourceAttr(tfNode, "project_id"),
					resource.TestCheckResourceAttr(tfNode, "filter_criteria", criteriaBug),
					checkNotificationSubscriptionAPI(tfNode, func(sub *notificationapi.NotificationSubscription) error {
						if sub.Scope == nil || sub.Scope.Id == nil || sub.Scope.Id.String() != "00000000-0000-636f-6c6c-656374696f6e" {
							return fmt.Errorf("API scope = %+v, want the organization (collection) scope id", sub.Scope)
						}
						return nil
					}),
					checkNotificationSubscriptionComputedMatchesAPI(tfNode),
					resource.TestCheckResourceAttrPair(dsNode, "id", tfNode, "id"),
					resource.TestCheckNoResourceAttr(dsNode, "project_id"),
					resource.TestCheckResourceAttrPair(dsNode, "flags", tfNode, "flags"),
					resource.TestCheckResourceAttrPair(dsNode, "permissions", tfNode, "permissions"),
					resource.TestCheckResourceAttrPair(dsNode, "modified_date", tfNode, "modified_date"),
					resource.TestCheckResourceAttrPair(dsNode, "status", tfNode, "status"),
					resource.TestCheckResourceAttrPair(dsNode, "last_modified_by_id", tfNode, "last_modified_by_id"),
					resource.TestCheckResourceAttrPair(dsNode, "subscriber_display_name", tfNode, "subscriber_display_name"),
				),
			},
			{
				Config:             hclNotificationSubscription(created),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclNotificationSubscription(updated),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(tfNode, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "description", updated.Description),
					resource.TestCheckResourceAttr(tfNode, "filter_criteria", criteriaTask),
					resource.TestCheckNoResourceAttr(tfNode, "project_id"),
					checkNotificationSubscriptionComputedMatchesAPI(tfNode),
				),
			},
			{
				Config:             hclNotificationSubscription(updated),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config:                  hclNotificationSubscription(updated),
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"filter_criteria"},
			},
			// Scoping the subscription to a project is a different subscription.
			{
				Config: hclNotificationSubscription(scoped),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(tfNode, plancheck.ResourceActionReplace),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "project_id", "data.betterado_project.test", "id"),
					checkNotificationSubscriptionComputedMatchesAPI(tfNode),
				),
			},
		},
	})
}
