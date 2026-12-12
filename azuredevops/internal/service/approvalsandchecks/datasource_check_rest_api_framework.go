package approvalsandchecks

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

// restAPIInvokeDefinitionID is the task definition id of the Invoke REST API check.
const restAPIInvokeDefinitionID = "9c3e8943-130d-4c78-ac63-8af81df62dfb"

var (
	_ datasource.DataSource                   = (*RestAPIDataSource)(nil)
	_ datasource.DataSourceWithConfigure      = (*RestAPIDataSource)(nil)
	_ datasource.DataSourceWithValidateConfig = (*RestAPIDataSource)(nil)
)

// RestAPIDataSource reads an existing Invoke REST API check, by id or by its target resource.
type RestAPIDataSource struct {
	client *client.AggregatedClient
}

func NewRestAPIDataSource() datasource.DataSource {
	return &RestAPIDataSource{}
}

func (d *RestAPIDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_check_rest_api"
}

func (d *RestAPIDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func restAPIDataComputedString(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: description}
}

func (d *RestAPIDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads an existing Invoke REST API check, either by its id or by the resource it is configured on.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the project.",
				Validators:  restAPIProjectIDValidators(),
			},
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The id of the check configuration. Set it, or set `target_resource_id` and `target_resource_type`.",
			},
			"target_resource_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The id of the resource the check is configured on.",
				Validators:  restAPINonBlankValidators(),
			},
			"target_resource_type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The type of the resource the check is configured on: endpoint, environment, queue, repository, securefile or variablegroup.",
				Validators:  restAPITargetResourceTypeValidators(),
			},
			"display_name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The display name of the check. When looking up by target resource, selects one check if the resource has several.",
				Validators:  restAPINonEmptyValidators(),
			},
			"connected_service_name_selector": restAPIDataComputedString("The kind of service connection the check uses: connectedServiceName or connectedServiceNameARM."),
			"connected_service_name":          restAPIDataComputedString("The name of the service connection the check calls."),
			"method":                          restAPIDataComputedString("The HTTP method of the call."),
			"body":                            restAPIDataComputedString("The request body."),
			"headers":                         restAPIDataComputedString("The request headers, as JSON. The service stores and returns them in clear text, so they are shown in state: a credential does not belong here (see `connected_service_name` and `variable_group_name` of the resource)."),
			"retry_interval":                  schema.Int64Attribute{Computed: true, Description: "Minutes between retries (ApiResponse completion only)."},
			"success_criteria":                restAPIDataComputedString("The expression that decides success (ApiResponse completion only)."),
			"url_suffix":                      restAPIDataComputedString("The string appended to the service connection URL."),
			"variable_group_name":             restAPIDataComputedString("The name of the linked variable group."),
			"completion_event":                restAPIDataComputedString("How the check completes: Callback or ApiResponse."),
			"timeout":                         schema.Int64Attribute{Computed: true, Description: "Minutes before the check times out."},
			"version":                         schema.Int64Attribute{Computed: true, Description: "The version of the check configuration, incremented on every write."},
			"target_resource_name":            restAPIDataComputedString("The display name the service gives the target resource."),
			"check_type_name":                 restAPIDataComputedString("The name of the check type, assigned by the service."),
			"created_by":                      restAPIDataComputedString("The display name of the identity that configured the check."),
			"created_on":                      restAPIDataComputedString("The time the check was configured (RFC 3339, UTC)."),
			"modified_by":                     restAPIDataComputedString("The display name of the identity that last modified the check."),
			"modified_on":                     restAPIDataComputedString("The time the check was last modified (RFC 3339, UTC)."),
			"issue": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The error or warning the service reports for the check configuration; null when it reports none.",
				Attributes: map[string]schema.Attribute{
					"type":             restAPIDataComputedString("The severity, `error` or `warning`."),
					"message":          restAPIDataComputedString("A description of the issue."),
					"detailed_message": restAPIDataComputedString("A more detailed description of the issue."),
				},
			},
		},
	}
}

// ValidateConfig requires a lookup key: the check id, or the target resource (id and type).
func (d *RestAPIDataSource) ValidateConfig(ctx context.Context, req datasource.ValidateConfigRequest, resp *datasource.ValidateConfigResponse) {
	var id, targetID, targetType types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("id"), &id)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("target_resource_id"), &targetID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("target_resource_type"), &targetType)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if msg := restAPILookupConflict(id, targetID, targetType); msg != "" {
		resp.Diagnostics.AddError("Invalid lookup", msg)
	}
}

// restAPILookupConflict returns the error text for an unusable combination of lookup
// attributes, or "" when the combination is usable or cannot be judged (unknown values).
func restAPILookupConflict(id, targetID, targetType types.String) string {
	if id.IsUnknown() || targetID.IsUnknown() || targetType.IsUnknown() {
		return ""
	}
	byID := !id.IsNull()
	byTarget := !targetID.IsNull() || !targetType.IsNull()
	switch {
	case byID && byTarget:
		return "Set either id, or target_resource_id and target_resource_type, not both."
	case !byID && (targetID.IsNull() || targetType.IsNull()):
		return "Set id, or both target_resource_id and target_resource_type."
	}
	return ""
}

func (d *RestAPIDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model restAPIModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := model.ProjectID.ValueString()

	var check *pipelineschecksextras.CheckConfiguration
	var err error
	if !model.ID.IsNull() {
		check, err = d.readByID(ctx, projectID, model.ID.ValueString())
		if err == nil && !model.DisplayName.IsNull() && restAPICheckDisplayName(check) != model.DisplayName.ValueString() {
			err = fmt.Errorf("check configuration %s has display_name %q, not %q", model.ID.ValueString(), restAPICheckDisplayName(check), model.DisplayName.ValueString())
		}
	} else {
		check, err = d.readByTarget(ctx, projectID, model.TargetResourceID.ValueString(), model.TargetResourceType.ValueString(), model.DisplayName)
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading REST API check", err.Error())
		return
	}
	if err := flattenRestAPIFW(&model, check); err != nil {
		resp.Diagnostics.AddError("Error flattening REST API check", err.Error())
		return
	}
	restAPIDataDefaults(&model)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (d *RestAPIDataSource) readByID(ctx context.Context, projectID, rawID string) (*pipelineschecksextras.CheckConfiguration, error) {
	id, err := strconv.Atoi(rawID)
	if err != nil {
		return nil, fmt.Errorf("check id must be an integer, got %q", rawID)
	}
	check, notFound, err := readCheckFromAPI(ctx, d.client, projectID, id)
	if err != nil {
		return nil, err
	}
	if notFound {
		return nil, fmt.Errorf("check configuration %d was not found in project %s", id, projectID)
	}
	if !restAPIIsInvokeRESTAPI(check) {
		return nil, fmt.Errorf("check configuration %d is not an Invoke REST API check", id)
	}
	return check, nil
}

func (d *RestAPIDataSource) readByTarget(ctx context.Context, projectID, targetID, targetType string, displayName types.String) (*pipelineschecksextras.CheckConfiguration, error) {
	expand := pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings
	checks, err := d.client.PipelinesChecksClientExtras.GetCheckConfigurationsOnResource(ctx, pipelineschecksextras.GetCheckConfigurationsOnResourceArgs{
		Project: &projectID, ResourceType: &targetType, ResourceId: &targetID, Expand: &expand,
	})
	if err != nil {
		return nil, err
	}
	if checks == nil {
		return nil, fmt.Errorf("the service returned no check list for %s %s", targetType, targetID)
	}
	var matches []*pipelineschecksextras.CheckConfiguration
	for i := range *checks {
		check := &(*checks)[i]
		if !restAPIIsInvokeRESTAPI(check) {
			continue
		}
		if !displayName.IsNull() && restAPICheckDisplayName(check) != displayName.ValueString() {
			continue
		}
		matches = append(matches, check)
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return nil, fmt.Errorf("no Invoke REST API check matches %s %s in project %s", targetType, targetID, projectID)
	default:
		return nil, fmt.Errorf("%d Invoke REST API checks match %s %s in project %s; set display_name or id to pick one", len(matches), targetType, targetID, projectID)
	}
}

// restAPIDataDefaults gives the settings the service omits when they are unset the values
// the resource defaults them to, so the data source never leaves a computed value null.
func restAPIDataDefaults(model *restAPIModel) {
	if model.RetryInterval.IsNull() || model.RetryInterval.IsUnknown() {
		model.RetryInterval = types.Int64Value(0)
	}
	if model.CompletionEvent.IsNull() || model.CompletionEvent.IsUnknown() {
		model.CompletionEvent = types.StringValue(string(CompleteEventValues.Callback))
	}
	if model.Timeout.IsNull() || model.Timeout.IsUnknown() {
		model.Timeout = types.Int64Value(1440)
	}
}

// restAPICheckSettings returns the settings object of a check, or nil when absent or unparsable.
func restAPICheckSettings(check *pipelineschecksextras.CheckConfiguration) map[string]interface{} {
	if check == nil || check.Settings == nil {
		return nil
	}
	settings, err := settingsAsMap(check.Settings)
	if err != nil {
		return nil
	}
	return settings
}

// restAPIIsInvokeRESTAPI reports whether the check is an Invoke REST API task check.
func restAPIIsInvokeRESTAPI(check *pipelineschecksextras.CheckConfiguration) bool {
	ref, ok := restAPICheckSettings(check)["definitionRef"].(map[string]interface{})
	if !ok {
		return false
	}
	id, ok := ref["id"].(string)
	return ok && id == restAPIInvokeDefinitionID
}

func restAPICheckDisplayName(check *pipelineschecksextras.CheckConfiguration) string {
	name, _ := restAPICheckSettings(check)["displayName"].(string) //nolint:errcheck // a missing display name compares as empty
	return name
}
