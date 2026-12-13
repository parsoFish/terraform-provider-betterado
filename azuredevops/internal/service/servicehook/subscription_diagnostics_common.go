package servicehook

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

const (
	diagnosticsSettleTimeout  = 30 * time.Second
	diagnosticsSettleInterval = time.Second
)

// subscriptionIDPattern matches the canonical textual form of a subscription id.
var subscriptionIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// diagnosticsSettleWait bounds the read-after-write poll; tests shorten it.
var diagnosticsSettleWait = struct {
	timeout  time.Duration
	interval time.Duration
}{diagnosticsSettleTimeout, diagnosticsSettleInterval}

// tracingAttrTypes is the object type of one diagnostic setting
// (delivery_results, delivery_tracing, evaluation_tracing).
var tracingAttrTypes = map[string]attr.Type{
	"enabled":            types.BoolType,
	"start_date":         types.StringType,
	"end_date":           types.StringType,
	"max_traced_entries": types.Int64Type,
	"traced_entries":     types.Int64Type,
}

// subscriptionDiagnosticsModel is the state of the resource and, with only
// subscription_id configured, of the data source.
type subscriptionDiagnosticsModel struct {
	ID                types.String `tfsdk:"id"`
	SubscriptionID    types.String `tfsdk:"subscription_id"`
	DeliveryResults   types.Object `tfsdk:"delivery_results"`
	DeliveryTracing   types.Object `tfsdk:"delivery_tracing"`
	EvaluationTracing types.Object `tfsdk:"evaluation_tracing"`
}

// tracingModel is one diagnostic setting as the user sees it.
type tracingModel struct {
	Enabled          types.Bool   `tfsdk:"enabled"`
	StartDate        types.String `tfsdk:"start_date"`
	EndDate          types.String `tfsdk:"end_date"`
	MaxTracedEntries types.Int64  `tfsdk:"max_traced_entries"`
	TracedEntries    types.Int64  `tfsdk:"traced_entries"`
}

// expandTracingEnabled returns the writable part of one setting, or nil when
// the user did not set `enabled` (null or unknown), so it is left untouched.
func expandTracingEnabled(ctx context.Context, obj types.Object) (*notification.UpdateSubscripitonTracingParameters, diag.Diagnostics) {
	if obj.IsNull() || obj.IsUnknown() {
		return nil, nil
	}
	var m tracingModel
	diags := obj.As(ctx, &m, basetypes.ObjectAsOptions{})
	if diags.HasError() {
		return nil, diags
	}
	if m.Enabled.IsNull() || m.Enabled.IsUnknown() {
		return nil, nil
	}
	enabled := m.Enabled.ValueBool()
	return &notification.UpdateSubscripitonTracingParameters{Enabled: &enabled}, nil
}

// expandDiagnosticsParameters builds the PUT body from the planned model.
// delivery_results is not part of it: the service rejects a write to it
// ("This subscription does not support tracing delivery results": seen live on
// both webhook and storage queue subscriptions, the two consumers this provider
// manages), so it is read-only here.
func expandDiagnosticsParameters(ctx context.Context, model subscriptionDiagnosticsModel) (*notification.UpdateSubscripitonDiagnosticsParameters, diag.Diagnostics) {
	var diags diag.Diagnostics
	params := &notification.UpdateSubscripitonDiagnosticsParameters{}
	var d diag.Diagnostics
	params.DeliveryTracing, d = expandTracingEnabled(ctx, model.DeliveryTracing)
	diags.Append(d...)
	params.EvaluationTracing, d = expandTracingEnabled(ctx, model.EvaluationTracing)
	diags.Append(d...)
	return params, diags
}

// diagnosticsParametersEmpty reports whether nothing would be written.
func diagnosticsParametersEmpty(p *notification.UpdateSubscripitonDiagnosticsParameters) bool {
	return p.DeliveryTracing == nil && p.EvaluationTracing == nil
}

// diagnosticsPrior is the adoption record: the two writable switches. Delivery results are
// read-only and the dates and entry counts belong to the service's tracing run, so none of
// them is recorded.
type diagnosticsPrior struct {
	DeliveryTracing   bool `json:"delivery_tracing"`
	EvaluationTracing bool `json:"evaluation_tracing"`
}

// diagnosticsPriorOf reads the two switches from the service's answer. The service omits a
// setting that is switched off.
func diagnosticsPriorOf(d *notification.SubscriptionDiagnostics) diagnosticsPrior {
	on := func(t *notification.SubscriptionTracing) bool { return t != nil && t.Enabled != nil && *t.Enabled }
	if d == nil {
		return diagnosticsPrior{}
	}
	return diagnosticsPrior{DeliveryTracing: on(d.DeliveryTracing), EvaluationTracing: on(d.EvaluationTracing)}
}

// diagnosticsParametersFor is the PUT body that sets both writable switches to the recorded values.
func diagnosticsParametersFor(p diagnosticsPrior) *notification.UpdateSubscripitonDiagnosticsParameters {
	delivery, evaluation := p.DeliveryTracing, p.EvaluationTracing
	return &notification.UpdateSubscripitonDiagnosticsParameters{
		DeliveryTracing:   &notification.UpdateSubscripitonTracingParameters{Enabled: &delivery},
		EvaluationTracing: &notification.UpdateSubscripitonTracingParameters{Enabled: &evaluation},
	}
}

// flattenTracing converts one API setting to an object value. The service
// omits a setting that is switched off, so a missing one is an object with
// enabled = false and no dates or counts.
func flattenTracing(ctx context.Context, t *notification.SubscriptionTracing) (types.Object, diag.Diagnostics) {
	if t == nil {
		t = &notification.SubscriptionTracing{}
	}
	m := tracingModel{
		Enabled:          types.BoolValue(t.Enabled != nil && *t.Enabled),
		StartDate:        flattenTime(t.StartDate),
		EndDate:          flattenTime(t.EndDate),
		MaxTracedEntries: intPointerValue(t.MaxTracedEntries),
		TracedEntries:    intPointerValue(t.TracedEntries),
	}
	return types.ObjectValueFrom(ctx, tracingAttrTypes, m)
}

// flattenDiagnostics writes the API object into the model, keeping id and
// subscription_id as they are.
func flattenDiagnostics(ctx context.Context, subscriptionID string, d *notification.SubscriptionDiagnostics, model *subscriptionDiagnosticsModel) diag.Diagnostics {
	var diags, dd diag.Diagnostics
	if d == nil {
		d = &notification.SubscriptionDiagnostics{}
	}
	model.ID = types.StringValue(subscriptionID)
	model.SubscriptionID = types.StringValue(subscriptionID)
	model.DeliveryResults, dd = flattenTracing(ctx, d.DeliveryResults)
	diags.Append(dd...)
	model.DeliveryTracing, dd = flattenTracing(ctx, d.DeliveryTracing)
	diags.Append(dd...)
	model.EvaluationTracing, dd = flattenTracing(ctx, d.EvaluationTracing)
	diags.Append(dd...)
	return diags
}

// diagnosticsReflect reports whether the settings the write asked for are what
// the service now returns.
func diagnosticsReflect(want *notification.UpdateSubscripitonDiagnosticsParameters, got *notification.SubscriptionDiagnostics) bool {
	if got == nil {
		return false
	}
	match := func(w *notification.UpdateSubscripitonTracingParameters, g *notification.SubscriptionTracing) bool {
		if w == nil || w.Enabled == nil {
			return true
		}
		// A setting that is off is omitted by the service.
		on := g != nil && g.Enabled != nil && *g.Enabled
		return on == *w.Enabled
	}
	return match(want.DeliveryTracing, got.DeliveryTracing) &&
		match(want.EvaluationTracing, got.EvaluationTracing)
}

// putDiagnostics writes the settings and returns the state they produced. The
// service is eventually consistent: the PUT response is trusted only when it is
// complete and shows what was written, otherwise the GET is polled (bounded,
// honouring ctx) until it does.
func putDiagnostics(ctx context.Context, c servicehooks.Client, subscriptionID string, params *notification.UpdateSubscripitonDiagnosticsParameters) (*notification.SubscriptionDiagnostics, error) {
	return putDiagnosticsThen(ctx, c, subscriptionID, params, nil)
}

// putDiagnosticsThen is putDiagnostics with a hook that runs as soon as the service has accepted
// the write, before the poll that can still fail.
func putDiagnosticsThen(ctx context.Context, c servicehooks.Client, subscriptionID string, params *notification.UpdateSubscripitonDiagnosticsParameters, accepted func()) (*notification.SubscriptionDiagnostics, error) {
	written, err := c.UpdateSubscriptionDiagnostics(ctx, servicehooks.UpdateSubscriptionDiagnosticsArgs{
		SubscriptionId:   &subscriptionID,
		UpdateParameters: params,
	})
	if err != nil {
		return nil, err
	}
	if accepted != nil {
		accepted()
	}
	// The service's PUT response carries only the settings that were written; it
	// omits delivery_results, so it is trusted only when complete.
	if written != nil && written.DeliveryResults != nil && diagnosticsReflect(params, written) {
		return written, nil
	}

	got, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("diagnostics of subscription %s to reflect the written settings", subscriptionID),
		Timeout:  diagnosticsSettleWait.timeout,
		Interval: diagnosticsSettleWait.interval,
	}, func(ctx context.Context) (*notification.SubscriptionDiagnostics, bool, error) {
		got, err := c.GetSubscriptionDiagnostics(ctx, servicehooks.GetSubscriptionDiagnosticsArgs{SubscriptionId: &subscriptionID})
		if err != nil {
			return nil, false, err
		}
		return got, diagnosticsReflect(params, got), nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("diagnostics of subscription %s did not reflect the written settings within %s", subscriptionID, t.Timeout)
		})
	}
	return got, nil
}

// flattenTime renders an API timestamp as RFC 3339 in UTC; absent or zero is null.
func flattenTime(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

func intPointerValue(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}
