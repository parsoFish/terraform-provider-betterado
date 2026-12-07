package approvalsandchecks

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*AzureMonitorCheckDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AzureMonitorCheckDataSource)(nil)
)

// AzureMonitorCheckDataSource reads one Query Azure Monitor alerts check: betterado_check_azure_monitor.
type AzureMonitorCheckDataSource struct {
	client *client.AggregatedClient
}

// NewAzureMonitorCheckDataSource returns the betterado_check_azure_monitor data source.
func NewAzureMonitorCheckDataSource() datasource.DataSource {
	return &AzureMonitorCheckDataSource{}
}

func (d *AzureMonitorCheckDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_check_azure_monitor"
}

func (d *AzureMonitorCheckDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *AzureMonitorCheckDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := taskCheckTypedDataSourceAttributes()
	attrs["azure_service_connection_id"] = schema.StringAttribute{Computed: true, Description: "The id of the Azure Resource Manager service connection."}
	attrs["resource_group_name"] = schema.StringAttribute{Computed: true, Description: "The Azure resource group whose alerts are queried."}
	attrs["filter_type"] = schema.StringAttribute{Computed: true, Description: "What the alerts are filtered by: `resource`, `alertrule` or `none`."}
	attrs["filter_resource"] = schema.StringAttribute{Computed: true, Description: "The Azure resource whose alerts are queried."}
	attrs["filter_alert_rule"] = schema.StringAttribute{Computed: true, Description: "The alert rule whose alerts are queried."}
	attrs["severity"] = schema.SetAttribute{Computed: true, ElementType: types.StringType, Description: "The alert severities that fail the check."}
	attrs["time_range"] = schema.StringAttribute{Computed: true, Description: "How far back alerts are queried."}
	attrs["alert_state"] = schema.SetAttribute{Computed: true, ElementType: types.StringType, Description: "The alert states that fail the check."}
	attrs["monitor_condition"] = schema.SetAttribute{Computed: true, ElementType: types.StringType, Description: "The monitor conditions that fail the check."}
	resp.Schema = schema.Schema{
		Description: "Reads a Query Azure Monitor alerts check configured on a pipeline resource.",
		Attributes:  attrs,
	}
}

func (d *AzureMonitorCheckDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model azureMonitorCheckModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	check, err := taskCheckReadForDataSource(ctx, d.client.PipelinesChecksClientExtras, model.ProjectID.ValueString(), model.ID.ValueString(),
		azureMonitorCheckDefinition.ID, "a Query Azure Monitor alerts check")
	if err != nil {
		resp.Diagnostics.AddError("Error reading Azure Monitor check", err.Error())
		return
	}
	if err := flattenAzureMonitorCheck(&model, check); err != nil {
		resp.Diagnostics.AddError("Error reading Azure Monitor check", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
