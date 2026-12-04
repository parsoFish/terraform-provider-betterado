package servicehook

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*servicehookNotificationsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*servicehookNotificationsDataSource)(nil)
)

// NewServicehookNotificationsDataSource returns the framework data source for
// betterado_servicehook_notifications.
func NewServicehookNotificationsDataSource() datasource.DataSource {
	return &servicehookNotificationsDataSource{}
}

// servicehookNotificationsDataSource lists the delivery history of a subscription.
type servicehookNotificationsDataSource struct {
	client *client.AggregatedClient
}

// notificationsDataModel is the tfsdk model of betterado_servicehook_notifications.
type notificationsDataModel struct {
	ID             types.String        `tfsdk:"id"`
	SubscriptionID types.String        `tfsdk:"subscription_id"`
	MaxResults     types.Int64         `tfsdk:"max_results"`
	Status         types.String        `tfsdk:"status"`
	Result         types.String        `tfsdk:"result"`
	Notifications  []notificationModel `tfsdk:"notifications"`
}

func (d *servicehookNotificationsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servicehook_notifications"
}

func (d *servicehookNotificationsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the notifications (delivery history) of a service hooks subscription, newest first as the service returns them, optionally filtered by status and result. The provider asks the organisation host and, when the subscription is not found there, the release host.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The subscription ID."},
			"subscription_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID (a UUID) of the subscription.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(uuidRegexp, "subscription_id must be a valid UUID (e.g. 00000000-0000-0000-0000-000000000000)"),
				},
			},
			"max_results": schema.Int64Attribute{
				Optional:    true,
				Description: "The maximum number of notifications to return. The service returns 100 when it is unset.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"status": schema.StringAttribute{
				Optional:    true,
				Description: "Return only notifications with this status: " + notificationJoinQuoted(notificationStatuses) + ".",
				Validators:  []validator.String{stringvalidator.OneOf(notificationStatuses...)},
			},
			"result": schema.StringAttribute{
				Optional:    true,
				Description: "Return only notifications with this result: " + notificationJoinQuoted(notificationResults) + ".",
				Validators:  []validator.String{stringvalidator.OneOf(notificationResults...)},
			},
			"notifications": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The notifications of the subscription.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: notificationAttributes(),
				},
			},
		},
	}
}

func (d *servicehookNotificationsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *servicehookNotificationsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_notifications data source: provider client not configured")
		return
	}
	var model notificationsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	subscriptionID, err := uuid.Parse(model.SubscriptionID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid subscription id", fmt.Sprintf("parsing %q: %s", model.SubscriptionID.ValueString(), err))
		return
	}

	args := servicehooks.GetNotificationsArgs{SubscriptionId: &subscriptionID}
	if !model.MaxResults.IsNull() {
		maxResults := int(model.MaxResults.ValueInt64())
		args.MaxResults = &maxResults
	}
	if !model.Status.IsNull() {
		status := servicehooks.NotificationStatus(model.Status.ValueString())
		args.Status = &status
	}
	if !model.Result.IsNull() {
		result := servicehooks.NotificationResult(model.Result.ValueString())
		args.Result = &result
	}

	found, err := onSubscriptionHosts(d.client, func(hooks servicehooks.Client) (*[]servicehooks.Notification, error) {
		return hooks.GetNotifications(d.client.Ctx, args)
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Subscription not found", fmt.Sprintf("no service hooks subscription with id %s", subscriptionID))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading the notifications of subscription %s: %s", subscriptionID, err))
		return
	}

	var notifications []servicehooks.Notification
	if found != nil {
		notifications = *found
	}
	flattened, diags := flattenNotifications(ctx, notifications)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(subscriptionID.String())
	model.SubscriptionID = types.StringValue(subscriptionID.String())
	model.Notifications = flattened
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
