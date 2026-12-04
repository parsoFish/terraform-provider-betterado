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
// when it has nothing to send: the plan leaves it unset (null or unknown), or
// it equals the prior value. Not re-sending an unchanged switch matters because
// the service rejects a switch the subscription does not support (delivery
// results exist only for Service Hooks subscriptions), even when it is false.
func notifDiagTracingParams(plan, prior types.Bool) *notificationapi.UpdateSubscripitonTracingParameters {
	if plan.IsNull() || plan.IsUnknown() {
		return nil
	}
	if !prior.IsNull() && !prior.IsUnknown() && prior.ValueBool() == plan.ValueBool() {
		return nil
	}
	v := plan.ValueBool()
	return &notificationapi.UpdateSubscripitonTracingParameters{Enabled: &v}
}

// notifDiagExpandUpdate converts the planned switches to API update parameters,
// leaving out the ones that equal prior (pass nil on create). It returns nil
// when there is nothing to send.
func notifDiagExpandUpdate(plan, prior *notifDiagModel) *notificationapi.UpdateSubscripitonDiagnosticsParameters {
	var pr, pd, pe types.Bool = types.BoolNull(), types.BoolNull(), types.BoolNull()
	if prior != nil {
		pr, pd, pe = prior.DeliveryResultsEnabled, prior.DeliveryTracingEnabled, prior.EvaluationTracingEnabled
	}
	p := &notificationapi.UpdateSubscripitonDiagnosticsParameters{
		DeliveryResults:   notifDiagTracingParams(plan.DeliveryResultsEnabled, pr),
		DeliveryTracing:   notifDiagTracingParams(plan.DeliveryTracingEnabled, pd),
		EvaluationTracing: notifDiagTracingParams(plan.EvaluationTracingEnabled, pe),
	}
	if p.DeliveryResults == nil && p.DeliveryTracing == nil && p.EvaluationTracing == nil {
		return nil
	}
	return p
}

// notifDiagDisableEnabled is the update parameter set that switches off every
// tracing block the state holds as enabled. It is what destroy sends: the
// diagnostics live and die with their subscription, so removing the resource
// restores the off default. Blocks already off are not sent (the service
// rejects a block the subscription does not support). It returns nil when
// nothing is enabled.
func notifDiagDisableEnabled(m *notifDiagModel) *notificationapi.UpdateSubscripitonDiagnosticsParameters {
	off := func(enabled types.Bool) *notificationapi.UpdateSubscripitonTracingParameters {
		if !enabled.ValueBool() {
			return nil
		}
		v := false
		return &notificationapi.UpdateSubscripitonTracingParameters{Enabled: &v}
	}
	p := &notificationapi.UpdateSubscripitonDiagnosticsParameters{
		DeliveryResults:   off(m.DeliveryResultsEnabled),
		DeliveryTracing:   off(m.DeliveryTracingEnabled),
		EvaluationTracing: off(m.EvaluationTracingEnabled),
	}
	if p.DeliveryResults == nil && p.DeliveryTracing == nil && p.EvaluationTracing == nil {
		return nil
	}
	return p
}
