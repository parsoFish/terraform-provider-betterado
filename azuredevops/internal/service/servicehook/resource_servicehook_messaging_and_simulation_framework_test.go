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

// Tests of the five consumer action resources of servicehook-11: the vso
// simulateDockerPush and simulatePullRequest actions, the Workplace Messaging
// Apps httpRequest action, the Zapier sendNotification action and the Zendesk
// createPrivateComment action. Every helper here carries the sh11 prefix.

const sh11ProjectID = "11111111-1111-1111-1111-111111111111"

// sh11ValidatesString runs the validators of one string attribute of a
// consumer action resource against a value and reports whether they accept it.
func sh11ValidatesString(t *testing.T, newResource func() resource.Resource, attribute, value string) bool {
	t.Helper()
	r, ok := newResource().(*consumerActionResource)
	require.True(t, ok)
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

// sh11Plan is a plan with the shared attributes of a consumer action: the
// computed ones unknown, the given ones set, everything else null.
func sh11Plan(t *testing.T, r *consumerActionResource, publisher, eventType string, publisherInputs map[string]string, extra map[string]attr.Value) tfsdk.Plan {
	t.Helper()
	values := map[string]attr.Value{
		"id": types.StringUnknown(), "publisher_id": types.StringValue(publisher), "event_type": types.StringValue(eventType),
		"publisher_inputs": consumerActionTestMap(t, publisherInputs),
		"status":           types.StringUnknown(), "resource_version": types.StringUnknown(),
		"event_description": types.StringUnknown(), "action_description": types.StringUnknown(),
	}
	for k, v := range extra {
		values[k] = v
	}
	return consumerActionTestPlan(t, r, values)
}

func sh11Meta(r resource.Resource) string {
	var meta resource.MetadataResponse
	r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	return meta.TypeName
}

// sh11Create runs Create against a mocked host and returns the response.
func sh11Create(t *testing.T, f consumerActionTestFixture, plan tfsdk.Plan) resource.CreateResponse {
	t.Helper()
	resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)
	return resp
}

// ---- vso simulateDockerPush and simulatePullRequest ----

type sh11SimulateCase struct {
	typeName    string
	newResource func() resource.Resource
	action      string
	publisher   string
	eventType   string
	otherEvent  string
	releaseHost bool
}

var sh11SimulateCases = []sh11SimulateCase{
	{
		typeName: "betterado_servicehook_vso_simulate_docker_push", newResource: NewServicehookVsoSimulateDockerPushResource,
		action: "simulateDockerPush", publisher: "dockerhub", eventType: "dockerhub.push", otherEvent: "acr.push", releaseHost: true,
	},
	{
		typeName: "betterado_servicehook_vso_simulate_pull_request", newResource: NewServicehookVsoSimulatePullRequestResource,
		action: "simulatePullRequest", publisher: "github", eventType: "externalgit.pullrequest", otherEvent: "git.pullrequest.created",
	},
}

func sh11SimulatePlan(t *testing.T, r *consumerActionResource, c sh11SimulateCase, justification attr.Value) tfsdk.Plan {
	return sh11Plan(t, r, c.publisher, c.eventType, map[string]string{"repo": "https://example.com/org/repo"},
		map[string]attr.Value{"business_justification": justification})
}

func TestUnitVsoSimulateDockerPushAndPullRequest_SchemaAndValidators(t *testing.T) {
	for _, c := range sh11SimulateCases {
		t.Run(c.typeName, func(t *testing.T) {
			r := c.newResource()
			assert.Equal(t, c.typeName, sh11Meta(r))

			s := consumerActionTestSchemaOf(t, r.(*consumerActionResource)).Schema
			assert.False(t, s.ValidateImplementation(context.Background()).HasError())
			assert.Len(t, s.Attributes, 9, "the shared subscription attributes plus business_justification")
			assert.True(t, s.Attributes["business_justification"].IsOptional())
			for name, a := range s.Attributes {
				assert.False(t, a.IsSensitive(), "%s: the action has no secret input", name)
			}

			assert.True(t, sh11ValidatesString(t, c.newResource, "event_type", c.eventType), "the action's own event type")
			assert.False(t, sh11ValidatesString(t, c.newResource, "event_type", c.otherEvent), "an event the action does not support")
			assert.False(t, sh11ValidatesString(t, c.newResource, "event_type", ""))
			assert.True(t, sh11ValidatesString(t, c.newResource, "business_justification", strings.Repeat("j", 1024)))
			assert.False(t, sh11ValidatesString(t, c.newResource, "business_justification", strings.Repeat("j", 1025)))
		})
	}
}

func TestUnitVsoSimulateDockerPushAndPullRequest_Create_SendsTheVsoConsumerThroughTheHostOfThePublisher(t *testing.T) {
	for _, c := range sh11SimulateCases {
		t.Run(c.typeName, func(t *testing.T) {
			f := newConsumerActionTestFixture(t, c.newResource)
			host := f.org
			if c.releaseHost {
				host = f.release // the organisation host has no expectation: a call to it fails the test
			}
			host.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
					sub := args.Subscription
					assert.Equal(t, "vso", *sub.ConsumerId)
					assert.Equal(t, c.action, *sub.ConsumerActionId)
					assert.Equal(t, c.publisher, *sub.PublisherId)
					assert.Equal(t, c.eventType, *sub.EventType)
					assert.Equal(t, map[string]string{"businessJustification": "simulate it"}, *sub.ConsumerInputs)
					return consumerActionTestAPISubscription("vso", c.action, c.publisher, c.eventType, map[string]string{"businessJustification": "simulate it"}), nil
				},
			)

			resp := sh11Create(t, f, sh11SimulatePlan(t, f.r, c, types.StringValue("simulate it")))

			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, consumerActionTestSubscriptionID, consumerActionTestStr(t, resp.State, "id").ValueString())
			assert.Equal(t, "simulate it", consumerActionTestStr(t, resp.State, "business_justification").ValueString())
			assert.Equal(t, c.eventType, consumerActionTestStr(t, resp.State, "event_type").ValueString())
		})
	}
}

// The service returns no action description for the simulate actions: the
// computed attribute must still be known after apply.
func TestUnitVsoSimulateDockerPushAndPullRequest_Create_ServiceWithoutAnActionDescription(t *testing.T) {
	c := sh11SimulateCases[1]
	f := newConsumerActionTestFixture(t, c.newResource)
	returned := consumerActionTestAPISubscription("vso", c.action, c.publisher, c.eventType, map[string]string{})
	returned.ActionDescription = nil
	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Empty(t, *args.Subscription.ConsumerInputs, "an unset justification is not sent")
			return returned, nil
		},
	)

	resp := sh11Create(t, f, sh11SimulatePlan(t, f.r, c, types.StringUnknown()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, consumerActionTestStr(t, resp.State, "action_description").IsUnknown())
	assert.True(t, consumerActionTestStr(t, resp.State, "business_justification").IsNull())
}

// Update builds state from the PUT response and never from a read: the service
// is eventually consistent, and a GET straight after the write can return the
// old subscription. The mock has no GetSubscription expectation.
func TestUnitVsoSimulateDockerPushAndPullRequest_Update_BuildsStateFromTheWriteResponseNotAStaleRead(t *testing.T) {
	for _, c := range sh11SimulateCases {
		t.Run(c.typeName, func(t *testing.T) {
			f := newConsumerActionTestFixture(t, c.newResource)
			host := f.org
			if c.releaseHost {
				host = f.release
			}
			prior := consumerActionTestState(t, f.r, map[string]attr.Value{
				"id": types.StringValue(consumerActionTestSubscriptionID), "publisher_id": types.StringValue(c.publisher), "event_type": types.StringValue(c.eventType),
				"status": types.StringValue("enabled"), "resource_version": types.StringValue("1.0"),
				"event_description": types.StringValue("d"), "action_description": types.StringValue("a"),
				"business_justification": types.StringValue("old"),
			})
			host.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args servicehooks.ReplaceSubscriptionArgs) (*servicehooks.Subscription, error) {
					assert.Equal(t, map[string]string{"businessJustification": "new"}, *args.Subscription.ConsumerInputs)
					assert.Equal(t, consumerActionTestSubscriptionID, args.SubscriptionId.String())
					return consumerActionTestAPISubscription("vso", c.action, c.publisher, c.eventType, map[string]string{"businessJustification": "new"}), nil
				},
			)
			resp := resource.UpdateResponse{State: prior}
			f.r.Update(context.Background(), resource.UpdateRequest{Plan: sh11SimulatePlan(t, f.r, c, types.StringValue("new")), State: prior}, &resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, "new", consumerActionTestStr(t, resp.State, "business_justification").ValueString())
		})
	}
}

func TestUnitVsoSimulateDockerPushAndPullRequest_Read_RefusesAnotherActionsSubscription(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookVsoSimulatePullRequestResource)
	f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
		consumerActionTestAPISubscription("vso", "simulateComment", "github", "externalgit.issuecomment", map[string]string{}), nil,
	)
	imported := map[string]attr.Value{"id": types.StringValue(consumerActionTestSubscriptionID)}
	resp := resource.ReadResponse{State: consumerActionTestState(t, f.r, imported)}
	f.r.Read(context.Background(), resource.ReadRequest{State: consumerActionTestState(t, f.r, imported)}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "vso/simulateComment")
}

// ---- Workplace Messaging Apps httpRequest ----

const sh11WorkplaceTypeName = "betterado_servicehook_workplace_messaging_apps_http_request"

func TestUnitWorkplaceMessagingAppsHttpRequest_SchemaAndSecrets(t *testing.T) {
	r := NewServicehookWorkplaceMessagingAppsHTTPRequestResource()
	assert.Equal(t, sh11WorkplaceTypeName, sh11Meta(r))

	s := consumerActionTestSchemaOf(t, r.(*consumerActionResource)).Schema
	assert.False(t, s.ValidateImplementation(context.Background()).HasError())
	assert.True(t, s.Attributes["url"].IsRequired())
	for _, name := range []string{"basic_auth_username", "basic_auth_password", "http_headers", "business_justification"} {
		assert.True(t, s.Attributes[name].IsOptional(), name)
	}
	assert.True(t, s.Attributes["basic_auth_password"].IsSensitive())
	assert.False(t, s.Attributes["basic_auth_username"].IsSensitive())
	assert.False(t, s.Attributes["http_headers"].IsSensitive())
}

func TestUnitWorkplaceMessagingAppsHttpRequest_Validators(t *testing.T) {
	newResource := NewServicehookWorkplaceMessagingAppsHTTPRequestResource
	cases := []struct {
		name, attribute, value string
		want                   bool
	}{
		{"any event type is supported", "event_type", "git.push", true},
		{"https url", "url", "https://example.com/hook", true},
		{"relative url", "url", "example.com/hook", false},
		{"ftp url", "url", "ftp://example.com/hook", false},
		{"username", "basic_auth_username", "someone", true},
		{"username with whitespace", "basic_auth_username", "some one", false},
		{"username at the limit", "basic_auth_username", strings.Repeat("u", 256), true},
		{"username over the limit", "basic_auth_username", strings.Repeat("u", 257), false},
		{"empty password", "basic_auth_password", "", false},
		{"password with whitespace", "basic_auth_password", "pass word", false},
		{"one header", "http_headers", "X-Trace:abc", true},
		{"two headers", "http_headers", "X-Trace:abc\nX-Other: def", true},
		{"header without a colon", "http_headers", "X-Trace", false},
		{"header name with whitespace", "http_headers", "X Trace:abc", false},
		{"justification over the limit", "business_justification", strings.Repeat("j", 1025), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, sh11ValidatesString(t, newResource, tc.attribute, tc.value))
		})
	}
}

func TestUnitWorkplaceMessagingAppsHttpRequest_Create_SendsTheInputsAndKeepsThePassword(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookWorkplaceMessagingAppsHTTPRequestResource)
	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, "workplaceMessagingApps", *args.Subscription.ConsumerId)
			assert.Equal(t, "httpRequest", *args.Subscription.ConsumerActionId)
			assert.Equal(t, map[string]string{
				"url": "https://example.com/hook", "basicAuthUsername": "someone", "basicAuthPassword": "s3cret",
				"httpHeaders": "X-Trace:abc", "businessJustification": "why",
			}, *args.Subscription.ConsumerInputs)
			// The service does not return the password.
			return consumerActionTestAPISubscription("workplaceMessagingApps", "httpRequest", "tfs", "git.push", map[string]string{
				"url": "https://example.com/hook", "basicAuthUsername": "someone", "httpHeaders": "X-Trace:abc", "businessJustification": "why",
			}), nil
		},
	)
	plan := sh11Plan(t, f.r, "tfs", "git.push", map[string]string{"projectId": sh11ProjectID}, map[string]attr.Value{
		"url": types.StringValue("https://example.com/hook"), "basic_auth_username": types.StringValue("someone"),
		"basic_auth_password": types.StringValue("s3cret"), "http_headers": types.StringValue("X-Trace:abc"),
		"business_justification": types.StringValue("why"),
	})
	resp := sh11Create(t, f, plan)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "https://example.com/hook", consumerActionTestStr(t, resp.State, "url").ValueString())
	assert.Equal(t, "someone", consumerActionTestStr(t, resp.State, "basic_auth_username").ValueString())
	assert.Equal(t, "s3cret", consumerActionTestStr(t, resp.State, "basic_auth_password").ValueString())
	assert.Equal(t, "X-Trace:abc", consumerActionTestStr(t, resp.State, "http_headers").ValueString())
}

func TestUnitWorkplaceMessagingAppsHttpRequest_Update_BuildsStateFromTheWriteResponseNotAStaleRead(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookWorkplaceMessagingAppsHTTPRequestResource)
	prior := consumerActionTestState(t, f.r, map[string]attr.Value{
		"id": types.StringValue(consumerActionTestSubscriptionID), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("git.push"),
		"status": types.StringValue("enabled"), "resource_version": types.StringValue("1.0"),
		"event_description": types.StringValue("d"), "action_description": types.StringValue("a"),
		"url": types.StringValue("https://old.example.com"), "basic_auth_password": types.StringValue("old"),
	})
	f.org.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.ReplaceSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, map[string]string{"url": "https://new.example.com", "basicAuthPassword": "new"}, *args.Subscription.ConsumerInputs)
			return consumerActionTestAPISubscription("workplaceMessagingApps", "httpRequest", "tfs", "git.push", map[string]string{"url": "https://new.example.com"}), nil
		},
	)
	plan := sh11Plan(t, f.r, "tfs", "git.push", map[string]string{"projectId": sh11ProjectID}, map[string]attr.Value{
		"url": types.StringValue("https://new.example.com"), "basic_auth_password": types.StringValue("new"),
	})
	resp := resource.UpdateResponse{State: prior}
	f.r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: prior}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "https://new.example.com", consumerActionTestStr(t, resp.State, "url").ValueString())
	assert.Equal(t, "new", consumerActionTestStr(t, resp.State, "basic_auth_password").ValueString())
}

// ---- Zapier sendNotification ----

func TestUnitZapierSendNotification_SchemaValidatorsAndCreate(t *testing.T) {
	r := NewServicehookZapierSendNotificationResource()
	assert.Equal(t, "betterado_servicehook_zapier_send_notification", sh11Meta(r))
	s := consumerActionTestSchemaOf(t, r.(*consumerActionResource)).Schema
	assert.False(t, s.ValidateImplementation(context.Background()).HasError())
	assert.True(t, s.Attributes["url"].IsRequired())
	assert.True(t, s.Attributes["business_justification"].IsOptional())
	for name, a := range s.Attributes {
		assert.False(t, a.IsSensitive(), "%s: the action has no secret input", name)
	}

	newResource := NewServicehookZapierSendNotificationResource
	assert.True(t, sh11ValidatesString(t, newResource, "event_type", "workitem.updated"), "any event type")
	assert.True(t, sh11ValidatesString(t, newResource, "url", "https://hooks.zapier.com/hooks/standard/1/abc/"))
	assert.False(t, sh11ValidatesString(t, newResource, "url", "hooks.zapier.com"))
	assert.False(t, sh11ValidatesString(t, newResource, "business_justification", strings.Repeat("j", 1025)))

	f := newConsumerActionTestFixture(t, newResource)
	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, "zapier", *args.Subscription.ConsumerId)
			assert.Equal(t, "sendNotification", *args.Subscription.ConsumerActionId)
			assert.Equal(t, map[string]string{"url": "https://hooks.zapier.com/hooks/1"}, *args.Subscription.ConsumerInputs)
			return consumerActionTestAPISubscription("zapier", "sendNotification", "tfs", "workitem.updated", map[string]string{"url": "https://hooks.zapier.com/hooks/1"}), nil
		},
	)
	plan := sh11Plan(t, f.r, "tfs", "workitem.updated", map[string]string{"projectId": sh11ProjectID},
		map[string]attr.Value{"url": types.StringValue("https://hooks.zapier.com/hooks/1")})
	resp := sh11Create(t, f, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "https://hooks.zapier.com/hooks/1", consumerActionTestStr(t, resp.State, "url").ValueString())
}

func TestUnitZapierSendNotification_Update_BuildsStateFromTheWriteResponseNotAStaleRead(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookZapierSendNotificationResource)
	prior := consumerActionTestState(t, f.r, map[string]attr.Value{
		"id": types.StringValue(consumerActionTestSubscriptionID), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("git.push"),
		"status": types.StringValue("enabled"), "resource_version": types.StringValue("1.0"),
		"event_description": types.StringValue("d"), "action_description": types.StringValue("a"),
		"url": types.StringValue("https://old.example.com"),
	})
	f.org.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).Return(
		consumerActionTestAPISubscription("zapier", "sendNotification", "tfs", "git.push", map[string]string{"url": "https://new.example.com"}), nil,
	)
	plan := sh11Plan(t, f.r, "tfs", "git.push", map[string]string{"projectId": sh11ProjectID},
		map[string]attr.Value{"url": types.StringValue("https://new.example.com")})
	resp := resource.UpdateResponse{State: prior}
	f.r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: prior}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "https://new.example.com", consumerActionTestStr(t, resp.State, "url").ValueString())
}

// ---- Zendesk createPrivateComment ----

func TestUnitZendeskCreatePrivateComment_SchemaAndSecrets(t *testing.T) {
	r := NewServicehookZendeskCreatePrivateCommentResource()
	assert.Equal(t, "betterado_servicehook_zendesk_create_private_comment", sh11Meta(r))
	s := consumerActionTestSchemaOf(t, r.(*consumerActionResource)).Schema
	assert.False(t, s.ValidateImplementation(context.Background()).HasError())
	for _, name := range []string{"account_name", "username", "api_token"} {
		assert.True(t, s.Attributes[name].IsRequired(), name)
	}
	assert.True(t, s.Attributes["api_token"].IsSensitive())
	assert.False(t, s.Attributes["account_name"].IsSensitive())
	assert.False(t, s.Attributes["username"].IsSensitive())
	assert.True(t, s.Attributes["business_justification"].IsOptional())
}

func TestUnitZendeskCreatePrivateComment_Validators(t *testing.T) {
	newResource := NewServicehookZendeskCreatePrivateCommentResource
	cases := []struct {
		name, attribute, value string
		want                   bool
	}{
		{"the action's own event type", "event_type", "workitem.commented", true},
		{"another event type", "event_type", "workitem.updated", false},
		{"account name", "account_name", "my-company", true},
		{"one character account name", "account_name", "a", true},
		{"account name starting with a hyphen", "account_name", "-company", false},
		{"account name ending with a hyphen", "account_name", "company-", false},
		{"account name with a dot", "account_name", "my.company", false},
		{"account name of 63 characters", "account_name", strings.Repeat("a", 63), true},
		{"account name of 64 characters", "account_name", strings.Repeat("a", 64), false},
		{"empty account name", "account_name", "", false},
		{"user name that is an address", "username", "agent@example.com", true},
		{"user name that is not an address", "username", "agent", false},
		{"user name at the limit", "username", strings.Repeat("u", 242) + "@ex.com", true},
		{"user name over the limit", "username", strings.Repeat("u", 250) + "@ex.com", false},
		{"api token of 100 characters", "api_token", strings.Repeat("t", 100), true},
		{"api token of 101 characters", "api_token", strings.Repeat("t", 101), false},
		{"empty api token", "api_token", "", false},
		{"justification over the limit", "business_justification", strings.Repeat("j", 1025), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, sh11ValidatesString(t, newResource, tc.attribute, tc.value))
		})
	}
}

func TestUnitZendeskCreatePrivateComment_Create_SendsTheConsumerInputsAndKeepsTheToken(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookZendeskCreatePrivateCommentResource)
	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, "zendesk", *args.Subscription.ConsumerId)
			assert.Equal(t, "createPrivateComment", *args.Subscription.ConsumerActionId)
			assert.Equal(t, "workitem.commented", *args.Subscription.EventType)
			assert.Equal(t, map[string]string{
				"accountName": "my-company", "username": "agent@example.com", "apiToken": "tok-1", "businessJustification": "why",
			}, *args.Subscription.ConsumerInputs)
			return consumerActionTestAPISubscription("zendesk", "createPrivateComment", "tfs", "workitem.commented", map[string]string{
				"accountName": "my-company", "username": "agent@example.com", "businessJustification": "why",
			}), nil
		},
	)
	plan := sh11Plan(t, f.r, "tfs", "workitem.commented", map[string]string{"projectId": sh11ProjectID}, map[string]attr.Value{
		"account_name": types.StringValue("my-company"), "username": types.StringValue("agent@example.com"),
		"api_token": types.StringValue("tok-1"), "business_justification": types.StringValue("why"),
	})
	resp := sh11Create(t, f, plan)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "my-company", consumerActionTestStr(t, resp.State, "account_name").ValueString())
	assert.Equal(t, "agent@example.com", consumerActionTestStr(t, resp.State, "username").ValueString())
	assert.Equal(t, "tok-1", consumerActionTestStr(t, resp.State, "api_token").ValueString())
	assert.Equal(t, "why", consumerActionTestStr(t, resp.State, "business_justification").ValueString())
}

func TestUnitZendeskCreatePrivateComment_Update_BuildsStateFromTheWriteResponseNotAStaleRead(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookZendeskCreatePrivateCommentResource)
	prior := consumerActionTestState(t, f.r, map[string]attr.Value{
		"id": types.StringValue(consumerActionTestSubscriptionID), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("workitem.commented"),
		"status": types.StringValue("enabled"), "resource_version": types.StringValue("1.0"),
		"event_description": types.StringValue("d"), "action_description": types.StringValue("a"),
		"account_name": types.StringValue("old-company"), "username": types.StringValue("old@example.com"), "api_token": types.StringValue("old"),
	})
	f.org.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.ReplaceSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, "new-company", (*args.Subscription.ConsumerInputs)["accountName"])
			assert.Equal(t, "new", (*args.Subscription.ConsumerInputs)["apiToken"])
			return consumerActionTestAPISubscription("zendesk", "createPrivateComment", "tfs", "workitem.commented",
				map[string]string{"accountName": "new-company", "username": "new@example.com"}), nil
		},
	)
	plan := sh11Plan(t, f.r, "tfs", "workitem.commented", map[string]string{"projectId": sh11ProjectID}, map[string]attr.Value{
		"account_name": types.StringValue("new-company"), "username": types.StringValue("new@example.com"), "api_token": types.StringValue("new"),
	})
	resp := resource.UpdateResponse{State: prior}
	f.r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: prior}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "new-company", consumerActionTestStr(t, resp.State, "account_name").ValueString())
	assert.Equal(t, "new", consumerActionTestStr(t, resp.State, "api_token").ValueString())
}
