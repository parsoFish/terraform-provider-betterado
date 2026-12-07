package approvalsandchecks

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*AzureFunctionCheckDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AzureFunctionCheckDataSource)(nil)
)

// AzureFunctionCheckDataSource reads one Invoke Azure Function check: betterado_check_azure_function.
type AzureFunctionCheckDataSource struct {
	client *client.AggregatedClient
}

// NewAzureFunctionCheckDataSource returns the betterado_check_azure_function data source.
func NewAzureFunctionCheckDataSource() datasource.DataSource {
	return &AzureFunctionCheckDataSource{}
}

func (d *AzureFunctionCheckDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_check_azure_function"
}

func (d *AzureFunctionCheckDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *AzureFunctionCheckDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := taskCheckTypedDataSourceAttributes()
	attrs["function_url"] = schema.StringAttribute{Computed: true, Description: "The URL of the Azure Function."}
	attrs["function_key"] = schema.StringAttribute{Computed: true, Sensitive: true, Description: "The function key, when the service returns it."}
	attrs["method"] = schema.StringAttribute{Computed: true, Description: "The HTTP method of the request."}
	attrs["headers"] = schema.StringAttribute{Computed: true, Description: "The request headers, as a JSON object."}
	attrs["query_parameters"] = schema.StringAttribute{Computed: true, Description: "The query string appended to the function URL."}
	attrs["body"] = schema.StringAttribute{Computed: true, Description: "The request body."}
	attrs["completion_event"] = schema.StringAttribute{Computed: true, Description: "`Callback` or `ApiResponse`."}
	attrs["success_criteria"] = schema.StringAttribute{Computed: true, Description: "The expression the response must satisfy."}
	resp.Schema = schema.Schema{
		Description: "Reads an Invoke Azure Function check configured on a pipeline resource.",
		Attributes:  attrs,
	}
}

func (d *AzureFunctionCheckDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model azureFunctionCheckModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	check, err := taskCheckReadForDataSource(ctx, d.client.PipelinesChecksClientExtras, model.ProjectID.ValueString(), model.ID.ValueString(),
		azureFunctionCheckDefinition.ID, "an Invoke Azure Function check")
	if err != nil {
		resp.Diagnostics.AddError("Error reading Azure Function check", err.Error())
		return
	}
	if err := flattenAzureFunctionCheck(&model, check); err != nil {
		resp.Diagnostics.AddError("Error reading Azure Function check", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
