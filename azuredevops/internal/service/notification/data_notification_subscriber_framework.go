package notification

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = &notificationSubscriberDataSource{}
	_ datasource.DataSourceWithConfigure = &notificationSubscriberDataSource{}
)

// notificationSubscriberDataSource implements the betterado_notification_subscriber data source.
type notificationSubscriberDataSource struct {
	client *client.AggregatedClient
}

// NewNotificationSubscriberDataSource returns a new framework data source for betterado_notification_subscriber.
func NewNotificationSubscriberDataSource() datasource.DataSource {
	return &notificationSubscriberDataSource{}
}

func (d *notificationSubscriberDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_subscriber"
}

func (d *notificationSubscriberDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the notification delivery settings of an Azure DevOps user or group.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The subscriber id (the same value as `subscriber_id`).",
			},
			"subscriber_id": schema.StringAttribute{
				Required:    true,
				Description: "The id (GUID) of the user or group (team).",
				Validators: []validator.String{
					stringvalidator.RegexMatches(notificationSubscriberUUIDRegexp, "must be a GUID"),
				},
			},
			"delivery_preference": schema.StringAttribute{
				Computed:    true,
				Description: "How the subscriber is notified by default.",
			},
			"preferred_email_address": schema.StringAttribute{
				Computed:    true,
				Description: "The preferred email address of the subscriber; null when none is set.",
			},
			"flags": schema.StringAttribute{
				Computed:    true,
				Description: "Capabilities of the subscriber, a comma separated list such as `deliveryPreferencesEditable, isUser`.",
			},
		},
	}
}

func (d *notificationSubscriberDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *notificationSubscriberDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "the notification client is nil")
		return
	}
	var config notificationSubscriberModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := config.SubscriberID.ValueString()
	subscriber, err := notificationSubscriberGet(ctx, d.client, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading notification subscriber", fmt.Sprintf("subscriber %s: %s", id, err))
		return
	}
	state := notificationSubscriberFlatten(subscriber, id, notificationSubscriberModel{})
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
