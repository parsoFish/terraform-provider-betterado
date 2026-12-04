//go:build all || servicehook

package servicehook

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const typedTestSubscriptionID = "7d2c4a63-1e8f-4b5a-8c3d-9e0f1a2b3c4d"

func typedTestMap(t *testing.T, m map[string]string) types.Map {
	t.Helper()
	if m == nil {
		return types.MapNull(types.StringType)
	}
	v, diags := types.MapValueFrom(context.Background(), types.StringType, m)
	require.False(t, diags.HasError(), "%v", diags)
	return v
}

func typedTestGoMap(t *testing.T, m types.Map) map[string]string {
	t.Helper()
	if m.IsNull() {
		return nil
	}
	out := map[string]string{}
	require.False(t, m.ElementsAs(context.Background(), &out, false).HasError())
	return out
}

func typedTestNotFound() error {
	code := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &code, Message: converter.String("subscription not found")}
}

// typedFixture is one typed resource with a mocked organisation and release host.
type typedFixture struct {
	r       *typedSubscriptionResource
	org     *azdosdkmocks.MockServicehooksClient
	release *azdosdkmocks.MockServicehooksClient
}

func newTypedFixture(t *testing.T, newResource func() resource.Resource) typedFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	org := azdosdkmocks.NewMockServicehooksClient(ctrl)
	release := azdosdkmocks.NewMockServicehooksClient(ctrl)
	r := newResource().(*typedSubscriptionResource)
	r.client = &client.AggregatedClient{ServiceHooksClient: org, ServiceHooksReleaseClient: release, Ctx: context.Background()}
	return typedFixture{r: r, org: org, release: release}
}

func (f typedFixture) schema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	f.r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func (f typedFixture) plan(t *testing.T, model any) tfsdk.Plan {
	t.Helper()
	s := f.schema(t).Schema
	p := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, p.Set(context.Background(), model).HasError())
	return p
}

func (f typedFixture) state(t *testing.T, model any) tfsdk.State {
	t.Helper()
	s := f.schema(t).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	if model != nil {
		require.False(t, st.Set(context.Background(), model).HasError())
	}
	return st
}

func (f typedFixture) create(t *testing.T, model any) (*resource.CreateResponse, tfsdk.State) {
	t.Helper()
	resp := &resource.CreateResponse{State: f.state(t, nil)}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: f.plan(t, model)}, resp)
	return resp, resp.State
}

func (f typedFixture) update(t *testing.T, plan, prior any) *resource.UpdateResponse {
	t.Helper()
	resp := &resource.UpdateResponse{State: f.state(t, prior)}
	f.r.Update(context.Background(), resource.UpdateRequest{Plan: f.plan(t, plan), State: f.state(t, prior)}, resp)
	return resp
}

func (f typedFixture) read(t *testing.T, prior any) *resource.ReadResponse {
	t.Helper()
	resp := &resource.ReadResponse{State: f.state(t, prior)}
	f.r.Read(context.Background(), resource.ReadRequest{State: f.state(t, prior)}, resp)
	return resp
}

func (f typedFixture) del(t *testing.T, prior any) *resource.DeleteResponse {
	t.Helper()
	resp := &resource.DeleteResponse{State: f.state(t, prior)}
	f.r.Delete(context.Background(), resource.DeleteRequest{State: f.state(t, prior)}, resp)
	return resp
}

// typedAPISubscription is what the service returns for a subscription.
func typedAPISubscription(publisher, eventType, consumer, action string, consumerInputs, publisherInputs map[string]string) *servicehooks.Subscription {
	id := uuid.MustParse(typedTestSubscriptionID)
	status := servicehooks.SubscriptionStatusValues.Enabled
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
		EventDescription:  converter.String("Any branch on any repository."),
		ActionDescription: converter.String("Described by the service"),
	}
}

func typedPlanFields(t *testing.T, publisher, eventType string, publisherInputs map[string]string) typedSubscriptionFields {
	t.Helper()
	return typedSubscriptionFields{
		ID:                    types.StringUnknown(),
		PublisherID:           types.StringValue(publisher),
		EventType:             types.StringValue(eventType),
		PublisherInputs:       typedTestMap(t, publisherInputs),
		BusinessJustification: types.StringNull(),
		Status:                types.StringUnknown(),
		EventDescription:      types.StringUnknown(),
		ActionDescription:     types.StringUnknown(),
	}
}

// ---------------------------------------------------------------- bamboo

func bambooPlan(t *testing.T) bambooQueueBuildModel {
	t.Helper()
	fields := typedPlanFields(t, "", "git.push", map[string]string{"projectId": "p-1"})
	fields.PublisherID = types.StringUnknown()
	return bambooQueueBuildModel{
		typedSubscriptionFields: fields,
		ServerBaseURL:           types.StringValue("https://bamboo.example.com"),
		Username:                types.StringValue("builder"),
		Password:                types.StringValue("s3cret"),
		PlanName:                types.StringValue("PROJ-PLAN"),
	}
}

func bambooAPI(inputs, publisherInputs map[string]string) *servicehooks.Subscription {
	return typedAPISubscription("tfs", "git.push", "bamboo", "queueBuild", inputs, publisherInputs)
}

func bambooStored(t *testing.T) bambooQueueBuildModel {
	t.Helper()
	m := bambooPlan(t)
	m.ID = types.StringValue(typedTestSubscriptionID)
	m.PublisherID = types.StringValue("tfs")
	m.Status = types.StringValue("enabled")
	m.EventDescription = types.StringValue("Any branch on any repository.")
	m.ActionDescription = types.StringValue("Described by the service")
	return m
}

func TestUnitServicehookBambooQueueBuild_Schema(t *testing.T) {
	f := newTypedFixture(t, NewServicehookBambooQueueBuildResource)
	var meta resource.MetadataResponse
	f.r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_servicehook_bamboo_queue_build", meta.TypeName)

	s := f.schema(t).Schema
	assert.Empty(t, s.ValidateImplementation(context.Background()))
	for _, name := range []string{"server_base_url", "username", "password", "plan_name", "event_type"} {
		assert.True(t, s.Attributes[name].IsRequired(), "%s is required", name)
	}
	assert.True(t, s.Attributes["password"].IsSensitive())
	assert.True(t, s.Attributes["publisher_id"].IsComputed() && !s.Attributes["publisher_id"].IsOptional(), "the publisher is fixed")
	for name, a := range s.Attributes {
		assert.NotEmpty(t, a.GetDescription(), "attribute %q needs a description", name)
	}
}

func TestUnitServicehookBambooQueueBuild_Validators(t *testing.T) {
	f := newTypedFixture(t, NewServicehookBambooQueueBuildResource)
	s := f.schema(t).Schema

	assertStringValidation(t, s.Attributes["event_type"], map[string]bool{
		"git.push": true, "build.complete": true, "tfvc.checkin": true,
		"workitem.created": false, "": false,
	})
	assertStringValidation(t, s.Attributes["server_base_url"], map[string]bool{
		"https://bamboo.example.com": true, "http://10.0.0.1:8085/bamboo": true,
		"ftp://bamboo.example.com": false, "bamboo.example.com": false, "": false,
	})
	assertStringValidation(t, s.Attributes["plan_name"], map[string]bool{"PROJ-PLAN": true, "": false})
	assertStringValidation(t, s.Attributes["business_justification"], map[string]bool{
		"because": true, "": false, string(make([]byte, 1025)): false,
	})
	assertStringValidation(t, s.Attributes["status"], map[string]bool{"enabled": true, "disabledByUser": true, "maybe": false})
}

// assertStringValidation runs the validators of a string attribute over values.
func assertStringValidation(t *testing.T, attr any, cases map[string]bool) {
	t.Helper()
	withValidators, ok := attr.(interface{ StringValidators() []validator.String })
	require.True(t, ok, "attribute %T has no string validators", attr)
	validators := withValidators.StringValidators()
	require.NotEmpty(t, validators)
	for value, valid := range cases {
		var diags int
		for _, v := range validators {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
			diags += resp.Diagnostics.ErrorsCount()
		}
		assert.Equal(t, valid, diags == 0, "value %q: valid=%v, got %d errors", value, valid, diags)
	}
}

func TestUnitServicehookBambooQueueBuild_Create(t *testing.T) {
	f := newTypedFixture(t, NewServicehookBambooQueueBuildResource)
	plan := bambooPlan(t)
	plan.BusinessJustification = types.StringValue("queue the nightly")

	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			sub := args.Subscription
			assert.Equal(t, "tfs", *sub.PublisherId)
			assert.Equal(t, "git.push", *sub.EventType)
			assert.Equal(t, "bamboo", *sub.ConsumerId)
			assert.Equal(t, "queueBuild", *sub.ConsumerActionId)
			assert.Equal(t, map[string]string{
				"serverBaseUrl": "https://bamboo.example.com", "username": "builder", "password": "s3cret",
				"planName": "PROJ-PLAN", "businessJustification": "queue the nightly",
			}, *sub.ConsumerInputs)
			assert.Equal(t, map[string]string{"projectId": "p-1"}, *sub.PublisherInputs)
			assert.Nil(t, sub.Id, "an id is the service's to assign")
			assert.Nil(t, sub.ResourceVersion)
			return bambooAPI(
				map[string]string{
					"serverBaseUrl": "https://bamboo.example.com", "username": "builder", "password": "********",
					"planName": "PROJ-PLAN", "businessJustification": "queue the nightly",
				},
				map[string]string{"projectId": "p-1", "tfsSubscriptionId": "server-made"},
			), nil
		},
	)
	// A GET after the write is not expected: the strict mock fails the test on one.

	resp, state := f.create(t, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got bambooQueueBuildModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.Equal(t, typedTestSubscriptionID, got.ID.ValueString())
	assert.Equal(t, "tfs", got.PublisherID.ValueString())
	assert.Equal(t, "enabled", got.Status.ValueString())
	assert.Equal(t, "s3cret", got.Password.ValueString(), "the masked password from the service is not taken")
	assert.Equal(t, "queue the nightly", got.BusinessJustification.ValueString())
	assert.Equal(t, map[string]string{"projectId": "p-1"}, typedTestGoMap(t, got.PublisherInputs), "an input the service made itself is not tracked")
	assert.Equal(t, "Any branch on any repository.", got.EventDescription.ValueString())
	assert.Equal(t, "Described by the service", got.ActionDescription.ValueString())
}

func TestUnitServicehookBambooQueueBuild_CreateKeepsThePlanWhenTheResponseHasNoInputs(t *testing.T) {
	f := newTypedFixture(t, NewServicehookBambooQueueBuildResource)
	response := bambooAPI(nil, nil)
	response.ConsumerInputs, response.PublisherInputs = nil, nil
	response.PublisherId, response.Status = nil, nil
	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).Return(response, nil)

	resp, state := f.create(t, bambooPlan(t))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got bambooQueueBuildModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.Equal(t, "PROJ-PLAN", got.PlanName.ValueString())
	assert.Equal(t, "builder", got.Username.ValueString())
	assert.Equal(t, "tfs", got.PublisherID.ValueString(), "the fixed publisher fills in a response without one")
	assert.False(t, got.Status.IsUnknown(), "no unknown value survives an apply")
	assert.False(t, got.ID.IsUnknown())
}

func TestUnitServicehookBambooQueueBuild_CreateError(t *testing.T) {
	f := newTypedFixture(t, NewServicehookBambooQueueBuildResource)
	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).Return(nil, errors.New("TF400898: boom"))
	resp, _ := f.create(t, bambooPlan(t))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "TF400898")
}

func TestUnitServicehookBambooQueueBuild_UpdateReplacesAndTakesTheWriteResponse(t *testing.T) {
	f := newTypedFixture(t, NewServicehookBambooQueueBuildResource)
	prior := bambooStored(t)
	prior.BusinessJustification = types.StringValue("old note")

	plan := bambooPlan(t)
	plan.ID = prior.ID
	plan.PublisherID = prior.PublisherID
	plan.Status = prior.Status
	plan.PlanName = types.StringValue("PROJ-OTHER")
	plan.BusinessJustification = types.StringNull() // removed

	f.org.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.ReplaceSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, typedTestSubscriptionID, args.SubscriptionId.String())
			assert.Equal(t, "PROJ-OTHER", (*args.Subscription.ConsumerInputs)["planName"])
			assert.NotContains(t, *args.Subscription.ConsumerInputs, "businessJustification", "a removed note is not sent")
			return bambooAPI(map[string]string{
				"serverBaseUrl": "https://bamboo.example.com", "username": "builder", "password": "********", "planName": "PROJ-OTHER",
			}, map[string]string{"projectId": "p-1"}), nil
		},
	)

	resp := f.update(t, plan, prior)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got bambooQueueBuildModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "PROJ-OTHER", got.PlanName.ValueString())
	assert.True(t, got.BusinessJustification.IsNull())
	assert.Equal(t, typedTestSubscriptionID, got.ID.ValueString())
}

func TestUnitServicehookBambooQueueBuild_Read(t *testing.T) {
	t.Run("a value changed outside Terraform shows as drift, the password stays", func(t *testing.T) {
		f := newTypedFixture(t, NewServicehookBambooQueueBuildResource)
		id := uuid.MustParse(typedTestSubscriptionID)
		f.org.EXPECT().GetSubscription(gomock.Any(), servicehooks.GetSubscriptionArgs{SubscriptionId: &id}).Return(bambooAPI(
			map[string]string{"serverBaseUrl": "https://other.example.com", "username": "builder", "password": "********", "planName": "CHANGED"},
			map[string]string{"projectId": "p-1", "tfsSubscriptionId": "x"},
		), nil)

		resp := f.read(t, bambooStored(t))
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got bambooQueueBuildModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "https://other.example.com", got.ServerBaseURL.ValueString())
		assert.Equal(t, "CHANGED", got.PlanName.ValueString())
		assert.Equal(t, "s3cret", got.Password.ValueString())
	})

	t.Run("a 404 removes the resource", func(t *testing.T) {
		f := newTypedFixture(t, NewServicehookBambooQueueBuildResource)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, typedTestNotFound())
		resp := f.read(t, bambooStored(t))
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull(), "the resource is gone from state")
	})

	t.Run("any other error is an error, not a removal", func(t *testing.T) {
		f := newTypedFixture(t, NewServicehookBambooQueueBuildResource)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))
		resp := f.read(t, bambooStored(t))
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})

	t.Run("an import reads every input and leaves the secret null", func(t *testing.T) {
		f := newTypedFixture(t, NewServicehookBambooQueueBuildResource)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(bambooAPI(
			map[string]string{
				"serverBaseUrl": "https://bamboo.example.com", "username": "builder", "password": "********",
				"planName": "PROJ-PLAN", "businessJustification": "note",
			},
			map[string]string{"projectId": "p-1", "tfsSubscriptionId": "x"},
		), nil)

		imported := bambooQueueBuildModel{
			typedSubscriptionFields: typedSubscriptionFields{
				ID: types.StringValue(typedTestSubscriptionID), PublisherID: types.StringNull(), EventType: types.StringNull(),
				PublisherInputs: types.MapNull(types.StringType), BusinessJustification: types.StringNull(), Status: types.StringNull(),
				EventDescription: types.StringNull(), ActionDescription: types.StringNull(),
			},
			ServerBaseURL: types.StringNull(), Username: types.StringNull(), Password: types.StringNull(), PlanName: types.StringNull(),
		}
		resp := f.read(t, imported)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got bambooQueueBuildModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "git.push", got.EventType.ValueString())
		assert.Equal(t, "PROJ-PLAN", got.PlanName.ValueString())
		assert.Equal(t, "note", got.BusinessJustification.ValueString())
		assert.Equal(t, map[string]string{"projectId": "p-1"}, typedTestGoMap(t, got.PublisherInputs))
		assert.True(t, got.Password.IsNull())
	})

	t.Run("importing a subscription of another consumer is refused", func(t *testing.T) {
		f := newTypedFixture(t, NewServicehookBambooQueueBuildResource)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
			typedAPISubscription("tfs", "git.push", "webHooks", "httpRequest", map[string]string{"url": "u"}, map[string]string{}), nil,
		)
		imported := bambooStored(t)
		imported.EventType = types.StringNull()
		resp := f.read(t, imported)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Wrong subscription type", resp.Diagnostics.Errors()[0].Summary())
	})
}

func TestUnitServicehookBambooQueueBuild_Delete(t *testing.T) {
	id := uuid.MustParse(typedTestSubscriptionID)

	f := newTypedFixture(t, NewServicehookBambooQueueBuildResource)
	f.org.EXPECT().DeleteSubscription(gomock.Any(), servicehooks.DeleteSubscriptionArgs{SubscriptionId: &id}).Return(nil)
	assert.False(t, f.del(t, bambooStored(t)).Diagnostics.HasError())

	f = newTypedFixture(t, NewServicehookBambooQueueBuildResource)
	f.org.EXPECT().DeleteSubscription(gomock.Any(), gomock.Any()).Return(typedTestNotFound())
	assert.False(t, f.del(t, bambooStored(t)).Diagnostics.HasError(), "already gone is a success")

	f = newTypedFixture(t, NewServicehookBambooQueueBuildResource)
	f.org.EXPECT().DeleteSubscription(gomock.Any(), gomock.Any()).Return(errors.New("503 unavailable"))
	resp := f.del(t, bambooStored(t))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "503 unavailable")
}

// ---------------------------------------------------------------- service bus

func serviceBusPlan(t *testing.T, publisher, eventType string) serviceBusTopicSendModel {
	t.Helper()
	return serviceBusTopicSendModel{
		typedSubscriptionFields: typedPlanFields(t, publisher, eventType, map[string]string{"projectId": "p-1"}),
		ConnectionString:        types.StringValue("Endpoint=sb://example.servicebus.windows.net/;SharedAccessKeyName=k;SharedAccessKey=abc="),
		TopicName:               types.StringValue("build-events"),
		BypassSerializer:        types.BoolNull(),
		ResourceDetailsToSend:   types.StringNull(),
		MessagesToSend:          types.StringNull(),
		DetailedMessagesToSend:  types.StringNull(),
		ResourceVersion:         types.StringUnknown(),
	}
}

func serviceBusStored(t *testing.T) serviceBusTopicSendModel {
	t.Helper()
	m := serviceBusPlan(t, "tfs", "git.push")
	m.ID = types.StringValue(typedTestSubscriptionID)
	m.Status = types.StringValue("enabled")
	m.ResourceVersion = types.StringValue("1.0")
	m.EventDescription = types.StringValue("Any branch on any repository.")
	m.ActionDescription = types.StringValue("Described by the service")
	return m
}

func serviceBusAPI(publisher, eventType string, inputs, publisherInputs map[string]string) *servicehooks.Subscription {
	return typedAPISubscription(publisher, eventType, "azureServiceBus", "serviceBusTopicSend", inputs, publisherInputs)
}

func TestUnitServicehookServiceBusTopicSend_Schema(t *testing.T) {
	f := newTypedFixture(t, NewServicehookAzureServiceBusServiceBusTopicSendResource)
	var meta resource.MetadataResponse
	f.r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_servicehook_azure_service_bus_service_bus_topic_send", meta.TypeName)

	s := f.schema(t).Schema
	assert.Empty(t, s.ValidateImplementation(context.Background()))
	for _, name := range []string{"publisher_id", "event_type", "connection_string", "topic_name"} {
		assert.True(t, s.Attributes[name].IsRequired(), "%s is required", name)
	}
	assert.True(t, s.Attributes["connection_string"].IsSensitive())
	for _, name := range []string{"bypass_serializer", "resource_details_to_send", "messages_to_send", "detailed_messages_to_send", "business_justification", "publisher_inputs"} {
		assert.True(t, s.Attributes[name].IsOptional() && !s.Attributes[name].IsComputed(), "%s is optional", name)
	}
	for name, a := range s.Attributes {
		assert.NotEmpty(t, a.GetDescription(), "attribute %q needs a description", name)
	}
}

func TestUnitServicehookServiceBusTopicSend_Validators(t *testing.T) {
	f := newTypedFixture(t, NewServicehookAzureServiceBusServiceBusTopicSendResource)
	s := f.schema(t).Schema

	assertStringValidation(t, s.Attributes["topic_name"], map[string]bool{
		"a": true, "build-events": true, "team.a/topic_1": true, "A1": true,
		"": false, "-leading": false, "trailing-": false, "has space": false, "bad$char": false,
		"this-name-is-way-too-long-this-name-is-way-too-long-xx": false,
	})
	assertStringValidation(t, s.Attributes["resource_details_to_send"], map[string]bool{"minimal": true, "none": true, "all": false, "": false})
	assertStringValidation(t, s.Attributes["messages_to_send"], map[string]bool{"text": true, "html": true, "markdown": true, "none": true, "all": false})
	assertStringValidation(t, s.Attributes["detailed_messages_to_send"], map[string]bool{"text": true, "none": true, "minimal": false})
	assertStringValidation(t, s.Attributes["connection_string"], map[string]bool{"Endpoint=sb://x": true, "": false, string(make([]byte, 501)): false})
	assertStringValidation(t, s.Attributes["publisher_id"], map[string]bool{"tfs": true, "rm": true, "": false})
}

func TestUnitServicehookServiceBusTopicSend_Create(t *testing.T) {
	f := newTypedFixture(t, NewServicehookAzureServiceBusServiceBusTopicSendResource)
	plan := serviceBusPlan(t, "tfs", "git.push")
	plan.BypassSerializer = types.BoolValue(true)
	plan.ResourceDetailsToSend = types.StringValue("minimal")
	plan.MessagesToSend = types.StringValue("text")
	plan.DetailedMessagesToSend = types.StringValue("none")

	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			sub := args.Subscription
			assert.Equal(t, "azureServiceBus", *sub.ConsumerId)
			assert.Equal(t, "serviceBusTopicSend", *sub.ConsumerActionId)
			assert.Equal(t, map[string]string{
				"connectionString": "Endpoint=sb://example.servicebus.windows.net/;SharedAccessKeyName=k;SharedAccessKey=abc=",
				"topicName":        "build-events", "bypassSerializer": "true", "resourceDetailsToSend": "minimal",
				"messagesToSend": "text", "detailedMessagesToSend": "none",
			}, *sub.ConsumerInputs)
			return serviceBusAPI("tfs", "git.push", map[string]string{
				"connectionString": "********", "topicName": "build-events", "bypassSerializer": "true",
				"resourceDetailsToSend": "minimal", "messagesToSend": "text", "detailedMessagesToSend": "none",
			}, map[string]string{"projectId": "p-1", "tfsSubscriptionId": "x"}), nil
		},
	)

	resp, state := f.create(t, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got serviceBusTopicSendModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.Equal(t, typedTestSubscriptionID, got.ID.ValueString())
	assert.True(t, got.BypassSerializer.ValueBool())
	assert.Equal(t, "minimal", got.ResourceDetailsToSend.ValueString())
	assert.Equal(t, "text", got.MessagesToSend.ValueString())
	assert.Equal(t, "none", got.DetailedMessagesToSend.ValueString())
	assert.Equal(t, "1.0", got.ResourceVersion.ValueString())
	assert.Equal(t, plan.ConnectionString.ValueString(), got.ConnectionString.ValueString())
}

func TestUnitServicehookServiceBusTopicSend_OptionsUnsetAreNotSent(t *testing.T) {
	f := newTypedFixture(t, NewServicehookAzureServiceBusServiceBusTopicSendResource)
	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, map[string]string{
				"connectionString": "Endpoint=sb://example.servicebus.windows.net/;SharedAccessKeyName=k;SharedAccessKey=abc=",
				"topicName":        "build-events",
			}, *args.Subscription.ConsumerInputs)
			assert.Nil(t, args.Subscription.ResourceVersion)
			// The service reports an option it holds no value for as empty, or not at all.
			return serviceBusAPI("tfs", "git.push", map[string]string{
				"connectionString": "********", "topicName": "build-events", "bypassSerializer": "false", "messagesToSend": "",
			}, map[string]string{"projectId": "p-1"}), nil
		},
	)

	resp, state := f.create(t, serviceBusPlan(t, "tfs", "git.push"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got serviceBusTopicSendModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.True(t, got.BypassSerializer.IsNull(), "an unset flag the service reports as false stays null")
	assert.True(t, got.MessagesToSend.IsNull())
	assert.True(t, got.ResourceDetailsToSend.IsNull())
	assert.True(t, got.DetailedMessagesToSend.IsNull())
}

func TestUnitServicehookServiceBusTopicSend_ReleaseHostPublisher(t *testing.T) {
	f := newTypedFixture(t, NewServicehookAzureServiceBusServiceBusTopicSendResource)
	plan := serviceBusPlan(t, "rm", "ms.vss-release.release-created-event")
	plan.PublisherInputs = types.MapNull(types.StringType)

	f.release.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, "rm", *args.Subscription.PublisherId)
			assert.Empty(t, *args.Subscription.PublisherInputs, "no publisher inputs is an empty object, not null")
			return serviceBusAPI("rm", "ms.vss-release.release-created-event",
				map[string]string{"connectionString": "********", "topicName": "build-events"}, map[string]string{}), nil
		},
	)
	resp, state := f.create(t, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got serviceBusTopicSendModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.True(t, got.PublisherInputs.IsNull())

	// Delete goes to the release host too.
	f.release.EXPECT().DeleteSubscription(gomock.Any(), gomock.Any()).Return(nil)
	stored := got
	assert.False(t, f.del(t, stored).Diagnostics.HasError())
}

func TestUnitServicehookServiceBusTopicSend_UpdateTakesTheWriteResponse(t *testing.T) {
	f := newTypedFixture(t, NewServicehookAzureServiceBusServiceBusTopicSendResource)
	prior := serviceBusStored(t)

	plan := serviceBusStored(t)
	plan.TopicName = types.StringValue("renamed-topic")
	plan.BypassSerializer = types.BoolValue(true)
	plan.Status = types.StringValue("disabledByUser")

	f.org.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.ReplaceSubscriptionArgs) (*servicehooks.Subscription, error) {
			sub := args.Subscription
			assert.Equal(t, typedTestSubscriptionID, args.SubscriptionId.String())
			assert.Equal(t, "renamed-topic", (*sub.ConsumerInputs)["topicName"])
			assert.Equal(t, "true", (*sub.ConsumerInputs)["bypassSerializer"])
			assert.Equal(t, "1.0", *sub.ResourceVersion)
			assert.Equal(t, servicehooks.SubscriptionStatusValues.DisabledByUser, *sub.Status)
			updated := serviceBusAPI("tfs", "git.push", map[string]string{
				"connectionString": "********", "topicName": "renamed-topic", "bypassSerializer": "true",
			}, map[string]string{"projectId": "p-1"})
			disabled := servicehooks.SubscriptionStatusValues.DisabledByUser
			updated.Status = &disabled
			return updated, nil
		},
	)

	resp := f.update(t, plan, prior)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got serviceBusTopicSendModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "renamed-topic", got.TopicName.ValueString())
	assert.True(t, got.BypassSerializer.ValueBool())
	assert.Equal(t, "disabledByUser", got.Status.ValueString())
}

func TestUnitServicehookServiceBusTopicSend_Read(t *testing.T) {
	t.Run("drift in the topic and a cleared flag is shown", func(t *testing.T) {
		f := newTypedFixture(t, NewServicehookAzureServiceBusServiceBusTopicSendResource)
		stored := serviceBusStored(t)
		stored.BypassSerializer = types.BoolValue(true)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(serviceBusAPI("tfs", "git.push",
			map[string]string{"connectionString": "********", "topicName": "elsewhere"}, map[string]string{"projectId": "p-1"}), nil)

		resp := f.read(t, stored)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got serviceBusTopicSendModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "elsewhere", got.TopicName.ValueString())
		assert.True(t, got.BypassSerializer.IsNull())
		assert.Equal(t, stored.ConnectionString.ValueString(), got.ConnectionString.ValueString())
	})

	t.Run("an import asks the release host after the organisation host", func(t *testing.T) {
		f := newTypedFixture(t, NewServicehookAzureServiceBusServiceBusTopicSendResource)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, typedTestNotFound())
		f.release.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(serviceBusAPI("rm", "ms.vss-release.release-created-event",
			map[string]string{"connectionString": "********", "topicName": "t"}, map[string]string{}), nil)

		imported := serviceBusTopicSendModel{
			typedSubscriptionFields: typedSubscriptionFields{
				ID: types.StringValue(typedTestSubscriptionID), PublisherID: types.StringNull(), EventType: types.StringNull(),
				PublisherInputs: types.MapNull(types.StringType), BusinessJustification: types.StringNull(), Status: types.StringNull(),
				EventDescription: types.StringNull(), ActionDescription: types.StringNull(),
			},
			ConnectionString: types.StringNull(), TopicName: types.StringNull(), BypassSerializer: types.BoolNull(),
			ResourceDetailsToSend: types.StringNull(), MessagesToSend: types.StringNull(), DetailedMessagesToSend: types.StringNull(),
			ResourceVersion: types.StringNull(),
		}
		resp := f.read(t, imported)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got serviceBusTopicSendModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "rm", got.PublisherID.ValueString())
		assert.Equal(t, "t", got.TopicName.ValueString())
		assert.True(t, got.ConnectionString.IsNull())
	})

	t.Run("a 404 removes the resource", func(t *testing.T) {
		f := newTypedFixture(t, NewServicehookAzureServiceBusServiceBusTopicSendResource)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, typedTestNotFound())
		resp := f.read(t, serviceBusStored(t))
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
}

func TestUnitServicehookServiceBusTopicSend_ReadFlag(t *testing.T) {
	yes, no, unset := types.BoolValue(true), types.BoolValue(false), types.BoolNull()
	cases := []struct {
		name     string
		returned string
		prior    types.Bool
		want     types.Bool
	}{
		{"on stays on", "true", yes, yes},
		{"on from nothing", "true", unset, yes},
		{"explicit false stays false", "false", no, no},
		{"unset stays unset when the service says false", "false", unset, unset},
		{"cleared outside Terraform is read as off", "false", yes, no},
		{"missing and unset", "", unset, unset},
		{"missing and explicit false", "", no, no},
		{"missing though it was on", "", yes, unset},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, readFlag(tc.returned, tc.prior))
		})
	}
}

func TestUnitServicehookTypedSubscription_ImportStateRejectsANonUUID(t *testing.T) {
	f := newTypedFixture(t, NewServicehookBambooQueueBuildResource)
	resp := &resource.ImportStateResponse{State: f.state(t, nil)}
	f.r.ImportState(context.Background(), resource.ImportStateRequest{ID: "not-a-uuid"}, resp)
	require.True(t, resp.Diagnostics.HasError())

	resp = &resource.ImportStateResponse{State: f.state(t, nil)}
	f.r.ImportState(context.Background(), resource.ImportStateRequest{ID: typedTestSubscriptionID}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestUnitServicehookTypedSubscription_UnconfiguredProviderIsAnError(t *testing.T) {
	f := newTypedFixture(t, NewServicehookBambooQueueBuildResource)
	f.r.client = nil
	resp, _ := f.create(t, bambooPlan(t))
	assert.True(t, resp.Diagnostics.HasError())
	assert.True(t, f.read(t, bambooStored(t)).Diagnostics.HasError())
	assert.True(t, f.del(t, bambooStored(t)).Diagnostics.HasError())
}

func TestUnitServicehookTypedSubscription_Configure(t *testing.T) {
	r := NewServicehookBambooQueueBuildResource().(*typedSubscriptionResource)

	resp := &resource.ConfigureResponse{}
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: nil}, resp)
	assert.False(t, resp.Diagnostics.HasError())

	resp = &resource.ConfigureResponse{}
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: 42}, resp)
	assert.True(t, resp.Diagnostics.HasError())

	agg := &client.AggregatedClient{}
	resp = &resource.ConfigureResponse{}
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: agg}, resp)
	assert.Same(t, agg, r.client)
}
