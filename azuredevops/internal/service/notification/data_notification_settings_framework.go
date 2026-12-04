package notification

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = &notificationSettingsDataSource{}
	_ datasource.DataSourceWithConfigure = &notificationSettingsDataSource{}
)

// notificationSettingsDataSource implements the betterado_notification_settings data source.
type notificationSettingsDataSource struct {
	client *client.AggregatedClient
}

// NewNotificationSettingsDataSource returns the framework data source for
// betterado_notification_settings.
func NewNotificationSettingsDataSource() datasource.DataSource {
	return &notificationSettingsDataSource{}
}

func (d *notificationSettingsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_settings"
}

func (d *notificationSettingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the organisation-wide Azure DevOps notification settings.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Always `" + notificationSettingsID + "`: the settings are a singleton.",
			},
			"default_group_delivery_preference": schema.StringAttribute{
				Computed:    true,
				Description: "How notifications of a group subscription are delivered: `eachMember` or `noDelivery`.",
			},
		},
	}
}

func (d *notificationSettingsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *notificationSettingsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "NotificationClient is nil; cannot read.")
		return
	}
	settings, err := d.client.NotificationClient.GetSettings(d.client.Ctx, notificationapi.GetSettingsArgs{})
	if err != nil {
		resp.Diagnostics.AddError("Error reading notification settings", err.Error())
		return
	}
	state, diags := notificationSettingsFlatten(settings)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
