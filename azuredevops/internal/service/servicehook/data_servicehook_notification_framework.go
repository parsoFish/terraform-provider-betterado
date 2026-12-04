package servicehook

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*servicehookNotificationDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*servicehookNotificationDataSource)(nil)
)

// NewServicehookNotificationDataSource returns the framework data source for
// betterado_servicehook_notification.
func NewServicehookNotificationDataSource() datasource.DataSource {
	return &servicehookNotificationDataSource{}
}

// servicehookNotificationDataSource reads one delivery record of a subscription.
type servicehookNotificationDataSource struct {
	client *client.AggregatedClient
}

// notificationDataModel is the tfsdk model of betterado_servicehook_notification.
type notificationDataModel struct {
	ID string `tfsdk:"id"`
	notificationModel
}

func (d *servicehookNotificationDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servicehook_notification"
}

func (d *servicehookNotificationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := notificationAttributes()
	attrs["id"] = schema.StringAttribute{Computed: true, Description: "The subscription ID and the notification ID, joined by `/`."}
	attrs["subscription_id"] = schema.StringAttribute{
		Required:    true,
		Description: "The ID (a UUID) of the subscription the notification belongs to.",
		Validators: []validator.String{
			stringvalidator.RegexMatches(uuidRegexp, "subscription_id must be a valid UUID (e.g. 00000000-0000-0000-0000-000000000000)"),
		},
	}
	attrs["notification_id"] = schema.Int64Attribute{
		Required:    true,
		Description: "The notification ID, as listed by `betterado_servicehook_notifications`.",
		Validators:  []validator.Int64{int64validator.AtLeast(1)},
	}
	resp.Schema = schema.Schema{
		Description: "Reads one notification (delivery record) of a service hooks subscription: its status, result, timestamps and, when the service returns them, the request, response and error of the delivery. The provider asks the organisation host and, when the subscription is not found there, the release host.",
		Attributes:  attrs,
	}
}

func (d *servicehookNotificationDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *servicehookNotificationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_notification data source: provider client not configured")
		return
	}
	var subscription types.String
	var notification types.Int64
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("subscription_id"), &subscription)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("notification_id"), &notification)...)
	if resp.Diagnostics.HasError() {
		return
	}
	subscriptionID, err := uuid.Parse(subscription.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid subscription id", fmt.Sprintf("parsing %q: %s", subscription.ValueString(), err))
		return
	}
	notificationID := int(notification.ValueInt64())

	found, err := onSubscriptionHosts(d.client, func(hooks servicehooks.Client) (*servicehooks.Notification, error) {
		return hooks.GetNotification(d.client.Ctx, servicehooks.GetNotificationArgs{
			SubscriptionId: &subscriptionID,
			NotificationId: &notificationID,
		})
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Notification not found",
				fmt.Sprintf("no notification %d for service hooks subscription %s: %s", notificationID, subscriptionID, err))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading notification %d of subscription %s: %s", notificationID, subscriptionID, err))
		return
	}
	if found == nil {
		resp.Diagnostics.AddError("Notification not found", fmt.Sprintf("the service returned no notification %d for subscription %s", notificationID, subscriptionID))
		return
	}

	model, diags := flattenNotification(ctx, *found)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The arguments are what the configuration asked for, whatever form the service echoes them in.
	model.SubscriptionID = types.StringValue(subscriptionID.String())
	model.NotificationID = types.Int64Value(int64(notificationID))
	out := notificationDataModel{ID: fmt.Sprintf("%s/%d", subscriptionID, notificationID), notificationModel: model}
	resp.Diagnostics.Append(resp.State.Set(ctx, &out)...)
}
