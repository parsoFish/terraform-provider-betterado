package notification

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// notificationSubscriptionTemplatesDataSourceID is the fixed id of the data source: the service
// has one set of templates per organisation, so there is nothing to key it by.
const notificationSubscriptionTemplatesDataSourceID = "notification-subscription-templates"

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &notificationSubscriptionTemplatesDataSource{}
	_ datasource.DataSourceWithConfigure = &notificationSubscriptionTemplatesDataSource{}
)

// notificationSubscriptionTemplatesDataSource implements the
// betterado_notification_subscription_templates data source.
type notificationSubscriptionTemplatesDataSource struct {
	client *client.AggregatedClient
}

// NewNotificationSubscriptionTemplatesDataSource returns the framework data source for
// betterado_notification_subscription_templates.
func NewNotificationSubscriptionTemplatesDataSource() datasource.DataSource {
	return &notificationSubscriptionTemplatesDataSource{}
}

// Metadata sets the data source type name.
func (d *notificationSubscriptionTemplatesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_subscription_templates"
}

// Schema defines the data source schema. Every attribute is computed.
func (d *notificationSubscriptionTemplatesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the subscription templates Azure DevOps defines: the filter, event type and event details to copy into a `betterado_notification_subscription`.",
		Attributes:  notificationSubscriptionTemplatesAttributes(),
	}
}

// Configure injects the provider client.
func (d *notificationSubscriptionTemplatesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// Read fetches the templates from the notification API. A failed read is always an error: a data
// source cannot be satisfied by an answer the service did not give.
func (d *notificationSubscriptionTemplatesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "the notification client is not configured")
		return
	}

	templates, err := d.client.NotificationClient.GetSubscriptionTemplates(d.client.Ctx, notificationapi.GetSubscriptionTemplatesArgs{})
	if err != nil {
		resp.Diagnostics.AddError("Error reading notification subscription templates", err.Error())
		return
	}
	if templates == nil {
		resp.Diagnostics.AddError("Error reading notification subscription templates", "the service returned no body")
		return
	}

	state := notificationSubscriptionTemplatesModel{
		ID:        types.StringValue(notificationSubscriptionTemplatesDataSourceID),
		Templates: make([]notificationSubscriptionTemplateModel, 0, len(*templates)),
	}
	for _, t := range *templates {
		flat, err := flattenNotificationSubscriptionTemplate(t)
		if err != nil {
			resp.Diagnostics.AddError("Error reading notification subscription templates", err.Error())
			return
		}
		state.Templates = append(state.Templates, flat)
	}
	sort.SliceStable(state.Templates, func(i, j int) bool {
		return state.Templates[i].ID.ValueString() < state.Templates[j].ID.ValueString()
	})
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
