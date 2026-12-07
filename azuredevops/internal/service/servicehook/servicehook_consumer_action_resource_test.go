//go:build all || servicehook

package servicehook

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const consumerActionTestSubscriptionID = "7a1b3a52-6d7e-4f3a-9b1c-0a1b2c3d4e5f"

// consumerActionTestResources are the five typed consumer action resources of servicehook-05.
var consumerActionTestResources = map[string]func() resource.Resource{
	"betterado_servicehook_appveyor_trigger_build":                              NewServicehookAppveyorTriggerBuildResource,
	"betterado_servicehook_azuqua_post_event_to_flo":                            NewServicehookAzuquaPostEventToFloResource,
	"betterado_servicehook_azure_app_service_deploy_web_app":                    NewServicehookAzureAppServiceDeployWebAppResource,
	"betterado_servicehook_azure_service_bus_service_bus_notification_hub_send": NewServicehookAzureServiceBusServiceBusNotificationHubSendResource,
	"betterado_servicehook_azure_service_bus_service_bus_queue_send":            NewServicehookAzureServiceBusServiceBusQueueSendResource,
}

type consumerActionTestFixture struct {
	r       *consumerActionResource
	org     *azdosdkmocks.MockServicehooksClient
	release *azdosdkmocks.MockServicehooksClient
}

func newConsumerActionTestFixture(t *testing.T, newResource func() resource.Resource) consumerActionTestFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	org := azdosdkmocks.NewMockServicehooksClient(ctrl)
	release := azdosdkmocks.NewMockServicehooksClient(ctrl)
	r, ok := newResource().(*consumerActionResource)
	require.True(t, ok)
	r.client = &client.AggregatedClient{ServiceHooksClient: org, ServiceHooksReleaseClient: release, Ctx: context.Background()}
	return consumerActionTestFixture{r: r, org: org, release: release}
}

func consumerActionTestSchemaOf(t *testing.T, r *consumerActionResource) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

// consumerActionTestRaw builds the raw value of an object of the resource's schema: every
// attribute null except the ones given.
func consumerActionTestRaw(t *testing.T, r *consumerActionResource, values map[string]attr.Value) tftypes.Value {
	t.Helper()
	s := consumerActionTestSchemaOf(t, r).Schema
	objType := s.Type().TerraformType(context.Background()).(tftypes.Object)
	raw := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		raw[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range values {
		require.Contains(t, raw, name, "the schema has no attribute %s", name)
		tv, err := v.ToTerraformValue(context.Background())
		require.NoError(t, err)
		raw[name] = tv
	}
	return tftypes.NewValue(objType, raw)
}

func consumerActionTestPlan(t *testing.T, r *consumerActionResource, values map[string]attr.Value) tfsdk.Plan {
	t.Helper()
	return tfsdk.Plan{Schema: consumerActionTestSchemaOf(t, r).Schema, Raw: consumerActionTestRaw(t, r, values)}
}

func consumerActionTestState(t *testing.T, r *consumerActionResource, values map[string]attr.Value) tfsdk.State {
	t.Helper()
	return tfsdk.State{Schema: consumerActionTestSchemaOf(t, r).Schema, Raw: consumerActionTestRaw(t, r, values)}
}

func consumerActionTestStr(t *testing.T, st tfsdk.State, name string) types.String {
	t.Helper()
	var v types.String
	require.False(t, st.GetAttribute(context.Background(), path.Root(name), &v).HasError())
	return v
}

func consumerActionTestBool(t *testing.T, st tfsdk.State, name string) types.Bool {
	t.Helper()
	var v types.Bool
	require.False(t, st.GetAttribute(context.Background(), path.Root(name), &v).HasError())
	return v
}

func consumerActionTestMap(t *testing.T, m map[string]string) types.Map {
	t.Helper()
	if m == nil {
		return types.MapNull(types.StringType)
	}
	v, diags := types.MapValueFrom(context.Background(), types.StringType, m)
	require.False(t, diags.HasError(), "%v", diags)
	return v
}

func consumerActionTestNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("subscription not found")}
}

// consumerActionTestAPISubscription is what the service returns for an appVeyor subscription.
func consumerActionTestAPISubscription(consumer, action, publisher, eventType string, consumerInputs map[string]string) *servicehooks.Subscription {
	id := uuid.MustParse(consumerActionTestSubscriptionID)
	status := servicehooks.SubscriptionStatusValues.Enabled
	publisherInputs := map[string]string{"projectId": "11111111-1111-1111-1111-111111111111"}
	return &servicehooks.Subscription{
		Id:                &id,
		PublisherId:       converter.String(publisher),
		EventType:         converter.String(eventType),
		ConsumerId:        converter.String(consumer),
		ConsumerActionId:  converter.String(action),
		ConsumerInputs:    &consumerInputs,
		PublisherInputs:   &publisherInputs,
		Status:            &status,
		ResourceVersion:   converter.String("1.0"),
		EventDescription:  converter.String("Any branch"),
		ActionDescription: converter.String("Trigger a build"),
	}
}

// consumerActionTestAppveyorPlan is a plan of the appveyor resource: configured attributes set,
// computed ones unknown, unset optional inputs null.
func consumerActionTestAppveyorPlan(t *testing.T, r *consumerActionResource) tfsdk.Plan {
	return consumerActionTestPlan(t, r, map[string]attr.Value{
		"id":                     types.StringUnknown(),
		"publisher_id":           types.StringValue("tfs"),
		"event_type":             types.StringValue("git.push"),
		"publisher_inputs":       consumerActionTestMap(t, map[string]string{"projectId": "11111111-1111-1111-1111-111111111111"}),
		"status":                 types.StringUnknown(),
		"resource_version":       types.StringUnknown(),
		"event_description":      types.StringUnknown(),
		"action_description":     types.StringUnknown(),
		"webhook_id":             types.StringValue("hook-123"),
		"project_name":           types.StringValue("my-project"),
		"business_justification": types.StringUnknown(),
	})
}

func TestUnitConsumerAction_SchemasAreValidAndNamed(t *testing.T) {
	for typeName, newResource := range consumerActionTestResources {
		t.Run(typeName, func(t *testing.T) {
			r := newResource()
			var meta resource.MetadataResponse
			r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, typeName, meta.TypeName)

			var resp resource.SchemaResponse
			r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
			for _, name := range []string{"id", "publisher_id", "event_type", "publisher_inputs", "status", "resource_version", "event_description", "action_description", "business_justification"} {
				assert.Contains(t, resp.Schema.Attributes, name)
			}
			assert.True(t, resp.Schema.Attributes["publisher_id"].IsRequired())
			assert.True(t, resp.Schema.Attributes["event_type"].IsRequired())
			assert.True(t, resp.Schema.Attributes["id"].IsComputed())
		})
	}
}

func TestUnitConsumerAction_SecretInputsAreSensitive(t *testing.T) {
	want := map[string][]string{
		"betterado_servicehook_azuqua_post_event_to_flo":                            {"client_token"},
		"betterado_servicehook_azure_app_service_deploy_web_app":                    {"basic_auth_password"},
		"betterado_servicehook_azure_service_bus_service_bus_notification_hub_send": {"connection_string"},
		"betterado_servicehook_azure_service_bus_service_bus_queue_send":            {"connection_string"},
		"betterado_servicehook_appveyor_trigger_build":                              nil,
	}
	for typeName, secrets := range want {
		r := consumerActionTestResources[typeName]().(*consumerActionResource)
		s := consumerActionTestSchemaOf(t, r).Schema
		var got []string
		for name, a := range s.Attributes {
			if a.IsSensitive() {
				got = append(got, name)
			}
		}
		assert.ElementsMatch(t, secrets, got, typeName)
	}
}

func TestUnitConsumerAction_Create_BuildsStateFromTheWriteResponse(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookAppveyorTriggerBuildResource)

	// No GetSubscription is expected: the service is eventually consistent, so
	// state comes from the POST response and gomock fails on any read.
	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			sub := args.Subscription
			assert.Equal(t, "appVeyor", *sub.ConsumerId)
			assert.Equal(t, "triggerBuild", *sub.ConsumerActionId)
			assert.Equal(t, "tfs", *sub.PublisherId)
			assert.Equal(t, "git.push", *sub.EventType)
			assert.Equal(t, map[string]string{"webHookId": "hook-123", "projectName": "my-project"}, *sub.ConsumerInputs)
			assert.Nil(t, sub.Id)
			assert.Nil(t, sub.Status, "an unset status is left to the service")
			// The service adds inputs of its own to what it returns.
			return consumerActionTestAPISubscription("appVeyor", "triggerBuild", "tfs", "git.push",
				map[string]string{"webHookId": "hook-123", "projectName": "my-project", "businessJustification": ""}), nil
		},
	)

	plan := consumerActionTestAppveyorPlan(t, f.r)
	resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, consumerActionTestSubscriptionID, consumerActionTestStr(t, resp.State, "id").ValueString())
	assert.Equal(t, "hook-123", consumerActionTestStr(t, resp.State, "webhook_id").ValueString())
	assert.Equal(t, "my-project", consumerActionTestStr(t, resp.State, "project_name").ValueString())
	assert.True(t, consumerActionTestStr(t, resp.State, "business_justification").IsNull(), "an input the configuration never set stays null")
	assert.Equal(t, "enabled", consumerActionTestStr(t, resp.State, "status").ValueString())
	assert.Equal(t, "1.0", consumerActionTestStr(t, resp.State, "resource_version").ValueString())
	assert.Equal(t, "Any branch", consumerActionTestStr(t, resp.State, "event_description").ValueString())
	assert.Equal(t, "Trigger a build", consumerActionTestStr(t, resp.State, "action_description").ValueString())
}

func TestUnitConsumerAction_Create_KeepsSecretsAndSendsBooleansAsStrings(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookAzureServiceBusServiceBusQueueSendResource)
	const secret = "Endpoint=sb://example.servicebus.windows.net/;SharedAccessKeyName=k;SharedAccessKey=v"

	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, "azureServiceBus", *args.Subscription.ConsumerId)
			assert.Equal(t, "serviceBusQueueSend", *args.Subscription.ConsumerActionId)
			assert.Equal(t, map[string]string{
				"connectionString": secret, "queueName": "builds", "bypassSerializer": "true",
				"messagesToSend": "text", "resourceDetailsToSend": "minimal",
			}, *args.Subscription.ConsumerInputs)
			// The service does not return the secret and writes the boolean capitalised.
			return consumerActionTestAPISubscription("azureServiceBus", "serviceBusQueueSend", "tfs", "build.complete",
				map[string]string{"queueName": "builds", "bypassSerializer": "True", "messagesToSend": "text", "resourceDetailsToSend": "minimal"}), nil
		},
	)

	plan := consumerActionTestPlan(t, f.r, map[string]attr.Value{
		"id": types.StringUnknown(), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("build.complete"),
		"status": types.StringUnknown(), "resource_version": types.StringUnknown(),
		"event_description": types.StringUnknown(), "action_description": types.StringUnknown(),
		"connection_string": types.StringValue(secret), "queue_name": types.StringValue("builds"),
		"bypass_serializer": types.BoolValue(true), "messages_to_send": types.StringValue("text"),
		"resource_details_to_send": types.StringValue("minimal"),
	})
	resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, secret, consumerActionTestStr(t, resp.State, "connection_string").ValueString())
	assert.True(t, consumerActionTestBool(t, resp.State, "bypass_serializer").ValueBool())
	assert.True(t, consumerActionTestStr(t, resp.State, "detailed_messages_to_send").IsNull())
}

func TestUnitConsumerAction_Create_ReleasePublisherUsesReleaseHost(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookAzureServiceBusServiceBusQueueSendResource)
	f.release.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).Return(
		consumerActionTestAPISubscription("azureServiceBus", "serviceBusQueueSend", "rm", "ms.vss-release.release-created-event", map[string]string{"queueName": "q"}), nil,
	)

	plan := consumerActionTestPlan(t, f.r, map[string]attr.Value{
		"id": types.StringUnknown(), "publisher_id": types.StringValue("rm"), "event_type": types.StringValue("ms.vss-release.release-created-event"),
		"status": types.StringUnknown(), "resource_version": types.StringUnknown(),
		"event_description": types.StringUnknown(), "action_description": types.StringUnknown(),
		"connection_string": types.StringValue("cs"), "queue_name": types.StringValue("q"),
	})
	resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestUnitConsumerAction_Create_Error(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookAppveyorTriggerBuildResource)
	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	plan := consumerActionTestAppveyorPlan(t, f.r)
	resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitConsumerAction_Update_BuildsStateFromTheWriteResponse(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookAzuquaPostEventToFloResource)

	prior := consumerActionTestState(t, f.r, map[string]attr.Value{
		"id": types.StringValue(consumerActionTestSubscriptionID), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("workitem.created"),
		"status": types.StringValue("enabled"), "resource_version": types.StringValue("1.0"),
		"event_description": types.StringValue("d"), "action_description": types.StringValue("a"),
		"webhook_id": types.StringValue("old"), "client_token": types.StringValue("old-token"),
	})
	plan := consumerActionTestPlan(t, f.r, map[string]attr.Value{
		"id": types.StringUnknown(), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("workitem.created"),
		"status": types.StringValue("disabledByUser"), "resource_version": types.StringValue("1.0"),
		"event_description": types.StringUnknown(), "action_description": types.StringUnknown(),
		"webhook_id": types.StringValue("new"), "client_token": types.StringValue("new-token"),
		"business_justification": types.StringValue("because"),
	})

	f.org.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.ReplaceSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, consumerActionTestSubscriptionID, args.SubscriptionId.String())
			assert.Equal(t, consumerActionTestSubscriptionID, args.Subscription.Id.String())
			assert.Equal(t, map[string]string{"webhookId": "new", "clientToken": "new-token", "businessJustification": "because"}, *args.Subscription.ConsumerInputs)
			assert.Equal(t, servicehooks.SubscriptionStatusValues.DisabledByUser, *args.Subscription.Status)
			updated := consumerActionTestAPISubscription("azuqua", "postEventToFlo", "tfs", "workitem.created",
				map[string]string{"webhookId": "new", "businessJustification": "because"})
			disabled := servicehooks.SubscriptionStatusValues.DisabledByUser
			updated.Status = &disabled
			return updated, nil
		},
	)

	resp := resource.UpdateResponse{State: prior}
	f.r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: prior}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, consumerActionTestSubscriptionID, consumerActionTestStr(t, resp.State, "id").ValueString())
	assert.Equal(t, "new", consumerActionTestStr(t, resp.State, "webhook_id").ValueString())
	assert.Equal(t, "new-token", consumerActionTestStr(t, resp.State, "client_token").ValueString())
	assert.Equal(t, "because", consumerActionTestStr(t, resp.State, "business_justification").ValueString())
	assert.Equal(t, "disabledByUser", consumerActionTestStr(t, resp.State, "status").ValueString())
}

func TestUnitConsumerAction_Update_Error(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookAppveyorTriggerBuildResource)
	prior := consumerActionTestState(t, f.r, map[string]attr.Value{
		"id": types.StringValue(consumerActionTestSubscriptionID), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("git.push"),
		"webhook_id": types.StringValue("old"),
	})
	f.org.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	plan := consumerActionTestAppveyorPlan(t, f.r)
	resp := resource.UpdateResponse{State: prior}
	f.r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: prior}, &resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestUnitConsumerAction_Read(t *testing.T) {
	stored := map[string]attr.Value{
		"id": types.StringValue(consumerActionTestSubscriptionID), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("git.push"),
		"publisher_inputs": consumerActionTestMap(t, map[string]string{"projectId": "11111111-1111-1111-1111-111111111111"}),
		"status":           types.StringValue("enabled"), "resource_version": types.StringValue("1.0"),
		"event_description": types.StringValue("Any branch"), "action_description": types.StringValue("Trigger a build"),
		"webhook_id": types.StringValue("hook-123"), "project_name": types.StringValue("my-project"),
	}

	t.Run("a value changed outside Terraform shows as drift", func(t *testing.T) {
		f := newConsumerActionTestFixture(t, NewServicehookAppveyorTriggerBuildResource)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
			consumerActionTestAPISubscription("appVeyor", "triggerBuild", "tfs", "git.push", map[string]string{"webHookId": "hook-123", "projectName": "renamed"}), nil,
		)
		resp := resource.ReadResponse{State: consumerActionTestState(t, f.r, stored)}
		f.r.Read(context.Background(), resource.ReadRequest{State: consumerActionTestState(t, f.r, stored)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, "renamed", consumerActionTestStr(t, resp.State, "project_name").ValueString())
		assert.Equal(t, "hook-123", consumerActionTestStr(t, resp.State, "webhook_id").ValueString())
	})

	t.Run("a 404 removes the resource", func(t *testing.T) {
		f := newConsumerActionTestFixture(t, NewServicehookAppveyorTriggerBuildResource)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, consumerActionTestNotFound())
		resp := resource.ReadResponse{State: consumerActionTestState(t, f.r, stored)}
		f.r.Read(context.Background(), resource.ReadRequest{State: consumerActionTestState(t, f.r, stored)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull(), "the resource is removed from state")
	})

	t.Run("any other error is returned and the resource stays", func(t *testing.T) {
		f := newConsumerActionTestFixture(t, NewServicehookAppveyorTriggerBuildResource)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 service unavailable"))
		resp := resource.ReadResponse{State: consumerActionTestState(t, f.r, stored)}
		f.r.Read(context.Background(), resource.ReadRequest{State: consumerActionTestState(t, f.r, stored)}, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})

	t.Run("an import takes every input the service returns", func(t *testing.T) {
		f := newConsumerActionTestFixture(t, NewServicehookAppveyorTriggerBuildResource)
		// The organisation host does not know it, the release host does.
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, consumerActionTestNotFound())
		f.release.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
			consumerActionTestAPISubscription("appVeyor", "triggerBuild", "tfs", "git.push", map[string]string{"webHookId": "hook-123", "projectName": "p", "businessJustification": ""}), nil,
		)
		imported := map[string]attr.Value{"id": types.StringValue(consumerActionTestSubscriptionID)}
		resp := resource.ReadResponse{State: consumerActionTestState(t, f.r, imported)}
		f.r.Read(context.Background(), resource.ReadRequest{State: consumerActionTestState(t, f.r, imported)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, "tfs", consumerActionTestStr(t, resp.State, "publisher_id").ValueString())
		assert.Equal(t, "hook-123", consumerActionTestStr(t, resp.State, "webhook_id").ValueString())
		assert.Equal(t, "p", consumerActionTestStr(t, resp.State, "project_name").ValueString())
		assert.True(t, consumerActionTestStr(t, resp.State, "business_justification").IsNull(), "an empty input is not kept")
	})

	t.Run("an import of another consumer's subscription is refused", func(t *testing.T) {
		f := newConsumerActionTestFixture(t, NewServicehookAppveyorTriggerBuildResource)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
			consumerActionTestAPISubscription("webHooks", "httpRequest", "tfs", "git.push", map[string]string{"url": "https://example.com"}), nil,
		)
		imported := map[string]attr.Value{"id": types.StringValue(consumerActionTestSubscriptionID)}
		resp := resource.ReadResponse{State: consumerActionTestState(t, f.r, imported)}
		f.r.Read(context.Background(), resource.ReadRequest{State: consumerActionTestState(t, f.r, imported)}, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "betterado_servicehook_subscription")
	})
}

func TestUnitConsumerAction_Read_RejectsAnUnparsableBoolean(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookAzureServiceBusServiceBusQueueSendResource)
	stored := map[string]attr.Value{
		"id": types.StringValue(consumerActionTestSubscriptionID), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("build.complete"),
		"connection_string": types.StringValue("cs"), "queue_name": types.StringValue("q"), "bypass_serializer": types.BoolValue(true),
	}
	f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
		consumerActionTestAPISubscription("azureServiceBus", "serviceBusQueueSend", "tfs", "build.complete", map[string]string{"queueName": "q", "bypassSerializer": "maybe"}), nil,
	)
	resp := resource.ReadResponse{State: consumerActionTestState(t, f.r, stored)}
	f.r.Read(context.Background(), resource.ReadRequest{State: consumerActionTestState(t, f.r, stored)}, &resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestUnitConsumerAction_Delete(t *testing.T) {
	stored := map[string]attr.Value{
		"id": types.StringValue(consumerActionTestSubscriptionID), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("git.push"),
		"webhook_id": types.StringValue("h"),
	}

	t.Run("deletes by id", func(t *testing.T) {
		f := newConsumerActionTestFixture(t, NewServicehookAppveyorTriggerBuildResource)
		f.org.EXPECT().DeleteSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args servicehooks.DeleteSubscriptionArgs) error {
				assert.Equal(t, consumerActionTestSubscriptionID, args.SubscriptionId.String())
				return nil
			},
		)
		resp := resource.DeleteResponse{}
		f.r.Delete(context.Background(), resource.DeleteRequest{State: consumerActionTestState(t, f.r, stored)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})
	t.Run("already gone is not an error", func(t *testing.T) {
		f := newConsumerActionTestFixture(t, NewServicehookAppveyorTriggerBuildResource)
		f.org.EXPECT().DeleteSubscription(gomock.Any(), gomock.Any()).Return(consumerActionTestNotFound())
		resp := resource.DeleteResponse{}
		f.r.Delete(context.Background(), resource.DeleteRequest{State: consumerActionTestState(t, f.r, stored)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})
	t.Run("another error is returned", func(t *testing.T) {
		f := newConsumerActionTestFixture(t, NewServicehookAppveyorTriggerBuildResource)
		f.org.EXPECT().DeleteSubscription(gomock.Any(), gomock.Any()).Return(errors.New("boom"))
		resp := resource.DeleteResponse{}
		f.r.Delete(context.Background(), resource.DeleteRequest{State: consumerActionTestState(t, f.r, stored)}, &resp)
		require.True(t, resp.Diagnostics.HasError())
	})
}

func TestUnitConsumerAction_ImportState(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookAppveyorTriggerBuildResource)
	s := consumerActionTestSchemaOf(t, f.r).Schema

	good := resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: consumerActionTestRaw(t, f.r, nil)}}
	f.r.ImportState(context.Background(), resource.ImportStateRequest{ID: consumerActionTestSubscriptionID}, &good)
	require.False(t, good.Diagnostics.HasError(), "%v", good.Diagnostics)
	assert.Equal(t, consumerActionTestSubscriptionID, consumerActionTestStr(t, good.State, "id").ValueString())

	bad := resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: consumerActionTestRaw(t, f.r, nil)}}
	f.r.ImportState(context.Background(), resource.ImportStateRequest{ID: "not-a-uuid"}, &bad)
	assert.True(t, bad.Diagnostics.HasError())
}

func TestUnitConsumerAction_Configure(t *testing.T) {
	r := NewServicehookAppveyorTriggerBuildResource().(*consumerActionResource)
	var resp resource.ConfigureResponse
	r.Configure(context.Background(), resource.ConfigureRequest{}, &resp)
	assert.False(t, resp.Diagnostics.HasError())

	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: "wrong"}, &resp)
	assert.True(t, resp.Diagnostics.HasError())

	resp = resource.ConfigureResponse{}
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: &client.AggregatedClient{}}, &resp)
	assert.False(t, resp.Diagnostics.HasError())
	assert.NotNil(t, r.client)
}

func TestUnitConsumerAction_WithoutAClientEveryOperationFails(t *testing.T) {
	r := NewServicehookAppveyorTriggerBuildResource().(*consumerActionResource)
	ctx := context.Background()
	var c resource.CreateResponse
	r.Create(ctx, resource.CreateRequest{}, &c)
	var rd resource.ReadResponse
	r.Read(ctx, resource.ReadRequest{}, &rd)
	var u resource.UpdateResponse
	r.Update(ctx, resource.UpdateRequest{}, &u)
	var d resource.DeleteResponse
	r.Delete(ctx, resource.DeleteRequest{}, &d)
	for _, diags := range [][]string{{c.Diagnostics.Errors()[0].Summary()}, {rd.Diagnostics.Errors()[0].Summary()}, {u.Diagnostics.Errors()[0].Summary()}, {d.Diagnostics.Errors()[0].Summary()}} {
		assert.Equal(t, "Client not configured", diags[0])
	}
}
