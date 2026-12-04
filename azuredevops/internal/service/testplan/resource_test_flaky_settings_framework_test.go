//go:build all || resource_test_flaky_settings

package testplan

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	resourceschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/testflakysettings"
)

const testFlakySettingsTestProject = "22222222-2222-2222-2222-222222222222"

// testFlakySettingsFake is a scripted testflakysettings.Client: every read answers the
// next reading of the script (the last one repeats), every update is recorded.
type testFlakySettingsFake struct {
	reads     []*testflakysettings.FlakySettings
	readErr   error
	updateErr error
	reading   int
	sent      []*testflakysettings.FlakySettings
}

func (f *testFlakySettingsFake) GetFlakySettings(context.Context, string) (*testflakysettings.FlakySettings, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	i := f.reading
	if i >= len(f.reads) {
		i = len(f.reads) - 1
	}
	f.reading++
	return f.reads[i], nil
}

func (f *testFlakySettingsFake) UpdateFlakySettings(_ context.Context, _ string, s *testflakysettings.FlakySettings) (*testflakysettings.FlakySettings, error) {
	f.sent = append(f.sent, s)
	return nil, f.updateErr
}

func testFlakySettingsTestResource(f *testFlakySettingsFake) *TestFlakySettingsResource {
	return &TestFlakySettingsResource{client: &client.AggregatedClient{TestFlakySettingsClient: f, Ctx: context.Background()}}
}

func testFlakySettingsFastSettle(t *testing.T) {
	t.Helper()
	timeout, interval := testSingletonSettleTimeout, testSingletonSettleInterval
	testSingletonSettleTimeout, testSingletonSettleInterval = 50*time.Millisecond, time.Millisecond
	t.Cleanup(func() { testSingletonSettleTimeout, testSingletonSettleInterval = timeout, interval })
}

// testFlakySettingsServed is what a project reports, as the live service does.
func testFlakySettingsServed(summary, manual bool, kind string) *testflakysettings.FlakySettings {
	return &testflakysettings.FlakySettings{
		AdvancedSystemDetectionMode: converter.String("disabled"),
		FlakyDetection: &testflakysettings.FlakyDetection{
			FlakyDetectionType:      converter.String(kind),
			FlakyDetectionPipelines: &testflakysettings.FlakyDetectionPipelines{IsAllPipelinesAllowed: converter.Bool(true)},
		},
		FlakyInSummaryReport:  converter.Bool(summary),
		ManualMarkUnmarkFlaky: converter.Bool(manual),
	}
}

func testFlakySettingsOpenPlan() testFlakySettingsModel {
	return testFlakySettingsModel{
		ID:                          types.StringUnknown(),
		ProjectID:                   types.StringValue(testFlakySettingsTestProject),
		FlakyDetectionType:          types.StringUnknown(),
		AllPipelinesAllowed:         types.BoolUnknown(),
		AllowedPipelineIDs:          types.SetUnknown(types.Int64Type),
		FlakyInSummaryReport:        types.BoolUnknown(),
		ManualMarkUnmarkFlaky:       types.BoolUnknown(),
		IsFlakyBugCreated:           types.BoolUnknown(),
		AdvancedSystemDetectionMode: types.StringUnknown(),
	}
}

func testFlakySettingsAnyUnknown(m testFlakySettingsModel) bool {
	return m.ID.IsUnknown() || m.FlakyDetectionType.IsUnknown() || m.AllPipelinesAllowed.IsUnknown() || m.AllowedPipelineIDs.IsUnknown() ||
		m.FlakyInSummaryReport.IsUnknown() || m.ManualMarkUnmarkFlaky.IsUnknown() || m.IsFlakyBugCreated.IsUnknown() ||
		m.AdvancedSystemDetectionMode.IsUnknown()
}

func TestUnitTestFlakySettings_SchemaShape(t *testing.T) {
	var resp resource.SchemaResponse
	NewTestFlakySettingsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	attrs := resp.Schema.Attributes

	assert.True(t, attrs["project_id"].IsRequired())
	for _, name := range []string{
		"flaky_detection_type", "all_pipelines_allowed", "allowed_pipeline_ids", "flaky_in_summary_report",
		"manual_mark_unmark_flaky", "is_flaky_bug_created", "advanced_system_detection_mode",
	} {
		assert.True(t, attrs[name].IsOptional(), name)
		assert.True(t, attrs[name].IsComputed(), name)
	}
}

func TestUnitTestFlakySettings_DetectionTypeValidatorRejectsAnUnknownType(t *testing.T) {
	var resp resource.SchemaResponse
	NewTestFlakySettingsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	attr, ok := resp.Schema.Attributes["flaky_detection_type"].(resourceschema.StringAttribute)
	require.True(t, ok)

	for value, accepted := range map[string]bool{"system": true, "custom": true, "random": false, "": false} {
		var rejected bool
		for _, v := range attr.Validators {
			res := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("flaky_detection_type"), ConfigValue: types.StringValue(value)}, res)
			rejected = rejected || res.Diagnostics.HasError()
		}
		assert.Equal(t, accepted, !rejected, "%q", value)
	}
}

func TestUnitTestFlakySettings_Create_MergesThePlanOverTheOriginalAndRecordsIt(t *testing.T) {
	testFlakySettingsFastSettle(t)
	original := testFlakySettingsServed(true, false, "system")
	after := testFlakySettingsServed(true, true, "system")
	fake := &testFlakySettingsFake{reads: []*testflakysettings.FlakySettings{original, after}}
	r := testFlakySettingsTestResource(fake)
	private := testResultRetentionFakePrivate{}

	plan := testFlakySettingsOpenPlan()
	plan.ManualMarkUnmarkFlaky = types.BoolValue(true)
	diags, wrote := r.createSettings(context.Background(), &plan, private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.True(t, wrote)

	require.Len(t, fake.sent, 1)
	sent := fake.sent[0]
	assert.True(t, *sent.ManualMarkUnmarkFlaky, "the configured value")
	assert.True(t, *sent.FlakyInSummaryReport, "an open value is sent as the project has it")
	assert.Equal(t, "system", *sent.FlakyDetection.FlakyDetectionType)
	assert.True(t, *sent.FlakyDetection.FlakyDetectionPipelines.IsAllPipelinesAllowed)
	assert.Equal(t, "disabled", *sent.AdvancedSystemDetectionMode)

	assert.Equal(t, testFlakySettingsTestProject, plan.ID.ValueString())
	assert.True(t, plan.ManualMarkUnmarkFlaky.ValueBool())
	assert.True(t, plan.IsFlakyBugCreated.IsNull(), "a value the service does not report is null, not unknown")
	assert.True(t, plan.AllowedPipelineIDs.IsNull())
	assert.False(t, testFlakySettingsAnyUnknown(plan), "no attribute may stay unknown after apply")

	var recorded testflakysettings.FlakySettings
	require.NoError(t, json.Unmarshal(private[testFlakySettingsOriginalKey], &recorded))
	assert.False(t, *recorded.ManualMarkUnmarkFlaky, "the original is what the project had before the write")
}

// The service lags behind a write: the first reads still return the old value. Create
// polls until the write shows and never builds state from the stale read.
func TestUnitTestFlakySettings_Create_WaitsForAStaleRead(t *testing.T) {
	testFlakySettingsFastSettle(t)
	stale, fresh := testFlakySettingsServed(true, false, "system"), testFlakySettingsServed(true, true, "system")
	fake := &testFlakySettingsFake{reads: []*testflakysettings.FlakySettings{stale, stale, stale, fresh, stale, fresh}}
	r := testFlakySettingsTestResource(fake)

	plan := testFlakySettingsOpenPlan()
	plan.ManualMarkUnmarkFlaky = types.BoolValue(true)
	diags, wrote := r.createSettings(context.Background(), &plan, testResultRetentionFakePrivate{})
	require.False(t, diags.HasError(), "%v", diags)
	assert.True(t, wrote)
	assert.True(t, plan.ManualMarkUnmarkFlaky.ValueBool())
	assert.Greater(t, fake.reading, 4, "it kept reading until two reads agreed")
}

func TestUnitTestFlakySettings_Create_UnappliedValueTimesOut(t *testing.T) {
	testFlakySettingsFastSettle(t)
	pinned := testFlakySettingsServed(true, false, "system")
	r := testFlakySettingsTestResource(&testFlakySettingsFake{reads: []*testflakysettings.FlakySettings{pinned}})

	plan := testFlakySettingsOpenPlan()
	plan.FlakyDetectionType = types.StringValue("custom")
	diags, wrote := r.createSettings(context.Background(), &plan, testResultRetentionFakePrivate{})
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "flaky_detection_type")
	assert.True(t, wrote, "the settings were written: the resource must be tracked so a destroy restores them")
	assert.Equal(t, "system", plan.FlakyDetectionType.ValueString(), "the state holds what the service reports")
	assert.False(t, testFlakySettingsAnyUnknown(plan))
}

func TestUnitTestFlakySettings_Create_ErrorsBeforeTheWriteStoreNothing(t *testing.T) {
	plan := testFlakySettingsOpenPlan()
	r := testFlakySettingsTestResource(&testFlakySettingsFake{readErr: errors.New("boom")})
	diags, wrote := r.createSettings(context.Background(), &plan, testResultRetentionFakePrivate{})
	require.True(t, diags.HasError())
	assert.False(t, wrote)

	r = testFlakySettingsTestResource(&testFlakySettingsFake{
		reads:     []*testflakysettings.FlakySettings{testFlakySettingsServed(true, false, "system")},
		updateErr: errors.New("refused"),
	})
	diags, wrote = r.createSettings(context.Background(), &plan, testResultRetentionFakePrivate{})
	require.True(t, diags.HasError())
	assert.False(t, wrote, "a refused write leaves nothing to track")
}

func TestUnitTestFlakySettings_RestorePutsTheOriginalBack(t *testing.T) {
	testFlakySettingsFastSettle(t)
	original := testFlakySettingsServed(true, false, "system")
	encoded, err := json.Marshal(original)
	require.NoError(t, err)
	fake := &testFlakySettingsFake{reads: []*testflakysettings.FlakySettings{original}}
	r := testFlakySettingsTestResource(fake)

	diags := r.restore(context.Background(), testFlakySettingsTestProject, testResultRetentionFakePrivate{testFlakySettingsOriginalKey: encoded})
	require.False(t, diags.HasError(), "%v", diags)
	require.Len(t, fake.sent, 1)
	assert.Equal(t, original, fake.sent[0])
}

func TestUnitTestFlakySettings_RestoreWithoutARecordDoesNothing(t *testing.T) {
	fake := &testFlakySettingsFake{}
	diags := testFlakySettingsTestResource(fake).restore(context.Background(), testFlakySettingsTestProject, testResultRetentionFakePrivate{})
	require.False(t, diags.HasError())
	assert.Empty(t, fake.sent)
}

func TestUnitTestFlakySettings_RestoreIgnoresAGoneProjectAndReportsOtherErrors(t *testing.T) {
	encoded, err := json.Marshal(testFlakySettingsServed(true, false, "system"))
	require.NoError(t, err)
	private := testResultRetentionFakePrivate{testFlakySettingsOriginalKey: encoded}

	gone := http.StatusNotFound
	served := []*testflakysettings.FlakySettings{testFlakySettingsServed(true, false, "system")}
	diags := testFlakySettingsTestResource(&testFlakySettingsFake{reads: served, updateErr: azuredevops.WrappedError{StatusCode: &gone}}).
		restore(context.Background(), testFlakySettingsTestProject, private)
	require.False(t, diags.HasError(), "%v", diags)

	diags = testFlakySettingsTestResource(&testFlakySettingsFake{reads: served, updateErr: errors.New("refused")}).
		restore(context.Background(), testFlakySettingsTestProject, private)
	require.True(t, diags.HasError())
}

func TestUnitTestFlakySettings_ExpandLeavesOutWhatThePlanDoesNotFix(t *testing.T) {
	plan := testFlakySettingsOpenPlan()
	got, diags := testFlakySettingsExpand(context.Background(), &plan)
	require.False(t, diags.HasError())
	assert.Equal(t, &testflakysettings.FlakySettings{}, got)

	ids, d := types.SetValueFrom(context.Background(), types.Int64Type, []int64{9, 3})
	require.False(t, d.HasError())
	plan.AllPipelinesAllowed = types.BoolValue(false)
	plan.AllowedPipelineIDs = ids
	got, diags = testFlakySettingsExpand(context.Background(), &plan)
	require.False(t, diags.HasError())
	assert.False(t, *got.FlakyDetection.FlakyDetectionPipelines.IsAllPipelinesAllowed)
	assert.Equal(t, []int{3, 9}, *got.FlakyDetection.FlakyDetectionPipelines.AllowedPipelines)
	assert.Nil(t, got.FlakyDetection.FlakyDetectionType)
}

func TestUnitTestFlakySettings_FlattenRoundTripsAllowedPipelines(t *testing.T) {
	served := testFlakySettingsServed(false, true, "custom")
	served.FlakyDetection.FlakyDetectionPipelines = &testflakysettings.FlakyDetectionPipelines{
		IsAllPipelinesAllowed: converter.Bool(false), AllowedPipelines: &[]int{4, 8},
	}
	served.IsFlakyBugCreated = converter.Bool(true)
	model := testFlakySettingsOpenPlan()
	require.False(t, testFlakySettingsFlatten(context.Background(), served, &model).HasError())

	assert.Equal(t, "custom", model.FlakyDetectionType.ValueString())
	assert.False(t, model.AllPipelinesAllowed.ValueBool())
	var ids []int64
	require.False(t, model.AllowedPipelineIDs.ElementsAs(context.Background(), &ids, false).HasError())
	assert.ElementsMatch(t, []int64{4, 8}, ids)
	assert.False(t, model.FlakyInSummaryReport.ValueBool())
	assert.True(t, model.ManualMarkUnmarkFlaky.ValueBool())
	assert.True(t, model.IsFlakyBugCreated.ValueBool())

	back, diags := testFlakySettingsExpand(context.Background(), &model)
	require.False(t, diags.HasError())
	assert.Empty(t, testFlakySettingsUnapplied(back, served), "what the model sends is what it was read from")
}

func TestUnitTestFlakySettings_UnappliedComparesIdsAsSets(t *testing.T) {
	sent := &testflakysettings.FlakySettings{FlakyDetection: &testflakysettings.FlakyDetection{
		FlakyDetectionPipelines: &testflakysettings.FlakyDetectionPipelines{AllowedPipelines: &[]int{2, 1}},
	}}
	got := &testflakysettings.FlakySettings{FlakyDetection: &testflakysettings.FlakyDetection{
		FlakyDetectionPipelines: &testflakysettings.FlakyDetectionPipelines{AllowedPipelines: &[]int{1, 2}},
	}}
	assert.Empty(t, testFlakySettingsUnapplied(sent, got))
	got.FlakyDetection.FlakyDetectionPipelines.AllowedPipelines = &[]int{1}
	assert.Equal(t, []string{"allowed_pipeline_ids"}, testFlakySettingsUnapplied(sent, got))
	assert.Equal(t, []string{"allowed_pipeline_ids"}, testFlakySettingsUnapplied(sent, &testflakysettings.FlakySettings{}))
}

func TestUnitTestFlakySettings_ReadRemovesAGoneResourceAndReturnsOtherErrors(t *testing.T) {
	model := testFlakySettingsModel{
		ID: types.StringValue(testFlakySettingsTestProject), ProjectID: types.StringValue(testFlakySettingsTestProject),
		FlakyDetectionType: types.StringValue("system"), AllPipelinesAllowed: types.BoolValue(true), AllowedPipelineIDs: types.SetNull(types.Int64Type),
		FlakyInSummaryReport: types.BoolValue(true), ManualMarkUnmarkFlaky: types.BoolValue(false), IsFlakyBugCreated: types.BoolNull(),
		AdvancedSystemDetectionMode: types.StringValue("disabled"),
	}
	for status, removed := range map[int]bool{http.StatusNotFound: true, http.StatusForbidden: false} {
		code := status
		r := testFlakySettingsTestResource(&testFlakySettingsFake{readErr: azuredevops.WrappedError{StatusCode: &code}})
		var schemaResp resource.SchemaResponse
		r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
		state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}
		require.False(t, state.Set(context.Background(), &model).HasError())

		resp := resource.ReadResponse{State: state}
		r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
		assert.Equal(t, removed, resp.State.Raw.IsNull(), "status %d", status)
		assert.Equal(t, !removed, resp.Diagnostics.HasError(), "status %d", status)
	}
}

func TestUnitTestFlakySettings_DataSourceReadsTheSettings(t *testing.T) {
	d := &TestFlakySettingsDataSource{client: &client.AggregatedClient{
		TestFlakySettingsClient: &testFlakySettingsFake{reads: []*testflakysettings.FlakySettings{testFlakySettingsServed(true, false, "system")}},
		Ctx:                     context.Background(),
	}}
	var schemaResp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	objType := schemaResp.Schema.Type().TerraformType(context.Background())
	values := map[string]tftypes.Value{}
	for name, attrType := range objType.(tftypes.Object).AttributeTypes {
		values[name] = tftypes.NewValue(attrType, nil)
	}
	values["project_id"] = tftypes.NewValue(tftypes.String, testFlakySettingsTestProject)
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, values)}
	resp := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got testFlakySettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, testFlakySettingsTestProject, got.ID.ValueString())
	assert.Equal(t, "system", got.FlakyDetectionType.ValueString())
	assert.True(t, got.AllPipelinesAllowed.ValueBool())
	assert.True(t, got.FlakyInSummaryReport.ValueBool())
	assert.False(t, got.ManualMarkUnmarkFlaky.ValueBool())
	assert.True(t, got.IsFlakyBugCreated.IsNull())
	assert.Equal(t, "disabled", got.AdvancedSystemDetectionMode.ValueString())
}
