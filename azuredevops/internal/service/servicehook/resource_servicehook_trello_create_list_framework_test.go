//go:build all || servicehook

package servicehook

import (
	"context"
	"strings"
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

const trelloCreateListTypeName = "betterado_servicehook_trello_create_list"

func trelloCreateListPlan(t *testing.T, r *consumerActionResource, extra map[string]attr.Value) tfsdk.Plan {
	t.Helper()
	values := map[string]attr.Value{
		"id": types.StringUnknown(), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("git.push"),
		"publisher_inputs": consumerActionTestMap(t, map[string]string{"projectId": "11111111-1111-1111-1111-111111111111"}),
		"status":           types.StringUnknown(), "resource_version": types.StringUnknown(),
		"event_description": types.StringUnknown(), "action_description": types.StringUnknown(),
		"user_token": types.StringValue("trello-secret-token"), "board_id": types.StringValue("5f3a9c1b2d4e6f7a"),
	}
	for k, v := range extra {
		values[k] = v
	}
	return consumerActionTestPlan(t, r, values)
}

func TestUnitTrelloCreateList_SchemaAndSecrets(t *testing.T) {
	r := NewServicehookTrelloCreateListResource()
	var meta resource.MetadataResponse
	r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, trelloCreateListTypeName, meta.TypeName)

	s := consumerActionTestSchemaOf(t, r.(*consumerActionResource)).Schema
	assert.False(t, s.ValidateImplementation(context.Background()).HasError())
	for _, name := range []string{"user_token", "board_id", "add_to_bottom", "list_name", "business_justification"} {
		assert.Contains(t, s.Attributes, name)
	}
	assert.True(t, s.Attributes["user_token"].IsRequired())
	assert.True(t, s.Attributes["user_token"].IsSensitive())
	assert.True(t, s.Attributes["board_id"].IsRequired())
	assert.True(t, s.Attributes["add_to_bottom"].IsOptional())
	assert.True(t, s.Attributes["list_name"].IsOptional())
	assert.False(t, s.Attributes["board_id"].IsSensitive())
	assert.False(t, s.Attributes["list_name"].IsSensitive())
}

func TestUnitTrelloCreateList_Validators(t *testing.T) {
	cases := []struct {
		name, attribute, value string
		want                   bool
	}{
		{"any event type is supported", "event_type", "git.push", true},
		{"empty event type", "event_type", "", false},
		{"board id of 8 characters", "board_id", strings.Repeat("a", 8), true},
		{"board id of 7 characters", "board_id", strings.Repeat("a", 7), false},
		{"board id of 64 characters", "board_id", strings.Repeat("a", 64), true},
		{"board id of 65 characters", "board_id", strings.Repeat("a", 65), false},
		{"empty user token", "user_token", "", false},
		{"list name at the limit", "list_name", strings.Repeat("l", 16384), true},
		{"list name over the limit", "list_name", strings.Repeat("l", 16385), false},
		{"justification over the limit", "business_justification", strings.Repeat("j", 1025), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, sh10ValidatesString(t, NewServicehookTrelloCreateListResource, tc.attribute, tc.value))
		})
	}
}

func TestUnitTrelloCreateList_Create_SendsTheActionInputsAndKeepsTheToken(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookTrelloCreateListResource)

	// No GetSubscription is expected: state comes from the POST response.
	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			sub := args.Subscription
			assert.Equal(t, "trello", *sub.ConsumerId)
			assert.Equal(t, "createList", *sub.ConsumerActionId)
			assert.Equal(t, map[string]string{
				"userToken": "trello-secret-token", "boardId": "5f3a9c1b2d4e6f7a",
				"addToBottom": "true", "listName": "Backlog {{{message.text}}}",
			}, *sub.ConsumerInputs)
			// The service never returns the token, and writes the boolean capitalised.
			return consumerActionTestAPISubscription("trello", "createList", "tfs", "git.push", map[string]string{
				"boardId": "5f3a9c1b2d4e6f7a", "addToBottom": "True", "listName": "Backlog {{{message.text}}}",
			}), nil
		},
	)

	plan := trelloCreateListPlan(t, f.r, map[string]attr.Value{
		"add_to_bottom": types.BoolValue(true),
		"list_name":     types.StringValue("Backlog {{{message.text}}}"),
	})
	resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, consumerActionTestSubscriptionID, consumerActionTestStr(t, resp.State, "id").ValueString())
	assert.Equal(t, "trello-secret-token", consumerActionTestStr(t, resp.State, "user_token").ValueString())
	assert.Equal(t, "5f3a9c1b2d4e6f7a", consumerActionTestStr(t, resp.State, "board_id").ValueString())
	assert.True(t, consumerActionTestBool(t, resp.State, "add_to_bottom").ValueBool())
	assert.Equal(t, "Backlog {{{message.text}}}", consumerActionTestStr(t, resp.State, "list_name").ValueString())
	assert.True(t, consumerActionTestStr(t, resp.State, "business_justification").IsNull())
}

func TestUnitTrelloCreateList_Update_BuildsStateFromTheWriteResponse(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookTrelloCreateListResource)
	prior := consumerActionTestState(t, f.r, map[string]attr.Value{
		"id": types.StringValue(consumerActionTestSubscriptionID), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("git.push"),
		"status": types.StringValue("enabled"), "resource_version": types.StringValue("1.0"),
		"event_description": types.StringValue("d"), "action_description": types.StringValue("a"),
		"user_token": types.StringValue("old-token"), "board_id": types.StringValue("oldboard00"),
		"add_to_bottom": types.BoolValue(true),
	})
	plan := trelloCreateListPlan(t, f.r, map[string]attr.Value{
		"id": types.StringUnknown(), "user_token": types.StringValue("new-token"), "board_id": types.StringValue("newboard00"),
		"add_to_bottom": types.BoolValue(false), "list_name": types.StringValue("Done"),
	})

	f.org.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.ReplaceSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, map[string]string{"userToken": "new-token", "boardId": "newboard00", "addToBottom": "false", "listName": "Done"}, *args.Subscription.ConsumerInputs)
			return consumerActionTestAPISubscription("trello", "createList", "tfs", "git.push",
				map[string]string{"boardId": "newboard00", "addToBottom": "False", "listName": "Done"}), nil
		},
	)
	resp := resource.UpdateResponse{State: prior}
	f.r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: prior}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "newboard00", consumerActionTestStr(t, resp.State, "board_id").ValueString())
	assert.Equal(t, "new-token", consumerActionTestStr(t, resp.State, "user_token").ValueString())
	assert.False(t, consumerActionTestBool(t, resp.State, "add_to_bottom").ValueBool())
	assert.Equal(t, "Done", consumerActionTestStr(t, resp.State, "list_name").ValueString())
}

func TestUnitTrelloCreateList_Read_RefusesAnotherConsumersSubscription(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookTrelloCreateListResource)
	f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
		consumerActionTestAPISubscription("trello", "createCard", "tfs", "git.push", map[string]string{"boardId": "x"}), nil,
	)
	imported := map[string]attr.Value{"id": types.StringValue(consumerActionTestSubscriptionID)}
	resp := resource.ReadResponse{State: consumerActionTestState(t, f.r, imported)}
	f.r.Read(context.Background(), resource.ReadRequest{State: consumerActionTestState(t, f.r, imported)}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "trello/createCard")
}
