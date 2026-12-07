package audit

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/auditstreams"
)

// auditStreamConsumerTypes are the sinks an audit stream can deliver to, in
// the spelling the service documents; a value is matched without regard to case.
var auditStreamConsumerTypes = []string{"Splunk", "AzureEventHub", "AzureMonitorLogs", "AzureEventGrid", "EventGrid"}

// auditStreamSettableStatuses are the two statuses a caller can set; the
// service sets the others (unknown, disabledBySystem, deleted, backfilling).
var auditStreamSettableStatuses = []string{auditstreams.StatusEnabled, auditstreams.StatusDisabledByUser}

// auditStreamRequiredInputs lists, per consumer type (lower case), the inputs
// the service documents as required. Only Splunk's are documented.
var auditStreamRequiredInputs = map[string][]string{
	"splunk": {"SplunkUrl", "SplunkEventCollectorToken"},
}

// auditStreamConsumerTypeValidator accepts the supported sinks, in any case.
type auditStreamConsumerTypeValidator struct{}

var _ validator.String = auditStreamConsumerTypeValidator{}

func (auditStreamConsumerTypeValidator) Description(_ context.Context) string {
	return "must be one of: " + strings.Join(auditStreamConsumerTypes, ", ") + " (case-insensitive)"
}

func (v auditStreamConsumerTypeValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v auditStreamConsumerTypeValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	for _, supported := range auditStreamConsumerTypes {
		if strings.EqualFold(req.ConfigValue.ValueString(), supported) {
			return
		}
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Invalid consumer_type",
		fmt.Sprintf("%q is not a supported audit stream sink; %s", req.ConfigValue.ValueString(), v.Description(ctx)))
}

// auditStreamCheckInputs reports what is wrong with the inputs of a consumer
// type: an empty key or value, or a missing input the type requires.
func auditStreamCheckInputs(consumerType string, inputs map[string]string) []string {
	var problems []string
	keys := make([]string, 0, len(inputs))
	for key := range inputs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if strings.TrimSpace(key) == "" {
			problems = append(problems, "an input has an empty name")
		} else if strings.TrimSpace(inputs[key]) == "" {
			problems = append(problems, fmt.Sprintf("input %q is empty", key))
		}
	}
	for _, required := range auditStreamRequiredInputs[strings.ToLower(consumerType)] {
		if _, ok := inputs[required]; !ok {
			problems = append(problems, fmt.Sprintf("a %s stream requires the input %q", consumerType, required))
		}
	}
	return problems
}

func auditStreamSchema() schema.Schema {
	return schema.Schema{
		Description: "Manages an audit stream of the organisation: a pipeline that delivers the organisation's audit log to an external sink. " +
			"A stream sends the organisation's audit events to the endpoint it is configured with. Audit streaming needs an organisation connected to Microsoft Entra ID.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The stream ID, as text.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"stream_id": schema.Int64Attribute{
				Computed:      true,
				Description:   "The integer stream ID the service assigned.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"consumer_type": schema.StringAttribute{
				Required:      true,
				Description:   "The type of sink the stream delivers to: one of " + strings.Join(auditStreamConsumerTypes, ", ") + ". It cannot change; changing it replaces the stream.",
				Validators:    []validator.String{auditStreamConsumerTypeValidator{}},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"consumer_inputs": schema.MapAttribute{
				Required:    true,
				Sensitive:   true,
				ElementType: types.StringType,
				Description: "The connection inputs of the sink (a URL, a token, a connection string, ...). A Splunk stream needs `SplunkUrl` and `SplunkEventCollectorToken`. " +
					"The service masks secret inputs when it reads them back, so they are not checked for drift: the value kept is the one in the configuration.",
			},
			"display_name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The label of the stream. The service picks one when it is not set.",
			},
			"status": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "Whether the stream delivers events: `enabled` or `disabledByUser`. Only these two can be set; when it is not set the service's status is kept. " +
					"A stream that is replaying old events (`backfilling`) is reported as `enabled`; `disabledBySystem` (see `status_reason`) is reported as it is.",
				Validators: []validator.String{stringvalidator.OneOf(auditStreamSettableStatuses...)},
			},
			"days_to_backfill": schema.Int64Attribute{
				Optional: true,
				Description: "The number of days of past audit events replayed into the stream when it is created; 0 or unset sends new events only. " +
					"It is used only at creation: the service does not return it, so it is not read back and changing it later has no effect.",
				Validators: []validator.Int64{int64validator.AtLeast(0)},
			},
			"status_reason": schema.StringAttribute{
				Computed:    true,
				Description: "The reason for the current status (for example invalid credentials), when the service gives one.",
			},
			"created_time": schema.StringAttribute{
				Computed:      true,
				Description:   "When the stream was created, as an RFC 3339 timestamp.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"updated_time": schema.StringAttribute{
				Computed:    true,
				Description: "When the stream was last updated, as an RFC 3339 timestamp.",
			},
		},
	}
}
