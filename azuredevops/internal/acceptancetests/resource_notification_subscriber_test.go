//go:build (all || data_notification_subscriber || resource_notification_subscriber) && !(exclude_data_notification_subscriber && exclude_resource_notification_subscriber)

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// notificationSubscriberAccEmailDomain is a reserved, undeliverable domain: the
// addresses the tests set on a throwaway team can never reach a mailbox.
const notificationSubscriberAccEmailDomain = "example.invalid"

// TestAccNotificationSubscriber_basic manages the delivery settings of a team
// the test creates (never a real user), changes them, imports them and checks
// that destroying the resource restores the settings it found.
func TestAccNotificationSubscriber_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	email1 := fmt.Sprintf("%s-a@%s", name, notificationSubscriberAccEmailDomain)
	email2 := fmt.Sprintf("%s-b@%s", name, notificationSubscriberAccEmailDomain)
	tfNode := "betterado_notification_subscriber.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkNotificationSubscriberRestored,
		Steps: []resource.TestStep{
			{
				Config: hclNotificationSubscriber(name, "noDelivery", email1),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "subscriber_id", "betterado_team.test", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "id", "betterado_team.test", "id"),
					resource.TestCheckResourceAttr(tfNode, "delivery_preference", "noDelivery"),
					resource.TestCheckResourceAttr(tfNode, "preferred_email_address", email1),
					resource.TestCheckResourceAttrSet(tfNode, "flags"),
					resource.TestMatchResourceAttr(tfNode, "flags", regexpNotificationSubscriberTeamFlag),
					checkNotificationSubscriberOnService(tfNode, "noDelivery", email1),
				),
			},
			{
				Config:             hclNotificationSubscriber(name, "noDelivery", email1),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclNotificationSubscriber(name, "preferredEmailAddress", email2),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tfNode, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "delivery_preference", "preferredEmailAddress"),
					resource.TestCheckResourceAttr(tfNode, "preferred_email_address", email2),
					checkNotificationSubscriberOnService(tfNode, "preferredEmailAddress", email2),
				),
			},
			{
				Config:             hclNotificationSubscriber(name, "preferredEmailAddress", email2),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Destroying the settings resource (the team stays) restores what
			// Terraform found: a new team delivers to each member and has no address.
			{
				Config: hclNotificationSubscriberTeamOnly(name),
				Check:  checkNotificationSubscriberTeamSettings("betterado_team.test", "eachMember", ""),
			},
		},
	})
}

var regexpNotificationSubscriberTeamFlag = regexp.MustCompile(`isTeam`)

func hclNotificationSubscriberTeamOnly(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_team" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
}
`, SharedFixtureProjectName, name)
}

func hclNotificationSubscriber(name, preference, email string) string {
	return hclNotificationSubscriberTeamOnly(name) + fmt.Sprintf(`
resource "betterado_notification_subscriber" "test" {
  subscriber_id           = betterado_team.test.id
  delivery_preference     = %[1]q
  preferred_email_address = %[2]q
}
`, preference, email)
}

// notificationSubscriberFromState returns the subscriber settings the service
// holds for the identity id of the named resource in state.
func notificationSubscriberFromState(s *terraform.State, tfNode string) (*notificationapi.NotificationSubscriber, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, fmt.Errorf("%s not found in state", tfNode)
	}
	id, err := uuid.Parse(res.Primary.ID)
	if err != nil {
		return nil, fmt.Errorf("%s has a non-GUID id %q: %w", tfNode, res.Primary.ID, err)
	}
	clients, err := getDirectClient()
	if err != nil {
		return nil, err
	}
	return clients.NotificationClient.GetSubscriber(context.Background(), notificationapi.GetSubscriberArgs{SubscriberId: &id})
}

const (
	// notificationSubscriberAccSettleTimeout bounds a wait for the service to serve a write.
	notificationSubscriberAccSettleTimeout = 2 * time.Minute
	// notificationSubscriberAccReadInterval spaces the reads so that successive ones can
	// be answered by different replicas.
	notificationSubscriberAccReadInterval = 2 * time.Second
	// notificationSubscriberAccStableReads is how many reads in a row must agree before a
	// check trusts them: replicas catch up one at a time, so one good read can be followed
	// by a stale one, and three in a row at an interval cover the replicas seen answering.
	notificationSubscriberAccStableReads = 3
)

// notificationSubscriberAccNotYet says whether a read error only means the subscriber is
// not served yet (the identity of a new team is not visible to the service). Every other
// error is a real failure and ends the wait.
func notificationSubscriberAccNotYet(err error) bool {
	return utils.ResponseWasNotFound(err) || utils.ResponseWasTypeKey(err, "IdentityNotFoundException")
}

// notificationSubscriberAccSettle reads the subscriber behind the named state node until
// accept, given each read, returns no difference for notificationSubscriberAccStableReads
// reads in a row, and returns the last read. A read that fails for any reason other than
// "not found yet" ends the wait with that error.
func notificationSubscriberAccSettle(s *terraform.State, tfNode string, accept func(*notificationapi.NotificationSubscriber) string) (*notificationapi.NotificationSubscriber, error) {
	var last *notificationapi.NotificationSubscriber
	err := retry.UntilDiff(context.Background(), retry.Options{
		What:      fmt.Sprintf("the service to serve the settings of %s", tfNode),
		Timeout:   notificationSubscriberAccSettleTimeout,
		Interval:  notificationSubscriberAccReadInterval,
		Stable:    notificationSubscriberAccStableReads,
		Retryable: notificationSubscriberAccNotYet,
	}, func(context.Context) (string, error) {
		sub, err := notificationSubscriberFromState(s, tfNode)
		if err != nil {
			return "", fmt.Errorf("reading the settings of %s: %w", tfNode, err)
		}
		last = sub
		return accept(sub), nil
	})
	return last, err
}

// notificationSubscriberAccEventuallyServes waits until the service serves the wanted
// settings, stably, and returns the last read. The service is eventually consistent after
// a write, so a check that looks once fails at random; one that never sees the wanted
// settings still fails.
func notificationSubscriberAccEventuallyServes(s *terraform.State, tfNode, preference, email string) (*notificationapi.NotificationSubscriber, error) {
	return notificationSubscriberAccSettle(s, tfNode, func(sub *notificationapi.NotificationSubscriber) string {
		if err := checkNotificationSubscriberValues(sub, preference, email); err != nil {
			return err.Error()
		}
		return ""
	})
}

// checkNotificationSubscriberOnService waits until the service serves the wanted delivery
// preference and email for the subscriber behind the named state node.
func checkNotificationSubscriberOnService(tfNode, preference, email string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		_, err := notificationSubscriberAccEventuallyServes(s, tfNode, preference, email)
		return err
	}
}

// checkNotificationSubscriberTeamSettings reads the settings of the team behind
// a betterado_team node, which carries the id of the team identity.
func checkNotificationSubscriberTeamSettings(teamNode, preference, email string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		_, err := notificationSubscriberAccEventuallyServes(s, teamNode, preference, email)
		return err
	}
}

func checkNotificationSubscriberValues(sub *notificationapi.NotificationSubscriber, preference, email string) error {
	if sub == nil || sub.DeliveryPreference == nil {
		return fmt.Errorf("the service returned no delivery preference")
	}
	if got := string(*sub.DeliveryPreference); got != preference {
		return fmt.Errorf("delivery preference on the service is %q, want %q", got, preference)
	}
	got := ""
	if sub.PreferredEmailAddress != nil {
		got = *sub.PreferredEmailAddress
	}
	if got != email {
		return fmt.Errorf("preferred email on the service is %q, want %q", got, email)
	}
	return nil
}

// checkNotificationSubscriberRestored checks that, once the configuration is
// destroyed, the service no longer serves the settings the test applied: either
// the team behind the subscriber is gone, or its settings are back to the
// defaults of a new team (each member, no preferred address).
func checkNotificationSubscriberRestored(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return err
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_notification_subscriber" {
			continue
		}
		id, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("non-GUID subscriber id %q: %w", res.Primary.ID, err)
		}
		err = testutils.EventuallyGone(func() error {
			sub, getErr := clients.NotificationClient.GetSubscriber(context.Background(), notificationapi.GetSubscriberArgs{SubscriberId: &id})
			if getErr != nil {
				if utils.ResponseWasNotFound(getErr) || utils.ResponseWasTypeKey(getErr, "IdentityNotFoundException") {
					return nil
				}
				return fmt.Errorf("error reading subscriber %s after destroy: %w", id, getErr)
			}
			if valuesErr := checkNotificationSubscriberValues(sub, "eachMember", ""); valuesErr != nil {
				return fmt.Errorf("subscriber %s was not restored by destroy: %w", id, valuesErr)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
