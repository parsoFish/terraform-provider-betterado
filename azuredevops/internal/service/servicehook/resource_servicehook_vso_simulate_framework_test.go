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

// sh10ValidatesString runs the validators of one string attribute of a consumer
// action resource against a value and reports whether they accept it.
func sh10ValidatesString(t *testing.T, newResource func() resource.Resource, attribute, value string) bool {
	t.Helper()
	r, ok := newResource().(*consumerActionResource)
	require.True(t, ok)
	attrSchema, ok := caSchemaOf(t, r).Schema.Attributes[attribute].(schema.StringAttribute)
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

// vsoSimulateCase describes one of the four vso simulate actions of this package.
type vsoSimulateCase struct {
	typeName    string
	newResource func() resource.Resource
	action      string
	publisher   string
	eventType   string
	otherEvent  string
	releaseHost bool
}

var vsoSimulateCases = []vsoSimulateCase{
	{
		typeName: "betterado_servicehook_vso_simulate_acr_push", newResource: NewServicehookVsoSimulateAcrPushResource,
		action: "simulateACRPush", publisher: "azurecontainerregistry", eventType: "acr.push", otherEvent: "dockerhub.push", releaseHost: true,
	},
	{
		typeName: "betterado_servicehook_vso_simulate_build_completion", newResource: NewServicehookVsoSimulateBuildCompletionResource,
		action: "simulateBuildCompletion", publisher: "jenkins", eventType: "externalbuild.completed", otherEvent: "build.complete",
	},
	{
		typeName: "betterado_servicehook_vso_simulate_code_push", newResource: NewServicehookVsoSimulateCodePushResource,
		action: "simulateCodePush", publisher: "github", eventType: "externalgit.push", otherEvent: "git.push",
	},
	{
		typeName: "betterado_servicehook_vso_simulate_comment", newResource: NewServicehookVsoSimulateCommentResource,
		action: "simulateComment", publisher: "github", eventType: "externalgit.issuecomment", otherEvent: "ms.vss-code.git-pullrequest-comment-event",
	},
}

func vsoSimulatePlan(t *testing.T, r *consumerActionResource, c vsoSimulateCase, justification attr.Value) tfsdk.Plan {
	t.Helper()
	return caPlan(t, r, map[string]attr.Value{
		"id": types.StringUnknown(), "publisher_id": types.StringValue(c.publisher), "event_type": types.StringValue(c.eventType),
		"publisher_inputs": caMap(t, map[string]string{"repo": "https://github.com/example/repo.git"}),
		"status":           types.StringUnknown(), "resource_version": types.StringUnknown(),
		"event_description": types.StringUnknown(), "action_description": types.StringUnknown(),
		"business_justification": justification,
	})
}

func TestUnitVsoSimulate_SchemaIsNamedAndHasOnlyTheJustificationInput(t *testing.T) {
	for _, c := range vsoSimulateCases {
		t.Run(c.typeName, func(t *testing.T) {
			r := c.newResource()
			var meta resource.MetadataResponse
			r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, c.typeName, meta.TypeName)

			s := caSchemaOf(t, r.(*consumerActionResource)).Schema
			assert.False(t, s.ValidateImplementation(context.Background()).HasError())
			assert.Len(t, s.Attributes, 9, "the shared subscription attributes plus business_justification")
			assert.True(t, s.Attributes["business_justification"].IsOptional())
			for name, a := range s.Attributes {
				assert.False(t, a.IsSensitive(), "%s has no secret input", name)
			}
		})
	}
}

func TestUnitVsoSimulate_Validators(t *testing.T) {
	for _, c := range vsoSimulateCases {
		t.Run(c.typeName, func(t *testing.T) {
			assert.True(t, sh10ValidatesString(t, c.newResource, "event_type", c.eventType), "the action's own event type")
			assert.False(t, sh10ValidatesString(t, c.newResource, "event_type", c.otherEvent), "an event the action does not support")
			assert.False(t, sh10ValidatesString(t, c.newResource, "event_type", ""))
			assert.True(t, sh10ValidatesString(t, c.newResource, "business_justification", strings.Repeat("j", 1024)))
			assert.False(t, sh10ValidatesString(t, c.newResource, "business_justification", strings.Repeat("j", 1025)))
		})
	}
}

func TestUnitVsoSimulate_Create_SendsTheVsoConsumerThroughTheHostOfThePublisher(t *testing.T) {
	for _, c := range vsoSimulateCases {
		t.Run(c.typeName, func(t *testing.T) {
			f := newCAFixture(t, c.newResource)
			host := f.org
			if c.releaseHost {
				host = f.release // the organisation host would fail the test: it has no expectation
			}
			host.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
					sub := args.Subscription
					assert.Equal(t, "vso", *sub.ConsumerId)
					assert.Equal(t, c.action, *sub.ConsumerActionId)
					assert.Equal(t, c.publisher, *sub.PublisherId)
					assert.Equal(t, c.eventType, *sub.EventType)
					assert.Equal(t, map[string]string{"businessJustification": "simulate it"}, *sub.ConsumerInputs)
					return caAPISubscription("vso", c.action, c.publisher, c.eventType, map[string]string{"businessJustification": "simulate it"}), nil
				},
			)

			plan := vsoSimulatePlan(t, f.r, c, types.StringValue("simulate it"))
			resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
			f.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)

			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, caSubscriptionID, caStr(t, resp.State, "id").ValueString())
			assert.Equal(t, "simulate it", caStr(t, resp.State, "business_justification").ValueString())
			assert.Equal(t, c.eventType, caStr(t, resp.State, "event_type").ValueString())
		})
	}
}

func TestUnitVsoSimulate_Create_WithoutInputsSendsNone(t *testing.T) {
	c := vsoSimulateCases[2]
	f := newCAFixture(t, c.newResource)
	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Empty(t, *args.Subscription.ConsumerInputs, "an unset justification is not sent")
			return caAPISubscription("vso", c.action, c.publisher, c.eventType, map[string]string{}), nil
		},
	)
	plan := vsoSimulatePlan(t, f.r, c, types.StringUnknown())
	resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, caStr(t, resp.State, "business_justification").IsNull())
}

// The service returns no action description for the simulate actions: the
// computed attribute must still be known after apply.
func TestUnitVsoSimulate_Create_ServiceWithoutAnActionDescription(t *testing.T) {
	c := vsoSimulateCases[1]
	f := newCAFixture(t, c.newResource)
	returned := caAPISubscription("vso", c.action, c.publisher, c.eventType, map[string]string{})
	returned.ActionDescription = nil
	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).Return(returned, nil)

	plan := vsoSimulatePlan(t, f.r, c, types.StringUnknown())
	resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, caStr(t, resp.State, "action_description").IsUnknown())
	assert.Equal(t, "Any branch", caStr(t, resp.State, "event_description").ValueString())
}

func TestUnitVsoSimulate_Update_BuildsStateFromTheWriteResponse(t *testing.T) {
	c := vsoSimulateCases[0]
	f := newCAFixture(t, c.newResource)
	prior := caState(t, f.r, map[string]attr.Value{
		"id": types.StringValue(caSubscriptionID), "publisher_id": types.StringValue(c.publisher), "event_type": types.StringValue(c.eventType),
		"status": types.StringValue("enabled"), "resource_version": types.StringValue("1.0"),
		"event_description": types.StringValue("d"), "action_description": types.StringValue("a"),
		"business_justification": types.StringValue("old"),
	})
	plan := vsoSimulatePlan(t, f.r, c, types.StringValue("new"))
	f.release.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.ReplaceSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, map[string]string{"businessJustification": "new"}, *args.Subscription.ConsumerInputs)
			return caAPISubscription("vso", c.action, c.publisher, c.eventType, map[string]string{"businessJustification": "new"}), nil
		},
	)
	resp := resource.UpdateResponse{State: prior}
	f.r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: prior}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "new", caStr(t, resp.State, "business_justification").ValueString())
}

func TestUnitVsoSimulate_Read_RefusesAnotherActionsSubscription(t *testing.T) {
	f := newCAFixture(t, NewServicehookVsoSimulateCodePushResource)
	f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
		caAPISubscription("vso", "simulateComment", "github", "externalgit.issuecomment", map[string]string{}), nil,
	)
	imported := map[string]attr.Value{"id": types.StringValue(caSubscriptionID)}
	resp := resource.ReadResponse{State: caState(t, f.r, imported)}
	f.r.Read(context.Background(), resource.ReadRequest{State: caState(t, f.r, imported)}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "vso/simulateComment")
}
