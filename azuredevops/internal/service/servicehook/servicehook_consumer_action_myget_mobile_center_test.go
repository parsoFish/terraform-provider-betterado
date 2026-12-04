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
	mobileCenterType     = "betterado_servicehook_mobile_center_send_notification"
	mygetPublishType     = "betterado_servicehook_myget_publish_package"
	mygetTriggerType     = "betterado_servicehook_myget_trigger_build"
	mygetTestSourceGUID  = "3f2c9a14-8d1e-4b7a-9c55-0e6d7a1b2c3d"
	mobileCenterTestURL  = "https://appcenter.ms/hooks/abc123"
	mygetTestFeed        = "my-feed_1"
	subscriptionTestProj = "11111111-1111-1111-1111-111111111111"
)

// mmResources are the three consumer action resources of servicehook-08.
var mmResources = map[string]func() resource.Resource{
	mobileCenterType: NewServicehookMobileCenterSendNotificationResource,
	mygetPublishType: NewServicehookMygetPublishPackageResource,
	mygetTriggerType: NewServicehookMygetTriggerBuildResource,
}

func TestUnitMobileCenterMyget_SchemasAreValidAndNamed(t *testing.T) {
	required := map[string][]string{
		mobileCenterType: {"url"},
		mygetPublishType: {"feed_id", "package_source_id"},
		mygetTriggerType: {"feed_id", "build_source_id"},
	}
	for typeName, newResource := range mmResources {
		t.Run(typeName, func(t *testing.T) {
			r := newResource()
			var meta resource.MetadataResponse
			r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, typeName, meta.TypeName)

			var resp resource.SchemaResponse
			r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
			for _, name := range append([]string{"id", "publisher_id", "event_type", "publisher_inputs", "status", "resource_version", "business_justification"}, required[typeName]...) {
				assert.Contains(t, resp.Schema.Attributes, name)
			}
			for _, name := range required[typeName] {
				assert.True(t, resp.Schema.Attributes[name].IsRequired(), "%s must be required", name)
				assert.False(t, resp.Schema.Attributes[name].IsSensitive(), "%s is not a secret", name)
			}
			assert.False(t, resp.Schema.Attributes["business_justification"].IsRequired())
		})
	}
}

func TestUnitMobileCenterMyget_EventTypesFollowTheAction(t *testing.T) {
	cases := []struct {
		typeName string
		accepts  string
		rejects  string
	}{
		{mobileCenterType, "workitem.updated", "workitem.created"},
		{mygetPublishType, "build.complete", "git.push"},
		{mygetTriggerType, "git.push", "build.complete"},
	}
	for _, tc := range cases {
		assert.True(t, validatesMMString(t, tc.typeName, "event_type", tc.accepts), "%s accepts %s", tc.typeName, tc.accepts)
		assert.False(t, validatesMMString(t, tc.typeName, "event_type", tc.rejects), "%s rejects %s", tc.typeName, tc.rejects)
	}
}

// validatesMMString runs the validators of one attribute of a resource of this
// work package against a value and reports whether they accept it.
func validatesMMString(t *testing.T, typeName, attribute, value string) bool {
	t.Helper()
	r := mmResources[typeName]().(*consumerActionResource)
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

func TestUnitMobileCenterMyget_Validators(t *testing.T) {
	cases := []struct {
		name      string
		typeName  string
		attribute string
		value     string
		want      bool
	}{
		{"app center https url", mobileCenterType, "url", mobileCenterTestURL, true},
		{"app center url without a scheme", mobileCenterType, "url", "appcenter.ms/hooks/abc", false},
		{"app center url with a space", mobileCenterType, "url", "https://appcenter.ms/a b", false},
		{"empty app center url", mobileCenterType, "url", "", false},
		{"justification at the limit", mobileCenterType, "business_justification", strings.Repeat("a", 1024), true},
		{"justification over the limit", mobileCenterType, "business_justification", strings.Repeat("a", 1025), false},

		{"feed id", mygetPublishType, "feed_id", "my-feed_1", true},
		{"feed id of one character", mygetPublishType, "feed_id", "a", true},
		{"feed id at 63 characters", mygetPublishType, "feed_id", strings.Repeat("a", 63), true},
		{"feed id over 63 characters", mygetPublishType, "feed_id", strings.Repeat("a", 64), false},
		{"feed id with an upper case letter", mygetPublishType, "feed_id", "MyFeed", false},
		{"feed id starting with a hyphen", mygetPublishType, "feed_id", "-feed", false},
		{"feed id ending with a hyphen", mygetPublishType, "feed_id", "feed-", false},
		{"feed id with a doubled separator", mygetPublishType, "feed_id", "my--feed", false},
		{"feed id with a space", mygetPublishType, "feed_id", "my feed", false},
		{"empty feed id", mygetTriggerType, "feed_id", "", false},
		{"trigger feed id", mygetTriggerType, "feed_id", "builds-2", true},

		{"package source id", mygetPublishType, "package_source_id", mygetTestSourceGUID, true},
		{"package source id that is not a guid", mygetPublishType, "package_source_id", "source-1", false},
		{"build source id", mygetTriggerType, "build_source_id", mygetTestSourceGUID, true},
		{"build source id that is not a guid", mygetTriggerType, "build_source_id", "12345", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, validatesMMString(t, tc.typeName, tc.attribute, tc.value))
		})
	}
}

func mmPlan(t *testing.T, r *consumerActionResource, eventType string, values map[string]attr.Value) tfsdk.Plan {
	t.Helper()
	all := map[string]attr.Value{
		"id": types.StringUnknown(), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue(eventType),
		"publisher_inputs":  consumerActionTestMap(t, map[string]string{"projectId": subscriptionTestProj}),
		"status":            types.StringUnknown(),
		"resource_version":  types.StringUnknown(),
		"event_description": types.StringUnknown(), "action_description": types.StringUnknown(),
	}
	for k, v := range values {
		all[k] = v
	}
	return consumerActionTestPlan(t, r, all)
}

func TestUnitMobileCenterMyget_Create_SendsTheServiceInputNamesAndBuildsStateFromTheResponse(t *testing.T) {
	cases := []struct {
		name      string
		newRes    func() resource.Resource
		consumer  string
		action    string
		eventType string
		values    map[string]attr.Value
		wantSent  map[string]string
		wantAttrs map[string]string
	}{
		{
			name: "mobile center", newRes: NewServicehookMobileCenterSendNotificationResource,
			consumer: "mobileCenter", action: "sendNotification", eventType: "workitem.updated",
			values:    map[string]attr.Value{"url": types.StringValue(mobileCenterTestURL), "business_justification": types.StringValue("why")},
			wantSent:  map[string]string{"url": mobileCenterTestURL, "businessJustification": "why"},
			wantAttrs: map[string]string{"url": mobileCenterTestURL, "business_justification": "why"},
		},
		{
			name: "myget publish package", newRes: NewServicehookMygetPublishPackageResource,
			consumer: "myGet", action: "publishPackage", eventType: "build.complete",
			values: map[string]attr.Value{
				"feed_id": types.StringValue(mygetTestFeed), "package_source_id": types.StringValue(mygetTestSourceGUID),
				"business_justification": types.StringNull(),
			},
			wantSent:  map[string]string{"feedId": mygetTestFeed, "packageSourceId": mygetTestSourceGUID},
			wantAttrs: map[string]string{"feed_id": mygetTestFeed, "package_source_id": mygetTestSourceGUID},
		},
		{
			name: "myget trigger build", newRes: NewServicehookMygetTriggerBuildResource,
			consumer: "myGet", action: "triggerBuild", eventType: "git.push",
			values: map[string]attr.Value{
				"feed_id": types.StringValue(mygetTestFeed), "build_source_id": types.StringValue(mygetTestSourceGUID),
				"business_justification": types.StringNull(),
			},
			wantSent:  map[string]string{"feedId": mygetTestFeed, "buildSourceId": mygetTestSourceGUID},
			wantAttrs: map[string]string{"feed_id": mygetTestFeed, "build_source_id": mygetTestSourceGUID},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newConsumerActionTestFixture(t, tc.newRes)
			// No GetSubscription is expected: state comes from the write response.
			f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
					sub := args.Subscription
					assert.Equal(t, tc.consumer, *sub.ConsumerId)
					assert.Equal(t, tc.action, *sub.ConsumerActionId)
					assert.Equal(t, tc.eventType, *sub.EventType)
					assert.Equal(t, tc.wantSent, *sub.ConsumerInputs)
					returned := map[string]string{"businessJustification": ""}
					for k, v := range tc.wantSent {
						returned[k] = v
					}
					return consumerActionTestAPISubscription(tc.consumer, tc.action, "tfs", tc.eventType, returned), nil
				},
			)

			plan := mmPlan(t, f.r, tc.eventType, tc.values)
			resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
			f.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)

			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, consumerActionTestSubscriptionID, consumerActionTestStr(t, resp.State, "id").ValueString())
			for attrName, want := range tc.wantAttrs {
				assert.Equal(t, want, consumerActionTestStr(t, resp.State, attrName).ValueString(), attrName)
			}
			if _, set := tc.wantAttrs["business_justification"]; !set {
				assert.True(t, consumerActionTestStr(t, resp.State, "business_justification").IsNull(), "an input the configuration never set stays null")
			}
		})
	}
}

func TestUnitMobileCenterMyget_Update_BuildsStateFromTheWriteResponse(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookMygetTriggerBuildResource)
	const other = "9b8a7c6d-5e4f-4a3b-8c2d-1e0f9a8b7c6d"

	prior := consumerActionTestState(t, f.r, map[string]attr.Value{
		"id": types.StringValue(consumerActionTestSubscriptionID), "publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("git.push"),
		"status": types.StringValue("enabled"), "resource_version": types.StringValue("1.0"),
		"event_description": types.StringValue("d"), "action_description": types.StringValue("a"),
		"feed_id": types.StringValue(mygetTestFeed), "build_source_id": types.StringValue(mygetTestSourceGUID),
	})
	plan := mmPlan(t, f.r, "git.push", map[string]attr.Value{
		"id": types.StringValue(consumerActionTestSubscriptionID), "status": types.StringValue("disabledByUser"), "resource_version": types.StringValue("1.0"),
		"feed_id": types.StringValue("feed-two"), "build_source_id": types.StringValue(other),
		"business_justification": types.StringValue("moved"),
	})
	f.org.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.ReplaceSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, map[string]string{"feedId": "feed-two", "buildSourceId": other, "businessJustification": "moved"}, *args.Subscription.ConsumerInputs)
			updated := consumerActionTestAPISubscription("myGet", "triggerBuild", "tfs", "git.push",
				map[string]string{"feedId": "feed-two", "buildSourceId": other, "businessJustification": "moved"})
			disabled := servicehooks.SubscriptionStatusValues.DisabledByUser
			updated.Status = &disabled
			return updated, nil
		},
	)

	resp := resource.UpdateResponse{State: prior}
	f.r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: prior}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "feed-two", consumerActionTestStr(t, resp.State, "feed_id").ValueString())
	assert.Equal(t, other, consumerActionTestStr(t, resp.State, "build_source_id").ValueString())
	assert.Equal(t, "moved", consumerActionTestStr(t, resp.State, "business_justification").ValueString())
	assert.Equal(t, "disabledByUser", consumerActionTestStr(t, resp.State, "status").ValueString())
}

func TestUnitMobileCenterMyget_Read_AnImportTakesEveryInputAndRefusesAnotherConsumer(t *testing.T) {
	imported := map[string]attr.Value{"id": types.StringValue(consumerActionTestSubscriptionID)}

	t.Run("an import reads the inputs", func(t *testing.T) {
		f := newConsumerActionTestFixture(t, NewServicehookMobileCenterSendNotificationResource)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
			consumerActionTestAPISubscription("mobileCenter", "sendNotification", "tfs", "workitem.updated", map[string]string{"url": mobileCenterTestURL, "businessJustification": ""}), nil,
		)
		resp := resource.ReadResponse{State: consumerActionTestState(t, f.r, imported)}
		f.r.Read(context.Background(), resource.ReadRequest{State: consumerActionTestState(t, f.r, imported)}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, mobileCenterTestURL, consumerActionTestStr(t, resp.State, "url").ValueString())
		assert.True(t, consumerActionTestStr(t, resp.State, "business_justification").IsNull())
	})

	t.Run("a myGet subscription is not a mobile center one", func(t *testing.T) {
		f := newConsumerActionTestFixture(t, NewServicehookMobileCenterSendNotificationResource)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
			consumerActionTestAPISubscription("myGet", "triggerBuild", "tfs", "git.push", map[string]string{"feedId": mygetTestFeed}), nil,
		)
		resp := resource.ReadResponse{State: consumerActionTestState(t, f.r, imported)}
		f.r.Read(context.Background(), resource.ReadRequest{State: consumerActionTestState(t, f.r, imported)}, &resp)
		require.True(t, resp.Diagnostics.HasError())
	})

	t.Run("the two myGet actions are told apart", func(t *testing.T) {
		f := newConsumerActionTestFixture(t, NewServicehookMygetPublishPackageResource)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
			consumerActionTestAPISubscription("myGet", "triggerBuild", "tfs", "git.push", map[string]string{"feedId": mygetTestFeed, "buildSourceId": mygetTestSourceGUID}), nil,
		)
		resp := resource.ReadResponse{State: consumerActionTestState(t, f.r, imported)}
		f.r.Read(context.Background(), resource.ReadRequest{State: consumerActionTestState(t, f.r, imported)}, &resp)
		require.True(t, resp.Diagnostics.HasError())
	})
}
