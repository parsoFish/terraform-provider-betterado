package testplan

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/testflakysettings"
)

// testFlakySettingsModel is the state model of betterado_test_flaky_settings, resource
// and data source alike.
type testFlakySettingsModel struct {
	ID                          types.String `tfsdk:"id"`
	ProjectID                   types.String `tfsdk:"project_id"`
	FlakyDetectionType          types.String `tfsdk:"flaky_detection_type"`
	AllPipelinesAllowed         types.Bool   `tfsdk:"all_pipelines_allowed"`
	AllowedPipelineIDs          types.Set    `tfsdk:"allowed_pipeline_ids"`
	FlakyInSummaryReport        types.Bool   `tfsdk:"flaky_in_summary_report"`
	ManualMarkUnmarkFlaky       types.Bool   `tfsdk:"manual_mark_unmark_flaky"`
	IsFlakyBugCreated           types.Bool   `tfsdk:"is_flaky_bug_created"`
	AdvancedSystemDetectionMode types.String `tfsdk:"advanced_system_detection_mode"`
}

// testFlakySettingsKnown reports whether a planned value carries something to send.
func testFlakySettingsKnown(v attr.Value) bool {
	return !v.IsNull() && !v.IsUnknown()
}

// testFlakySettingsExpand builds the settings a plan fixes: a value that is null or
// unknown in the plan is left out.
func testFlakySettingsExpand(ctx context.Context, m *testFlakySettingsModel) (*testflakysettings.FlakySettings, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := &testflakysettings.FlakySettings{}
	if testFlakySettingsKnown(m.AdvancedSystemDetectionMode) {
		out.AdvancedSystemDetectionMode = converter.String(m.AdvancedSystemDetectionMode.ValueString())
	}
	if testFlakySettingsKnown(m.FlakyInSummaryReport) {
		out.FlakyInSummaryReport = converter.Bool(m.FlakyInSummaryReport.ValueBool())
	}
	if testFlakySettingsKnown(m.IsFlakyBugCreated) {
		out.IsFlakyBugCreated = converter.Bool(m.IsFlakyBugCreated.ValueBool())
	}
	if testFlakySettingsKnown(m.ManualMarkUnmarkFlaky) {
		out.ManualMarkUnmarkFlaky = converter.Bool(m.ManualMarkUnmarkFlaky.ValueBool())
	}

	detection := &testflakysettings.FlakyDetection{}
	if testFlakySettingsKnown(m.FlakyDetectionType) {
		detection.FlakyDetectionType = converter.String(m.FlakyDetectionType.ValueString())
	}
	pipelines := &testflakysettings.FlakyDetectionPipelines{}
	if testFlakySettingsKnown(m.AllPipelinesAllowed) {
		pipelines.IsAllPipelinesAllowed = converter.Bool(m.AllPipelinesAllowed.ValueBool())
	}
	if testFlakySettingsKnown(m.AllowedPipelineIDs) {
		var ids []int64
		diags.Append(m.AllowedPipelineIDs.ElementsAs(ctx, &ids, false)...)
		allowed := make([]int, 0, len(ids))
		for _, id := range ids {
			allowed = append(allowed, int(id))
		}
		sort.Ints(allowed)
		pipelines.AllowedPipelines = &allowed
	}
	// The service refuses a pipelines list next to custom detection.
	custom := detection.FlakyDetectionType != nil && *detection.FlakyDetectionType == testflakysettings.FlakyDetectionTypeCustom
	if !custom && (pipelines.IsAllPipelinesAllowed != nil || pipelines.AllowedPipelines != nil) {
		detection.FlakyDetectionPipelines = pipelines
	}
	if detection.FlakyDetectionType != nil || detection.FlakyDetectionPipelines != nil {
		out.FlakyDetection = detection
	}
	return out, diags
}

// testFlakySettingsMerge returns planned with every value it leaves out taken from
// fallback, so that a write always carries a complete object.
func testFlakySettingsMerge(planned, fallback *testflakysettings.FlakySettings) *testflakysettings.FlakySettings {
	out := *planned
	if out.AdvancedSystemDetectionMode == nil {
		out.AdvancedSystemDetectionMode = fallback.AdvancedSystemDetectionMode
	}
	if out.FlakyInSummaryReport == nil {
		out.FlakyInSummaryReport = fallback.FlakyInSummaryReport
	}
	if out.IsFlakyBugCreated == nil {
		out.IsFlakyBugCreated = fallback.IsFlakyBugCreated
	}
	if out.ManualMarkUnmarkFlaky == nil {
		out.ManualMarkUnmarkFlaky = fallback.ManualMarkUnmarkFlaky
	}

	detection := testflakysettings.FlakyDetection{}
	if out.FlakyDetection != nil {
		detection = *out.FlakyDetection
	}
	if fallback.FlakyDetection != nil {
		if detection.FlakyDetectionType == nil {
			detection.FlakyDetectionType = fallback.FlakyDetection.FlakyDetectionType
		}
		pipelines := testflakysettings.FlakyDetectionPipelines{}
		if detection.FlakyDetectionPipelines != nil {
			pipelines = *detection.FlakyDetectionPipelines
		}
		if fallback.FlakyDetection.FlakyDetectionPipelines != nil {
			if pipelines.IsAllPipelinesAllowed == nil {
				pipelines.IsAllPipelinesAllowed = fallback.FlakyDetection.FlakyDetectionPipelines.IsAllPipelinesAllowed
			}
			if pipelines.AllowedPipelines == nil {
				pipelines.AllowedPipelines = fallback.FlakyDetection.FlakyDetectionPipelines.AllowedPipelines
			}
		}
		detection.FlakyDetectionPipelines = &pipelines
	}
	if detection.FlakyDetectionType != nil || detection.FlakyDetectionPipelines != nil {
		out.FlakyDetection = &detection
	}
	return &out
}

// testFlakySettingsFlatten maps what the service reports onto the model. A value the
// service does not report is null.
func testFlakySettingsFlatten(ctx context.Context, got *testflakysettings.FlakySettings, m *testFlakySettingsModel) diag.Diagnostics {
	var diags diag.Diagnostics
	m.AdvancedSystemDetectionMode = testFlakySettingsString(got.AdvancedSystemDetectionMode)
	m.FlakyInSummaryReport = testFlakySettingsBool(got.FlakyInSummaryReport)
	m.IsFlakyBugCreated = testFlakySettingsBool(got.IsFlakyBugCreated)
	m.ManualMarkUnmarkFlaky = testFlakySettingsBool(got.ManualMarkUnmarkFlaky)

	m.FlakyDetectionType = types.StringNull()
	m.AllPipelinesAllowed = types.BoolNull()
	m.AllowedPipelineIDs = types.SetNull(types.Int64Type)
	if got.FlakyDetection == nil {
		return diags
	}
	m.FlakyDetectionType = testFlakySettingsString(got.FlakyDetection.FlakyDetectionType)
	if pipelines := got.FlakyDetection.FlakyDetectionPipelines; pipelines != nil {
		m.AllPipelinesAllowed = testFlakySettingsBool(pipelines.IsAllPipelinesAllowed)
		if pipelines.AllowedPipelines != nil {
			ids := make([]int64, 0, len(*pipelines.AllowedPipelines))
			for _, id := range *pipelines.AllowedPipelines {
				ids = append(ids, int64(id))
			}
			set, d := types.SetValueFrom(ctx, types.Int64Type, ids)
			diags.Append(d...)
			m.AllowedPipelineIDs = set
		}
	}
	return diags
}

func testFlakySettingsString(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

func testFlakySettingsBool(v *bool) types.Bool {
	if v == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*v)
}

// testFlakySettingsUnapplied names the sent values the service does not report yet.
func testFlakySettingsUnapplied(sent, got *testflakysettings.FlakySettings) []string {
	var pending []string
	if sent.AdvancedSystemDetectionMode != nil && !testFlakySettingsEqual(sent.AdvancedSystemDetectionMode, got.AdvancedSystemDetectionMode) {
		pending = append(pending, "advanced_system_detection_mode")
	}
	if sent.FlakyInSummaryReport != nil && !testFlakySettingsEqual(sent.FlakyInSummaryReport, got.FlakyInSummaryReport) {
		pending = append(pending, "flaky_in_summary_report")
	}
	if sent.IsFlakyBugCreated != nil && !testFlakySettingsEqual(sent.IsFlakyBugCreated, got.IsFlakyBugCreated) {
		pending = append(pending, "is_flaky_bug_created")
	}
	if sent.ManualMarkUnmarkFlaky != nil && !testFlakySettingsEqual(sent.ManualMarkUnmarkFlaky, got.ManualMarkUnmarkFlaky) {
		pending = append(pending, "manual_mark_unmark_flaky")
	}
	if sent.FlakyDetection == nil {
		return pending
	}
	gotDetection := got.FlakyDetection
	if gotDetection == nil {
		gotDetection = &testflakysettings.FlakyDetection{}
	}
	if sent.FlakyDetection.FlakyDetectionType != nil && !testFlakySettingsEqual(sent.FlakyDetection.FlakyDetectionType, gotDetection.FlakyDetectionType) {
		pending = append(pending, "flaky_detection_type")
	}
	if sentPipelines := sent.FlakyDetection.FlakyDetectionPipelines; sentPipelines != nil {
		gotPipelines := gotDetection.FlakyDetectionPipelines
		if gotPipelines == nil {
			gotPipelines = &testflakysettings.FlakyDetectionPipelines{}
		}
		if sentPipelines.IsAllPipelinesAllowed != nil && !testFlakySettingsEqual(sentPipelines.IsAllPipelinesAllowed, gotPipelines.IsAllPipelinesAllowed) {
			pending = append(pending, "all_pipelines_allowed")
		}
		if sentPipelines.AllowedPipelines != nil && !testFlakySettingsSameIDs(*sentPipelines.AllowedPipelines, gotPipelines.AllowedPipelines) {
			pending = append(pending, "allowed_pipeline_ids")
		}
	}
	return pending
}

func testFlakySettingsEqual[T comparable](sent, got *T) bool {
	return got != nil && *sent == *got
}

// testFlakySettingsSameIDs compares two id lists as sets; an absent list is empty.
func testFlakySettingsSameIDs(sent []int, got *[]int) bool {
	var have []int
	if got != nil {
		have = *got
	}
	want := append([]int(nil), sent...)
	have = append([]int(nil), have...)
	sort.Ints(want)
	sort.Ints(have)
	if len(want) != len(have) {
		return false
	}
	for i := range want {
		if want[i] != have[i] {
			return false
		}
	}
	return true
}
