package approvalsandchecks

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	restAPITimeoutMinMinutes = 1
	restAPITimeoutMaxMinutes = 43200
)

var (
	restAPIUUIDPattern     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	restAPINonBlankPattern = regexp.MustCompile(`\S`)

	// restAPITargetResourceTypes are the resource types a check can be configured on.
	restAPITargetResourceTypes = []string{"endpoint", "environment", "queue", "repository", "securefile", "variablegroup"}
	// restAPIConnectedServiceSelectors are the service connection kinds the task accepts.
	restAPIConnectedServiceSelectors = []string{"connectedServiceName", "connectedServiceNameARM"}
	// restAPIHTTPMethods are the HTTP methods the Invoke REST API task accepts.
	restAPIHTTPMethods = []string{"OPTIONS", "GET", "HEAD", "POST", "PUT", "DELETE", "TRACE", "PATCH"}
)

func restAPIProjectIDValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(restAPIUUIDPattern, "must be a valid UUID")}
}

func restAPINonBlankValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(restAPINonBlankPattern, "must not be empty or blank")}
}

func restAPINonEmptyValidators() []validator.String {
	return []validator.String{stringvalidator.LengthAtLeast(1)}
}

func restAPITargetResourceTypeValidators() []validator.String {
	return []validator.String{stringvalidator.OneOf(restAPITargetResourceTypes...)}
}

func restAPIConnectedServiceSelectorValidators() []validator.String {
	return []validator.String{stringvalidator.OneOf(restAPIConnectedServiceSelectors...)}
}

func restAPIMethodValidators() []validator.String {
	return []validator.String{stringvalidator.OneOf(restAPIHTTPMethods...)}
}

func restAPICompletionEventValidators() []validator.String {
	return []validator.String{stringvalidator.OneOf(string(CompleteEventValues.Callback), string(CompleteEventValues.ApiResponse))}
}

func restAPIRetryIntervalValidators() []validator.Int64 {
	return []validator.Int64{int64validator.AtLeast(0)}
}

func restAPITimeoutValidators() []validator.Int64 {
	return []validator.Int64{int64validator.Between(restAPITimeoutMinMinutes, restAPITimeoutMaxMinutes)}
}

var _ resource.ResourceWithValidateConfig = (*RestAPIResource)(nil)

// ValidateConfig rejects a success_criteria that completion_event = Callback would drop:
// the task only evaluates the criteria for ApiResponse, so the service never stores it.
func (r *RestAPIResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var criteria, event types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("success_criteria"), &criteria)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("completion_event"), &event)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if diagMsg := restAPISuccessCriteriaConflict(criteria, event); diagMsg != "" {
		resp.Diagnostics.AddAttributeError(path.Root("success_criteria"), "Invalid success_criteria", diagMsg)
	}
}

// restAPISuccessCriteriaConflict returns the error text when success_criteria is set while
// completion_event is (or defaults to) Callback; it returns "" when the pair is acceptable
// or cannot be judged yet because a value is unknown.
func restAPISuccessCriteriaConflict(criteria, event types.String) string {
	if criteria.IsUnknown() || event.IsUnknown() || criteria.IsNull() || criteria.ValueString() == "" {
		return ""
	}
	if event.IsNull() || event.ValueString() == string(CompleteEventValues.Callback) {
		return "success_criteria can only be set when completion_event = \"ApiResponse\"; the service ignores it for \"Callback\" (the default)."
	}
	return ""
}
