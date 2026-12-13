package notification

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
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
	UserID         types.String `tfsdk:"user_id"`
	OptedOut       types.Bool   `tfsdk:"opted_out"`
}

func (d *notificationSubscriptionUserSettingsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_subscription_user_settings"
}

func (d *notificationSubscriptionUserSettingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads whether a user is opted out of a shared (team or default) notification subscription.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The `<subscription_id>/<user_id>` pair.",
			},
			"subscription_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the shared subscription.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"user_id": schema.StringAttribute{
				Required:    true,
				Description: "The identity id (a GUID) of the user.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"opted_out": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the user is opted out of the subscription.",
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
	userID, err := uuid.Parse(config.UserID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid user_id", err.Error())
		return
	}
	sub, err := notificationUserSettingsFind(ctx, d.client, subscriptionID, userID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading notification subscription user settings", err.Error())
		return
	}
	if sub == nil {
		resp.Diagnostics.AddError("Subscription not found for the user",
			fmt.Sprintf("the subscription list of user %s holds no subscription %q", userID, subscriptionID))
		return
	}
	if sub.UserSettings == nil || sub.UserSettings.OptedOut == nil {
		resp.Diagnostics.AddError("Subscription has no user settings",
			fmt.Sprintf("subscription %q returned no userSettings: only shared subscriptions that can be opted out of carry them", subscriptionID))
		return
	}

	state := notificationSubscriptionUserSettingsDataModel{
		ID:             types.StringValue(notificationUserSettingsBuildID(subscriptionID, userID.String())),
		SubscriptionID: config.SubscriptionID,
		UserID:         types.StringValue(userID.String()),
		OptedOut:       types.BoolValue(*sub.UserSettings.OptedOut),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
