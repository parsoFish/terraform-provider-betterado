//go:build all || servicehook

package servicehook

import (
	"context"
	"errors"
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

// ca09Case describes one of the chat and card consumer actions of servicehook-09.
type ca09Case struct {
	typeName    string
	newResource func() resource.Resource
	consumer    string
	action      string
	// inputs are the typed attributes the test configures, with the service's key for each.
	inputs map[string]string
	keys   map[string]string
	secret []string
}

var ca09Cases = []ca09Case{
	{
		typeName: "betterado_servicehook_slack_post_message_to_channel", newResource: NewServicehookSlackPostMessageToChannelResource,
		consumer: "slack", action: "postMessageToChannel",
		inputs: map[string]string{"url": "https://hooks.slack.example/services/T0/B0/x", "business_justification": "why"},
		keys:   map[string]string{"url": "url", "business_justification": "businessJustification"},
	},
	{
		typeName: "betterado_servicehook_office365_post_message_to_group", newResource: NewServicehookOffice365PostMessageToGroupResource,
		consumer: "office365", action: "postMessageToGroup",
		inputs: map[string]string{"office_connector_url": "https://outlook.office.example/webhook/abc", "business_justification": "why"},
		keys:   map[string]string{"office_connector_url": "officeConnectorUrl", "business_justification": "businessJustification"},
	},
	{
		typeName: "betterado_servicehook_teams_post_message_to_team", newResource: NewServicehookTeamsPostMessageToTeamResource,
		consumer: "teams", action: "postMessageToTeam",
		inputs: map[string]string{"teams_url": "https://example.webhook.office.example/webhookb2/abc", "business_justification": "why"},
		keys:   map[string]string{"teams_url": "teamsUrl", "business_justification": "businessJustification"},
	},
	{
		typeName: "betterado_servicehook_trello_create_card", newResource: NewServicehookTrelloCreateCardResource,
		consumer: "trello", action: "createCard",
		inputs: map[string]string{"user_token": "tok-123", "board_id": "board-001", "list_id": "list-0001", "labels": "red,blue", "card_name": "a card", "card_description": "details", "business_justification": "why"},
		keys: map[string]string{
			"user_token": "userToken", "board_id": "boardId", "list_id": "listId", "labels": "labels",
			"card_name": "cardName", "card_description": "cardDescription", "business_justification": "businessJustification",
		},
		secret: []string{"user_token"},
	},
}

// serviceInputs are the consumer inputs the service holds for the case's configuration: every non-secret one.
func (c ca09Case) serviceInputs() map[string]string {
	out := map[string]string{}
	for attrName, value := range c.inputs {
		if !servicehookConsumerAction09Contains(c.secret, attrName) {
			out[c.keys[attrName]] = value
		}
	}
	return out
}

// requestInputs are the consumer inputs the provider must send: every one.
func (c ca09Case) requestInputs() map[string]string {
	out := map[string]string{}
	for attrName, value := range c.inputs {
		out[c.keys[attrName]] = value
	}
	return out
}

// servicehookConsumerAction09Map builds a string map value from constants.
func servicehookConsumerAction09Map(m map[string]string) types.Map {
	elements := map[string]attr.Value{}
	for k, v := range m {
		elements[k] = types.StringValue(v)
	}
	return types.MapValueMust(types.StringType, elements)
}

func servicehookConsumerAction09Contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func (c ca09Case) planValues() map[string]attr.Value {
	values := map[string]attr.Value{
		"id": types.StringUnknown(), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("git.push"),
		"publisher_inputs": servicehookConsumerAction09Map(map[string]string{"projectId": "11111111-1111-1111-1111-111111111111"}),
		"status":           types.StringUnknown(), "resource_version": types.StringUnknown(),
		"event_description": types.StringUnknown(), "action_description": types.StringUnknown(),
	}
	for attrName, value := range c.inputs {
		values[attrName] = types.StringValue(value)
	}
	return values
}

func TestUnitConsumerAction09_SchemasAreValidNamedAndKeepSecrets(t *testing.T) {
	for _, c := range ca09Cases {
		t.Run(c.typeName, func(t *testing.T) {
			r := c.newResource()
			var meta resource.MetadataResponse
			r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, c.typeName, meta.TypeName)

			cr, ok := r.(*consumerActionResource)
			require.True(t, ok)
			assert.Equal(t, c.consumer, cr.spec.ConsumerID)
			assert.Equal(t, c.action, cr.spec.ActionID)

			s := consumerActionTestSchemaOf(t, cr).Schema
			assert.False(t, s.ValidateImplementation(context.Background()).HasError())
			for attrName := range c.inputs {
				require.Contains(t, s.Attributes, attrName)
			}
			var sensitive []string
			for name, a := range s.Attributes {
				if a.IsSensitive() {
					sensitive = append(sensitive, name)
				}
			}
			assert.ElementsMatch(t, c.secret, sensitive)
			for _, name := range []string{"publisher_id", "event_type"} {
				assert.True(t, s.Attributes[name].IsRequired(), name)
			}
		})
	}
}

// The service is eventually consistent after a write: state comes from the POST
// response and the mock fails the test on any GET.
func TestUnitConsumerAction09_Create_SendsEveryInputAndBuildsStateFromTheWriteResponse(t *testing.T) {
	for _, c := range ca09Cases {
		t.Run(c.typeName, func(t *testing.T) {
			f := newConsumerActionTestFixture(t, c.newResource)
			f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
					sub := args.Subscription
					assert.Equal(t, c.consumer, *sub.ConsumerId)
					assert.Equal(t, c.action, *sub.ConsumerActionId)
					assert.Equal(t, c.requestInputs(), *sub.ConsumerInputs)
					// The service does not return a secret input and adds inputs of its own.
					returned := c.serviceInputs()
					returned["addedByTheService"] = "x"
					return consumerActionTestAPISubscription(c.consumer, c.action, "tfs", "git.push", returned), nil
				},
			)
			plan := consumerActionTestPlan(t, f.r, c.planValues())
			resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
			f.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)

			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, consumerActionTestSubscriptionID, consumerActionTestStr(t, resp.State, "id").ValueString())
			for attrName, value := range c.inputs {
				assert.Equal(t, value, consumerActionTestStr(t, resp.State, attrName).ValueString(), attrName)
			}
		})
	}
}

func TestUnitConsumerAction09_Update_ReplacesAndKeepsTheSecret(t *testing.T) {
	c := ca09Cases[3] // trello: has a secret and a boolean
	f := newConsumerActionTestFixture(t, c.newResource)

	prior := consumerActionTestState(t, f.r, map[string]attr.Value{
		"id": types.StringValue(consumerActionTestSubscriptionID), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("git.push"),
		"status": types.StringValue("enabled"), "resource_version": types.StringValue("1.0"),
		"event_description": types.StringValue("d"), "action_description": types.StringValue("a"),
		"user_token": types.StringValue("old"), "board_id": types.StringValue("board-001"), "list_id": types.StringValue("list-0001"),
		"add_to_top": types.BoolValue(false),
	})
	plan := consumerActionTestPlan(t, f.r, map[string]attr.Value{
		"id": types.StringUnknown(), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("git.push"),
		"status": types.StringUnknown(), "resource_version": types.StringUnknown(),
		"event_description": types.StringUnknown(), "action_description": types.StringUnknown(),
		"user_token": types.StringValue("new"), "board_id": types.StringValue("board-001"), "list_id": types.StringValue("list-0002"),
		"add_to_top": types.BoolValue(true), "labels": types.StringValue("green"),
	})
	f.org.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.ReplaceSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, consumerActionTestSubscriptionID, args.SubscriptionId.String())
			assert.Equal(t, map[string]string{
				"userToken": "new", "boardId": "board-001", "listId": "list-0002", "addToTop": "true", "labels": "green",
			}, *args.Subscription.ConsumerInputs)
			// The service writes the boolean capitalised.
			return consumerActionTestAPISubscription("trello", "createCard", "tfs", "git.push",
				map[string]string{"boardId": "board-001", "listId": "list-0002", "addToTop": "True", "labels": "green"}), nil
		},
	)
	resp := resource.UpdateResponse{State: prior}
	f.r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: prior}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "new", consumerActionTestStr(t, resp.State, "user_token").ValueString())
	assert.Equal(t, "list-0002", consumerActionTestStr(t, resp.State, "list_id").ValueString())
	assert.True(t, consumerActionTestBool(t, resp.State, "add_to_top").ValueBool())
}

func TestUnitConsumerAction09_Read(t *testing.T) {
	c := ca09Cases[0] // slack
	stored := map[string]attr.Value{
		"id": types.StringValue(consumerActionTestSubscriptionID), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("git.push"),
		"status": types.StringValue("enabled"), "url": types.StringValue(c.inputs["url"]),
	}

	t.Run("a value changed outside Terraform shows as drift", func(t *testing.T) {
		f := newConsumerActionTestFixture(t, c.newResource)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
			consumerActionTestAPISubscription(c.consumer, c.action, "tfs", "git.push", map[string]string{"url": "https://hooks.slack.example/other"}), nil,
		)
		resp := resource.ReadResponse{State: consumerActionTestState(t, f.r, stored)}
		f.r.Read(context.Background(), resource.ReadRequest{State: consumerActionTestState(t, f.r, stored)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, "https://hooks.slack.example/other", consumerActionTestStr(t, resp.State, "url").ValueString())
	})
	t.Run("a 404 removes the resource", func(t *testing.T) {
		f := newConsumerActionTestFixture(t, c.newResource)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, consumerActionTestNotFound())
		resp := resource.ReadResponse{State: consumerActionTestState(t, f.r, stored)}
		f.r.Read(context.Background(), resource.ReadRequest{State: consumerActionTestState(t, f.r, stored)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("any other error is returned and the resource stays", func(t *testing.T) {
		f := newConsumerActionTestFixture(t, c.newResource)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))
		resp := resource.ReadResponse{State: consumerActionTestState(t, f.r, stored)}
		f.r.Read(context.Background(), resource.ReadRequest{State: consumerActionTestState(t, f.r, stored)}, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
	t.Run("an import of another consumer's subscription is refused", func(t *testing.T) {
		f := newConsumerActionTestFixture(t, ca09Cases[2].newResource) // teams
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
			consumerActionTestAPISubscription(c.consumer, c.action, "tfs", "git.push", map[string]string{"url": "https://x.example"}), nil,
		)
		imported := map[string]attr.Value{"id": types.StringValue(consumerActionTestSubscriptionID)}
		resp := resource.ReadResponse{State: consumerActionTestState(t, f.r, imported)}
		f.r.Read(context.Background(), resource.ReadRequest{State: consumerActionTestState(t, f.r, imported)}, &resp)
		require.True(t, resp.Diagnostics.HasError())
	})
	t.Run("an import takes the typed inputs the service returns", func(t *testing.T) {
		f := newConsumerActionTestFixture(t, ca09Cases[3].newResource) // trello
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
			consumerActionTestAPISubscription("trello", "createCard", "tfs", "git.push",
				map[string]string{"boardId": "board-001", "listId": "list-0001", "addToTop": "False", "cardName": ""}), nil,
		)
		imported := map[string]attr.Value{"id": types.StringValue(consumerActionTestSubscriptionID)}
		resp := resource.ReadResponse{State: consumerActionTestState(t, f.r, imported)}
		f.r.Read(context.Background(), resource.ReadRequest{State: consumerActionTestState(t, f.r, imported)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, "board-001", consumerActionTestStr(t, resp.State, "board_id").ValueString())
		assert.False(t, consumerActionTestBool(t, resp.State, "add_to_top").ValueBool())
		assert.True(t, consumerActionTestStr(t, resp.State, "user_token").IsNull(), "a secret is never returned by the service")
		assert.True(t, consumerActionTestStr(t, resp.State, "card_name").IsNull(), "an empty input is not kept")
	})
}

func TestUnitConsumerAction09_Delete(t *testing.T) {
	c := ca09Cases[1]
	stored := map[string]attr.Value{
		"id": types.StringValue(consumerActionTestSubscriptionID), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("git.push"),
	}
	f := newConsumerActionTestFixture(t, c.newResource)
	f.org.EXPECT().DeleteSubscription(gomock.Any(), gomock.Any()).Return(nil)
	resp := resource.DeleteResponse{}
	f.r.Delete(context.Background(), resource.DeleteRequest{State: consumerActionTestState(t, f.r, stored)}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

// servicehookConsumerAction09Validates runs the validators of one attribute against a value.
func servicehookConsumerAction09Validates(t *testing.T, newResource func() resource.Resource, attribute, value string) bool {
	t.Helper()
	r := newResource().(*consumerActionResource)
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

func TestUnitConsumerAction09_Validators(t *testing.T) {
	slack, office, teams, trello := ca09Cases[0].newResource, ca09Cases[1].newResource, ca09Cases[2].newResource, ca09Cases[3].newResource
	cases := []struct {
		name        string
		newResource func() resource.Resource
		attribute   string
		value       string
		want        bool
	}{
		{"slack https url", slack, "url", "https://hooks.slack.com/services/T0/B0/x", true},
		{"slack url without a scheme", slack, "url", "hooks.slack.com/services", false},
		{"slack url with a space", slack, "url", "https://hooks.slack.com/a b", false},
		{"slack justification at the limit", slack, "business_justification", strings.Repeat("a", 1024), true},
		{"slack justification over the limit", slack, "business_justification", strings.Repeat("a", 1025), false},
		{"empty event type", slack, "event_type", "", false},
		{"empty publisher", slack, "publisher_id", "", false},
		{"office url", office, "office_connector_url", "https://outlook.office.com/webhook/abc", true},
		{"office url without a scheme", office, "office_connector_url", "outlook.office.com", false},
		{"teams url", teams, "teams_url", "https://x.webhook.office.com/webhookb2/abc", true},
		{"teams url without a scheme", teams, "teams_url", "ftp://x", false},
		{"trello empty token", trello, "user_token", "", false},
		{"trello board id at the minimum", trello, "board_id", strings.Repeat("b", 8), true},
		{"trello board id too short", trello, "board_id", strings.Repeat("b", 7), false},
		{"trello board id too long", trello, "board_id", strings.Repeat("b", 65), false},
		{"trello list id at the minimum", trello, "list_id", strings.Repeat("l", 9), true},
		{"trello list id too short", trello, "list_id", strings.Repeat("l", 8), false},
		{"trello one label", trello, "labels", "red", true},
		{"trello labels", trello, "labels", "red,green,purple", true},
		{"trello unknown label", trello, "labels", "pink", false},
		{"trello labels with a space", trello, "labels", "red, green", false},
		{"trello labels with a trailing comma", trello, "labels", "red,", false},
		{"trello card name at the limit", trello, "card_name", strings.Repeat("n", 400), true},
		{"trello card name over the limit", trello, "card_name", strings.Repeat("n", 401), false},
		{"trello card description at the limit", trello, "card_description", strings.Repeat("d", 16384), true},
		{"trello card description over the limit", trello, "card_description", strings.Repeat("d", 16385), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, servicehookConsumerAction09Validates(t, tc.newResource, tc.attribute, tc.value))
		})
	}
}
