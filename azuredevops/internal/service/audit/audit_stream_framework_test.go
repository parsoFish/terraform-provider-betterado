//go:build all || audit

package audit

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/auditstreams"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// auditStreamFake is an auditstreams.Client answered by the test. A call the
// test did not expect fails it.
type auditStreamFake struct {
	t        *testing.T
	create   func(auditstreams.StreamWrite, int) (*auditstreams.Stream, error)
	get      func(int) (*auditstreams.Stream, error)
	update   func(auditstreams.StreamWrite) (*auditstreams.Stream, error)
	setState func(int, string) (*auditstreams.Stream, error)
	del      func(int) error
}

func (f *auditStreamFake) CreateStream(_ context.Context, w auditstreams.StreamWrite, days int) (*auditstreams.Stream, error) {
	require.NotNil(f.t, f.create, "unexpected Create call")
	return f.create(w, days)
}

func (f *auditStreamFake) GetStream(_ context.Context, id int) (*auditstreams.Stream, error) {
	require.NotNil(f.t, f.get, "unexpected Get call")
	return f.get(id)
}

func (f *auditStreamFake) UpdateStream(_ context.Context, w auditstreams.StreamWrite) (*auditstreams.Stream, error) {
	require.NotNil(f.t, f.update, "unexpected Update call")
	return f.update(w)
}

func (f *auditStreamFake) UpdateStreamStatus(_ context.Context, id int, status string) (*auditstreams.Stream, error) {
	require.NotNil(f.t, f.setState, "unexpected UpdateStatus call")
	return f.setState(id, status)
}

func (f *auditStreamFake) DeleteStream(_ context.Context, id int) error {
	require.NotNil(f.t, f.del, "unexpected Delete call")
	return f.del(id)
}

func auditStreamTestAnswer(display, status string) *auditstreams.Stream {
	return &auditstreams.Stream{
		ID:             7,
		ConsumerType:   "Splunk",
		ConsumerInputs: map[string]string{"SplunkUrl": "https://splunk.example.com:8088", "SplunkEventCollectorToken": "************"},
		DisplayName:    display,
		Status:         status,
		CreatedTime:    "2026-12-07T01:02:03Z",
	}
}

func auditStreamTestResource(t *testing.T, fake *auditStreamFake) *AuditStreamResource {
	t.Helper()
	fake.t = t
	return &AuditStreamResource{client: &client.AggregatedClient{AuditStreamsClient: fake, Ctx: context.Background()}}
}

func auditStreamTestSchema(t *testing.T) rschema.Schema {
	t.Helper()
	resp := resource.SchemaResponse{}
	NewAuditStreamResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func auditStreamTestInputs(values map[string]string) types.Map {
	elems := map[string]attr.Value{}
	for k, v := range values {
		elems[k] = types.StringValue(v)
	}
	return types.MapValueMust(types.StringType, elems)
}

var auditStreamTestRealInputs = map[string]string{"SplunkUrl": "https://splunk.example.com:8088", "SplunkEventCollectorToken": "not-a-real-token"}

// auditStreamTestPlan is a create plan: configured values set, the rest unknown.
func auditStreamTestPlan() auditStreamModel {
	return auditStreamModel{
		ID:             types.StringUnknown(),
		StreamID:       types.Int64Unknown(),
		ConsumerType:   types.StringValue("Splunk"),
		ConsumerInputs: auditStreamTestInputs(auditStreamTestRealInputs),
		DisplayName:    types.StringValue("test-acc-stream"),
		Status:         types.StringUnknown(),
		DaysToBackfill: types.Int64Value(2),
		StatusReason:   types.StringUnknown(),
		CreatedTime:    types.StringUnknown(),
		UpdatedTime:    types.StringUnknown(),
	}
}

// auditStreamTestPrior is the state of a created, enabled stream.
func auditStreamTestPrior(t *testing.T) auditStreamModel {
	t.Helper()
	m, diags := auditStreamSettle(auditStreamModel{
		ConsumerType:   types.StringValue("Splunk"),
		ConsumerInputs: auditStreamTestInputs(auditStreamTestRealInputs),
		DaysToBackfill: types.Int64Value(2),
	}, auditStreamTestAnswer("test-acc-stream", "enabled"))
	require.False(t, diags.HasError())
	return m
}

func auditStreamTestEmptyState(t *testing.T) tfsdk.State {
	t.Helper()
	return tfsdk.State{Schema: auditStreamTestSchema(t), Raw: tftypes.NewValue(auditStreamTestSchema(t).Type().TerraformType(context.Background()), nil)}
}

func auditStreamTestState(t *testing.T, m auditStreamModel) tfsdk.State {
	t.Helper()
	s := auditStreamTestEmptyState(t)
	require.False(t, s.Set(context.Background(), &m).HasError())
	return s
}

func auditStreamTestPlanOf(t *testing.T, m auditStreamModel) tfsdk.Plan {
	t.Helper()
	p := tfsdk.Plan{Schema: auditStreamTestSchema(t), Raw: tftypes.NewValue(auditStreamTestSchema(t).Type().TerraformType(context.Background()), nil)}
	require.False(t, p.Set(context.Background(), &m).HasError())
	return p
}

func auditStreamTestModel(t *testing.T, st tfsdk.State) auditStreamModel {
	t.Helper()
	var m auditStreamModel
	require.False(t, st.Get(context.Background(), &m).HasError())
	return m
}

func auditStreamTestFastPolling(t *testing.T) {
	t.Helper()
	oldInterval, oldTimeout := auditStreamPollInterval, auditStreamPollTimeout
	auditStreamPollInterval, auditStreamPollTimeout = time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { auditStreamPollInterval, auditStreamPollTimeout = oldInterval, oldTimeout })
}

func auditStreamTestCreate(t *testing.T, r *AuditStreamResource, plan auditStreamModel) *resource.CreateResponse {
	t.Helper()
	resp := &resource.CreateResponse{State: auditStreamTestEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: auditStreamTestPlanOf(t, plan)}, resp)
	return resp
}

func auditStreamTestNotFound() error { return azuredevops.WrappedError{StatusCode: converter.Int(404)} }

func TestAuditStream_SchemaIsValid(t *testing.T) {
	ctx := context.Background()
	rs := auditStreamTestSchema(t)
	assert.False(t, rs.ValidateImplementation(ctx).HasError())

	assert.True(t, rs.Attributes["consumer_type"].IsRequired())
	assert.True(t, rs.Attributes["consumer_inputs"].IsRequired())
	assert.True(t, rs.Attributes["consumer_inputs"].IsSensitive(), "sink inputs hold secrets")
	for _, name := range []string{"display_name", "status"} {
		assert.True(t, rs.Attributes[name].IsOptional() && rs.Attributes[name].IsComputed(), name)
	}
	assert.True(t, rs.Attributes["days_to_backfill"].IsOptional())
	assert.False(t, rs.Attributes["days_to_backfill"].IsComputed(), "the service never returns it")
	for _, name := range []string{"id", "stream_id", "status_reason", "created_time", "updated_time"} {
		assert.True(t, rs.Attributes[name].IsComputed() && !rs.Attributes[name].IsOptional(), name)
	}

	ds := datasource.SchemaResponse{}
	NewAuditStreamDataSource().Schema(ctx, datasource.SchemaRequest{}, &ds)
	require.False(t, ds.Diagnostics.HasError(), "%v", ds.Diagnostics)
	assert.False(t, ds.Schema.ValidateImplementation(ctx).HasError())
	assert.NotContains(t, ds.Schema.Attributes, "consumer_inputs", "the data source never exposes sink inputs")
}

func TestAuditStream_ConsumerTypeValidator(t *testing.T) {
	for value, ok := range map[string]bool{
		"Splunk": true, "splunk": true, "AzureEventHub": true, "azureMonitorLogs": true, "eventGrid": true, "AzureEventGrid": true,
		"": false, "kafka": false, "Splunk ": false,
	} {
		resp := &validator.StringResponse{}
		auditStreamConsumerTypeValidator{}.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("consumer_type"), ConfigValue: types.StringValue(value)}, resp)
		assert.Equal(t, !ok, resp.Diagnostics.HasError(), "consumer_type %q", value)
	}
	resp := &validator.StringResponse{}
	auditStreamConsumerTypeValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringUnknown()}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "an unknown value is judged when it is known")
}

func TestAuditStream_StatusAndBackfillValidators(t *testing.T) {
	rs := auditStreamTestSchema(t)
	statusValidators := rs.Attributes["status"].(rschema.StringAttribute).Validators
	require.NotEmpty(t, statusValidators)
	for value, ok := range map[string]bool{
		"enabled": true, "disabledByUser": true,
		"unknown": false, "disabledBySystem": false, "deleted": false, "backfilling": false, "Enabled": false, "": false,
	} {
		resp := &validator.StringResponse{}
		for _, v := range statusValidators {
			v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("status"), ConfigValue: types.StringValue(value)}, resp)
		}
		assert.Equal(t, !ok, resp.Diagnostics.HasError(), "status %q", value)
	}

	backfill := rs.Attributes["days_to_backfill"].(rschema.Int64Attribute).Validators
	require.NotEmpty(t, backfill)
	for value, ok := range map[int64]bool{0: true, 30: true, -1: false} {
		resp := &validator.Int64Response{}
		for _, v := range backfill {
			v.ValidateInt64(context.Background(), validator.Int64Request{Path: path.Root("days_to_backfill"), ConfigValue: types.Int64Value(value)}, resp)
		}
		assert.Equal(t, !ok, resp.Diagnostics.HasError(), "days_to_backfill %d", value)
	}
}

func TestAuditStream_CheckInputs(t *testing.T) {
	assert.Empty(t, auditStreamCheckInputs("splunk", auditStreamTestRealInputs))
	assert.Empty(t, auditStreamCheckInputs("AzureEventHub", map[string]string{"anything": "x"}), "only Splunk's inputs are documented")
	assert.Len(t, auditStreamCheckInputs("Splunk", map[string]string{"SplunkUrl": "https://x.example.com"}), 1, "the token is missing")
	assert.Len(t, auditStreamCheckInputs("Splunk", map[string]string{}), 2)
	assert.NotEmpty(t, auditStreamCheckInputs("AzureEventHub", map[string]string{"ConnectionString": " "}), "an empty value")
	assert.NotEmpty(t, auditStreamCheckInputs("AzureEventHub", map[string]string{"": "x"}), "an empty name")
}

func TestAuditStream_ValidateConfigChecksTheInputsOfTheSink(t *testing.T) {
	validate := func(m auditStreamModel) *resource.ValidateConfigResponse {
		cfg := tfsdk.Config{Schema: auditStreamTestSchema(t), Raw: auditStreamTestPlanOf(t, m).Raw}
		resp := &resource.ValidateConfigResponse{}
		(&AuditStreamResource{}).ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: cfg}, resp)
		return resp
	}
	assert.False(t, validate(auditStreamTestPlan()).Diagnostics.HasError())

	missing := auditStreamTestPlan()
	missing.ConsumerInputs = auditStreamTestInputs(map[string]string{"SplunkUrl": "https://x.example.com"})
	assert.True(t, validate(missing).Diagnostics.HasError())

	unknownType := auditStreamTestPlan()
	unknownType.ConsumerType = types.StringUnknown()
	unknownType.ConsumerInputs = auditStreamTestInputs(map[string]string{})
	assert.False(t, validate(unknownType).Diagnostics.HasError(), "nothing is judged while the type is unknown")

	unknownValue := auditStreamTestPlan()
	unknownValue.ConsumerInputs = types.MapValueMust(types.StringType, map[string]attr.Value{
		"SplunkUrl": types.StringValue("https://x.example.com"), "SplunkEventCollectorToken": types.StringUnknown(),
	})
	assert.False(t, validate(unknownValue).Diagnostics.HasError(), "an input that is not known yet is not empty")
}

func TestAuditStream_CreateSendsThePlanAndBuildsStateFromTheResponse(t *testing.T) {
	var sent auditstreams.StreamWrite
	var sentDays int
	// No Get and no status call: a read straight after the write may be stale, and no status was planned.
	r := auditStreamTestResource(t, &auditStreamFake{create: func(w auditstreams.StreamWrite, days int) (*auditstreams.Stream, error) {
		sent, sentDays = w, days
		return auditStreamTestAnswer("test-acc-stream", "enabled"), nil
	}})
	resp := auditStreamTestCreate(t, r, auditStreamTestPlan())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, 0, sent.ID, "a create sends no id")
	assert.Equal(t, "Splunk", sent.ConsumerType)
	assert.Equal(t, auditStreamTestRealInputs, sent.ConsumerInputs)
	assert.Equal(t, "test-acc-stream", sent.DisplayName)
	assert.Equal(t, 2, sentDays)

	got := auditStreamTestModel(t, resp.State)
	assert.Equal(t, "7", got.ID.ValueString())
	assert.EqualValues(t, 7, got.StreamID.ValueInt64())
	assert.Equal(t, "enabled", got.Status.ValueString())
	assert.Equal(t, "2026-12-07T01:02:03Z", got.CreatedTime.ValueString())
	assert.True(t, got.UpdatedTime.IsNull(), "a value the plan left unknown and the service never set is null")
	assert.True(t, got.StatusReason.IsNull())
	assert.EqualValues(t, 2, got.DaysToBackfill.ValueInt64())

	var inputs map[string]string
	require.False(t, got.ConsumerInputs.ElementsAs(context.Background(), &inputs, false).HasError())
	assert.Equal(t, auditStreamTestRealInputs, inputs, "the masked secret of the answer never replaces the configured one")
}

func TestAuditStream_CreateWithoutBackfillSendsZero(t *testing.T) {
	plan := auditStreamTestPlan()
	plan.DaysToBackfill = types.Int64Null()
	plan.DisplayName = types.StringUnknown()
	sentDays := -1
	r := auditStreamTestResource(t, &auditStreamFake{create: func(w auditstreams.StreamWrite, days int) (*auditstreams.Stream, error) {
		sentDays = days
		assert.Empty(t, w.DisplayName, "an unset display name is left to the service")
		return auditStreamTestAnswer("https://splunk.example.com:8088", "enabled"), nil
	}})
	resp := auditStreamTestCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 0, sentDays)
	got := auditStreamTestModel(t, resp.State)
	assert.Equal(t, "https://splunk.example.com:8088", got.DisplayName.ValueString(), "the service's default label is adopted")
	assert.True(t, got.DaysToBackfill.IsNull())
}

func TestAuditStream_CreateFailures(t *testing.T) {
	for name, answer := range map[string]func() (*auditstreams.Stream, error){
		"service error":       func() (*auditstreams.Stream, error) { return nil, errors.New("boom") },
		"no id in the answer": func() (*auditstreams.Stream, error) { return &auditstreams.Stream{}, nil },
		"empty answer":        func() (*auditstreams.Stream, error) { return nil, nil },
	} {
		t.Run(name, func(t *testing.T) {
			r := auditStreamTestResource(t, &auditStreamFake{create: func(auditstreams.StreamWrite, int) (*auditstreams.Stream, error) { return answer() }})
			resp := auditStreamTestCreate(t, r, auditStreamTestPlan())
			assert.True(t, resp.Diagnostics.HasError())
			assert.True(t, resp.State.Raw.IsNull())
		})
	}
}

func TestAuditStream_CreateAppliesAPlannedStatusAfterwards(t *testing.T) {
	plan := auditStreamTestPlan()
	plan.Status = types.StringValue("disabledByUser")
	var calls []string
	r := auditStreamTestResource(t, &auditStreamFake{
		create: func(auditstreams.StreamWrite, int) (*auditstreams.Stream, error) {
			calls = append(calls, "create")
			return auditStreamTestAnswer("test-acc-stream", "enabled"), nil
		},
		setState: func(id int, status string) (*auditstreams.Stream, error) {
			calls = append(calls, "status:"+status)
			assert.Equal(t, 7, id)
			return auditStreamTestAnswer("test-acc-stream", "disabledByUser"), nil
		},
	})
	resp := auditStreamTestCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"create", "status:disabledByUser"}, calls)
	assert.Equal(t, "disabledByUser", auditStreamTestModel(t, resp.State).Status.ValueString())
}

func TestAuditStream_CreateSkipsTheStatusCallWhenTheStreamAlreadyHasIt(t *testing.T) {
	plan := auditStreamTestPlan()
	plan.Status = types.StringValue("enabled")
	r := auditStreamTestResource(t, &auditStreamFake{create: func(auditstreams.StreamWrite, int) (*auditstreams.Stream, error) {
		return auditStreamTestAnswer("test-acc-stream", "backfilling"), nil // replaying old events: enabled
	}})
	resp := auditStreamTestCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "enabled", auditStreamTestModel(t, resp.State).Status.ValueString(), "backfilling is shown as enabled")
}

// The status call can answer without the stream, and a read right after it can
// still show the old status: the create waits for the planned one.
func TestAuditStream_CreateWaitsOutAStaleReadAfterTheStatusCall(t *testing.T) {
	auditStreamTestFastPolling(t)
	plan := auditStreamTestPlan()
	plan.Status = types.StringValue("disabledByUser")
	reads := 0
	r := auditStreamTestResource(t, &auditStreamFake{
		create: func(auditstreams.StreamWrite, int) (*auditstreams.Stream, error) {
			return auditStreamTestAnswer("x", "enabled"), nil
		},
		setState: func(int, string) (*auditstreams.Stream, error) { return nil, nil },
		get: func(int) (*auditstreams.Stream, error) {
			reads++
			switch reads {
			case 1:
				return nil, auditStreamTestNotFound()
			case 2, 3:
				return auditStreamTestAnswer("x", "enabled"), nil
			}
			return auditStreamTestAnswer("x", "disabledByUser"), nil
		},
	})
	resp := auditStreamTestCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 4, reads)
	assert.Equal(t, "disabledByUser", auditStreamTestModel(t, resp.State).Status.ValueString())
}

// A stream the system disabled never becomes enabled: the create ends with a
// clear error that names what the stream shows, and keeps the stream in state.
func TestAuditStream_CreateTimesOutWithTheStatusReasonAndKeepsTheStream(t *testing.T) {
	auditStreamTestFastPolling(t)
	plan := auditStreamTestPlan()
	plan.Status = types.StringValue("enabled")
	disabled := auditStreamTestAnswer("x", "disabledBySystem")
	disabled.StatusReason = "invalid credentials"
	r := auditStreamTestResource(t, &auditStreamFake{
		create:   func(auditstreams.StreamWrite, int) (*auditstreams.Stream, error) { return disabled, nil },
		setState: func(int, string) (*auditstreams.Stream, error) { return disabled, nil },
		get:      func(int) (*auditstreams.Stream, error) { return disabled, nil },
	})
	resp := auditStreamTestCreate(t, r, plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "invalid credentials")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "disabledBySystem")
	assert.False(t, resp.State.Raw.IsNull(), "the stream exists, so it stays in state and the apply taints it")
	assert.Equal(t, "7", auditStreamTestModel(t, resp.State).ID.ValueString())
}

func TestAuditStream_StatusCallFailureKeepsTheStream(t *testing.T) {
	plan := auditStreamTestPlan()
	plan.Status = types.StringValue("disabledByUser")
	r := auditStreamTestResource(t, &auditStreamFake{
		create: func(auditstreams.StreamWrite, int) (*auditstreams.Stream, error) {
			return auditStreamTestAnswer("x", "enabled"), nil
		},
		setState: func(int, string) (*auditstreams.Stream, error) { return nil, errors.New("status refused") },
	})
	resp := auditStreamTestCreate(t, r, plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "status refused")
	assert.False(t, resp.State.Raw.IsNull())
}

func auditStreamTestRead(t *testing.T, r *AuditStreamResource, m auditStreamModel) *resource.ReadResponse {
	t.Helper()
	st := auditStreamTestState(t, m)
	resp := &resource.ReadResponse{State: st}
	r.Read(context.Background(), resource.ReadRequest{State: st}, resp)
	return resp
}

func TestAuditStream_ReadKeepsMaskedSecretsAndShowsDriftOfPlainInputs(t *testing.T) {
	answer := auditStreamTestAnswer("renamed outside", "disabledBySystem")
	answer.StatusReason = "invalid credentials"
	answer.ConsumerInputs["SplunkUrl"] = "https://other.example.com:8088"
	answer.UpdatedTime = "2026-12-08T00:00:00Z"
	r := auditStreamTestResource(t, &auditStreamFake{get: func(id int) (*auditstreams.Stream, error) {
		assert.Equal(t, 7, id)
		return answer, nil
	}})
	resp := auditStreamTestRead(t, r, auditStreamTestPrior(t))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	got := auditStreamTestModel(t, resp.State)
	assert.Equal(t, "renamed outside", got.DisplayName.ValueString())
	assert.Equal(t, "disabledBySystem", got.Status.ValueString())
	assert.Equal(t, "invalid credentials", got.StatusReason.ValueString())
	assert.Equal(t, "2026-12-08T00:00:00Z", got.UpdatedTime.ValueString())
	assert.EqualValues(t, 2, got.DaysToBackfill.ValueInt64(), "the create-only value is kept")
	var inputs map[string]string
	require.False(t, got.ConsumerInputs.ElementsAs(context.Background(), &inputs, false).HasError())
	assert.Equal(t, "https://other.example.com:8088", inputs["SplunkUrl"], "a plain input that changed is drift")
	assert.Equal(t, "not-a-real-token", inputs["SplunkEventCollectorToken"], "a masked secret keeps the configured value")
}

func TestAuditStream_ReadShowsBackfillingAsEnabledAndKeepsTheCaseOfTheType(t *testing.T) {
	prior := auditStreamTestPrior(t)
	prior.ConsumerType = types.StringValue("splunk")
	answer := auditStreamTestAnswer("test-acc-stream", "backfilling")
	r := auditStreamTestResource(t, &auditStreamFake{get: func(int) (*auditstreams.Stream, error) { return answer, nil }})
	got := auditStreamTestModel(t, auditStreamTestRead(t, r, prior).State)
	assert.Equal(t, "enabled", got.Status.ValueString())
	assert.Equal(t, "splunk", got.ConsumerType.ValueString(), "a type that differs only in case is not drift")
}

func TestAuditStream_ReadAdoptsTheServiceInputsOnImport(t *testing.T) {
	imported := auditStreamModel{
		ID: types.StringValue("7"), StreamID: types.Int64Null(), ConsumerType: types.StringNull(),
		ConsumerInputs: types.MapNull(types.StringType), DisplayName: types.StringNull(), Status: types.StringNull(),
		DaysToBackfill: types.Int64Null(), StatusReason: types.StringNull(), CreatedTime: types.StringNull(), UpdatedTime: types.StringNull(),
	}
	r := auditStreamTestResource(t, &auditStreamFake{get: func(int) (*auditstreams.Stream, error) { return auditStreamTestAnswer("x", "enabled"), nil }})
	got := auditStreamTestModel(t, auditStreamTestRead(t, r, imported).State)
	assert.Equal(t, "Splunk", got.ConsumerType.ValueString())
	assert.Equal(t, "x", got.DisplayName.ValueString())
	assert.True(t, got.DaysToBackfill.IsNull(), "days_to_backfill stays unset after an import")
	var inputs map[string]string
	require.False(t, got.ConsumerInputs.ElementsAs(context.Background(), &inputs, false).HasError())
	assert.Equal(t, "************", inputs["SplunkEventCollectorToken"], "the service masks the secret")
}

func TestAuditStream_ReadRemovesAStreamThatIsGone(t *testing.T) {
	for name, get := range map[string]func(int) (*auditstreams.Stream, error){
		"404":            func(int) (*auditstreams.Stream, error) { return nil, auditStreamTestNotFound() },
		"marked deleted": func(int) (*auditstreams.Stream, error) { return auditStreamTestAnswer("x", "deleted"), nil },
		"empty answer":   func(int) (*auditstreams.Stream, error) { return nil, nil },
	} {
		t.Run(name, func(t *testing.T) {
			resp := auditStreamTestRead(t, auditStreamTestResource(t, &auditStreamFake{get: get}), auditStreamTestPrior(t))
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull())
		})
	}
}

func TestAuditStream_ReadReportsOtherErrors(t *testing.T) {
	for _, status := range []int{401, 403, 500} {
		r := auditStreamTestResource(t, &auditStreamFake{get: func(int) (*auditstreams.Stream, error) {
			return nil, azuredevops.WrappedError{StatusCode: converter.Int(status)}
		}})
		resp := auditStreamTestRead(t, r, auditStreamTestPrior(t))
		assert.True(t, resp.Diagnostics.HasError(), "status %d is not 'gone'", status)
		assert.False(t, resp.State.Raw.IsNull())
	}
}

func auditStreamTestUpdate(t *testing.T, r *AuditStreamResource, plan auditStreamModel) *resource.UpdateResponse {
	t.Helper()
	prior := auditStreamTestState(t, auditStreamTestPrior(t))
	resp := &resource.UpdateResponse{State: prior}
	r.Update(context.Background(), resource.UpdateRequest{Plan: auditStreamTestPlanOf(t, plan), State: prior}, resp)
	return resp
}

// auditStreamTestUpdatePlan changes the label and leaves the computed values unknown, as a plan does.
func auditStreamTestUpdatePlan(t *testing.T, display string) auditStreamModel {
	t.Helper()
	plan := auditStreamTestPrior(t)
	plan.DisplayName = types.StringValue(display)
	plan.Status = types.StringUnknown()
	plan.StatusReason = types.StringUnknown()
	plan.UpdatedTime = types.StringUnknown()
	return plan
}

func TestAuditStream_UpdateSendsTheIDAndBuildsStateFromTheResponse(t *testing.T) {
	var sent auditstreams.StreamWrite
	// No Get and no status call.
	r := auditStreamTestResource(t, &auditStreamFake{update: func(w auditstreams.StreamWrite) (*auditstreams.Stream, error) {
		sent = w
		answer := auditStreamTestAnswer("renamed", "enabled")
		answer.UpdatedTime = "2026-12-08T00:00:00Z"
		return answer, nil
	}})
	resp := auditStreamTestUpdate(t, r, auditStreamTestUpdatePlan(t, "renamed"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, 7, sent.ID)
	assert.Equal(t, "Splunk", sent.ConsumerType)
	assert.Equal(t, "renamed", sent.DisplayName)
	assert.Equal(t, auditStreamTestRealInputs, sent.ConsumerInputs, "an update sends the unchanged inputs, with their real secrets")
	got := auditStreamTestModel(t, resp.State)
	assert.Equal(t, "renamed", got.DisplayName.ValueString())
	assert.Equal(t, "2026-12-08T00:00:00Z", got.UpdatedTime.ValueString())
}

func TestAuditStream_UpdateWaitsOutAStaleReadWhenTheWriteReturnsNothing(t *testing.T) {
	auditStreamTestFastPolling(t)
	reads := 0
	r := auditStreamTestResource(t, &auditStreamFake{
		update: func(auditstreams.StreamWrite) (*auditstreams.Stream, error) { return nil, nil },
		get: func(int) (*auditstreams.Stream, error) {
			reads++
			if reads < 3 {
				return auditStreamTestAnswer("test-acc-stream", "enabled"), nil // still the old label
			}
			return auditStreamTestAnswer("renamed", "enabled"), nil
		},
	})
	resp := auditStreamTestUpdate(t, r, auditStreamTestUpdatePlan(t, "renamed"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 3, reads)
	assert.Equal(t, "renamed", auditStreamTestModel(t, resp.State).DisplayName.ValueString())
}

func TestAuditStream_UpdateOfTheStatusAloneCallsOnlyTheStatusRoute(t *testing.T) {
	plan := auditStreamTestPrior(t)
	plan.Status = types.StringValue("disabledByUser")
	plan.StatusReason = types.StringUnknown()
	plan.UpdatedTime = types.StringUnknown()
	var statusCalls int
	r := auditStreamTestResource(t, &auditStreamFake{
		get: func(int) (*auditstreams.Stream, error) {
			return auditStreamTestAnswer("test-acc-stream", "enabled"), nil
		},
		setState: func(_ int, status string) (*auditstreams.Stream, error) {
			statusCalls++
			assert.Equal(t, "disabledByUser", status)
			return auditStreamTestAnswer("test-acc-stream", "disabledByUser"), nil
		},
	})
	resp := auditStreamTestUpdate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 1, statusCalls)
	assert.Equal(t, "disabledByUser", auditStreamTestModel(t, resp.State).Status.ValueString())
}

func TestAuditStream_UpdateOfBackfillAloneCallsNothingButARead(t *testing.T) {
	plan := auditStreamTestPrior(t)
	plan.DaysToBackfill = types.Int64Value(9)
	plan.Status = types.StringUnknown()
	plan.StatusReason = types.StringUnknown()
	plan.UpdatedTime = types.StringUnknown()
	r := auditStreamTestResource(t, &auditStreamFake{
		get: func(int) (*auditstreams.Stream, error) {
			return auditStreamTestAnswer("test-acc-stream", "enabled"), nil
		},
	})
	resp := auditStreamTestUpdate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.EqualValues(t, 9, auditStreamTestModel(t, resp.State).DaysToBackfill.ValueInt64(), "the create-only value is only recorded")
}

func TestAuditStream_UpdateFailureLeavesTheStateAlone(t *testing.T) {
	r := auditStreamTestResource(t, &auditStreamFake{update: func(auditstreams.StreamWrite) (*auditstreams.Stream, error) { return nil, errors.New("refused") }})
	resp := auditStreamTestUpdate(t, r, auditStreamTestUpdatePlan(t, "renamed"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "test-acc-stream", auditStreamTestModel(t, resp.State).DisplayName.ValueString())
}

func TestAuditStream_Delete(t *testing.T) {
	for name, tc := range map[string]struct {
		err     error
		wantErr bool
	}{
		"deleted":               {nil, false},
		"already gone":          {auditStreamTestNotFound(), false},
		"service error":         {errors.New("boom"), true},
		"forbidden is an error": {azuredevops.WrappedError{StatusCode: converter.Int(403)}, true},
	} {
		t.Run(name, func(t *testing.T) {
			var deleted int
			r := auditStreamTestResource(t, &auditStreamFake{del: func(id int) error { deleted = id; return tc.err }})
			resp := &resource.DeleteResponse{State: auditStreamTestState(t, auditStreamTestPrior(t))}
			r.Delete(context.Background(), resource.DeleteRequest{State: resp.State}, resp)
			assert.Equal(t, 7, deleted)
			assert.Equal(t, tc.wantErr, resp.Diagnostics.HasError())
		})
	}
}

func TestAuditStream_ImportState(t *testing.T) {
	for id, ok := range map[string]bool{"7": true, " 12 ": true, "0": false, "-3": false, "abc": false, "": false, "1.5": false} {
		resp := &resource.ImportStateResponse{State: auditStreamTestEmptyState(t)}
		(&AuditStreamResource{}).ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		assert.Equal(t, !ok, resp.Diagnostics.HasError(), "import id %q", id)
		if ok {
			var got types.String
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &got).HasError())
			assert.NotEmpty(t, got.ValueString())
		}
	}
}

func TestAuditStream_NoClientIsAnError(t *testing.T) {
	r := &AuditStreamResource{}
	cr := &resource.CreateResponse{State: auditStreamTestEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: auditStreamTestPlanOf(t, auditStreamTestPlan())}, cr)
	assert.True(t, cr.Diagnostics.HasError())
	rr := &resource.ReadResponse{State: auditStreamTestState(t, auditStreamTestPrior(t))}
	r.Read(context.Background(), resource.ReadRequest{State: rr.State}, rr)
	assert.True(t, rr.Diagnostics.HasError())
}
