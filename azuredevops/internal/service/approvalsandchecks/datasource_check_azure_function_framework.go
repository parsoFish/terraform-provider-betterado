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
	attrs["method"] = schema.StringAttribute{Computed: true, Description: "The HTTP method of the request."}
	attrs["headers"] = schema.StringAttribute{Computed: true, Description: "The request headers, as a JSON object. The service stores and returns them in clear text, so they are shown in state: a credential does not belong here (see `function_key` and `variable_group_name` of the resource)."}
	attrs["query_parameters"] = schema.StringAttribute{Computed: true, Description: "The query string appended to the function URL."}
	attrs["body"] = schema.StringAttribute{Computed: true, Description: "The request body."}
	attrs["completion_event"] = schema.StringAttribute{Computed: true, Description: "`Callback` or `ApiResponse`."}
	attrs["success_criteria"] = schema.StringAttribute{Computed: true, Description: "The expression the response must satisfy."}
	resp.Schema = schema.Schema{
		Description: "Reads an Invoke Azure Function check configured on a pipeline resource. The function key the service returns for the check is not read: no data source returns a secret value.",
		Attributes:  attrs,
	}
}

func (d *AzureFunctionCheckDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	// The service echoes the function key in clear text. It is read into the model of the resource and
	// left out of the state of the data source.
	var config azureFunctionCheckDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	check, err := taskCheckReadForDataSource(ctx, d.client.PipelinesChecksClientExtras, config.ProjectID.ValueString(), config.ID.ValueString(),
		azureFunctionCheckDefinition.ID, "an Invoke Azure Function check")
	if err != nil {
		resp.Diagnostics.AddError("Error reading Azure Function check", err.Error())
		return
	}
	model := azureFunctionCheckModel{ProjectID: config.ProjectID}
	if err := flattenAzureFunctionCheck(&model, check); err != nil {
		resp.Diagnostics.AddError("Error reading Azure Function check", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, azureFunctionCheckDataModelOf(model))...)
}

// azureFunctionCheckDataModel is the state of the data source: the model of the resource without the
// function key.
type azureFunctionCheckDataModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	TargetResourceID   types.String `tfsdk:"target_resource_id"`
	TargetResourceType types.String `tfsdk:"target_resource_type"`
	DisplayName        types.String `tfsdk:"display_name"`
	FunctionURL        types.String `tfsdk:"function_url"`
	Method             types.String `tfsdk:"method"`
	Headers            types.String `tfsdk:"headers"`
	QueryParameters    types.String `tfsdk:"query_parameters"`
	Body               types.String `tfsdk:"body"`
	CompletionEvent    types.String `tfsdk:"completion_event"`
	SuccessCriteria    types.String `tfsdk:"success_criteria"`
	VariableGroupName  types.String `tfsdk:"variable_group_name"`
	RetryInterval      types.Int64  `tfsdk:"retry_interval"`
	Timeout            types.Int64  `tfsdk:"timeout"`
	Version            types.Int64  `tfsdk:"version"`
}

// azureFunctionCheckDataModelOf copies what the data source returns out of the model of the resource.
func azureFunctionCheckDataModelOf(m azureFunctionCheckModel) *azureFunctionCheckDataModel {
	return &azureFunctionCheckDataModel{
		ID: m.ID, ProjectID: m.ProjectID, TargetResourceID: m.TargetResourceID, TargetResourceType: m.TargetResourceType,
		DisplayName: m.DisplayName, FunctionURL: m.FunctionURL, Method: m.Method, Headers: m.Headers,
		QueryParameters: m.QueryParameters, Body: m.Body, CompletionEvent: m.CompletionEvent, SuccessCriteria: m.SuccessCriteria,
		VariableGroupName: m.VariableGroupName, RetryInterval: m.RetryInterval, Timeout: m.Timeout, Version: m.Version,
	}
}
