//go:build (all || data_notification_event_type) && !exclude_data_notification_event_type

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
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

const (
	notificationEventTypeWorkItem = "ms.vss-work.workitem-changed-event"
	notificationEventTypeBuild    = "ms.vss-build.build-completed-event"
)

// TestAccNotificationEventTypeDataSource_basic reads two event types and
// asserts every attribute against the live API read-back, then re-plans to
// prove the lookup is idempotent. The data source is read-only reference data:
// there is nothing to update, import or destroy.
func TestAccNotificationEventTypeDataSource_basic(t *testing.T) {
	workItem := "data.betterado_notification_event_type.work_item"
	build := "data.betterado_notification_event_type.build"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclNotificationEventTypeDataSource(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(workItem, "id", notificationEventTypeWorkItem),
					resource.TestCheckResourceAttr(workItem, "event_type", notificationEventTypeWorkItem),
					resource.TestCheckResourceAttr(workItem, "name", "Work item"),
					resource.TestCheckResourceAttr(workItem, "category.id", "ms.vss-work.work-event-category"),
					resource.TestCheckResourceAttr(workItem, "category.name", "Work"),
					resource.TestCheckResourceAttr(workItem, "has_initiator", "true"),
					resource.TestCheckResourceAttr(workItem, "custom_subscriptions_allowed", "true"),
					resource.TestCheckResourceAttr(workItem, "event_publisher.id", "ms.vss-work.work-event-publisher"),
					resource.TestCheckResourceAttrSet(workItem, "event_publisher.subscription_management_info.service_instance_type"),
					resource.TestCheckTypeSetElemAttr(workItem, "supported_scopes.*", "project"),
					resource.TestCheckResourceAttrSet(workItem, "roles.0.id"),
					resource.TestCheckResourceAttrSet(workItem, "roles.0.name"),
					resource.TestCheckResourceAttrSet(workItem, "roles.0.supports_groups"),
					resource.TestCheckResourceAttrSet(workItem, "color"),
					resource.TestCheckResourceAttrSet(workItem, "icon"),
					resource.TestCheckResourceAttrSet(workItem, "fields.%"),
					checkNotificationEventTypeMatchesAPI(workItem, notificationEventTypeWorkItem, true),
					checkNotificationEventTypeMatchesAPI(build, notificationEventTypeBuild, false),
					resource.TestCheckResourceAttr(build, "id", notificationEventTypeBuild),
					resource.TestCheckResourceAttrSet(build, "fields.ms.vss-build.build-reason-event-field.id"),
					resource.TestCheckResourceAttr(build, "fields.ms.vss-build.build-reason-event-field.name", "Build reason"),
					resource.TestCheckResourceAttr(build, "fields.ms.vss-build.build-reason-event-field.field_type.operators.0.id", "equalTo"),
					resource.TestCheckResourceAttr(build, "fields.ms.vss-build.build-reason-event-field.field_type.value.end_point", "_apis/build/buildreasons"),
					resource.TestCheckResourceAttr(build, "fields.ms.vss-build.status-event-field.field_type.value.data_source.0.value", "Succeeded"),
					resource.TestCheckResourceAttr(build, "fields.ms.vss-build.status-event-field.field_type.value.data_source.0.display_value", "Succeeded"),
				),
			},
			{
				Config:             hclNotificationEventTypeDataSource(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccNotificationEventTypeDataSource_notFound(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_notification_event_type" "missing" {
  event_type = %q
}
`, testutils.GenerateResourceName()),
				ExpectError: regexp.MustCompile(`Notification event type not found`),
			},
		},
	})
}

func hclNotificationEventTypeDataSource() string {
	return fmt.Sprintf(`
data "betterado_notification_event_type" "work_item" {
  event_type = %q
}

data "betterado_notification_event_type" "build" {
  event_type = %q
}
`, notificationEventTypeWorkItem, notificationEventTypeBuild)
}

// checkNotificationEventTypeMatchesAPI compares the data source in state with a
// fresh GET of the event type. When capture is set the response is stored as
// live evidence.
func checkNotificationEventTypeMatchesAPI(tfNode, eventType string, capture bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("data source %s not in state", tfNode)
		}
		clients, err := client.GetAzdoClient(
			context.Background(),
			azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
			os.Getenv("AZDO_ORG_SERVICE_URL"),
		)
		if err != nil {
			return fmt.Errorf("building ADO client: %w", err)
		}
		et, err := clients.NotificationClient.GetEventType(context.Background(), notificationapi.GetEventTypeArgs{EventType: &eventType})
		if err != nil {
			return fmt.Errorf("reading event type %s: %w", eventType, err)
		}
		if capture {
			url := fmt.Sprintf("%s/_apis/notification/EventTypes/%s?api-version=7.1-preview.1",
				strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), eventType)
			_ = testutils.CaptureLiveEvidence("acceptance-data-notification-event-type", url, et)
		}

		attrs := rs.Primary.Attributes
		want := map[string]string{}
		put := func(key string, v *string) {
			if v != nil {
				want[key] = *v
			}
		}
		put("id", et.Id)
		put("name", et.Name)
		put("color", et.Color)
		put("icon", et.Icon)
		if et.Category != nil {
			put("category.id", et.Category.Id)
			put("category.name", et.Category.Name)
		}
		if et.HasInitiator != nil {
			want["has_initiator"] = strconv.FormatBool(*et.HasInitiator)
		}
		if et.CustomSubscriptionsAllowed != nil {
			want["custom_subscriptions_allowed"] = strconv.FormatBool(*et.CustomSubscriptionsAllowed)
		}
		if et.EventPublisher != nil {
			put("event_publisher.id", et.EventPublisher.Id)
			if info := et.EventPublisher.SubscriptionManagementInfo; info != nil && info.ServiceInstanceType != nil {
				want["event_publisher.subscription_management_info.service_instance_type"] = info.ServiceInstanceType.String()
			}
		}
		if et.SupportedScopes != nil {
			want["supported_scopes.#"] = strconv.Itoa(len(*et.SupportedScopes))
			for i, scope := range *et.SupportedScopes {
				want[fmt.Sprintf("supported_scopes.%d", i)] = scope
			}
		}
		if et.Roles != nil {
			want["roles.#"] = strconv.Itoa(len(*et.Roles))
			for i, r := range *et.Roles {
				put(fmt.Sprintf("roles.%d.id", i), r.Id)
				put(fmt.Sprintf("roles.%d.name", i), r.Name)
				if r.SupportsGroups != nil {
					want[fmt.Sprintf("roles.%d.supports_groups", i)] = strconv.FormatBool(*r.SupportsGroups)
				}
			}
		}
		fieldCount := 0
		if et.Fields != nil {
			fieldCount = len(*et.Fields)
			for key, f := range *et.Fields {
				addNotificationEventTypeFieldExpectations(want, "fields."+key, f)
			}
		}
		want["fields.%"] = strconv.Itoa(fieldCount)

		for key, expected := range want {
			if got := attrs[key]; got != expected {
				return fmt.Errorf("%s: %s = %q, API says %q", tfNode, key, got, expected)
			}
		}
		return nil
	}
}

// addNotificationEventTypeFieldExpectations records the state attributes one
// API field must produce under prefix.
func addNotificationEventTypeFieldExpectations(want map[string]string, prefix string, f notificationapi.NotificationEventField) {
	put := func(key string, v *string) {
		if v != nil {
			want[prefix+"."+key] = *v
		}
	}
	put("id", f.Id)
	put("name", f.Name)
	put("path", f.Path)
	if f.SupportedScopes != nil {
		want[prefix+".supported_scopes.#"] = strconv.Itoa(len(*f.SupportedScopes))
	}
	ft := f.FieldType
	if ft == nil {
		return
	}
	put("field_type.id", ft.Id)
	if ft.SubscriptionFieldType != nil {
		want[prefix+".field_type.subscription_field_type"] = string(*ft.SubscriptionFieldType)
	}
	if ft.Operators != nil {
		want[prefix+".field_type.operators.#"] = strconv.Itoa(len(*ft.Operators))
		for i, op := range *ft.Operators {
			put(fmt.Sprintf("field_type.operators.%d.id", i), op.Id)
			put(fmt.Sprintf("field_type.operators.%d.display_name", i), op.DisplayName)
		}
	}
	if ft.OperatorConstraints != nil {
		want[prefix+".field_type.operator_constraints.#"] = strconv.Itoa(len(*ft.OperatorConstraints))
	}
	if v := ft.Value; v != nil {
		put("field_type.value.end_point", v.EndPoint)
		put("field_type.value.result_template", v.ResultTemplate)
		if v.DataSource != nil {
			want[prefix+".field_type.value.data_source.#"] = strconv.Itoa(len(*v.DataSource))
			for i, iv := range *v.DataSource {
				put(fmt.Sprintf("field_type.value.data_source.%d.value", i), iv.Value)
				put(fmt.Sprintf("field_type.value.data_source.%d.display_value", i), iv.DisplayValue)
			}
		}
	}
}
