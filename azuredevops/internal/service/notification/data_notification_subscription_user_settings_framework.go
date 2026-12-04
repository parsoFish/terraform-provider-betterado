package notification

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = &notificationSubscriptionUserSettingsDataSource{}
	_ datasource.DataSourceWithConfigure = &notificationSubscriptionUserSettingsDataSource{}
)

// notificationSubscriptionUserSettingsDataSource implements the
// betterado_notification_subscription_user_settings data source.
type notificationSubscriptionUserSettingsDataSource struct {
	client *client.AggregatedClient
}

// NewNotificationSubscriptionUserSettingsDataSource returns the framework data source
// for betterado_notification_subscription_user_settings.
func NewNotificationSubscriptionUserSettingsDataSource() datasource.DataSource {
	return &notificationSubscriptionUserSettingsDataSource{}
}

// notificationSubscriptionUserSettingsDataModel is the data source state model.
type notificationSubscriptionUserSettingsDataModel struct {
	ID             types.String `tfsdk:"id"`
	SubscriptionID types.String `tfsdk:"subscription_id"`
	OptedOut       types.Bool   `tfsdk:"opted_out"`
}

func (d *notificationSubscriptionUserSettingsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_subscription_user_settings"
}

func (d *notificationSubscriptionUserSettingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads whether the authenticated identity is opted out of a shared (team or default) " +
			"notification subscription. The service serves these settings only for the caller.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The id of the subscription.",
			},
			"subscription_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the shared subscription.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"opted_out": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the authenticated identity is opted out of the subscription.",
			},
		},
	}
}

func (d *notificationSubscriptionUserSettingsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *notificationSubscriptionUserSettingsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config notificationSubscriptionUserSettingsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "NotificationClient is nil; cannot read.")
		return
	}

	subscriptionID := config.SubscriptionID.ValueString()
	sub, err := d.client.NotificationClient.GetSubscription(d.client.Ctx, notificationapi.GetSubscriptionArgs{
		SubscriptionId: &subscriptionID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading notification subscription", err.Error())
		return
	}
	if sub == nil || sub.UserSettings == nil || sub.UserSettings.OptedOut == nil {
		resp.Diagnostics.AddError("Subscription has no user settings",
			fmt.Sprintf("subscription %q returned no userSettings: only shared subscriptions that can be opted out of carry them", subscriptionID))
		return
	}

	state := notificationSubscriptionUserSettingsDataModel{
		ID:             types.StringValue(subscriptionID),
		SubscriptionID: config.SubscriptionID,
		OptedOut:       types.BoolValue(*sub.UserSettings.OptedOut),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
