//go:build all || servicehook

package servicehook

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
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

const (
	notifSubscriptionID = "7a1b3a52-6d7e-4f3a-9b1c-0a1b2c3d4e5f"
	notifEventID        = "0c1d2e3f-4a5b-4c6d-8e7f-a1b2c3d4e5f6"
	notifSubscriberID   = "5e6f7a8b-9c0d-4e1f-a2b3-c4d5e6f70809"
)

type notificationFixture struct {
	org     *azdosdkmocks.MockServicehooksClient
	release *azdosdkmocks.MockServicehooksClient
	c       *client.AggregatedClient
}

func newNotificationFixture(t *testing.T) notificationFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	org := azdosdkmocks.NewMockServicehooksClient(ctrl)
	release := azdosdkmocks.NewMockServicehooksClient(ctrl)
	return notificationFixture{
		org: org, release: release,
		c: &client.AggregatedClient{ServiceHooksClient: org, ServiceHooksReleaseClient: release, Ctx: context.Background()},
	}
}

// notificationRead runs Read of a data source against a configuration whose
// attributes are the given values (everything else null).
func notificationRead(t *testing.T, d datasource.DataSource, values map[string]attr.Value) *datasource.ReadResponse {
	t.Helper()
	var sch datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)

	objType := sch.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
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
	config := tfsdk.Config{Schema: sch.Schema, Raw: tftypes.NewValue(objType, raw)}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(objType, nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	return resp
}

func notificationStateValue(t *testing.T, resp *datasource.ReadResponse, p path.Path, target any) {
	t.Helper()
	require.False(t, resp.State.GetAttribute(context.Background(), p, target).HasError())
}

func notificationTestMap(t *testing.T, m types.Map) map[string]string {
	t.Helper()
	out, diags := stringMapFrom(context.Background(), m)
	require.False(t, diags.HasError(), "%v", diags)
	return out
}

func notificationNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("subscription not found")}
}

func apiNotification(id int, result servicehooks.NotificationResult) servicehooks.Notification {
	subID := uuid.MustParse(notifSubscriptionID)
	eventID := uuid.MustParse(notifEventID)
	subscriberID := uuid.MustParse(notifSubscriberID)
	status := servicehooks.NotificationStatusValues.Completed
	created := azuredevops.Time{Time: time.Date(2026, 12, 4, 10, 30, 0, 0, time.UTC)}
	modified := azuredevops.Time{Time: time.Date(2026, 12, 4, 10, 30, 5, 0, time.UTC)}
	return servicehooks.Notification{
		Id: &id, SubscriptionId: &subID, EventId: &eventID, SubscriberId: &subscriberID,
		Status: &status, Result: &result, CreatedDate: &created, ModifiedDate: &modified,
	}
}

func apiNotificationWithDetails(id int) servicehooks.Notification {
	n := apiNotification(id, servicehooks.NotificationResultValues.Failed)
	queued := azuredevops.Time{Time: time.Date(2026, 12, 4, 10, 30, 1, 0, time.UTC)}
	attempts, duration := 1, 0.25
	n.Details = &servicehooks.NotificationDetails{
		ConsumerId: converter.String("webHooks"), ConsumerActionId: converter.String("httpRequest"),
		PublisherId: converter.String("tfs"), EventType: converter.String("workitem.created"),
		Event:        &servicehooks.Event{Message: &servicehooks.FormattedEventMessage{Text: converter.String("Bug #1 created")}},
		QueuedDate:   &queued,
		ErrorMessage: converter.String("405 Method Not Allowed"), ErrorDetail: converter.String("detail"),
		Request: converter.String("POST /"), Response: converter.String("<html/>"),
		RequestAttempts: &attempts, RequestDuration: &duration,
		PublisherInputs: &map[string]string{"projectId": "p"},
		ConsumerInputs:  &map[string]string{"url": "https://example.com/hook"},
	}
	return n
}

func TestUnitServicehookNotificationsDataSource_Schema(t *testing.T) {
	d := NewServicehookNotificationsDataSource()
	var sch datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError())
	assert.False(t, sch.Schema.ValidateImplementation(context.Background()).HasError())

	assert.True(t, sch.Schema.Attributes["subscription_id"].IsRequired())
	for _, name := range []string{"max_results", "status", "result"} {
		assert.True(t, sch.Schema.Attributes[name].IsOptional(), name)
	}
	assert.True(t, sch.Schema.Attributes["notifications"].IsComputed())
	for name, a := range sch.Schema.Attributes {
		assert.NotEmpty(t, a.GetDescription(), "attribute %q needs a description", name)
	}
	var meta datasource.MetadataResponse
	d.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_servicehook_notifications", meta.TypeName)
}

func TestUnitServicehookNotificationsDataSource_Read_PassesTheFiltersAndKeepsTheServiceOrder(t *testing.T) {
	f := newNotificationFixture(t)
	f.org.EXPECT().GetNotifications(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.GetNotificationsArgs) (*[]servicehooks.Notification, error) {
			assert.Equal(t, notifSubscriptionID, args.SubscriptionId.String())
			assert.Equal(t, 5, *args.MaxResults)
			assert.Equal(t, servicehooks.NotificationStatusValues.Completed, *args.Status)
			assert.Equal(t, servicehooks.NotificationResultValues.Failed, *args.Result)
			return &[]servicehooks.Notification{apiNotificationWithDetails(7), apiNotification(3, servicehooks.NotificationResultValues.Failed)}, nil
		},
	)
	d := &servicehookNotificationsDataSource{client: f.c}
	resp := notificationRead(t, d, map[string]attr.Value{
		"subscription_id": types.StringValue(notifSubscriptionID), "max_results": types.Int64Value(5),
		"status": types.StringValue("completed"), "result": types.StringValue("failed"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var id string
	notificationStateValue(t, resp, path.Root("id"), &id)
	assert.Equal(t, notifSubscriptionID, id)
	var got []notificationModel
	notificationStateValue(t, resp, path.Root("notifications"), &got)
	require.Len(t, got, 2)
	assert.EqualValues(t, 7, got[0].NotificationID.ValueInt64())
	assert.EqualValues(t, 3, got[1].NotificationID.ValueInt64())
	assert.Equal(t, "failed", got[0].Result.ValueString())
	assert.Equal(t, "completed", got[0].Status.ValueString())
	assert.Equal(t, notifEventID, got[0].EventID.ValueString())
	assert.Equal(t, "2026-12-04T10:30:00Z", got[0].CreatedDate.ValueString())
	require.NotNil(t, got[0].Details)
	assert.Equal(t, "405 Method Not Allowed", got[0].Details.ErrorMessage.ValueString())
	assert.Equal(t, "Bug #1 created", got[0].Details.EventMessage.ValueString())
	assert.EqualValues(t, 1, got[0].Details.RequestAttempts.ValueInt64())
	assert.InDelta(t, 0.25, got[0].Details.RequestDuration.ValueFloat64(), 0.0001)
	assert.Nil(t, got[1].Details, "a notification without details has none")
}

func TestUnitServicehookNotificationsDataSource_Read_NoFiltersSendsNone(t *testing.T) {
	f := newNotificationFixture(t)
	f.org.EXPECT().GetNotifications(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.GetNotificationsArgs) (*[]servicehooks.Notification, error) {
			assert.Nil(t, args.MaxResults)
			assert.Nil(t, args.Status)
			assert.Nil(t, args.Result)
			return &[]servicehooks.Notification{}, nil
		},
	)
	resp := notificationRead(t, &servicehookNotificationsDataSource{client: f.c}, map[string]attr.Value{"subscription_id": types.StringValue(notifSubscriptionID)})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got []notificationModel
	notificationStateValue(t, resp, path.Root("notifications"), &got)
	assert.NotNil(t, got, "no notifications is an empty list, not null")
	assert.Empty(t, got)
}

func TestUnitServicehookNotificationsDataSource_Read_Hosts(t *testing.T) {
	cfg := map[string]attr.Value{"subscription_id": types.StringValue(notifSubscriptionID)}

	t.Run("a subscription the organisation host does not know is read from the release host", func(t *testing.T) {
		f := newNotificationFixture(t)
		f.org.EXPECT().GetNotifications(gomock.Any(), gomock.Any()).Return(nil, notificationNotFound())
		f.release.EXPECT().GetNotifications(gomock.Any(), gomock.Any()).Return(
			&[]servicehooks.Notification{apiNotification(1, servicehooks.NotificationResultValues.Succeeded)}, nil,
		)
		resp := notificationRead(t, &servicehookNotificationsDataSource{client: f.c}, cfg)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got []notificationModel
		notificationStateValue(t, resp, path.Root("notifications"), &got)
		require.Len(t, got, 1)
	})

	t.Run("not found on both hosts is a clear error", func(t *testing.T) {
		f := newNotificationFixture(t)
		f.org.EXPECT().GetNotifications(gomock.Any(), gomock.Any()).Return(nil, notificationNotFound())
		f.release.EXPECT().GetNotifications(gomock.Any(), gomock.Any()).Return(nil, notificationNotFound())
		resp := notificationRead(t, &servicehookNotificationsDataSource{client: f.c}, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Subscription not found", resp.Diagnostics.Errors()[0].Summary())
	})

	t.Run("another error is returned and the release host is not asked", func(t *testing.T) {
		f := newNotificationFixture(t)
		f.org.EXPECT().GetNotifications(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))
		resp := notificationRead(t, &servicehookNotificationsDataSource{client: f.c}, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Read error", resp.Diagnostics.Errors()[0].Summary())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "503 unavailable")
	})
}

func TestUnitServicehookNotificationsDataSource_WithoutAClientReadFails(t *testing.T) {
	resp := notificationRead(t, NewServicehookNotificationsDataSource(), map[string]attr.Value{"subscription_id": types.StringValue(notifSubscriptionID)})
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Client not configured", resp.Diagnostics.Errors()[0].Summary())
}

func TestUnitServicehookNotificationDataSource_Schema(t *testing.T) {
	d := NewServicehookNotificationDataSource()
	var sch datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError())
	assert.False(t, sch.Schema.ValidateImplementation(context.Background()).HasError())

	assert.True(t, sch.Schema.Attributes["subscription_id"].IsRequired())
	assert.True(t, sch.Schema.Attributes["notification_id"].IsRequired())
	for name, a := range sch.Schema.Attributes {
		assert.NotEmpty(t, a.GetDescription(), "attribute %q needs a description", name)
		if name != "subscription_id" && name != "notification_id" {
			assert.True(t, a.IsComputed() && !a.IsOptional(), "%s is computed only", name)
		}
	}
	var meta datasource.MetadataResponse
	d.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_servicehook_notification", meta.TypeName)
}

func TestUnitServicehookNotificationDataSource_Read(t *testing.T) {
	cfg := map[string]attr.Value{"subscription_id": types.StringValue(notifSubscriptionID), "notification_id": types.Int64Value(7)}

	t.Run("reads every field and the details", func(t *testing.T) {
		f := newNotificationFixture(t)
		f.org.EXPECT().GetNotification(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args servicehooks.GetNotificationArgs) (*servicehooks.Notification, error) {
				assert.Equal(t, notifSubscriptionID, args.SubscriptionId.String())
				assert.Equal(t, 7, *args.NotificationId)
				n := apiNotificationWithDetails(7)
				return &n, nil
			},
		)
		resp := notificationRead(t, &servicehookNotificationDataSource{client: f.c}, cfg)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		var got notificationDataModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, notifSubscriptionID+"/7", got.ID)
		assert.EqualValues(t, 7, got.NotificationID.ValueInt64())
		assert.Equal(t, notifSubscriptionID, got.SubscriptionID.ValueString())
		assert.Equal(t, notifSubscriberID, got.SubscriberID.ValueString())
		assert.Equal(t, "failed", got.Result.ValueString())
		assert.Equal(t, "2026-12-04T10:30:05Z", got.ModifiedDate.ValueString())
		require.NotNil(t, got.Details)
		assert.Equal(t, "webHooks", got.Details.ConsumerID.ValueString())
		assert.Equal(t, "2026-12-04T10:30:01Z", got.Details.QueuedDate.ValueString())
		assert.True(t, got.Details.DequeuedDate.IsNull())
		assert.Equal(t, "<html/>", got.Details.Response.ValueString())
		assert.Equal(t, "p", notificationTestMap(t, got.Details.PublisherInputs)["projectId"])
	})

	t.Run("a record without details leaves them null", func(t *testing.T) {
		f := newNotificationFixture(t)
		n := apiNotification(7, servicehooks.NotificationResultValues.Pending)
		f.org.EXPECT().GetNotification(gomock.Any(), gomock.Any()).Return(&n, nil)
		resp := notificationRead(t, &servicehookNotificationDataSource{client: f.c}, cfg)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got notificationDataModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Nil(t, got.Details)
	})

	t.Run("the release host is asked when the organisation host does not know the subscription", func(t *testing.T) {
		f := newNotificationFixture(t)
		n := apiNotification(7, servicehooks.NotificationResultValues.Succeeded)
		f.org.EXPECT().GetNotification(gomock.Any(), gomock.Any()).Return(nil, notificationNotFound())
		f.release.EXPECT().GetNotification(gomock.Any(), gomock.Any()).Return(&n, nil)
		resp := notificationRead(t, &servicehookNotificationDataSource{client: f.c}, cfg)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})

	t.Run("not found on both hosts is an error", func(t *testing.T) {
		f := newNotificationFixture(t)
		f.org.EXPECT().GetNotification(gomock.Any(), gomock.Any()).Return(nil, notificationNotFound())
		f.release.EXPECT().GetNotification(gomock.Any(), gomock.Any()).Return(nil, notificationNotFound())
		resp := notificationRead(t, &servicehookNotificationDataSource{client: f.c}, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Notification not found", resp.Diagnostics.Errors()[0].Summary())
	})

	t.Run("another error is returned", func(t *testing.T) {
		f := newNotificationFixture(t)
		f.org.EXPECT().GetNotification(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp := notificationRead(t, &servicehookNotificationDataSource{client: f.c}, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	})

	t.Run("an empty answer is an error, not a blank record", func(t *testing.T) {
		f := newNotificationFixture(t)
		f.org.EXPECT().GetNotification(gomock.Any(), gomock.Any()).Return(nil, nil)
		resp := notificationRead(t, &servicehookNotificationDataSource{client: f.c}, cfg)
		require.True(t, resp.Diagnostics.HasError())
	})

	t.Run("without a client", func(t *testing.T) {
		resp := notificationRead(t, NewServicehookNotificationDataSource(), cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Client not configured", resp.Diagnostics.Errors()[0].Summary())
	})
}

// Observed on the live service for a webhook subscription with basic authentication and a custom header:
// the notification's request log shows the Authorization and custom header values as `********` and its
// consumerInputs show basicAuthPassword as `********`, but httpHeaders and the url, which the service does not
// class as confidential (a Slack, Teams or Zapier webhook URL is a credential and is one of them), come back in
// clear text. So the delivery's request and consumer inputs can carry a secret, and no notification data
// source returns either of them.
func TestUnitServicehookNotificationDataSources_ReturnNoRequestAndNoConsumerInputs(t *testing.T) {
	ctx := context.Background()
	for name, d := range map[string]datasource.DataSource{
		"betterado_servicehook_notification":          NewServicehookNotificationDataSource(),
		"betterado_servicehook_notifications":         NewServicehookNotificationsDataSource(),
		"betterado_servicehook_notifications_summary": NewServicehookNotificationsSummaryDataSource(),
	} {
		var sch datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &sch)
		require.False(t, sch.Diagnostics.HasError(), name)
		for path, a := range servicehookNotificationDetailsAttributesOf(sch.Schema.Attributes) {
			assert.NotEqual(t, "request", path, "%s", name)
			assert.NotEqual(t, "consumer_inputs", path, "%s", name)
			assert.False(t, a.IsSensitive(), "%s: %s would be a secret returned by a data source", name, path)
		}
	}
	var details notificationDetailsModel
	_, hasRequest := reflect.TypeOf(details).FieldByName("Request")
	_, hasConsumerInputs := reflect.TypeOf(details).FieldByName("ConsumerInputs")
	assert.False(t, hasRequest)
	assert.False(t, hasConsumerInputs)
}

// servicehookNotificationDetailsAttributesOf returns the attributes of every `details` object found in
// attrs or in a nested list of notifications, keyed by their name.
func servicehookNotificationDetailsAttributesOf(attrs map[string]schema.Attribute) map[string]schema.Attribute {
	found := map[string]schema.Attribute{}
	var walk func(map[string]schema.Attribute, bool)
	walk = func(in map[string]schema.Attribute, inDetails bool) {
		for name, a := range in {
			if inDetails {
				found[name] = a
			}
			switch n := a.(type) {
			case schema.SingleNestedAttribute:
				walk(n.Attributes, inDetails || name == "details")
			case schema.ListNestedAttribute:
				walk(n.NestedObject.Attributes, inDetails)
			case schema.SetNestedAttribute:
				walk(n.NestedObject.Attributes, inDetails)
			}
		}
	}
	walk(attrs, false)
	return found
}
