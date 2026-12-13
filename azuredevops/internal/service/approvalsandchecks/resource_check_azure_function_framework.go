package approvalsandchecks

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

// azureFunctionCheckDefinition is the server task the Invoke Azure Function check runs,
// as the checks page of the service names it.
var azureFunctionCheckDefinition = taskCheckDefinitionRef{
	ID:      "537fdb7a-a601-4537-aa70-92645a2b5ce4",
	Name:    "AzureFunction",
	Version: "2.282.0",
}

const (
	azureFunctionCheckDefaultMethod = "POST"
	// azureFunctionCheckWaitCallback and azureFunctionCheckWaitAPIResponse are the stored
	// forms of the completion event: the waitForCompletion input.
	azureFunctionCheckWaitCallback    = "true"
	azureFunctionCheckWaitAPIResponse = "false"
)

var azureFunctionCheckMethods = []string{"OPTIONS", "GET", "HEAD", "POST", "PUT", "DELETE", "TRACE", "PATCH"}

var (
	_ resource.Resource                   = (*AzureFunctionCheckResource)(nil)
	_ resource.ResourceWithConfigure      = (*AzureFunctionCheckResource)(nil)
	_ resource.ResourceWithImportState    = (*AzureFunctionCheckResource)(nil)
	_ resource.ResourceWithValidateConfig = (*AzureFunctionCheckResource)(nil)
)

// AzureFunctionCheckResource manages an Invoke Azure Function check: betterado_check_azure_function.
type AzureFunctionCheckResource struct {
	client *client.AggregatedClient
}

// NewAzureFunctionCheckResource returns the betterado_check_azure_function resource.
func NewAzureFunctionCheckResource() resource.Resource {
	return &AzureFunctionCheckResource{}
}

type azureFunctionCheckModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	TargetResourceID   types.String `tfsdk:"target_resource_id"`
	TargetResourceType types.String `tfsdk:"target_resource_type"`
	DisplayName        types.String `tfsdk:"display_name"`
	FunctionURL        types.String `tfsdk:"function_url"`
	FunctionKey        types.String `tfsdk:"function_key"`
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

func (r *AzureFunctionCheckResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_check_azure_function"
}

func (r *AzureFunctionCheckResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.client = agg
}

func (r *AzureFunctionCheckResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := taskCheckTypedResourceAttributes()
	attrs["function_url"] = schema.StringAttribute{
		Required:    true,
		Description: "The URL of the Azure Function to invoke.",
		Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
	}
	attrs["function_key"] = schema.StringAttribute{
		Optional:    true,
		Sensitive:   true,
		Description: "The function key sent with the request.",
	}
	attrs["method"] = schema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Default:     staticCheckString(azureFunctionCheckDefaultMethod),
		Description: "The HTTP method of the request. One of `" + taskCheckJoinSorted(azureFunctionCheckMethods) + "`. Defaults to `POST`.",
		Validators:  []validator.String{stringvalidator.OneOf(azureFunctionCheckMethods...)},
	}
	attrs["headers"] = schema.StringAttribute{
		Optional:    true,
		Description: "The request headers, as a JSON object. The service stores and returns them in clear text and they are shown in plans and state, so they are not a place for a credential: send the function key in `function_key` (sensitive) and reference any other secret as a `$(variable)` of the linked variable group (`variable_group_name`).",
	}
	attrs["query_parameters"] = schema.StringAttribute{
		Optional:    true,
		Description: "The query string appended to the function URL.",
	}
	attrs["body"] = schema.StringAttribute{
		Optional:    true,
		Description: "The request body.",
	}
	attrs["completion_event"] = schema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Default:     staticCheckString(string(CompleteEventValues.Callback)),
		Description: "How the check learns the outcome: `Callback` (the function calls back) or `ApiResponse` (the response is evaluated against `success_criteria`). Defaults to `Callback`.",
		Validators: []validator.String{stringvalidator.OneOf(
			string(CompleteEventValues.Callback), string(CompleteEventValues.ApiResponse),
		)},
	}
	attrs["success_criteria"] = schema.StringAttribute{
		Optional:    true,
		Description: "The expression the response must satisfy. Only valid when `completion_event` is `ApiResponse`.",
	}
	resp.Schema = schema.Schema{
		Description: "Manages an Invoke Azure Function check on a pipeline resource: the check calls an Azure Function and passes when it reports success.",
		Attributes:  attrs,
	}
}

func (r *AzureFunctionCheckResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m azureFunctionCheckModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	for _, d := range azureFunctionCheckValidate(&m) {
		resp.Diagnostics.AddAttributeError(path.Root(d.attr), d.summary, d.detail)
	}
}

// taskCheckProblem is a configuration error tied to one attribute.
type taskCheckProblem struct{ attr, summary, detail string }

// azureFunctionCheckValidate returns the configuration errors that can be decided from known
// values: success_criteria is only evaluated when the completion event is ApiResponse.
func azureFunctionCheckValidate(m *azureFunctionCheckModel) []taskCheckProblem {
	if m.SuccessCriteria.IsNull() || m.SuccessCriteria.IsUnknown() || m.SuccessCriteria.ValueString() == "" {
		return nil
	}
	if m.CompletionEvent.IsUnknown() {
		return nil
	}
	event := string(CompleteEventValues.Callback)
	if !m.CompletionEvent.IsNull() {
		event = m.CompletionEvent.ValueString()
	}
	if event == string(CompleteEventValues.ApiResponse) {
		return nil
	}
	return []taskCheckProblem{{
		attr:    "success_criteria",
		summary: "Invalid success_criteria",
		detail:  "success_criteria is only evaluated when completion_event is \"ApiResponse\".",
	}}
}

func (r *AzureFunctionCheckResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan azureFunctionCheckModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.write(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *AzureFunctionCheckResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state azureFunctionCheckModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	plan.Version = state.Version
	resp.Diagnostics.Append(r.write(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *AzureFunctionCheckResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state azureFunctionCheckModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid check ID", err.Error())
		return
	}
	check, notFound, err := taskCheckRead(ctx, r.client.PipelinesChecksClientExtras, state.ProjectID.ValueString(), id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading Azure Function check", err.Error())
		return
	}
	if notFound {
		resp.State.RemoveResource(ctx)
		return
	}
	if err := flattenAzureFunctionCheck(&state, check); err != nil {
		resp.Diagnostics.AddError("Error reading Azure Function check", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *AzureFunctionCheckResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state azureFunctionCheckModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid check ID", err.Error())
		return
	}
	if err := taskCheckDelete(ctx, r.client.PipelinesChecksClientExtras, state.ProjectID.ValueString(), id); err != nil {
		resp.Diagnostics.AddError("Error deleting Azure Function check", err.Error())
	}
}

func (r *AzureFunctionCheckResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importCheckState(ctx, req, resp)
}

func (r *AzureFunctionCheckResource) write(ctx context.Context, plan *azureFunctionCheckModel) diag.Diagnostics {
	var diags diag.Diagnostics
	check, err := expandAzureFunctionCheck(plan)
	if err != nil {
		diags.AddError("Invalid Azure Function check configuration", err.Error())
		return diags
	}
	written, err := taskCheckWrite(ctx, r.client.PipelinesChecksClientExtras, plan.ProjectID.ValueString(), check, taskCheckDefaultPoller())
	if err != nil {
		diags.AddError("Error writing Azure Function check", err.Error())
		return diags
	}
	if err := flattenAzureFunctionCheck(plan, written); err != nil {
		diags.AddError("Error reading Azure Function check", err.Error())
	}
	return diags
}

func expandAzureFunctionCheck(m *azureFunctionCheckModel) (*pipelineschecksextras.CheckConfiguration, error) {
	wait := azureFunctionCheckWaitCallback
	if m.CompletionEvent.ValueString() == string(CompleteEventValues.ApiResponse) {
		wait = azureFunctionCheckWaitAPIResponse
	}
	method := m.Method.ValueString()
	if method == "" {
		method = azureFunctionCheckDefaultMethod
	}
	inputs := map[string]string{
		"function":          m.FunctionURL.ValueString(),
		"method":            method,
		"waitForCompletion": wait,
	}
	taskCheckSetInput(inputs, "key", m.FunctionKey)
	taskCheckSetInput(inputs, "headers", m.Headers)
	taskCheckSetInput(inputs, "queryParameters", m.QueryParameters)
	taskCheckSetInput(inputs, "body", m.Body)
	if wait == azureFunctionCheckWaitAPIResponse {
		taskCheckSetInput(inputs, "successCriteria", m.SuccessCriteria)
	}
	env := taskCheckEnvelope{
		ID:                 m.ID.ValueString(),
		TargetResourceID:   m.TargetResourceID.ValueString(),
		TargetResourceType: m.TargetResourceType.ValueString(),
		Timeout:            m.Timeout.ValueInt64(),
		Version:            m.Version.ValueInt64(),
	}
	return taskCheckBuildConfiguration(env, taskCheckSettings{
		DisplayName:         m.DisplayName.ValueString(),
		Definition:          azureFunctionCheckDefinition,
		Inputs:              inputs,
		RetryInterval:       taskCheckRetryPtr(m.RetryInterval),
		LinkedVariableGroup: taskCheckPtrString(m.VariableGroupName),
	})
}

// flattenAzureFunctionCheck sets the model from a service response. The service returns the
// function key in clear text, so a key changed outside Terraform shows as drift.
func flattenAzureFunctionCheck(m *azureFunctionCheckModel, check *pipelineschecksextras.CheckConfiguration) error {
	env := taskCheckEnvelope{}
	if err := taskCheckApplyEnvelope(&env, check); err != nil {
		return err
	}
	settings, err := taskCheckDecodeSettings(check)
	if err != nil {
		return err
	}
	m.ID = types.StringValue(env.ID)
	m.TargetResourceID = types.StringValue(env.TargetResourceID)
	m.TargetResourceType = types.StringValue(env.TargetResourceType)
	m.Timeout = types.Int64Value(env.Timeout)
	m.Version = types.Int64Value(env.Version)
	m.DisplayName = types.StringValue(settings.DisplayName)
	m.VariableGroupName = taskCheckVariableGroupValue(settings.LinkedVariableGroup)
	m.RetryInterval = taskCheckRetryValue(settings.RetryInterval)

	in := settings.Inputs
	m.FunctionURL = types.StringValue(in["function"])
	m.Method = types.StringValue(taskCheckStringOrDefault(in, "method", azureFunctionCheckDefaultMethod))
	m.Headers = taskCheckOptionalString(in, "headers")
	m.QueryParameters = taskCheckOptionalString(in, "queryParameters")
	m.Body = taskCheckOptionalString(in, "body")
	m.SuccessCriteria = taskCheckOptionalString(in, "successCriteria")
	if in["waitForCompletion"] == azureFunctionCheckWaitAPIResponse {
		m.CompletionEvent = types.StringValue(string(CompleteEventValues.ApiResponse))
	} else {
		m.CompletionEvent = types.StringValue(string(CompleteEventValues.Callback))
	}
	m.FunctionKey = taskCheckOptionalString(in, "key")
	return nil
}
