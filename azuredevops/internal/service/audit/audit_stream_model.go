package audit

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/auditstreams"
)

type auditStreamModel struct {
	ID             types.String `tfsdk:"id"`
	StreamID       types.Int64  `tfsdk:"stream_id"`
	ConsumerType   types.String `tfsdk:"consumer_type"`
	ConsumerInputs types.Map    `tfsdk:"consumer_inputs"`
	DisplayName    types.String `tfsdk:"display_name"`
	Status         types.String `tfsdk:"status"`
	DaysToBackfill types.Int64  `tfsdk:"days_to_backfill"`
	StatusReason   types.String `tfsdk:"status_reason"`
	CreatedTime    types.String `tfsdk:"created_time"`
	UpdatedTime    types.String `tfsdk:"updated_time"`
}

// auditStreamStatusOf reports a service status as the resource shows it: a
// stream that is replaying old events delivers, so it is `enabled`.
func auditStreamStatusOf(status string) string {
	if status == auditstreams.StatusBackfilling {
		return auditstreams.StatusEnabled
	}
	return status
}

// auditStreamNullableString is null for an empty value.
func auditStreamNullableString(value string) types.String {
	if value == "" {
		return types.StringNull()
	}
	return types.StringValue(value)
}

// auditStreamExpandInputs reads the consumer inputs of a plan.
func auditStreamExpandInputs(ctx context.Context, inputs types.Map) (map[string]string, diag.Diagnostics) {
	out := map[string]string{}
	if inputs.IsNull() || inputs.IsUnknown() {
		return out, nil
	}
	diags := inputs.ElementsAs(ctx, &out, false)
	return out, diags
}

// auditStreamExpand builds the writable part of a stream from a plan. The
// display name is the plan's when it is set, otherwise the fallback.
func auditStreamExpand(ctx context.Context, plan auditStreamModel, id int, fallbackDisplayName string) (auditstreams.StreamWrite, diag.Diagnostics) {
	inputs, diags := auditStreamExpandInputs(ctx, plan.ConsumerInputs)
	display := fallbackDisplayName
	if !plan.DisplayName.IsNull() && !plan.DisplayName.IsUnknown() {
		display = plan.DisplayName.ValueString()
	}
	return auditstreams.StreamWrite{
		ID:             id,
		ConsumerType:   plan.ConsumerType.ValueString(),
		ConsumerInputs: inputs,
		DisplayName:    display,
	}, diags
}

// auditStreamIsMasked reports whether the service masked a secret input.
func auditStreamIsMasked(value string) bool {
	return value != "" && strings.Trim(value, "*") == ""
}

// auditStreamMergeInputs builds the inputs to keep. The service masks secret
// inputs, so a key of the prior inputs keeps its prior value unless the service
// shows a different, unmasked one (drift of a plain input such as a URL). With
// no prior inputs (an import) the service's are taken as they are.
func auditStreamMergeInputs(prior types.Map, server map[string]string) (types.Map, diag.Diagnostics) {
	if prior.IsNull() || prior.IsUnknown() {
		if len(server) == 0 {
			return types.MapNull(types.StringType), nil
		}
		return types.MapValueFrom(context.Background(), types.StringType, server)
	}
	merged := map[string]string{}
	diags := prior.ElementsAs(context.Background(), &merged, false)
	if diags.HasError() {
		return prior, diags
	}
	for key, kept := range merged {
		if seen, ok := server[key]; ok && seen != "" && !auditStreamIsMasked(seen) {
			merged[key] = seen
		} else {
			merged[key] = kept
		}
	}
	return types.MapValueFrom(context.Background(), types.StringType, merged)
}

// auditStreamSettle builds the state from a stream the service returned and
// the model it is reconciled with (the plan after a write, the prior state
// after a read). Values the service does not return are kept from the model.
func auditStreamSettle(prior auditStreamModel, stream *auditstreams.Stream) (auditStreamModel, diag.Diagnostics) {
	inputs, diags := auditStreamMergeInputs(prior.ConsumerInputs, stream.ConsumerInputs)

	consumerType := types.StringValue(stream.ConsumerType)
	if stream.ConsumerType == "" || (!prior.ConsumerType.IsNull() && !prior.ConsumerType.IsUnknown() && strings.EqualFold(prior.ConsumerType.ValueString(), stream.ConsumerType)) {
		consumerType = prior.ConsumerType
	}
	display := auditStreamNullableString(stream.DisplayName)
	if stream.DisplayName == "" && !prior.DisplayName.IsNull() && !prior.DisplayName.IsUnknown() {
		display = prior.DisplayName
	}
	days := prior.DaysToBackfill
	if days.IsUnknown() {
		days = types.Int64Null()
	}
	return auditStreamModel{
		ID:             types.StringValue(strconv.Itoa(stream.ID)),
		StreamID:       types.Int64Value(int64(stream.ID)),
		ConsumerType:   consumerType,
		ConsumerInputs: inputs,
		DisplayName:    display,
		Status:         auditStreamNullableString(auditStreamStatusOf(stream.Status)),
		DaysToBackfill: days,
		StatusReason:   auditStreamNullableString(stream.StatusReason),
		CreatedTime:    auditStreamNullableString(stream.CreatedTime),
		UpdatedTime:    auditStreamNullableString(stream.UpdatedTime),
	}, diags
}

// auditStreamParseID reads a stream id: a positive integer.
func auditStreamParseID(text string) (int, error) {
	id, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("%q is not an audit stream id (a positive integer)", text)
	}
	return id, nil
}
