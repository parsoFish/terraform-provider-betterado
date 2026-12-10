//go:build (all || resource_notification_subscription) && !exclude_resource_notification_subscription

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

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
		page, listErr := clients.GraphClient.ListUsers(context.Background(), args)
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
	identities, err := clients.IdentityClient.ReadIdentities(context.Background(), identity.ReadIdentitiesArgs{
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
	Status           string // "" (unset)
	StatusMessage    string // "" (unset)
	OmitProject      bool   // scope the subscription to the organization
	WithDataSource   bool   // also read the subscription through the data source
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
	if a.Status != "" {
		fmt.Fprintf(&extra, "  status            = %q\n", a.Status)
	}
	if a.StatusMessage != "" {
		fmt.Fprintf(&extra, "  status_message    = %q\n", a.StatusMessage)
	}
	if a.BlockUserOptOut != "" {
		fmt.Fprintf(&extra, "  admin_settings = {\n    block_user_opt_out = %s\n  }\n", a.BlockUserOptOut)
	}
	projectLine := "project_id        = data.betterado_project.test.id"
	if a.OmitProject {
		projectLine = ""
	}
	dataSource := ""
	if a.WithDataSource {
		dataSource = `
data "betterado_notification_subscription" "by_id" {
  id = betterado_notification_subscription.test.id
}
`
	}
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_notification_subscription" "test" {
  %[5]s
  subscription_type = "ms.vss-work.workitem-changed-event"
  subscriber_id     = %[2]q
  channel_type      = %[3]q
  %[4]s
}
%[6]s`, SharedFixtureProjectName, a.SubscriberID, a.ChannelType, strings.TrimSpace(extra.String()), projectLine, dataSource)
}

// checkNotificationSubscriptionComputedMatchesAPI compares every read-only attribute in state with
// the REST read-back: an attribute the service does not report must be absent from state.
func checkNotificationSubscriptionComputedMatchesAPI(tfNode string) resource.TestCheckFunc {
	return checkNotificationSubscriptionStateAndAPI(tfNode, func(attrs map[string]string, sub *notificationapi.NotificationSubscription) error {
		want := map[string]string{}
		if sub.Flags != nil {
			want["flags"] = string(*sub.Flags)
		}
		if sub.Permissions != nil {
			want["permissions"] = string(*sub.Permissions)
		}
		if sub.ModifiedDate != nil {
			want["modified_date"] = sub.ModifiedDate.Time.UTC().Format(time.RFC3339Nano)
		}
		if sub.Status != nil {
			want["status"] = string(*sub.Status)
		}
		if sub.StatusMessage != nil {
			want["status_message"] = *sub.StatusMessage
		}
		if sub.Scope != nil && sub.Scope.Name != nil {
			want["scope_name"] = *sub.Scope.Name
		}
		if sub.Subscriber != nil {
			putNotificationSubscriptionAccString(want, "subscriber_display_name", sub.Subscriber.DisplayName)
			putNotificationSubscriptionAccString(want, "subscriber_descriptor", sub.Subscriber.Descriptor)
		}
		if sub.LastModifiedBy != nil {
			putNotificationSubscriptionAccString(want, "last_modified_by_id", sub.LastModifiedBy.Id)
			putNotificationSubscriptionAccString(want, "last_modified_by_display_name", sub.LastModifiedBy.DisplayName)
			putNotificationSubscriptionAccString(want, "last_modified_by_descriptor", sub.LastModifiedBy.Descriptor)
			if sub.LastModifiedBy.IsDeletedInOrigin != nil {
				want["last_modified_by_is_deleted_in_origin"] = fmt.Sprintf("%t", *sub.LastModifiedBy.IsDeletedInOrigin)
			}
		}
		if sub.Subscriber != nil && sub.Subscriber.IsDeletedInOrigin != nil {
			want["subscriber_is_deleted_in_origin"] = fmt.Sprintf("%t", *sub.Subscriber.IsDeletedInOrigin)
		}
		if sub.UserSettings != nil && sub.UserSettings.OptedOut != nil {
			want["user_settings.opted_out"] = fmt.Sprintf("%t", *sub.UserSettings.OptedOut)
		}
		if sub.ExtendedProperties != nil {
			want["extended_properties.%"] = fmt.Sprintf("%d", len(*sub.ExtendedProperties))
			for k, v := range *sub.ExtendedProperties {
				want["extended_properties."+k] = v
			}
		}
		for _, name := range []string{
			"flags", "permissions", "modified_date", "status", "status_message", "scope_name",
			"subscriber_display_name", "subscriber_descriptor", "last_modified_by_id",
			"last_modified_by_display_name", "last_modified_by_descriptor", "last_modified_by_is_deleted_in_origin",
			"extended_properties.%", "subscriber_is_deleted_in_origin", "user_settings.opted_out",
		} {
			got, inState := attrs[name]
			wantValue, inAPI := want[name]
			switch {
			case inAPI && (!inState || got != wantValue):
				return fmt.Errorf("%s in state = %q (set: %t), API reports %q", name, got, inState, wantValue)
			case !inAPI && inState:
				return fmt.Errorf("%s in state = %q, but the API reports nothing", name, got)
			}
		}
		return nil
	})
}

func putNotificationSubscriptionAccString(dst map[string]string, key string, value *string) {
	if value != nil {
		dst[key] = *value
	}
}

// checkNotificationSubscriptionStateAndAPI hands the state attributes and the API object of the
// subscription behind tfNode to check.
func checkNotificationSubscriptionStateAndAPI(tfNode string, check func(map[string]string, *notificationapi.NotificationSubscription) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		attrs := res.Primary.Attributes
		return checkNotificationSubscriptionAPI(tfNode, func(sub *notificationapi.NotificationSubscription) error {
			return check(attrs, sub)
		})(s)
	}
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
	identities, err := clients.IdentityClient.ReadIdentities(context.Background(), identity.ReadIdentitiesArgs{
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
		sub, err := clients.NotificationClient.GetSubscription(context.Background(), notificationapi.GetSubscriptionArgs{SubscriptionId: &subID})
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
	if err := clients.NotificationClient.DeleteSubscription(context.Background(), notificationapi.DeleteSubscriptionArgs{SubscriptionId: &subID}); err != nil {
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
			sub, err := clients.NotificationClient.GetSubscription(context.Background(), notificationapi.GetSubscriptionArgs{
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

		sub, err := clients.NotificationClient.GetSubscription(context.Background(), notificationapi.GetSubscriptionArgs{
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
