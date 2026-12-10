//go:build (all || data_notification_subscription_templates) && !exclude_data_notification_subscription_templates

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// notificationSubscriptionTemplatesKnownID is a template every Azure DevOps Services organisation has.
const notificationSubscriptionTemplatesKnownID = "ms.vss-build.build-fails-subscription-template"

// TestAccDataNotificationSubscriptionTemplates_basic reads the server-defined subscription templates
// and asserts every exposed attribute of every template against a direct read of the same API.
//
// Requires: TF_ACC=1, AZDO_ORG_SERVICE_URL, AZDO_PERSONAL_ACCESS_TOKEN
func TestAccDataNotificationSubscriptionTemplates_basic(t *testing.T) {
	ds := "data.betterado_notification_subscription_templates.test"
	config := `data "betterado_notification_subscription_templates" "test" {}`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "id", "notification-subscription-templates"),
					resource.TestCheckResourceAttrSet(ds, "templates.0.id"),
					checkNotificationSubscriptionTemplatesMatchAPI(ds),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func notificationSubscriptionTemplatesAcceptanceString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func checkNotificationSubscriptionTemplatesMatchAPI(dsNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("data source %s not in state", dsNode)
		}
		attrs := rs.Primary.Attributes

		clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
		if err != nil {
			return fmt.Errorf("creating client: %w", err)
		}
		templates, err := clients.NotificationClient.GetSubscriptionTemplates(context.Background(), notificationapi.GetSubscriptionTemplatesArgs{})
		if err != nil {
			return fmt.Errorf("reading templates: %w", err)
		}
		if templates == nil || len(*templates) == 0 {
			return fmt.Errorf("the service returned no subscription templates")
		}
		url := fmt.Sprintf("%s/_apis/notification/SubscriptionTemplates?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"))
		_ = testutils.CaptureLiveEvidence("acceptance-data-notification-subscription-templates", url, templates)

		want := append([]notificationapi.NotificationSubscriptionTemplate{}, (*templates)...)
		sort.SliceStable(want, func(i, j int) bool {
			return notificationSubscriptionTemplatesAcceptanceString(want[i].Id) < notificationSubscriptionTemplatesAcceptanceString(want[j].Id)
		})
		if got := attrs["templates.#"]; got != strconv.Itoa(len(want)) {
			return fmt.Errorf("templates.# = %q, the service returned %d", got, len(want))
		}

		sawKnown := false
		for i, tpl := range want {
			prefix := fmt.Sprintf("templates.%d.", i)
			expect := map[string]string{
				prefix + "id":          notificationSubscriptionTemplatesAcceptanceString(tpl.Id),
				prefix + "description": notificationSubscriptionTemplatesAcceptanceString(tpl.Description),
			}
			if tpl.Type != nil {
				expect[prefix+"type"] = string(*tpl.Type)
			}
			if tpl.Filter != nil {
				expect[prefix+"filter.type"] = notificationSubscriptionTemplatesAcceptanceString(tpl.Filter.Type)
				expect[prefix+"filter.event_type"] = notificationSubscriptionTemplatesAcceptanceString(tpl.Filter.EventType)
				if tpl.Filter.Criteria != nil {
					if attrs[prefix+"filter.criteria"] == "" {
						return fmt.Errorf("%sfilter.criteria is empty, the service returned criteria", prefix)
					}
				} else if v, set := attrs[prefix+"filter.criteria"]; set && v != "" {
					return fmt.Errorf("%sfilter.criteria = %q, the service returned none", prefix, v)
				}
			}
			if ev := tpl.NotificationEventInformation; ev != nil {
				ep := prefix + "notification_event_information."
				expect[ep+"id"] = notificationSubscriptionTemplatesAcceptanceString(ev.Id)
				expect[ep+"name"] = notificationSubscriptionTemplatesAcceptanceString(ev.Name)
				expect[ep+"color"] = notificationSubscriptionTemplatesAcceptanceString(ev.Color)
				expect[ep+"icon"] = notificationSubscriptionTemplatesAcceptanceString(ev.Icon)
				if ev.CustomSubscriptionsAllowed != nil {
					expect[ep+"custom_subscriptions_allowed"] = strconv.FormatBool(*ev.CustomSubscriptionsAllowed)
				}
				if ev.HasInitiator != nil {
					expect[ep+"has_initiator"] = strconv.FormatBool(*ev.HasInitiator)
				}
				if ev.Category != nil {
					expect[ep+"category.id"] = notificationSubscriptionTemplatesAcceptanceString(ev.Category.Id)
					expect[ep+"category.name"] = notificationSubscriptionTemplatesAcceptanceString(ev.Category.Name)
				}
				if ev.SupportedScopes != nil {
					expect[ep+"supported_scopes.#"] = strconv.Itoa(len(*ev.SupportedScopes))
					for j, scope := range *ev.SupportedScopes {
						expect[fmt.Sprintf("%ssupported_scopes.%d", ep, j)] = scope
					}
				}
				if ev.Roles != nil {
					expect[ep+"roles.#"] = strconv.Itoa(len(*ev.Roles))
					for j, role := range *ev.Roles {
						expect[fmt.Sprintf("%sroles.%d.id", ep, j)] = notificationSubscriptionTemplatesAcceptanceString(role.Id)
						expect[fmt.Sprintf("%sroles.%d.name", ep, j)] = notificationSubscriptionTemplatesAcceptanceString(role.Name)
						if role.SupportsGroups != nil {
							expect[fmt.Sprintf("%sroles.%d.supports_groups", ep, j)] = strconv.FormatBool(*role.SupportsGroups)
						}
					}
				}
				if ev.EventPublisher != nil {
					expect[ep+"event_publisher.id"] = notificationSubscriptionTemplatesAcceptanceString(ev.EventPublisher.Id)
					if info := ev.EventPublisher.SubscriptionManagementInfo; info != nil && info.ServiceInstanceType != nil {
						expect[ep+"event_publisher.subscription_management_info.service_instance_type"] = info.ServiceInstanceType.String()
					}
				}
				fieldCount := 0
				if ev.Fields != nil {
					fieldCount = len(*ev.Fields)
				}
				expect[ep+"fields.%"] = strconv.Itoa(fieldCount)
			}
			for key, value := range expect {
				if got := attrs[key]; got != value {
					return fmt.Errorf("%s = %q, the service returned %q", key, got, value)
				}
			}
			if notificationSubscriptionTemplatesAcceptanceString(tpl.Id) == notificationSubscriptionTemplatesKnownID {
				sawKnown = true
			}
		}
		if !sawKnown {
			return fmt.Errorf("the well-known template %q is not among the %d returned", notificationSubscriptionTemplatesKnownID, len(want))
		}
		return nil
	}
}
