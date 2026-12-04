//go:build all || servicehook

package servicehook

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/forminput"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// servicehookPublisherHooksFixture is a pair of mocked service hooks clients, one per host.
type servicehookPublisherHooksFixture struct {
	org     *azdosdkmocks.MockServicehooksClient
	release *azdosdkmocks.MockServicehooksClient
	client  *client.AggregatedClient
}

func servicehookPublisherNewHooksFixture(t *testing.T, withRelease bool) servicehookPublisherHooksFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	f := servicehookPublisherHooksFixture{
		org:     azdosdkmocks.NewMockServicehooksClient(ctrl),
		release: azdosdkmocks.NewMockServicehooksClient(ctrl),
	}
	f.client = &client.AggregatedClient{ServiceHooksClient: f.org, Ctx: context.Background()}
	if withRelease {
		f.client.ServiceHooksReleaseClient = f.release
	}
	return f
}

// servicehookPublisherReadDataSource runs Read of a data source on a config whose attributes are
// null except the ones given, and decodes the state into out.
func servicehookPublisherReadDataSource(t *testing.T, d datasource.DataSource, values map[string]attr.Value, out interface{}) datasource.ReadResponse {
	t.Helper()
	var schemaResp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(context.Background()).HasError())

	objType := schemaResp.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	raw := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		raw[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range values {
		require.Contains(t, raw, name)
		tv, err := v.ToTerraformValue(context.Background())
		require.NoError(t, err)
		raw[name] = tv
	}
	cfg := tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, raw)}
	resp := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, &resp)
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), out).HasError())
	}
	return resp
}

func servicehookPublisherWithEvent(id, event string) *servicehooks.Publisher {
	input := forminput.InputDescriptor{Id: converter.String("projectId"), Name: converter.String("Project")}
	return &servicehooks.Publisher{
		Id:               converter.String(id),
		Name:             converter.String("Name of " + id),
		Description:      converter.String("Description of " + id),
		InputDescriptors: &[]forminput.InputDescriptor{input},
		SupportedEvents: &[]servicehooks.EventTypeDescriptor{{
			Id: converter.String(event), Name: converter.String("Event " + event),
			SupportedResourceVersions: &[]string{"1.0", "2.0"},
		}},
	}
}

func TestUnitServicehookPublisher_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewServicehookPublisherDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_servicehook_publisher", resp.TypeName)
}

func TestUnitServicehookPublisher_ReadsAnOrganisationPublisherWithItsEvents(t *testing.T) {
	f := servicehookPublisherNewHooksFixture(t, true)
	f.org.EXPECT().GetPublisher(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.GetPublisherArgs) (*servicehooks.Publisher, error) {
			assert.Equal(t, "tfs", *args.PublisherId)
			return servicehookPublisherWithEvent("tfs", "git.push"), nil
		},
	)

	var model publishersItemModel
	resp := servicehookPublisherReadDataSource(t, &servicehookPublisherDataSource{client: f.client}, map[string]attr.Value{"id": types.StringValue("tfs")}, &model)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "tfs", model.ID.ValueString())
	assert.Equal(t, "Name of tfs", model.Name.ValueString())
	require.Len(t, model.InputDescriptors, 1)
	assert.Equal(t, "projectId", model.InputDescriptors[0].ID.ValueString())
	require.Len(t, model.SupportedEvents, 1)
	assert.Equal(t, "git.push", model.SupportedEvents[0].ID.ValueString())
	assert.Len(t, model.SupportedEvents[0].SupportedResourceVersions.Elements(), 2)
}

// The organisation host also answers for `rm`, but with no events: the release host serves it.
func TestUnitServicehookPublisher_AReleasePublisherIsReadFromTheReleaseHost(t *testing.T) {
	f := servicehookPublisherNewHooksFixture(t, true)
	f.release.EXPECT().GetPublisher(gomock.Any(), gomock.Any()).Return(servicehookPublisherWithEvent("rm", "ms.vss-release.release-created-event"), nil)

	var model publishersItemModel
	resp := servicehookPublisherReadDataSource(t, &servicehookPublisherDataSource{client: f.client}, map[string]attr.Value{"id": types.StringValue("rm")}, &model)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, model.SupportedEvents, 1)
	assert.Equal(t, "ms.vss-release.release-created-event", model.SupportedEvents[0].ID.ValueString())
}

func TestUnitServicehookPublisher_AnUnknownIDOnTheFirstHostIsAskedOfTheOther(t *testing.T) {
	f := servicehookPublisherNewHooksFixture(t, true)
	f.org.EXPECT().GetPublisher(gomock.Any(), gomock.Any()).Return(nil, consumerActionTestNotFound())
	f.release.EXPECT().GetPublisher(gomock.Any(), gomock.Any()).Return(servicehookPublisherWithEvent("other", "e"), nil)

	var model publishersItemModel
	resp := servicehookPublisherReadDataSource(t, &servicehookPublisherDataSource{client: f.client}, map[string]attr.Value{"id": types.StringValue("other")}, &model)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "other", model.ID.ValueString())
}

func TestUnitServicehookPublisher_NotFoundOnBothHostsIsAnError(t *testing.T) {
	f := servicehookPublisherNewHooksFixture(t, true)
	f.org.EXPECT().GetPublisher(gomock.Any(), gomock.Any()).Return(nil, consumerActionTestNotFound())
	f.release.EXPECT().GetPublisher(gomock.Any(), gomock.Any()).Return(nil, consumerActionTestNotFound())

	var model publishersItemModel
	resp := servicehookPublisherReadDataSource(t, &servicehookPublisherDataSource{client: f.client}, map[string]attr.Value{"id": types.StringValue("nonesuch")}, &model)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Publisher not found", resp.Diagnostics.Errors()[0].Summary())
}

func TestUnitServicehookPublisher_AnotherErrorIsReturnedNotTreatedAsGone(t *testing.T) {
	f := servicehookPublisherNewHooksFixture(t, true)
	f.org.EXPECT().GetPublisher(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))

	var model publishersItemModel
	resp := servicehookPublisherReadDataSource(t, &servicehookPublisherDataSource{client: f.client}, map[string]attr.Value{"id": types.StringValue("tfs")}, &model)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Read error", resp.Diagnostics.Errors()[0].Summary())
}

func TestUnitServicehookPublisher_WithoutAReleaseClientOnlyTheOrganisationHostIsAsked(t *testing.T) {
	f := servicehookPublisherNewHooksFixture(t, false)
	f.org.EXPECT().GetPublisher(gomock.Any(), gomock.Any()).Return(servicehookPublisherWithEvent("rm", "e"), nil)

	var model publishersItemModel
	resp := servicehookPublisherReadDataSource(t, &servicehookPublisherDataSource{client: f.client}, map[string]attr.Value{"id": types.StringValue("rm")}, &model)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestUnitServicehookPublisher_SchemaRequiresTheIDAndComputesTheRest(t *testing.T) {
	d := NewServicehookPublisherDataSource()
	var resp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	assert.True(t, resp.Schema.Attributes["id"].IsRequired())
	assert.True(t, resp.Schema.Attributes["supported_events"].IsComputed())
}

func TestUnitServicehookPublisher_WithoutAClientTheReadFails(t *testing.T) {
	var resp datasource.ReadResponse
	(&servicehookPublisherDataSource{}).Read(context.Background(), datasource.ReadRequest{}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Client not configured", resp.Diagnostics.Errors()[0].Summary())
}

func TestUnitServicehookPublisher_Configure(t *testing.T) {
	d := NewServicehookPublisherDataSource().(*servicehookPublisherDataSource)
	var resp datasource.ConfigureResponse
	d.Configure(context.Background(), datasource.ConfigureRequest{}, &resp)
	assert.False(t, resp.Diagnostics.HasError())
	d.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: "wrong"}, &resp)
	assert.True(t, resp.Diagnostics.HasError())
	resp = datasource.ConfigureResponse{}
	d.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: &client.AggregatedClient{}}, &resp)
	assert.False(t, resp.Diagnostics.HasError())
	assert.NotNil(t, d.client)
}

func servicehookPublisherSubscriptionWith(id, publisher, consumer string, status servicehooks.SubscriptionStatus, publisherInputs, consumerInputs map[string]string) servicehooks.Subscription {
	subID := uuid.MustParse(id)
	return servicehooks.Subscription{
		Id: &subID, PublisherId: converter.String(publisher), EventType: converter.String("git.push"),
		ConsumerId: converter.String(consumer), ConsumerActionId: converter.String("act"),
		PublisherInputs: &publisherInputs, ConsumerInputs: &consumerInputs, Status: &status,
		ResourceVersion: converter.String("1.0"), EventDescription: converter.String("event"), ActionDescription: converter.String("action"),
	}
}

const (
	servicehookPublisherSubA = "11111111-1111-4111-8111-111111111111"
	servicehookPublisherSubB = "22222222-2222-4222-8222-222222222222"
	servicehookPublisherSubC = "33333333-3333-4333-8333-333333333333"
)

func TestUnitServicehookSubscriptions_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewServicehookSubscriptionsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_servicehook_subscriptions", resp.TypeName)
}

func TestUnitServicehookSubscriptions_WithoutFiltersBothHostsAreMergedOrderedByID(t *testing.T) {
	f := servicehookPublisherNewHooksFixture(t, true)
	enabled := servicehooks.SubscriptionStatusValues.Enabled
	f.org.EXPECT().ListSubscriptions(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.ListSubscriptionsArgs) (*[]servicehooks.Subscription, error) {
			assert.Nil(t, args.PublisherId)
			assert.Nil(t, args.EventType)
			assert.Nil(t, args.ConsumerId)
			assert.Nil(t, args.ConsumerActionId)
			return &[]servicehooks.Subscription{
				servicehookPublisherSubscriptionWith(servicehookPublisherSubC, "tfs", "webHooks", enabled, map[string]string{"projectId": "p"}, map[string]string{"url": "https://c.example"}),
				servicehookPublisherSubscriptionWith(servicehookPublisherSubA, "tfs", "slack", enabled, nil, map[string]string{"url": "https://a.example", "empty": ""}),
			}, nil
		},
	)
	f.release.EXPECT().ListSubscriptions(gomock.Any(), gomock.Any()).Return(&[]servicehooks.Subscription{
		servicehookPublisherSubscriptionWith(servicehookPublisherSubB, "rm", "webHooks", enabled, nil, nil),
		servicehookPublisherSubscriptionWith(servicehookPublisherSubA, "tfs", "slack", enabled, nil, nil), // a duplicate: the organisation host wins
	}, nil)

	var model subscriptionsDataModel
	resp := servicehookPublisherReadDataSource(t, &servicehookSubscriptionsDataSource{client: f.client}, nil, &model)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, model.Subscriptions, 3)
	assert.Equal(t, []string{servicehookPublisherSubA, servicehookPublisherSubB, servicehookPublisherSubC}, []string{
		model.Subscriptions[0].ID.ValueString(), model.Subscriptions[1].ID.ValueString(), model.Subscriptions[2].ID.ValueString(),
	})
	assert.NotEmpty(t, model.ID.ValueString())

	first := model.Subscriptions[0]
	assert.Equal(t, "tfs", first.PublisherID.ValueString())
	assert.Equal(t, "slack", first.ConsumerID.ValueString())
	assert.Equal(t, "act", first.ConsumerActionID.ValueString())
	assert.Equal(t, "enabled", first.Status.ValueString())
	assert.Equal(t, "1.0", first.ResourceVersion.ValueString())
	assert.Equal(t, "event", first.EventDescription.ValueString())
	assert.Equal(t, "action", first.ActionDescription.ValueString())
	assert.Equal(t, map[string]attr.Value{"url": types.StringValue("https://a.example")}, first.ConsumerInputs.Elements(), "an empty input is not kept")
	assert.True(t, model.Subscriptions[1].ConsumerInputs.IsNull())
}

func TestUnitServicehookSubscriptions_FiltersAreSentToTheServiceAndAPublisherNarrowsTheHost(t *testing.T) {
	f := servicehookPublisherNewHooksFixture(t, true)
	// `tfs` is served by the organisation host alone: the release host is not asked.
	f.org.EXPECT().ListSubscriptions(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.ListSubscriptionsArgs) (*[]servicehooks.Subscription, error) {
			assert.Equal(t, "tfs", *args.PublisherId)
			assert.Equal(t, "git.push", *args.EventType)
			assert.Equal(t, "webHooks", *args.ConsumerId)
			assert.Equal(t, "httpRequest", *args.ConsumerActionId)
			return &[]servicehooks.Subscription{}, nil
		},
	)

	var model subscriptionsDataModel
	resp := servicehookPublisherReadDataSource(t, &servicehookSubscriptionsDataSource{client: f.client}, map[string]attr.Value{
		"publisher_id": types.StringValue("tfs"), "event_type": types.StringValue("git.push"),
		"consumer_id": types.StringValue("webHooks"), "consumer_action_id": types.StringValue("httpRequest"),
	}, &model)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, model.Subscriptions)
	assert.False(t, model.Subscriptions == nil, "no match is an empty list, not null")
}

func TestUnitServicehookSubscriptions_AReleasePublisherIsListedFromTheReleaseHost(t *testing.T) {
	f := servicehookPublisherNewHooksFixture(t, true)
	enabled := servicehooks.SubscriptionStatusValues.Enabled
	f.release.EXPECT().ListSubscriptions(gomock.Any(), gomock.Any()).Return(&[]servicehooks.Subscription{
		servicehookPublisherSubscriptionWith(servicehookPublisherSubB, "rm", "webHooks", enabled, nil, nil),
	}, nil)

	var model subscriptionsDataModel
	resp := servicehookPublisherReadDataSource(t, &servicehookSubscriptionsDataSource{client: f.client}, map[string]attr.Value{"publisher_id": types.StringValue("rm")}, &model)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, model.Subscriptions, 1)
}

func TestUnitServicehookSubscriptions_StatusAndInputFiltersApplyToWhatTheServiceReturns(t *testing.T) {
	f := servicehookPublisherNewHooksFixture(t, false)
	enabled, disabled := servicehooks.SubscriptionStatusValues.Enabled, servicehooks.SubscriptionStatusValues.DisabledByUser
	listing := &[]servicehooks.Subscription{
		servicehookPublisherSubscriptionWith(servicehookPublisherSubA, "tfs", "webHooks", enabled, map[string]string{"projectId": "p1", "branch": "main"}, map[string]string{"url": "https://a.example"}),
		servicehookPublisherSubscriptionWith(servicehookPublisherSubB, "tfs", "webHooks", disabled, map[string]string{"projectId": "p1"}, map[string]string{"url": "https://b.example"}),
		servicehookPublisherSubscriptionWith(servicehookPublisherSubC, "tfs", "webHooks", enabled, map[string]string{"projectId": "p2"}, map[string]string{"url": "https://c.example"}),
	}
	ids := func(m subscriptionsDataModel) []string {
		var out []string
		for _, s := range m.Subscriptions {
			out = append(out, s.ID.ValueString())
		}
		return out
	}
	run := func(t *testing.T, values map[string]attr.Value) []string {
		f.org.EXPECT().ListSubscriptions(gomock.Any(), gomock.Any()).Return(listing, nil)
		var model subscriptionsDataModel
		resp := servicehookPublisherReadDataSource(t, &servicehookSubscriptionsDataSource{client: f.client}, values, &model)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		return ids(model)
	}

	t.Run("status", func(t *testing.T) {
		assert.Equal(t, []string{servicehookPublisherSubB}, run(t, map[string]attr.Value{"status": types.StringValue("disabledByUser")}))
	})
	t.Run("publisher input", func(t *testing.T) {
		assert.Equal(t, []string{servicehookPublisherSubA, servicehookPublisherSubB}, run(t, map[string]attr.Value{"publisher_inputs": servicehookConsumerAction09Map(map[string]string{"projectId": "p1"})}))
	})
	t.Run("every publisher input must match", func(t *testing.T) {
		assert.Equal(t, []string{servicehookPublisherSubA}, run(t, map[string]attr.Value{"publisher_inputs": servicehookConsumerAction09Map(map[string]string{"projectId": "p1", "branch": "main"})}))
	})
	t.Run("consumer input", func(t *testing.T) {
		assert.Equal(t, []string{servicehookPublisherSubC}, run(t, map[string]attr.Value{"consumer_inputs": servicehookConsumerAction09Map(map[string]string{"url": "https://c.example"})}))
	})
	t.Run("an input a subscription lacks does not match", func(t *testing.T) {
		assert.Empty(t, run(t, map[string]attr.Value{"consumer_inputs": servicehookConsumerAction09Map(map[string]string{"nope": "x"})}))
	})
	t.Run("filters combine", func(t *testing.T) {
		assert.Equal(t, []string{servicehookPublisherSubA}, run(t, map[string]attr.Value{
			"status": types.StringValue("enabled"), "publisher_inputs": servicehookConsumerAction09Map(map[string]string{"projectId": "p1"}),
		}))
	})
}

func TestUnitServicehookSubscriptions_ListErrorIsReturned(t *testing.T) {
	f := servicehookPublisherNewHooksFixture(t, true)
	f.org.EXPECT().ListSubscriptions(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))

	var model subscriptionsDataModel
	resp := servicehookPublisherReadDataSource(t, &servicehookSubscriptionsDataSource{client: f.client}, nil, &model)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "503 unavailable")
}

func TestUnitServicehookSubscriptions_AReleaseHostErrorIsReturned(t *testing.T) {
	f := servicehookPublisherNewHooksFixture(t, true)
	f.org.EXPECT().ListSubscriptions(gomock.Any(), gomock.Any()).Return(&[]servicehooks.Subscription{}, nil)
	f.release.EXPECT().ListSubscriptions(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	var model subscriptionsDataModel
	resp := servicehookPublisherReadDataSource(t, &servicehookSubscriptionsDataSource{client: f.client}, nil, &model)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "release host")
}

func TestUnitServicehookSubscriptions_TheFilterIDDependsOnTheFilters(t *testing.T) {
	a := subscriptionsFilterID(subscriptionsDataModel{PublisherID: types.StringValue("tfs")}, nil, nil)
	b := subscriptionsFilterID(subscriptionsDataModel{PublisherID: types.StringValue("rm")}, nil, nil)
	c := subscriptionsFilterID(subscriptionsDataModel{PublisherID: types.StringValue("tfs")}, map[string]string{"k": "v"}, nil)
	assert.NotEqual(t, a, b)
	assert.NotEqual(t, a, c)
	assert.Equal(t, a, subscriptionsFilterID(subscriptionsDataModel{PublisherID: types.StringValue("tfs")}, nil, nil))
}

func TestUnitServicehookSubscriptions_WithoutAClientTheReadFails(t *testing.T) {
	var resp datasource.ReadResponse
	(&servicehookSubscriptionsDataSource{}).Read(context.Background(), datasource.ReadRequest{}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Client not configured", resp.Diagnostics.Errors()[0].Summary())
}

func TestUnitServicehookSubscriptions_Configure(t *testing.T) {
	d := NewServicehookSubscriptionsDataSource().(*servicehookSubscriptionsDataSource)
	var resp datasource.ConfigureResponse
	d.Configure(context.Background(), datasource.ConfigureRequest{}, &resp)
	assert.False(t, resp.Diagnostics.HasError())
	d.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: "wrong"}, &resp)
	assert.True(t, resp.Diagnostics.HasError())
	resp = datasource.ConfigureResponse{}
	d.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: &client.AggregatedClient{}}, &resp)
	assert.False(t, resp.Diagnostics.HasError())
	assert.NotNil(t, d.client)
}
