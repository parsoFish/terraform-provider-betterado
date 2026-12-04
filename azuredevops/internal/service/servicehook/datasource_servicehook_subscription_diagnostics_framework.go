package servicehook

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = &servicehookSubscriptionDiagnosticsDataSource{}
	_ datasource.DataSourceWithConfigure = &servicehookSubscriptionDiagnosticsDataSource{}
)

// servicehookSubscriptionDiagnosticsDataSource reads the diagnostic settings of
// one service hook subscription.
type servicehookSubscriptionDiagnosticsDataSource struct {
	client *client.AggregatedClient
}

// NewServicehookSubscriptionDiagnosticsDataSource returns a new framework data source.
func NewServicehookSubscriptionDiagnosticsDataSource() datasource.DataSource {
	return &servicehookSubscriptionDiagnosticsDataSource{}
}

func (d *servicehookSubscriptionDiagnosticsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servicehook_subscription_diagnostics"
}

func diagnosticSettingDataAttribute(what string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: "Diagnostic setting for " + what + ".",
		Attributes: map[string]schema.Attribute{
			"enabled":            schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether this diagnostic setting is switched on."},
			"start_date":         schema.StringAttribute{Computed: true, MarkdownDescription: "When tracing started (RFC 3339)."},
			"end_date":           schema.StringAttribute{Computed: true, MarkdownDescription: "When tracing ends (RFC 3339)."},
			"max_traced_entries": schema.Int64Attribute{Computed: true, MarkdownDescription: "The maximum number of result details the service traces."},
			"traced_entries":     schema.Int64Attribute{Computed: true, MarkdownDescription: "The number of entries traced so far or remaining, as reported by the service."},
		},
	}
}

func (d *servicehookSubscriptionDiagnosticsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads the diagnostic settings (delivery results retention, delivery tracing and evaluation tracing) of one Azure DevOps service hook subscription. This uses a preview API.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, MarkdownDescription: "The id of the subscription (same as `subscription_id`)."},
			"subscription_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The id (a UUID) of the service hook subscription.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(subscriptionIDPattern, "must be a subscription id (a UUID)"),
				},
			},
			"delivery_results":   diagnosticSettingDataAttribute("retaining the results of each delivery"),
			"delivery_tracing":   diagnosticSettingDataAttribute("troubleshooting notification delivery"),
			"evaluation_tracing": diagnosticSettingDataAttribute("troubleshooting event matching"),
		},
	}
}

func (d *servicehookSubscriptionDiagnosticsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	d.client = c
}

func (d *servicehookSubscriptionDiagnosticsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_subscription_diagnostics data source Read: provider client not configured")
		return
	}
	var model subscriptionDiagnosticsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := model.SubscriptionID.ValueString()
	got, err := d.client.ServiceHooksClient.GetSubscriptionDiagnostics(ctx, servicehooks.GetSubscriptionDiagnosticsArgs{SubscriptionId: &id})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading diagnostics of subscription %s: %s", id, err))
		return
	}
	resp.Diagnostics.Append(flattenDiagnostics(id, got, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
