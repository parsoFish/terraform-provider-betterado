package notification

import (
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
)

// notifDiagModel is the Terraform model shared by the
// betterado_notification_subscription_diagnostics resource and data source.
// Every tracing block of the API (deliveryResults, deliveryTracing,
// evaluationTracing) is flattened to six attributes.
type notifDiagModel struct {
	ID             types.String `tfsdk:"id"`
	SubscriptionID types.String `tfsdk:"subscription_id"`

	DeliveryResultsEnabled          types.Bool   `tfsdk:"delivery_results_enabled"`
	DeliveryResultsStartDate        types.String `tfsdk:"delivery_results_start_date"`
	DeliveryResultsEndDate          types.String `tfsdk:"delivery_results_end_date"`
	DeliveryResultsMaxTracedEntries types.Int64  `tfsdk:"delivery_results_max_traced_entries"`
	DeliveryResultsTracedEntries    types.Int64  `tfsdk:"delivery_results_traced_entries"`

	DeliveryTracingEnabled          types.Bool   `tfsdk:"delivery_tracing_enabled"`
	DeliveryTracingStartDate        types.String `tfsdk:"delivery_tracing_start_date"`
	DeliveryTracingEndDate          types.String `tfsdk:"delivery_tracing_end_date"`
	DeliveryTracingMaxTracedEntries types.Int64  `tfsdk:"delivery_tracing_max_traced_entries"`
	DeliveryTracingTracedEntries    types.Int64  `tfsdk:"delivery_tracing_traced_entries"`

	EvaluationTracingEnabled          types.Bool   `tfsdk:"evaluation_tracing_enabled"`
	EvaluationTracingStartDate        types.String `tfsdk:"evaluation_tracing_start_date"`
	EvaluationTracingEndDate          types.String `tfsdk:"evaluation_tracing_end_date"`
	EvaluationTracingMaxTracedEntries types.Int64  `tfsdk:"evaluation_tracing_max_traced_entries"`
	EvaluationTracingTracedEntries    types.Int64  `tfsdk:"evaluation_tracing_traced_entries"`
}

// notifDiagTracing is the flattened form of one SubscriptionTracing block.
type notifDiagTracing struct {
	Enabled          types.Bool
	StartDate        types.String
	EndDate          types.String
	MaxTracedEntries types.Int64
	TracedEntries    types.Int64
}

// notifDiagFlattenTracing maps one API tracing block to its attributes. The
// previous enabled value is kept when the API omits the flag and the previous
// value is known; otherwise an omitted flag means tracing is off. Every returned
// value is known, so state never holds an unknown after apply.
func notifDiagFlattenTracing(t *notificationapi.SubscriptionTracing, prevEnabled types.Bool) notifDiagTracing {
	out := notifDiagTracing{
		Enabled:          prevEnabled,
		StartDate:        types.StringNull(),
		EndDate:          types.StringNull(),
		MaxTracedEntries: types.Int64Null(),
		TracedEntries:    types.Int64Null(),
	}
	if t != nil {
		if t.Enabled != nil {
			out.Enabled = types.BoolValue(*t.Enabled)
		}
		if t.StartDate != nil && !t.StartDate.Time.IsZero() {
			out.StartDate = types.StringValue(t.StartDate.Time.UTC().Format(time.RFC3339Nano))
		}
		if t.EndDate != nil && !t.EndDate.Time.IsZero() {
			out.EndDate = types.StringValue(t.EndDate.Time.UTC().Format(time.RFC3339Nano))
		}
		if t.MaxTracedEntries != nil {
			out.MaxTracedEntries = types.Int64Value(int64(*t.MaxTracedEntries))
		}
		if t.TracedEntries != nil {
			out.TracedEntries = types.Int64Value(int64(*t.TracedEntries))
		}
	}
	if out.Enabled.IsNull() || out.Enabled.IsUnknown() {
		out.Enabled = types.BoolValue(false)
	}
	return out
}

// notifDiagFlatten writes an API diagnostics object into the model. The
// subscription id is the resource id. A nil response leaves the model as is.
func notifDiagFlatten(subscriptionID string, d *notificationapi.SubscriptionDiagnostics, m *notifDiagModel) {
	m.ID = types.StringValue(subscriptionID)
	m.SubscriptionID = types.StringValue(subscriptionID)

	var results, delivery, evaluation *notificationapi.SubscriptionTracing
	if d != nil {
		results, delivery, evaluation = d.DeliveryResults, d.DeliveryTracing, d.EvaluationTracing
	}

	r := notifDiagFlattenTracing(results, m.DeliveryResultsEnabled)
	m.DeliveryResultsEnabled, m.DeliveryResultsStartDate, m.DeliveryResultsEndDate = r.Enabled, r.StartDate, r.EndDate
	m.DeliveryResultsMaxTracedEntries, m.DeliveryResultsTracedEntries = r.MaxTracedEntries, r.TracedEntries

	dt := notifDiagFlattenTracing(delivery, m.DeliveryTracingEnabled)
	m.DeliveryTracingEnabled, m.DeliveryTracingStartDate, m.DeliveryTracingEndDate = dt.Enabled, dt.StartDate, dt.EndDate
	m.DeliveryTracingMaxTracedEntries, m.DeliveryTracingTracedEntries = dt.MaxTracedEntries, dt.TracedEntries

	e := notifDiagFlattenTracing(evaluation, m.EvaluationTracingEnabled)
	m.EvaluationTracingEnabled, m.EvaluationTracingStartDate, m.EvaluationTracingEndDate = e.Enabled, e.StartDate, e.EndDate
	m.EvaluationTracingMaxTracedEntries, m.EvaluationTracingTracedEntries = e.MaxTracedEntries, e.TracedEntries
}

// notifDiagTracingParams builds the update parameters for one switch, or nil
// when the plan leaves it unset (null or unknown): an unset switch is not sent.
func notifDiagTracingParams(enabled types.Bool) *notificationapi.UpdateSubscripitonTracingParameters {
	if enabled.IsNull() || enabled.IsUnknown() {
		return nil
	}
	v := enabled.ValueBool()
	return &notificationapi.UpdateSubscripitonTracingParameters{Enabled: &v}
}

// notifDiagExpandUpdate converts the planned switches to API update parameters.
// It returns nil when no switch is set.
func notifDiagExpandUpdate(m *notifDiagModel) *notificationapi.UpdateSubscripitonDiagnosticsParameters {
	p := &notificationapi.UpdateSubscripitonDiagnosticsParameters{
		DeliveryResults:   notifDiagTracingParams(m.DeliveryResultsEnabled),
		DeliveryTracing:   notifDiagTracingParams(m.DeliveryTracingEnabled),
		EvaluationTracing: notifDiagTracingParams(m.EvaluationTracingEnabled),
	}
	if p.DeliveryResults == nil && p.DeliveryTracing == nil && p.EvaluationTracing == nil {
		return nil
	}
	return p
}

// notifDiagDisableAll is the update parameter set that switches every tracing
// block off. It is what destroy sends: the diagnostics object lives and dies
// with its subscription, so removing the resource restores the off default.
func notifDiagDisableAll() *notificationapi.UpdateSubscripitonDiagnosticsParameters {
	off := false
	return &notificationapi.UpdateSubscripitonDiagnosticsParameters{
		DeliveryResults:   &notificationapi.UpdateSubscripitonTracingParameters{Enabled: &off},
		DeliveryTracing:   &notificationapi.UpdateSubscripitonTracingParameters{Enabled: &off},
		EvaluationTracing: &notificationapi.UpdateSubscripitonTracingParameters{Enabled: &off},
	}
}
