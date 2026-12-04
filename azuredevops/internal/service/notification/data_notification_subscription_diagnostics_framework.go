package notification

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	schemavalidator "github.com/hashicorp/terraform-plugin-framework/schema/validator"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = &notificationSubscriptionDiagnosticsDataSource{}
	_ datasource.DataSourceWithConfigure = &notificationSubscriptionDiagnosticsDataSource{}
)

// notificationSubscriptionDiagnosticsDataSource implements the
// betterado_notification_subscription_diagnostics data source.
type notificationSubscriptionDiagnosticsDataSource struct {
	client *client.AggregatedClient
}

// NewNotificationSubscriptionDiagnosticsDataSource returns the framework data
// source for betterado_notification_subscription_diagnostics.
func NewNotificationSubscriptionDiagnosticsDataSource() datasource.DataSource {
	return &notificationSubscriptionDiagnosticsDataSource{}
}

func (d *notificationSubscriptionDiagnosticsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_subscription_diagnostics"
}

// notifDiagDataTracingAttrs returns the six computed attributes of one tracing block.
func notifDiagDataTracingAttrs(prefix, what string) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		prefix + "_enabled":            schema.BoolAttribute{Computed: true, Description: "Whether " + what + " is enabled."},
		prefix + "_start_date":         schema.StringAttribute{Computed: true, Description: "When " + what + " started (RFC 3339)."},
		prefix + "_end_date":           schema.StringAttribute{Computed: true, Description: "When " + what + " stops (RFC 3339)."},
		prefix + "_max_traced_entries": schema.Int64Attribute{Computed: true, Description: "The maximum number of entries traced for " + what + "."},
		prefix + "_traced_entries":     schema.Int64Attribute{Computed: true, Description: "The number of entries traced so far for " + what + "."},
	}
}

func (d *notificationSubscriptionDiagnosticsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{Computed: true, Description: "The subscription id."},
		"subscription_id": schema.StringAttribute{
			Required:    true,
			Description: "The id of the notification subscription whose diagnostics settings are read.",
			Validators:  []schemavalidator.String{stringvalidator.LengthAtLeast(1)},
		},
	}
	for prefix, what := range map[string]string{
		"delivery_results":   "retaining delivery results",
		"delivery_tracing":   "tracing of notification delivery",
		"evaluation_tracing": "tracing of event matching",
	} {
		for k, v := range notifDiagDataTracingAttrs(prefix, what) {
			attrs[k] = v
		}
	}
	resp.Schema = schema.Schema{
		Description: "Reads the diagnostics (tracing) settings of one Azure DevOps notification subscription.",
		Attributes:  attrs,
	}
}

func (d *notificationSubscriptionDiagnosticsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *notificationSubscriptionDiagnosticsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m notifDiagModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := m.SubscriptionID.ValueString()
	diag, err := d.client.NotificationClient.GetSubscriptionDiagnostics(ctx, notificationapi.GetSubscriptionDiagnosticsArgs{SubscriptionId: &id})
	if err != nil {
		resp.Diagnostics.AddError("Error reading notification subscription diagnostics", err.Error())
		return
	}
	notifDiagFlatten(id, diag, &m)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
