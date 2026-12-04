package notification

import (
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
)

// ── admin_settings ────────────────────────────────────────────────────────────

const notifSubAdminBlockUserOptOut = "block_user_opt_out"

func notifSubAdminSettingsAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{notifSubAdminBlockUserOptOut: types.BoolType}
}

func notifSubAdminSettingsSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional: true,
		Computed: true,
		Description: "Admin-managed settings of a group subscription. The service returns and honours " +
			"them only when `subscriber_id` is a group or team.",
		PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
		Attributes: map[string]schema.Attribute{
			notifSubAdminBlockUserOptOut: schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "When true, members of the subscribed group cannot opt out of the subscription.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

// notifSubAdminSettingsFlatten maps the API admin settings to the state object. Absent settings
// (a user subscriber) are a null object.
func notifSubAdminSettingsFlatten(settings *notificationapi.SubscriptionAdminSettings) types.Object {
	if settings == nil {
		return types.ObjectNull(notifSubAdminSettingsAttrTypes())
	}
	return types.ObjectValueMust(notifSubAdminSettingsAttrTypes(), map[string]attr.Value{
		notifSubAdminBlockUserOptOut: types.BoolPointerValue(settings.BlockUserOptOut),
	})
}

// notifSubAdminDesired returns the configured block_user_opt_out when it is known, and whether it is.
func notifSubAdminDesired(obj types.Object) (bool, bool) {
	if obj.IsNull() || obj.IsUnknown() {
		return false, false
	}
	v, ok := obj.Attributes()[notifSubAdminBlockUserOptOut].(types.Bool)
	if !ok || v.IsNull() || v.IsUnknown() {
		return false, false
	}
	return v.ValueBool(), true
}

// ── diagnostics ───────────────────────────────────────────────────────────────

// notifSubDiagnosticsFullTracings names the tracing blocks surfaced with their enabled flag, window
// and counters.
var notifSubDiagnosticsFullTracings = []string{"evaluation_tracing", "delivery_results", "delivery_tracing"}

func notifSubDiagnosticsAttrTypes() map[string]attr.Type {
	out := map[string]attr.Type{}
	for _, p := range notifSubDiagnosticsFullTracings {
		out[p+"_enabled"] = types.BoolType
		out[p+"_start_date"] = types.StringType
		out[p+"_end_date"] = types.StringType
		out[p+"_max_traced_entries"] = types.Int64Type
		out[p+"_traced_entries"] = types.Int64Type
	}
	return out
}

func notifSubDiagnosticsSchema() schema.SingleNestedAttribute {
	attrs := map[string]schema.Attribute{}
	titles := map[string]string{
		"evaluation_tracing": "tracing event matching",
		"delivery_results":   "retaining delivery results (service hook subscriptions)",
		"delivery_tracing":   "tracing notification delivery",
	}
	for _, p := range notifSubDiagnosticsFullTracings {
		attrs[p+"_enabled"] = schema.BoolAttribute{Computed: true, Description: "Whether " + titles[p] + " is enabled."}
		attrs[p+"_start_date"] = schema.StringAttribute{Computed: true, Description: "RFC 3339 time at which " + titles[p] + " started."}
		attrs[p+"_end_date"] = schema.StringAttribute{Computed: true, Description: "RFC 3339 time until which " + titles[p] + " runs."}
		attrs[p+"_max_traced_entries"] = schema.Int64Attribute{Computed: true, Description: "Maximum number of entries recorded when " + titles[p] + "."}
		attrs[p+"_traced_entries"] = schema.Int64Attribute{Computed: true, Description: "Remaining entry count for " + titles[p] + "."}
	}
	return schema.SingleNestedAttribute{
		Computed: true,
		Description: "Read-only diagnostics state of the subscription. The service omits a tracing block that " +
			"was never switched on, in which case its `*_enabled` flag is false and its other values are null.",
		Attributes: attrs,
	}
}

func notifSubTimeValue(t *azuredevops.Time) attr.Value {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

func notifSubIntValue(i *int) attr.Value {
	if i == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*i))
}

func notifSubTracingEnabled(t *notificationapi.SubscriptionTracing) bool {
	return t != nil && t.Enabled != nil && *t.Enabled
}

// notifSubDiagnosticsFlatten maps the embedded diagnostics to the always-known state object.
func notifSubDiagnosticsFlatten(d *notificationapi.SubscriptionDiagnostics) types.Object {
	if d == nil {
		d = &notificationapi.SubscriptionDiagnostics{}
	}
	values := map[string]attr.Value{}
	tracings := map[string]*notificationapi.SubscriptionTracing{
		"evaluation_tracing": d.EvaluationTracing,
		"delivery_results":   d.DeliveryResults,
		"delivery_tracing":   d.DeliveryTracing,
	}
	for _, p := range notifSubDiagnosticsFullTracings {
		t := tracings[p]
		values[p+"_enabled"] = types.BoolValue(notifSubTracingEnabled(t))
		if t == nil {
			t = &notificationapi.SubscriptionTracing{}
		}
		values[p+"_start_date"] = notifSubTimeValue(t.StartDate)
		values[p+"_end_date"] = notifSubTimeValue(t.EndDate)
		values[p+"_max_traced_entries"] = notifSubIntValue(t.MaxTracedEntries)
		values[p+"_traced_entries"] = notifSubIntValue(t.TracedEntries)
	}
	return types.ObjectValueMust(notifSubDiagnosticsAttrTypes(), values)
}

// ── user_settings ─────────────────────────────────────────────────────────────

const notifSubUserOptedOut = "opted_out"

func notifSubUserSettingsAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{notifSubUserOptedOut: types.BoolType}
}

func notifSubUserSettingsSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed: true,
		Description: "Settings of the calling identity for a group subscription. The service reports them only for " +
			"subscriptions shared with a group or team; for a personal subscription this is null.",
		Attributes: map[string]schema.Attribute{
			notifSubUserOptedOut: schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the calling identity opted out of receiving the group subscription.",
			},
		},
	}
}

// notifSubUserSettingsFlatten maps the user settings to the state object; absent settings are a null object.
func notifSubUserSettingsFlatten(settings *notificationapi.SubscriptionUserSettings) types.Object {
	if settings == nil {
		return types.ObjectNull(notifSubUserSettingsAttrTypes())
	}
	return types.ObjectValueMust(notifSubUserSettingsAttrTypes(), map[string]attr.Value{
		notifSubUserOptedOut: types.BoolPointerValue(settings.OptedOut),
	})
}
