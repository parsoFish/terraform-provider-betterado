//go:build all || servicehook

package servicehook

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const uservoiceSendLinkedWorkItemEventTypeName = "betterado_servicehook_uservoice_send_linked_work_item_event"

func uservoicePlan(t *testing.T, r *consumerActionResource, eventType string, extra map[string]attr.Value) tfsdk.Plan {
	t.Helper()
	values := map[string]attr.Value{
		"id": types.StringUnknown(), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue(eventType),
		"publisher_inputs": consumerActionTestMap(t, map[string]string{"projectId": "11111111-1111-1111-1111-111111111111"}),
		"status":           types.StringUnknown(), "resource_version": types.StringUnknown(),
		"event_description": types.StringUnknown(), "action_description": types.StringUnknown(),
		"url": types.StringValue("https://example.uservoice.com/api/v1/hook"), "auth_token": types.StringValue("uv-secret"),
	}
	for k, v := range extra {
		values[k] = v
	}
	return consumerActionTestPlan(t, r, values)
}

func TestUnitUservoiceSendLinkedWorkItemEvent_SchemaAndSecrets(t *testing.T) {
	r := NewServicehookUservoiceSendLinkedWorkItemEventResource()
	var meta resource.MetadataResponse
	r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, uservoiceSendLinkedWorkItemEventTypeName, meta.TypeName)

	s := consumerActionTestSchemaOf(t, r.(*consumerActionResource)).Schema
	assert.False(t, s.ValidateImplementation(context.Background()).HasError())
	assert.True(t, s.Attributes["url"].IsRequired())
	assert.False(t, s.Attributes["url"].IsSensitive())
	assert.True(t, s.Attributes["auth_token"].IsRequired())
	assert.True(t, s.Attributes["auth_token"].IsSensitive())
	assert.True(t, s.Attributes["business_justification"].IsOptional())
}

func TestUnitUservoiceSendLinkedWorkItemEvent_Validators(t *testing.T) {
	cases := []struct {
		name, attribute, value string
		want                   bool
	}{
		{"work item created", "event_type", "workitem.created", true},
		{"work item updated", "event_type", "workitem.updated", true},
		{"work item deleted is not supported", "event_type", "workitem.deleted", false},
		{"push is not supported", "event_type", "git.push", false},
		{"https url", "url", "https://example.uservoice.com/hook", true},
		{"url without a scheme", "url", "example.uservoice.com/hook", false},
		{"url with a space", "url", "https://example.com/a b", false},
		{"empty token", "auth_token", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, sh10ValidatesString(t, NewServicehookUservoiceSendLinkedWorkItemEventResource, tc.attribute, tc.value))
		})
	}
}

func TestUnitUservoiceSendLinkedWorkItemEvent_Create_SendsTheInputsAndKeepsTheToken(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookUservoiceSendLinkedWorkItemEventResource)
	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			sub := args.Subscription
			assert.Equal(t, "userVoice", *sub.ConsumerId)
			assert.Equal(t, "sendLinkedWorkItemEvent", *sub.ConsumerActionId)
			assert.Equal(t, "workitem.created", *sub.EventType)
			assert.Equal(t, map[string]string{
				"url": "https://example.uservoice.com/api/v1/hook", "authToken": "uv-secret", "businessJustification": "why",
			}, *sub.ConsumerInputs)
			return consumerActionTestAPISubscription("userVoice", "sendLinkedWorkItemEvent", "tfs", "workitem.created", map[string]string{
				"url": "https://example.uservoice.com/api/v1/hook", "businessJustification": "why",
			}), nil
		},
	)
	plan := uservoicePlan(t, f.r, "workitem.created", map[string]attr.Value{"business_justification": types.StringValue("why")})
	resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "uv-secret", consumerActionTestStr(t, resp.State, "auth_token").ValueString())
	assert.Equal(t, "https://example.uservoice.com/api/v1/hook", consumerActionTestStr(t, resp.State, "url").ValueString())
	assert.Equal(t, "why", consumerActionTestStr(t, resp.State, "business_justification").ValueString())
}

func TestUnitUservoiceSendLinkedWorkItemEvent_Update_BuildsStateFromTheWriteResponse(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookUservoiceSendLinkedWorkItemEventResource)
	prior := consumerActionTestState(t, f.r, map[string]attr.Value{
		"id": types.StringValue(consumerActionTestSubscriptionID), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("workitem.created"),
		"status": types.StringValue("enabled"), "resource_version": types.StringValue("1.0"),
		"event_description": types.StringValue("d"), "action_description": types.StringValue("a"),
		"url": types.StringValue("https://old.example.com"), "auth_token": types.StringValue("old"),
	})
	plan := uservoicePlan(t, f.r, "workitem.created", map[string]attr.Value{
		"url": types.StringValue("https://new.example.com"), "auth_token": types.StringValue("new"),
	})
	f.org.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.ReplaceSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, map[string]string{"url": "https://new.example.com", "authToken": "new"}, *args.Subscription.ConsumerInputs)
			return consumerActionTestAPISubscription("userVoice", "sendLinkedWorkItemEvent", "tfs", "workitem.created", map[string]string{"url": "https://new.example.com"}), nil
		},
	)
	resp := resource.UpdateResponse{State: prior}
	f.r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: prior}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "https://new.example.com", consumerActionTestStr(t, resp.State, "url").ValueString())
	assert.Equal(t, "new", consumerActionTestStr(t, resp.State, "auth_token").ValueString())
}
