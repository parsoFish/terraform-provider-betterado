//go:build all || servicehook

package servicehook

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	bambooTopicTypeName   = "betterado_servicehook_bamboo_queue_build"
	topicSendTypeName     = "betterado_servicehook_azure_service_bus_service_bus_topic_send"
	topicSendTestSecret   = "Endpoint=sb://example.servicebus.windows.net/;SharedAccessKeyName=k;SharedAccessKey=v"
	bambooTestProjectGUID = "11111111-1111-1111-1111-111111111111"
)

func bambooTopicSchemaOf(t *testing.T, typeName string, newResource func() resource.Resource) (*consumerActionResource, resource.SchemaResponse) {
	t.Helper()
	r, ok := newResource().(*consumerActionResource)
	require.True(t, ok)
	var meta resource.MetadataResponse
	r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, typeName, meta.TypeName)
	resp := consumerActionTestSchemaOf(t, r)
	assert.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return r, resp
}

func TestUnitServicehookBambooAndTopicSend_Schemas(t *testing.T) {
	_, bamboo := bambooTopicSchemaOf(t, bambooTopicTypeName, NewServicehookBambooQueueBuildResource)
	for _, name := range []string{"publisher_id", "event_type", "server_base_url", "username", "password", "plan_name"} {
		require.Contains(t, bamboo.Schema.Attributes, name)
		assert.True(t, bamboo.Schema.Attributes[name].IsRequired(), name)
	}
	assert.True(t, bamboo.Schema.Attributes["password"].IsSensitive())
	assert.False(t, bamboo.Schema.Attributes["username"].IsSensitive())
	assert.True(t, bamboo.Schema.Attributes["business_justification"].IsOptional())

	_, topic := bambooTopicSchemaOf(t, topicSendTypeName, NewServicehookAzureServiceBusServiceBusTopicSendResource)
	for _, name := range []string{"connection_string", "topic_name"} {
		assert.True(t, topic.Schema.Attributes[name].IsRequired(), name)
	}
	assert.True(t, topic.Schema.Attributes["connection_string"].IsSensitive())
	for _, name := range []string{"bypass_serializer", "resource_details_to_send", "messages_to_send", "detailed_messages_to_send", "business_justification"} {
		assert.True(t, topic.Schema.Attributes[name].IsOptional(), name)
	}
}

func TestUnitServicehookBambooAndTopicSend_Validators(t *testing.T) {
	cases := []struct {
		name      string
		typeName  string
		newRes    func() resource.Resource
		attribute string
		value     string
		want      bool
	}{
		{"bamboo push", bambooTopicTypeName, NewServicehookBambooQueueBuildResource, "event_type", "git.push", true},
		{"bamboo build complete", bambooTopicTypeName, NewServicehookBambooQueueBuildResource, "event_type", "build.complete", true},
		{"bamboo tfvc", bambooTopicTypeName, NewServicehookBambooQueueBuildResource, "event_type", "tfvc.checkin", true},
		{"bamboo other event", bambooTopicTypeName, NewServicehookBambooQueueBuildResource, "event_type", "workitem.created", false},
		{"bamboo https url", bambooTopicTypeName, NewServicehookBambooQueueBuildResource, "server_base_url", "https://bamboo.example.com", true},
		{"bamboo http url with port", bambooTopicTypeName, NewServicehookBambooQueueBuildResource, "server_base_url", "http://bamboo.example.com:8085/bamboo", true},
		{"bamboo ftp url", bambooTopicTypeName, NewServicehookBambooQueueBuildResource, "server_base_url", "ftp://bamboo.example.com", false},
		{"bamboo url with a space", bambooTopicTypeName, NewServicehookBambooQueueBuildResource, "server_base_url", "https://bamboo.example.com/a b", false},
		{"bamboo empty user", bambooTopicTypeName, NewServicehookBambooQueueBuildResource, "username", "", false},
		{"bamboo empty password", bambooTopicTypeName, NewServicehookBambooQueueBuildResource, "password", "", false},
		{"bamboo empty plan", bambooTopicTypeName, NewServicehookBambooQueueBuildResource, "plan_name", "", false},
		{"bamboo justification over the limit", bambooTopicTypeName, NewServicehookBambooQueueBuildResource, "business_justification", strings.Repeat("a", 1025), false},

		{"topic name", topicSendTypeName, NewServicehookAzureServiceBusServiceBusTopicSendResource, "topic_name", "team.events/prod_1-a", true},
		{"topic name of one character", topicSendTypeName, NewServicehookAzureServiceBusServiceBusTopicSendResource, "topic_name", "t", true},
		{"topic name starting with a hyphen", topicSendTypeName, NewServicehookAzureServiceBusServiceBusTopicSendResource, "topic_name", "-events", false},
		{"topic name ending with a period", topicSendTypeName, NewServicehookAzureServiceBusServiceBusTopicSendResource, "topic_name", "events.", false},
		{"topic name with a space", topicSendTypeName, NewServicehookAzureServiceBusServiceBusTopicSendResource, "topic_name", "my topic", false},
		{"topic name over 50 characters", topicSendTypeName, NewServicehookAzureServiceBusServiceBusTopicSendResource, "topic_name", strings.Repeat("a", 51), false},
		{"topic name of 50 characters", topicSendTypeName, NewServicehookAzureServiceBusServiceBusTopicSendResource, "topic_name", strings.Repeat("a", 50), true},
		{"topic connection string over 500 characters", topicSendTypeName, NewServicehookAzureServiceBusServiceBusTopicSendResource, "connection_string", strings.Repeat("c", 501), false},
		{"topic resource details minimal", topicSendTypeName, NewServicehookAzureServiceBusServiceBusTopicSendResource, "resource_details_to_send", "minimal", true},
		{"topic resource details all", topicSendTypeName, NewServicehookAzureServiceBusServiceBusTopicSendResource, "resource_details_to_send", "all", false},
		{"topic messages markdown", topicSendTypeName, NewServicehookAzureServiceBusServiceBusTopicSendResource, "messages_to_send", "markdown", true},
		{"topic messages unknown", topicSendTypeName, NewServicehookAzureServiceBusServiceBusTopicSendResource, "messages_to_send", "rtf", false},
		{"topic detailed messages none", topicSendTypeName, NewServicehookAzureServiceBusServiceBusTopicSendResource, "detailed_messages_to_send", "none", true},
		{"topic takes any event type", topicSendTypeName, NewServicehookAzureServiceBusServiceBusTopicSendResource, "event_type", "ms.vss-release.release-created-event", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := bambooTopicSchemaOf(t, tc.typeName, tc.newRes)
			got := bambooTopicAccepts(t, r, tc.attribute, tc.value)
			assert.Equal(t, tc.want, got)
		})
	}
}

func bambooTestPlan(t *testing.T, r *consumerActionResource, status attr.Value) tfsdk.Plan {
	return consumerActionTestPlan(t, r, map[string]attr.Value{
		"id": types.StringUnknown(), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("build.complete"),
		"publisher_inputs": consumerActionTestMap(t, map[string]string{"projectId": bambooTestProjectGUID}),
		"status":           status, "resource_version": types.StringUnknown(),
		"event_description": types.StringUnknown(), "action_description": types.StringUnknown(),
		"server_base_url": types.StringValue("https://bamboo.example.com"), "username": types.StringValue("builder"),
		"password": types.StringValue("pw"), "plan_name": types.StringValue("PROJ-PLAN"),
	})
}

func TestUnitServicehookBambooQueueBuild_CreateKeepsThePasswordAndTakesTheWriteResponse(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookBambooQueueBuildResource)

	// No GetSubscription is expected: the state comes from the POST response.
	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			sub := args.Subscription
			assert.Equal(t, "bamboo", *sub.ConsumerId)
			assert.Equal(t, "queueBuild", *sub.ConsumerActionId)
			assert.Equal(t, "build.complete", *sub.EventType)
			assert.Equal(t, map[string]string{
				"serverBaseUrl": "https://bamboo.example.com", "username": "builder", "password": "pw", "planName": "PROJ-PLAN",
			}, *sub.ConsumerInputs)
			// The service masks the password and adds an empty justification.
			return consumerActionTestAPISubscription("bamboo", "queueBuild", "tfs", "build.complete", map[string]string{
				"serverBaseUrl": "https://bamboo.example.com", "username": "builder", "password": "********", "planName": "PROJ-PLAN", "businessJustification": "",
			}), nil
		},
	)

	plan := bambooTestPlan(t, f.r, types.StringUnknown())
	resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, consumerActionTestSubscriptionID, consumerActionTestStr(t, resp.State, "id").ValueString())
	assert.Equal(t, "pw", consumerActionTestStr(t, resp.State, "password").ValueString())
	assert.Equal(t, "PROJ-PLAN", consumerActionTestStr(t, resp.State, "plan_name").ValueString())
	assert.True(t, consumerActionTestStr(t, resp.State, "business_justification").IsNull())
}

func TestUnitServicehookBambooQueueBuild_UpdateTakesTheWriteResponseNotARead(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookBambooQueueBuildResource)
	prior := consumerActionTestState(t, f.r, map[string]attr.Value{
		"id": types.StringValue(consumerActionTestSubscriptionID), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("build.complete"),
		"status": types.StringValue("enabled"), "resource_version": types.StringValue("1.0"),
		"event_description": types.StringValue("d"), "action_description": types.StringValue("a"),
		"server_base_url": types.StringValue("https://bamboo.example.com"), "username": types.StringValue("builder"),
		"password": types.StringValue("pw"), "plan_name": types.StringValue("OLD-PLAN"),
	})
	plan := consumerActionTestPlan(t, f.r, map[string]attr.Value{
		"id": types.StringUnknown(), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("build.complete"),
		"status": types.StringValue("enabled"), "resource_version": types.StringValue("1.0"),
		"event_description": types.StringUnknown(), "action_description": types.StringUnknown(),
		"server_base_url": types.StringValue("https://bamboo.example.com"), "username": types.StringValue("builder"),
		"password": types.StringValue("pw2"), "plan_name": types.StringValue("NEW-PLAN"),
	})

	// The service answers reads with the old plan for a while after a write;
	// only the PUT response is trusted, so no GetSubscription is expected.
	f.org.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.ReplaceSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, consumerActionTestSubscriptionID, args.SubscriptionId.String())
			assert.Equal(t, "NEW-PLAN", (*args.Subscription.ConsumerInputs)["planName"])
			assert.Equal(t, "pw2", (*args.Subscription.ConsumerInputs)["password"])
			return consumerActionTestAPISubscription("bamboo", "queueBuild", "tfs", "build.complete", map[string]string{
				"serverBaseUrl": "https://bamboo.example.com", "username": "builder", "planName": "NEW-PLAN",
			}), nil
		},
	)

	resp := resource.UpdateResponse{State: prior}
	f.r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: prior}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "NEW-PLAN", consumerActionTestStr(t, resp.State, "plan_name").ValueString())
	assert.Equal(t, "pw2", consumerActionTestStr(t, resp.State, "password").ValueString())
}

func topicSendTestPlan(t *testing.T, r *consumerActionResource, publisher, eventType string, extra map[string]attr.Value) tfsdk.Plan {
	values := map[string]attr.Value{
		"id": types.StringUnknown(), "publisher_id": types.StringValue(publisher), "event_type": types.StringValue(eventType),
		"status": types.StringUnknown(), "resource_version": types.StringUnknown(),
		"event_description": types.StringUnknown(), "action_description": types.StringUnknown(),
		"connection_string": types.StringValue(topicSendTestSecret), "topic_name": types.StringValue("events"),
	}
	for k, v := range extra {
		values[k] = v
	}
	return consumerActionTestPlan(t, r, values)
}

func TestUnitServicehookTopicSend_CreateSendsOptionsOnlyWhenSet(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookAzureServiceBusServiceBusTopicSendResource)
	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, "azureServiceBus", *args.Subscription.ConsumerId)
			assert.Equal(t, "serviceBusTopicSend", *args.Subscription.ConsumerActionId)
			assert.Equal(t, map[string]string{
				"connectionString": topicSendTestSecret, "topicName": "events", "bypassSerializer": "true",
				"messagesToSend": "html", "resourceDetailsToSend": "none",
			}, *args.Subscription.ConsumerInputs)
			return consumerActionTestAPISubscription("azureServiceBus", "serviceBusTopicSend", "tfs", "git.push", map[string]string{
				"topicName": "events", "bypassSerializer": "True", "messagesToSend": "html", "resourceDetailsToSend": "none",
			}), nil
		},
	)
	plan := topicSendTestPlan(t, f.r, "tfs", "git.push", map[string]attr.Value{
		"bypass_serializer": types.BoolValue(true), "messages_to_send": types.StringValue("html"), "resource_details_to_send": types.StringValue("none"),
	})
	resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, topicSendTestSecret, consumerActionTestStr(t, resp.State, "connection_string").ValueString())
	assert.True(t, consumerActionTestBool(t, resp.State, "bypass_serializer").ValueBool())
	assert.Equal(t, "html", consumerActionTestStr(t, resp.State, "messages_to_send").ValueString())
	assert.True(t, consumerActionTestStr(t, resp.State, "detailed_messages_to_send").IsNull())
}

func TestUnitServicehookTopicSend_CreateOfAReleasePublisherUsesTheReleaseHost(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookAzureServiceBusServiceBusTopicSendResource)
	f.release.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.NotContains(t, *args.Subscription.ConsumerInputs, "bypassSerializer", "an unset option is not sent")
			return consumerActionTestAPISubscription("azureServiceBus", "serviceBusTopicSend", "rm", "ms.vss-release.release-created-event",
				map[string]string{"topicName": "events"}), nil
		},
	)
	plan := topicSendTestPlan(t, f.r, "rm", "ms.vss-release.release-created-event", nil)
	resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, consumerActionTestBool(t, resp.State, "bypass_serializer").IsNull())
}

func TestUnitServicehookTopicSend_ReadOfAnImportKeepsTheTopicAndRefusesAnotherAction(t *testing.T) {
	imported := map[string]attr.Value{"id": types.StringValue(consumerActionTestSubscriptionID)}

	f := newConsumerActionTestFixture(t, NewServicehookAzureServiceBusServiceBusTopicSendResource)
	f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
		consumerActionTestAPISubscription("azureServiceBus", "serviceBusTopicSend", "tfs", "git.push",
			map[string]string{"topicName": "events", "messagesToSend": "text", "connectionString": "********"}), nil,
	)
	resp := resource.ReadResponse{State: consumerActionTestState(t, f.r, imported)}
	f.r.Read(context.Background(), resource.ReadRequest{State: consumerActionTestState(t, f.r, imported)}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "events", consumerActionTestStr(t, resp.State, "topic_name").ValueString())
	assert.Equal(t, "text", consumerActionTestStr(t, resp.State, "messages_to_send").ValueString())
	assert.True(t, consumerActionTestStr(t, resp.State, "connection_string").IsNull(), "the secret is never read back")

	g := newConsumerActionTestFixture(t, NewServicehookAzureServiceBusServiceBusTopicSendResource)
	g.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
		consumerActionTestAPISubscription("azureServiceBus", "serviceBusQueueSend", "tfs", "git.push", map[string]string{"queueName": "q"}), nil,
	)
	resp = resource.ReadResponse{State: consumerActionTestState(t, g.r, imported)}
	g.r.Read(context.Background(), resource.ReadRequest{State: consumerActionTestState(t, g.r, imported)}, &resp)
	require.True(t, resp.Diagnostics.HasError())
}

// bambooTopicAccepts runs the validators of one string attribute against a
// value and reports whether they accept it.
func bambooTopicAccepts(t *testing.T, r *consumerActionResource, attribute, value string) bool {
	t.Helper()
	attrSchema, ok := consumerActionTestSchemaOf(t, r).Schema.Attributes[attribute].(schema.StringAttribute)
	require.True(t, ok, "%s is not a string attribute", attribute)
	require.NotEmpty(t, attrSchema.Validators, "%s has no validators", attribute)
	for _, v := range attrSchema.Validators {
		var resp validator.StringResponse
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(attribute), ConfigValue: types.StringValue(value)}, &resp)
		if resp.Diagnostics.HasError() {
			return false
		}
	}
	return true
}
