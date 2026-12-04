//go:build all || servicehook

package servicehook

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// consumerActionValidatesString runs the validators of one attribute of a consumer action
// resource against a value and reports whether they accept it.
func consumerActionValidatesString(t *testing.T, typeName, attribute, value string) bool {
	t.Helper()
	r := consumerActionTestResources[typeName]().(*consumerActionResource)
	attrSchema, ok := consumerActionTestSchemaOf(t, r).Schema.Attributes[attribute].(schema.StringAttribute)
	require.True(t, ok, "%s.%s is not a string attribute", typeName, attribute)
	require.NotEmpty(t, attrSchema.Validators, "%s.%s has no validators", typeName, attribute)

	for _, v := range attrSchema.Validators {
		req := validator.StringRequest{Path: path.Root(attribute), ConfigValue: types.StringValue(value)}
		var resp validator.StringResponse
		v.ValidateString(context.Background(), req, &resp)
		if resp.Diagnostics.HasError() {
			return false
		}
	}
	return true
}

func TestUnitConsumerAction_Validators(t *testing.T) {
	const (
		appveyor = "betterado_servicehook_appveyor_trigger_build"
		azuqua   = "betterado_servicehook_azuqua_post_event_to_flo"
		appSvc   = "betterado_servicehook_azure_app_service_deploy_web_app"
		hub      = "betterado_servicehook_azure_service_bus_service_bus_notification_hub_send"
		queue    = "betterado_servicehook_azure_service_bus_service_bus_queue_send"
	)
	cases := []struct {
		name      string
		typeName  string
		attribute string
		value     string
		want      bool
	}{
		{"appveyor accepts git.push", appveyor, "event_type", "git.push", true},
		{"appveyor rejects another event", appveyor, "event_type", "build.complete", false},
		{"app service accepts git.push", appSvc, "event_type", "git.push", true},
		{"app service rejects another event", appSvc, "event_type", "workitem.created", false},
		{"azuqua takes any event", azuqua, "event_type", "workitem.created", true},
		{"empty event type", azuqua, "event_type", "", false},
		{"empty publisher", azuqua, "publisher_id", "", false},
		{"empty webhook id", appveyor, "webhook_id", "", false},
		{"empty client token", azuqua, "client_token", "", false},
		{"justification at the limit", appveyor, "business_justification", strings.Repeat("a", 1024), true},
		{"justification over the limit", appveyor, "business_justification", strings.Repeat("a", 1025), false},

		{"app service https url", appSvc, "url", "https://example.scm.azurewebsites.net/deploy", true},
		{"app service http url", appSvc, "url", "http://example.com/deploy", true},
		{"app service url without scheme", appSvc, "url", "example.com/deploy", false},
		{"app service url with a space", appSvc, "url", "https://example.com/a b", false},
		{"basic auth user", appSvc, "basic_auth_username", "deployer", true},
		{"basic auth user with a space", appSvc, "basic_auth_username", "de ployer", false},
		{"basic auth password too long", appSvc, "basic_auth_password", strings.Repeat("p", 257), false},
		{"basic auth password at the limit", appSvc, "basic_auth_password", strings.Repeat("p", 256), true},

		{"queue name", queue, "queue_name", "builds", true},
		{"queue name with punctuation", queue, "queue_name", "team.builds/prod_1-a", true},
		{"queue name of one character", queue, "queue_name", "q", true},
		{"queue name starting with a hyphen", queue, "queue_name", "-builds", false},
		{"queue name ending with a period", queue, "queue_name", "builds.", false},
		{"queue name with a space", queue, "queue_name", "my queue", false},
		{"queue name over 50 characters", queue, "queue_name", strings.Repeat("a", 51), false},
		{"queue name of 50 characters", queue, "queue_name", strings.Repeat("a", 50), true},
		{"hub name", hub, "notification_hub_name", "hub-1", true},
		{"hub name with a colon", hub, "notification_hub_name", "hub:1", false},
		{"connection string", queue, "connection_string", "Endpoint=sb://x.servicebus.windows.net/;SharedAccessKeyName=k;SharedAccessKey=v", true},
		{"connection string over 500 characters", queue, "connection_string", strings.Repeat("c", 501), false},

		{"resource details minimal", queue, "resource_details_to_send", "minimal", true},
		{"resource details none", queue, "resource_details_to_send", "none", true},
		{"resource details all is the unset value", queue, "resource_details_to_send", "all", false},
		{"messages markdown", queue, "messages_to_send", "markdown", true},
		{"messages unknown", queue, "messages_to_send", "rtf", false},
		{"detailed messages html", queue, "detailed_messages_to_send", "html", true},
		{"detailed messages unknown", queue, "detailed_messages_to_send", "minimal", false},

		{"single tag", hub, "tags_expression", "release", true},
		{"tag expression", hub, "tags_expression", "(A || B) && !C", true},
		{"tag with punctuation", hub, "tags_expression", "team:alpha_1 || @owner", true},
		{"tag expression with an operator at the end", hub, "tags_expression", "A &&", false},
		{"tag with a space inside", hub, "tags_expression", "two words", false},
		{"tag over 120 characters", hub, "tags_expression", strings.Repeat("a", 121), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, consumerActionValidatesString(t, tc.typeName, tc.attribute, tc.value))
		})
	}
}
