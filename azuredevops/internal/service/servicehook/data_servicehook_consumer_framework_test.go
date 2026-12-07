//go:build all || servicehook

package servicehook

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/forminput"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func consumerDSNotFound() error {
	code := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &code, Message: converter.String("not found")}
}

// consumerDSRead runs Read of a data source with the given configuration
// values (every other attribute null) against a mocked service hooks client.
func consumerDSRead(t *testing.T, ds datasource.DataSource, c *client.AggregatedClient, config map[string]string) *datasource.ReadResponse {
	t.Helper()
	if configurable, ok := ds.(datasource.DataSourceWithConfigure); ok {
		var cr datasource.ConfigureResponse
		configurable.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: c}, &cr)
		require.False(t, cr.Diagnostics.HasError(), "%v", cr.Diagnostics)
	}
	var sch datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)

	objType := sch.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	values := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range config {
		values[name] = tftypes.NewValue(tftypes.String, v)
	}
	cfg := tfsdk.Config{Schema: sch.Schema, Raw: tftypes.NewValue(objType, values)}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	return resp
}

func consumerDSClient(t *testing.T) (*client.AggregatedClient, *azdosdkmocks.MockServicehooksClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockServicehooksClient(gomock.NewController(t))
	return &client.AggregatedClient{ServiceHooksClient: mock, Ctx: context.Background()}, mock
}

// consumerDSDescriptors is an input descriptor that carries every field the
// data source flattens, and one that carries none of the optional ones.
func consumerDSDescriptors() *[]forminput.InputDescriptor {
	mode := forminput.InputModeValues.Combo
	dataType := forminput.InputDataTypeValues.String
	minValue, maxValue := 0.5, 10.0
	return &[]forminput.InputDescriptor{
		{
			Id:                         converter.String("topicName"),
			Name:                       converter.String("Topic name"),
			Description:                converter.String("The topic"),
			InputMode:                  &mode,
			IsConfidential:             converter.Bool(false),
			UseInDefaultDescription:    converter.Bool(true),
			HasDynamicValueInformation: converter.Bool(true),
			DependencyInputIds:         &[]string{"connectionString"},
			Validation: &forminput.InputValidation{
				DataType:                    &dataType,
				IsRequired:                  converter.Bool(true),
				MinLength:                   converter.Int(1),
				MaxLength:                   converter.Int(50),
				MinValue:                    &minValue,
				MaxValue:                    &maxValue,
				Pattern:                     converter.String("^[a-z]+$"),
				PatternMismatchErrorMessage: converter.String("letters only"),
			},
			Values: &forminput.InputValues{
				DefaultValue:              converter.String(""),
				IsLimitedToPossibleValues: converter.Bool(true),
				PossibleValues: &[]forminput.InputValue{
					{Value: converter.String(""), DisplayValue: converter.String("All")},
					{Value: converter.String("minimal"), DisplayValue: converter.String("Minimal")},
				},
			},
		},
		{Id: converter.String("bare")},
	}
}

func consumerDSAction(id string) servicehooks.ConsumerAction {
	return servicehooks.ConsumerAction{
		Id:                           converter.String(id),
		ConsumerId:                   converter.String("azureServiceBus"),
		Name:                         converter.String("Send " + id),
		Description:                  converter.String("sends it"),
		SupportedEventTypes:          &[]string{"*"},
		SupportedResourceVersions:    &map[string][]string{"git.push": {"1.0", "2.0"}},
		AllowResourceVersionOverride: converter.Bool(true),
		InputDescriptors:             consumerDSDescriptors(),
	}
}

func consumerDSConsumer(id string) servicehooks.Consumer {
	auth := servicehooks.AuthenticationTypeValues.External
	return servicehooks.Consumer{
		Id:                 converter.String(id),
		Name:               converter.String("Name of " + id),
		Description:        converter.String("describes " + id),
		AuthenticationType: &auth,
		ImageUrl:           converter.String("https://img"),
		InformationUrl:     converter.String("https://info"),
		ExternalConfiguration: &servicehooks.ExternalConfigurationDescriptor{
			CreateSubscriptionUrl:        converter.String("https://create"),
			EditSubscriptionPropertyName: converter.String("editUrl"),
			HostedOnly:                   converter.Bool(true),
		},
		InputDescriptors: &[]forminput.InputDescriptor{{Id: converter.String("connectionString"), IsConfidential: converter.Bool(true)}},
		Actions:          &[]servicehooks.ConsumerAction{consumerDSAction("a1"), consumerDSAction("a2")},
	}
}

func TestUnitServicehookConsumerDataSources_Schemas(t *testing.T) {
	cases := map[string]struct {
		ds       datasource.DataSource
		typeName string
		inputs   []string
	}{
		"consumers":        {NewServicehookConsumersDataSource(), "betterado_servicehook_consumers", []string{"publisher_id"}},
		"consumer":         {NewServicehookConsumerDataSource(), "betterado_servicehook_consumer", []string{"consumer_id"}},
		"consumer_actions": {NewServicehookConsumerActionsDataSource(), "betterado_servicehook_consumer_actions", []string{"consumer_id", "publisher_id"}},
		"consumer_action":  {NewServicehookConsumerActionDataSource(), "betterado_servicehook_consumer_action", []string{"consumer_id", "consumer_action_id"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var meta datasource.MetadataResponse
			tc.ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, tc.typeName, meta.TypeName)

			var sch datasource.SchemaResponse
			tc.ds.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
			require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)
			assert.Empty(t, sch.Schema.ValidateImplementation(context.Background()))

			want := map[string]bool{}
			for _, in := range tc.inputs {
				want[in] = true
			}
			for attr, a := range sch.Schema.Attributes {
				assert.NotEmpty(t, a.GetDescription(), "attribute %q needs a description", attr)
				if want[attr] {
					assert.False(t, a.IsComputed(), "%s is an input", attr)
				} else {
					assert.True(t, a.IsComputed() && !a.IsOptional() && !a.IsRequired(), "%s is computed only", attr)
				}
			}
			for in := range want {
				assert.Contains(t, sch.Schema.Attributes, in)
			}
		})
	}
}

func TestUnitServicehookConsumersDataSource_Read(t *testing.T) {
	t.Run("flattens every consumer with its inputs and actions", func(t *testing.T) {
		c, mock := consumerDSClient(t)
		mock.EXPECT().ListConsumers(gomock.Any(), servicehooks.ListConsumersArgs{}).Return(
			&[]servicehooks.Consumer{consumerDSConsumer("azureServiceBus"), {Id: converter.String("webHooks")}}, nil,
		)

		resp := consumerDSRead(t, NewServicehookConsumersDataSource(), c, nil)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		var got consumersDataModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "consumers", got.ID.ValueString())
		assert.True(t, got.PublisherID.IsNull())
		require.Len(t, got.Consumers, 2)

		first := got.Consumers[0]
		assert.Equal(t, "azureServiceBus", first.ID.ValueString())
		assert.Equal(t, "external", first.AuthenticationType.ValueString())
		assert.Equal(t, "https://img", first.ImageURL.ValueString())
		require.NotNil(t, first.ExternalConfiguration)
		assert.Equal(t, "editUrl", first.ExternalConfiguration.EditSubscriptionPropertyName.ValueString())
		assert.True(t, first.ExternalConfiguration.HostedOnly.ValueBool())
		require.Len(t, first.InputDescriptors, 1)
		assert.True(t, first.InputDescriptors[0].IsConfidential.ValueBool())
		require.Len(t, first.Actions, 2)
		assert.Equal(t, "a1", first.Actions[0].ID.ValueString())
		assert.Equal(t, "azureServiceBus", first.Actions[0].ConsumerID.ValueString())
		require.Len(t, first.Actions[0].InputDescriptors, 2)

		second := got.Consumers[1]
		assert.Equal(t, "webHooks", second.ID.ValueString())
		assert.True(t, second.AuthenticationType.IsNull())
		assert.Nil(t, second.ExternalConfiguration)
		assert.Empty(t, second.InputDescriptors)
		assert.Empty(t, second.Actions)
	})

	t.Run("the publisher filter is passed to the service", func(t *testing.T) {
		c, mock := consumerDSClient(t)
		mock.EXPECT().ListConsumers(gomock.Any(), servicehooks.ListConsumersArgs{PublisherId: converter.String("tfs")}).
			Return(&[]servicehooks.Consumer{}, nil)

		resp := consumerDSRead(t, NewServicehookConsumersDataSource(), c, map[string]string{"publisher_id": "tfs"})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got consumersDataModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "consumers/tfs", got.ID.ValueString())
		assert.NotNil(t, got.Consumers, "an empty result is an empty list")
		assert.Empty(t, got.Consumers)
	})

	t.Run("an unknown publisher is an error", func(t *testing.T) {
		c, mock := consumerDSClient(t)
		mock.EXPECT().ListConsumers(gomock.Any(), gomock.Any()).Return(nil, consumerDSNotFound())
		resp := consumerDSRead(t, NewServicehookConsumersDataSource(), c, map[string]string{"publisher_id": "nope"})
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Publisher not found", resp.Diagnostics.Errors()[0].Summary())
	})

	t.Run("another error is returned as it is", func(t *testing.T) {
		c, mock := consumerDSClient(t)
		mock.EXPECT().ListConsumers(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))
		resp := consumerDSRead(t, NewServicehookConsumersDataSource(), c, nil)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "503 unavailable")
	})

	t.Run("an unconfigured provider is an error, not a panic", func(t *testing.T) {
		resp := consumerDSRead(t, NewServicehookConsumersDataSource(), nil, nil)
		require.True(t, resp.Diagnostics.HasError())
	})
}

func TestUnitServicehookConsumerDataSource_Read(t *testing.T) {
	t.Run("flattens the consumer and the descriptor detail", func(t *testing.T) {
		c, mock := consumerDSClient(t)
		mock.EXPECT().GetConsumer(gomock.Any(), servicehooks.GetConsumerArgs{ConsumerId: converter.String("azureServiceBus")}).
			Return(func() *servicehooks.Consumer { v := consumerDSConsumer("azureServiceBus"); return &v }(), nil)

		resp := consumerDSRead(t, NewServicehookConsumerDataSource(), c, map[string]string{"consumer_id": "azureServiceBus"})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		var got consumerDataModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "azureServiceBus", got.ID.ValueString())
		assert.Equal(t, "azureServiceBus", got.ConsumerID.ValueString())
		assert.Equal(t, "Name of azureServiceBus", got.Name.ValueString())
		assert.Equal(t, "external", got.AuthenticationType.ValueString())
		require.Len(t, got.Actions, 2)

		descriptors := got.Actions[0].InputDescriptors
		require.Len(t, descriptors, 2)
		topic := descriptors[0]
		assert.Equal(t, "topicName", topic.ID.ValueString())
		assert.Equal(t, "combo", topic.InputMode.ValueString())
		assert.True(t, topic.HasDynamicValueInformation.ValueBool())
		assert.Equal(t, []string{"connectionString"}, consumerDSStrings(t, topic.DependencyInputIDs.Elements()))
		require.NotNil(t, topic.Validation)
		assert.Equal(t, "string", topic.Validation.DataType.ValueString())
		assert.Equal(t, int64(1), topic.Validation.MinLength.ValueInt64())
		assert.Equal(t, int64(50), topic.Validation.MaxLength.ValueInt64())
		assert.Equal(t, "0.5", topic.Validation.MinValue.ValueString())
		assert.Equal(t, "10", topic.Validation.MaxValue.ValueString())
		assert.Equal(t, "^[a-z]+$", topic.Validation.Pattern.ValueString())
		assert.Equal(t, "letters only", topic.Validation.PatternMismatchErrorMessage.ValueString())
		require.NotNil(t, topic.Values)
		assert.True(t, topic.Values.IsLimitedToPossibleValues.ValueBool())
		require.Len(t, topic.Values.PossibleValues, 2)
		assert.Equal(t, "", topic.Values.PossibleValues[0].Value.ValueString(), "an empty value is kept, not made null")
		assert.Equal(t, "All", topic.Values.PossibleValues[0].DisplayValue.ValueString())

		bare := descriptors[1]
		assert.Nil(t, bare.Validation)
		assert.Nil(t, bare.Values)
		assert.True(t, bare.InputMode.IsNull())
		assert.Empty(t, bare.DependencyInputIDs.Elements())
		assert.False(t, bare.DependencyInputIDs.IsNull(), "a missing dependency list is empty")
	})

	t.Run("an unknown consumer is an error", func(t *testing.T) {
		c, mock := consumerDSClient(t)
		mock.EXPECT().GetConsumer(gomock.Any(), gomock.Any()).Return(nil, consumerDSNotFound())
		resp := consumerDSRead(t, NewServicehookConsumerDataSource(), c, map[string]string{"consumer_id": "nope"})
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Consumer not found", resp.Diagnostics.Errors()[0].Summary())
	})

	t.Run("another error is returned as it is", func(t *testing.T) {
		c, mock := consumerDSClient(t)
		mock.EXPECT().GetConsumer(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))
		resp := consumerDSRead(t, NewServicehookConsumerDataSource(), c, map[string]string{"consumer_id": "bamboo"})
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "503 unavailable")
	})

	t.Run("an empty answer is an error", func(t *testing.T) {
		c, mock := consumerDSClient(t)
		mock.EXPECT().GetConsumer(gomock.Any(), gomock.Any()).Return(nil, nil)
		resp := consumerDSRead(t, NewServicehookConsumerDataSource(), c, map[string]string{"consumer_id": "bamboo"})
		require.True(t, resp.Diagnostics.HasError())
	})
}

func TestUnitServicehookConsumerActionsDataSource_Read(t *testing.T) {
	t.Run("lists the actions of the consumer", func(t *testing.T) {
		c, mock := consumerDSClient(t)
		mock.EXPECT().ListConsumerActions(gomock.Any(), servicehooks.ListConsumerActionsArgs{ConsumerId: converter.String("azureServiceBus")}).
			Return(&[]servicehooks.ConsumerAction{consumerDSAction("a1"), consumerDSAction("a2")}, nil)

		resp := consumerDSRead(t, NewServicehookConsumerActionsDataSource(), c, map[string]string{"consumer_id": "azureServiceBus"})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		var got consumerActionsDataModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "azureServiceBus/actions", got.ID.ValueString())
		require.Len(t, got.Actions, 2)
		assert.Equal(t, "a2", got.Actions[1].ID.ValueString())
		assert.Equal(t, []string{"*"}, consumerDSStrings(t, got.Actions[0].SupportedEventTypes.Elements()))
		assert.True(t, got.Actions[0].AllowResourceVersionOverride.ValueBool())
		versions := got.Actions[0].SupportedResourceVersions.Elements()
		require.Contains(t, versions, "git.push")
	})

	t.Run("the publisher filter is passed to the service", func(t *testing.T) {
		c, mock := consumerDSClient(t)
		mock.EXPECT().ListConsumerActions(gomock.Any(), servicehooks.ListConsumerActionsArgs{
			ConsumerId: converter.String("bamboo"), PublisherId: converter.String("tfs"),
		}).Return(&[]servicehooks.ConsumerAction{}, nil)
		resp := consumerDSRead(t, NewServicehookConsumerActionsDataSource(), c, map[string]string{"consumer_id": "bamboo", "publisher_id": "tfs"})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})

	t.Run("an unknown consumer is an error", func(t *testing.T) {
		c, mock := consumerDSClient(t)
		mock.EXPECT().ListConsumerActions(gomock.Any(), gomock.Any()).Return(nil, consumerDSNotFound())
		resp := consumerDSRead(t, NewServicehookConsumerActionsDataSource(), c, map[string]string{"consumer_id": "nope"})
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Consumer not found", resp.Diagnostics.Errors()[0].Summary())
	})

	t.Run("another error is returned as it is", func(t *testing.T) {
		c, mock := consumerDSClient(t)
		mock.EXPECT().ListConsumerActions(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))
		resp := consumerDSRead(t, NewServicehookConsumerActionsDataSource(), c, map[string]string{"consumer_id": "bamboo"})
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "503 unavailable")
	})
}

func TestUnitServicehookConsumerActionDataSource_Read(t *testing.T) {
	config := map[string]string{"consumer_id": "azureServiceBus", "consumer_action_id": "serviceBusTopicSend"}

	t.Run("reads one action", func(t *testing.T) {
		c, mock := consumerDSClient(t)
		action := consumerDSAction("serviceBusTopicSend")
		mock.EXPECT().GetConsumerAction(gomock.Any(), servicehooks.GetConsumerActionArgs{
			ConsumerId: converter.String("azureServiceBus"), ConsumerActionId: converter.String("serviceBusTopicSend"),
		}).Return(&action, nil)

		resp := consumerDSRead(t, NewServicehookConsumerActionDataSource(), c, config)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		var got consumerActionDataModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "azureServiceBus/serviceBusTopicSend", got.ID.ValueString())
		assert.Equal(t, "Send serviceBusTopicSend", got.Name.ValueString())
		assert.Equal(t, []string{"*"}, consumerDSStrings(t, got.SupportedEventTypes.Elements()))
		require.Contains(t, got.SupportedResourceVersions.Elements(), "git.push")
		assert.True(t, got.AllowResourceVersionOverride.ValueBool())
		assert.Len(t, got.InputDescriptors, 2)
	})

	t.Run("an action with no lists has empty lists", func(t *testing.T) {
		c, mock := consumerDSClient(t)
		mock.EXPECT().GetConsumerAction(gomock.Any(), gomock.Any()).Return(&servicehooks.ConsumerAction{Id: converter.String("x")}, nil)
		resp := consumerDSRead(t, NewServicehookConsumerActionDataSource(), c, config)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got consumerActionDataModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.False(t, got.SupportedEventTypes.IsNull())
		assert.Empty(t, got.SupportedEventTypes.Elements())
		assert.Empty(t, got.SupportedResourceVersions.Elements())
		assert.True(t, got.AllowResourceVersionOverride.IsNull())
		assert.Empty(t, got.InputDescriptors)
	})

	t.Run("an unknown action is an error", func(t *testing.T) {
		c, mock := consumerDSClient(t)
		mock.EXPECT().GetConsumerAction(gomock.Any(), gomock.Any()).Return(nil, consumerDSNotFound())
		resp := consumerDSRead(t, NewServicehookConsumerActionDataSource(), c, config)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Consumer action not found", resp.Diagnostics.Errors()[0].Summary())
	})

	t.Run("another error is returned as it is", func(t *testing.T) {
		c, mock := consumerDSClient(t)
		mock.EXPECT().GetConsumerAction(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))
		resp := consumerDSRead(t, NewServicehookConsumerActionDataSource(), c, config)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "503 unavailable")
	})
}

func TestUnitServicehookConsumerDataSources_Configure(t *testing.T) {
	for name, ds := range map[string]datasource.DataSourceWithConfigure{
		"consumers":        NewServicehookConsumersDataSource().(datasource.DataSourceWithConfigure),
		"consumer":         NewServicehookConsumerDataSource().(datasource.DataSourceWithConfigure),
		"consumer_actions": NewServicehookConsumerActionsDataSource().(datasource.DataSourceWithConfigure),
		"consumer_action":  NewServicehookConsumerActionDataSource().(datasource.DataSourceWithConfigure),
	} {
		t.Run(name, func(t *testing.T) {
			resp := &datasource.ConfigureResponse{}
			ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: nil}, resp)
			assert.False(t, resp.Diagnostics.HasError())

			resp = &datasource.ConfigureResponse{}
			ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: 42}, resp)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

func consumerDSStrings(t *testing.T, elements []attr.Value) []string {
	t.Helper()
	out := make([]string, 0, len(elements))
	for _, e := range elements {
		str, ok := e.(types.String)
		require.True(t, ok, "element %v is not a string", e)
		out = append(out, str.ValueString())
	}
	return out
}

// The service writes the bounds of a number input as JSON numbers (`"minValue": 0.0`).
// The SDK model must read them: listing the consumers failed on exactly that.
func TestUnitServicehookConsumers_SDKReadsNumericBounds(t *testing.T) {
	body := `[{"id":"x","actions":[{"id":"y","inputDescriptors":[{"id":"ttl","validation":{"dataType":"number","minValue":0.0,"maxValue":604800.0}}]}]}]`

	var consumers []servicehooks.Consumer
	require.NoError(t, json.Unmarshal([]byte(body), &consumers))

	flat, diags := flattenConsumer(context.Background(), consumers[0])
	require.False(t, diags.HasError(), "%v", diags)
	validation := flat.Actions[0].InputDescriptors[0].Validation
	require.NotNil(t, validation)
	assert.Equal(t, "0", validation.MinValue.ValueString())
	assert.Equal(t, "604800", validation.MaxValue.ValueString())
}
