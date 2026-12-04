package servicehook

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// notificationDetailsModel is the delivery detail of one notification: what
// was sent to the consumer, what came back and how long it took.
type notificationDetailsModel struct {
	ConsumerID           types.String  `tfsdk:"consumer_id"`
	ConsumerActionID     types.String  `tfsdk:"consumer_action_id"`
	PublisherID          types.String  `tfsdk:"publisher_id"`
	EventType            types.String  `tfsdk:"event_type"`
	EventMessage         types.String  `tfsdk:"event_message"`
	EventDetailedMessage types.String  `tfsdk:"event_detailed_message"`
	QueuedDate           types.String  `tfsdk:"queued_date"`
	DequeuedDate         types.String  `tfsdk:"dequeued_date"`
	ProcessedDate        types.String  `tfsdk:"processed_date"`
	CompletedDate        types.String  `tfsdk:"completed_date"`
	RequestAttempts      types.Int64   `tfsdk:"request_attempts"`
	RequestDuration      types.Float64 `tfsdk:"request_duration"`
	ErrorMessage         types.String  `tfsdk:"error_message"`
	ErrorDetail          types.String  `tfsdk:"error_detail"`
	Request              types.String  `tfsdk:"request"`
	Response             types.String  `tfsdk:"response"`
	PublisherInputs      types.Map     `tfsdk:"publisher_inputs"`
	ConsumerInputs       types.Map     `tfsdk:"consumer_inputs"`
}

// notificationModel is one notification (delivery record) of a subscription.
type notificationModel struct {
	NotificationID types.Int64               `tfsdk:"notification_id"`
	SubscriptionID types.String              `tfsdk:"subscription_id"`
	EventID        types.String              `tfsdk:"event_id"`
	SubscriberID   types.String              `tfsdk:"subscriber_id"`
	Status         types.String              `tfsdk:"status"`
	Result         types.String              `tfsdk:"result"`
	CreatedDate    types.String              `tfsdk:"created_date"`
	ModifiedDate   types.String              `tfsdk:"modified_date"`
	Details        *notificationDetailsModel `tfsdk:"details"`
}

// Values of the notification status and result filters.
var (
	notificationStatuses = []string{
		string(servicehooks.NotificationStatusValues.Queued),
		string(servicehooks.NotificationStatusValues.Processing),
		string(servicehooks.NotificationStatusValues.RequestInProgress),
		string(servicehooks.NotificationStatusValues.Completed),
	}
	notificationResults = []string{
		string(servicehooks.NotificationResultValues.Pending),
		string(servicehooks.NotificationResultValues.Succeeded),
		string(servicehooks.NotificationResultValues.Failed),
		string(servicehooks.NotificationResultValues.Filtered),
	}
)

func notificationComputedString(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: description}
}

// notificationDetailsAttributes is the schema of the details of a notification.
func notificationDetailsAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"consumer_id":            notificationComputedString("The consumer the notification was sent to."),
		"consumer_action_id":     notificationComputedString("The action of the consumer."),
		"publisher_id":           notificationComputedString("The publisher that raised the event."),
		"event_type":             notificationComputedString("The type of the event."),
		"event_message":          notificationComputedString("The text of the event's message."),
		"event_detailed_message": notificationComputedString("The text of the event's detailed message."),
		"queued_date":            notificationComputedString("When the notification was queued (RFC 3339)."),
		"dequeued_date":          notificationComputedString("When the notification was dequeued for processing (RFC 3339)."),
		"processed_date":         notificationComputedString("When the notification finished processing, just before the request was sent to the consumer (RFC 3339)."),
		"completed_date":         notificationComputedString("When the consumer's response was received (RFC 3339)."),
		"request_attempts": schema.Int64Attribute{
			Computed: true, Description: "The number of requests attempted to be sent to the consumer.",
		},
		"request_duration": schema.Float64Attribute{
			Computed: true, Description: "The duration of the request to the consumer, in seconds.",
		},
		"error_message": notificationComputedString("The error message of a failed delivery."),
		"error_detail":  notificationComputedString("The error detail of a failed delivery."),
		"request": schema.StringAttribute{
			Computed: true, Sensitive: true,
			Description: "The request that was sent to the consumer. It can carry the credentials of the consumer's inputs, so it is sensitive.",
		},
		"response": notificationComputedString("The response of the consumer."),
		"publisher_inputs": schema.MapAttribute{
			Computed: true, ElementType: types.StringType, Description: "The publisher inputs the subscription had when the notification was created.",
		},
		"consumer_inputs": schema.MapAttribute{
			Computed: true, ElementType: types.StringType, Sensitive: true,
			Description: "The consumer inputs the subscription had when the notification was created.",
		},
	}
}

// notificationAttributes is the schema of one notification. The single
// notification data source makes subscription_id and notification_id its
// arguments; everywhere else all of it is computed.
func notificationAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"notification_id": schema.Int64Attribute{Computed: true, Description: "The notification ID."},
		"subscription_id": notificationComputedString("The ID of the subscription the notification belongs to."),
		"event_id":        notificationComputedString("The ID of the event that caused the notification."),
		"subscriber_id":   notificationComputedString("The ID of the identity that last touched the subscription."),
		"status":          notificationComputedString("The status of the notification: " + notificationJoinQuoted(notificationStatuses) + "."),
		"result":          notificationComputedString("The result of the notification: " + notificationJoinQuoted(notificationResults) + "."),
		"created_date":    notificationComputedString("When the notification was created (RFC 3339)."),
		"modified_date":   notificationComputedString("When the notification was last modified (RFC 3339)."),
		"details": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "What was sent to the consumer and what came back. Empty when the service returns no details.",
			Attributes:  notificationDetailsAttributes(),
		},
	}
}

func notificationJoinQuoted(values []string) string {
	return "`" + strings.Join(values, "`, `") + "`"
}

// notificationTime formats a service timestamp as RFC 3339, or null when absent.
func notificationTime(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

func notificationUUID(id *uuid.UUID) types.String {
	if id == nil {
		return types.StringNull()
	}
	return types.StringValue(id.String())
}

func notificationString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func notificationMessageText(m *servicehooks.FormattedEventMessage) types.String {
	if m == nil {
		return types.StringNull()
	}
	return notificationString(m.Text)
}

// flattenNotification converts an API notification to its model.
func flattenNotification(ctx context.Context, n servicehooks.Notification) (notificationModel, diag.Diagnostics) {
	out := notificationModel{
		NotificationID: types.Int64Null(),
		SubscriptionID: notificationUUID(n.SubscriptionId),
		EventID:        notificationUUID(n.EventId),
		SubscriberID:   notificationUUID(n.SubscriberId),
		Status:         types.StringNull(),
		Result:         types.StringNull(),
		CreatedDate:    notificationTime(n.CreatedDate),
		ModifiedDate:   notificationTime(n.ModifiedDate),
	}
	if n.Id != nil {
		out.NotificationID = types.Int64Value(int64(*n.Id))
	}
	if n.Status != nil {
		out.Status = types.StringValue(string(*n.Status))
	}
	if n.Result != nil {
		out.Result = types.StringValue(string(*n.Result))
	}
	if n.Details == nil {
		return out, nil
	}

	d := n.Details
	var diags diag.Diagnostics
	details := &notificationDetailsModel{
		ConsumerID:       notificationString(d.ConsumerId),
		ConsumerActionID: notificationString(d.ConsumerActionId),
		PublisherID:      notificationString(d.PublisherId),
		EventType:        notificationString(d.EventType),
		QueuedDate:       notificationTime(d.QueuedDate),
		DequeuedDate:     notificationTime(d.DequeuedDate),
		ProcessedDate:    notificationTime(d.ProcessedDate),
		CompletedDate:    notificationTime(d.CompletedDate),
		RequestAttempts:  types.Int64Null(),
		RequestDuration:  types.Float64Null(),
		ErrorMessage:     notificationString(d.ErrorMessage),
		ErrorDetail:      notificationString(d.ErrorDetail),
		Request:          notificationString(d.Request),
		Response:         notificationString(d.Response),
	}
	if d.Event != nil {
		details.EventMessage = notificationMessageText(d.Event.Message)
		details.EventDetailedMessage = notificationMessageText(d.Event.DetailedMessage)
	} else {
		details.EventMessage = types.StringNull()
		details.EventDetailedMessage = types.StringNull()
	}
	if d.RequestAttempts != nil {
		details.RequestAttempts = types.Int64Value(int64(*d.RequestAttempts))
	}
	if d.RequestDuration != nil {
		details.RequestDuration = types.Float64Value(*d.RequestDuration)
	}
	var mapDiags diag.Diagnostics
	details.PublisherInputs, mapDiags = notificationInputMap(ctx, d.PublisherInputs)
	diags.Append(mapDiags...)
	details.ConsumerInputs, mapDiags = notificationInputMap(ctx, d.ConsumerInputs)
	diags.Append(mapDiags...)
	out.Details = details
	return out, diags
}

// notificationInputMap converts an API input map; absent gives null.
func notificationInputMap(ctx context.Context, m *map[string]string) (types.Map, diag.Diagnostics) {
	if m == nil {
		return types.MapNull(types.StringType), nil
	}
	return types.MapValueFrom(ctx, types.StringType, *m)
}

// flattenNotifications converts a list of API notifications, keeping the service's order.
func flattenNotifications(ctx context.Context, in []servicehooks.Notification) ([]notificationModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := make([]notificationModel, 0, len(in))
	for _, n := range in {
		m, d := flattenNotification(ctx, n)
		diags.Append(d...)
		out = append(out, m)
	}
	return out, diags
}

// onSubscriptionHosts runs a read against the organisation host and, when the
// subscription is not found there, against the release host: a subscription and
// its notifications live only on the host that serves its publisher. A subscription
// found on neither host reports the organisation host's 404.
func onSubscriptionHosts[T any](c *client.AggregatedClient, call func(servicehooks.Client) (T, error)) (T, error) {
	var zero T
	if c == nil || c.ServiceHooksClient == nil {
		return zero, fmt.Errorf("provider has no service hooks client")
	}
	result, err := call(c.ServiceHooksClient)
	if err == nil || !utils.ResponseWasNotFound(err) || c.ServiceHooksReleaseClient == nil {
		return result, err
	}
	releaseResult, releaseErr := call(c.ServiceHooksReleaseClient)
	if releaseErr != nil {
		if utils.ResponseWasNotFound(releaseErr) {
			return zero, err
		}
		return zero, releaseErr
	}
	return releaseResult, nil
}
