package notification

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &notificationEventTypeDataSource{}
	_ datasource.DataSourceWithConfigure = &notificationEventTypeDataSource{}
)

// notificationEventTypeDataSource implements the betterado_notification_event_type data source.
type notificationEventTypeDataSource struct {
	client *client.AggregatedClient
}

// NewNotificationEventTypeDataSource returns the framework data source for
// betterado_notification_event_type.
func NewNotificationEventTypeDataSource() datasource.DataSource {
	return &notificationEventTypeDataSource{}
}

// Metadata sets the data source type name.
func (d *notificationEventTypeDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_event_type"
}

// Schema defines the data source schema.
func (d *notificationEventTypeDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the metadata of one Azure DevOps notification event type: its category, publisher, roles, supported scopes and the fields, operators and values available to subscription filters.",
		Attributes:  notificationEventTypeAttributes(),
	}
}

// Configure injects the provider client.
func (d *notificationEventTypeDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

// Read fetches the event type from the notification API. An unknown event type
// is an error: a data source cannot be satisfied by an object that is not there.
func (d *notificationEventTypeDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "the notification client is not configured")
		return
	}

	var config notificationEventTypeModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	eventType := config.EventType.ValueString()
	et, err := d.client.NotificationClient.GetEventType(d.client.Ctx, notificationapi.GetEventTypeArgs{EventType: &eventType})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Notification event type not found",
				fmt.Sprintf("Event type %q does not exist: %s", eventType, err))
			return
		}
		resp.Diagnostics.AddError("Error reading notification event type", fmt.Sprintf("event type %q: %s", eventType, err))
		return
	}
	if et == nil {
		resp.Diagnostics.AddError("Error reading notification event type",
			fmt.Sprintf("the service returned no body for event type %q", eventType))
		return
	}

	state := flattenNotificationEventType(eventType, et)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
