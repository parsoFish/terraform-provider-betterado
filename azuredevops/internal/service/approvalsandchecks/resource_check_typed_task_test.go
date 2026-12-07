//go:build all || approvalsandchecks

package approvalsandchecks

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
	"github.com/stretchr/testify/require"
)

// ── Schemas ──────────────────────────────────────────────────────────────────

func TestTaskCheckResourceSchemasAreValid(t *testing.T) {
	ctx := context.Background()
	for _, r := range []resource.Resource{
		NewTaskCheckResource(), NewAzureFunctionCheckResource(), NewAzureMonitorCheckResource(), NewEvaluateArtifactCheckResource(),
	} {
		var resp resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%T: %s", r, resp.Diagnostics)
		require.Empty(t, resp.Schema.ValidateImplementation(ctx), "%T", r)
		for _, name := range []string{"id", "project_id", "target_resource_id", "target_resource_type", "display_name", "timeout", "version"} {
			require.Contains(t, resp.Schema.Attributes, name, "%T", r)
		}
	}
}

func TestTaskCheckDataSourceSchemasAreValid(t *testing.T) {
	ctx := context.Background()
	for _, d := range []datasource.DataSource{
		NewTaskCheckDataSource(), NewAzureFunctionCheckDataSource(), NewAzureMonitorCheckDataSource(), NewEvaluateArtifactCheckDataSource(),
	} {
		var resp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%T: %s", d, resp.Diagnostics)
		require.Empty(t, resp.Schema.ValidateImplementation(ctx), "%T", d)
		require.True(t, resp.Schema.Attributes["id"].IsRequired(), "%T looks a check up by id", d)
		require.True(t, resp.Schema.Attributes["project_id"].IsRequired(), "%T", d)
		for name, attr := range resp.Schema.Attributes {
			if name != "id" && name != "project_id" {
				require.True(t, attr.IsComputed(), "%T attribute %s", d, name)
			}
		}
	}
}

func TestTaskCheckTypeNames(t *testing.T) {
	ctx := context.Background()
	want := map[string]resource.Resource{
		"betterado_check_task":              NewTaskCheckResource(),
		"betterado_check_azure_function":    NewAzureFunctionCheckResource(),
		"betterado_check_azure_monitor":     NewAzureMonitorCheckResource(),
		"betterado_check_evaluate_artifact": NewEvaluateArtifactCheckResource(),
	}
	for name, r := range want {
		var resp resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		require.Equal(t, name, resp.TypeName)
		_, ok := r.(resource.ResourceWithImportState)
		require.True(t, ok, "%s must be importable", name)
	}
}

func TestTaskCheckImportStateParsesProjectAndID(t *testing.T) {
	// importCheckState is shared; the new resources rely on its "<project_id>/<check_id>" form.
	for _, bad := range []string{"", "only-one", "proj/not-a-number"} {
		var resp resource.ImportStateResponse
		importCheckState(context.Background(), resource.ImportStateRequest{ID: bad}, &resp)
		require.True(t, resp.Diagnostics.HasError(), "id %q must be rejected", bad)
	}
}

// ── Generic task check ───────────────────────────────────────────────────────

func TestTaskCheckExpandFlattenRoundTrip(t *testing.T) {
	ctx := context.Background()
	inputs, d := types.MapValueFrom(ctx, types.StringType, map[string]string{"k": "v", "n": "1"})
	require.False(t, d.HasError())
	in := taskCheckModel{
		ProjectID: types.StringValue("proj"), TargetResourceID: types.StringValue("res"), TargetResourceType: types.StringValue("environment"),
		DisplayName: types.StringValue("gate"), DefinitionID: types.StringValue("def"), DefinitionName: types.StringValue("Def"),
		DefinitionVersion: types.StringValue("1.0.0"), Inputs: inputs, LinkedVariableGroup: types.StringValue("vars"),
		RetryInterval: types.Int64Value(9), Timeout: types.Int64Value(60), Version: types.Int64Unknown(), ID: types.StringUnknown(),
	}
	check, err := expandTaskCheck(ctx, &in)
	require.NoError(t, err)

	check.Id = ptrInt(12)
	var out taskCheckModel
	out.Inputs = types.MapNull(types.StringType)
	require.False(t, flattenTaskCheck(ctx, &out, check).HasError())
	require.Equal(t, "12", out.ID.ValueString())
	require.Equal(t, in.TargetResourceID, out.TargetResourceID)
	require.Equal(t, in.TargetResourceType, out.TargetResourceType)
	require.Equal(t, in.DisplayName, out.DisplayName)
	require.Equal(t, in.DefinitionID, out.DefinitionID)
	require.Equal(t, in.DefinitionName, out.DefinitionName)
	require.Equal(t, in.DefinitionVersion, out.DefinitionVersion)
	require.True(t, in.Inputs.Equal(out.Inputs))
	require.Equal(t, in.LinkedVariableGroup, out.LinkedVariableGroup)
	require.Equal(t, int64(9), out.RetryInterval.ValueInt64())
	require.Equal(t, int64(60), out.Timeout.ValueInt64())
}

func TestTaskCheckFlattenKeepsAnUnsetInputsMapUnset(t *testing.T) {
	ctx := context.Background()
	check := &pipelineschecksextras.CheckConfiguration{
		Id: ptrInt(3), Resource: &pipelineschecksextras.Resource{Id: ptrString("r"), Type: ptrString("endpoint")},
		Settings: map[string]interface{}{"displayName": "x", "definitionRef": map[string]interface{}{"id": "d", "name": "n", "version": "1"}},
	}
	unset := taskCheckModel{Inputs: types.MapNull(types.StringType)}
	require.False(t, flattenTaskCheck(ctx, &unset, check).HasError())
	require.True(t, unset.Inputs.IsNull(), "no inputs configured and none returned stays null")

	empty := taskCheckModel{Inputs: types.MapValueMust(types.StringType, map[string]attr.Value{})}
	require.False(t, flattenTaskCheck(ctx, &empty, check).HasError())
	require.False(t, empty.Inputs.IsNull(), "an explicit empty map stays an empty map")
	require.Empty(t, empty.Inputs.Elements())
}

func TestTaskCheckWriteBuildsStateFromTheWriteResponse(t *testing.T) {
	ctx := context.Background()
	api := &taskCheckFakeAPI{}
	r := &TaskCheckResource{client: &client.AggregatedClient{PipelinesChecksClientExtras: api}}
	plan := taskCheckModel{
		ProjectID: types.StringValue("proj"), TargetResourceID: types.StringValue("res"), TargetResourceType: types.StringValue("endpoint"),
		DisplayName: types.StringValue("gate"), DefinitionID: types.StringValue("def"), DefinitionName: types.StringValue("Def"),
		DefinitionVersion: types.StringValue("1.0.0"), Inputs: types.MapNull(types.StringType), LinkedVariableGroup: types.StringNull(),
		RetryInterval: types.Int64Value(0), Timeout: types.Int64Value(1440), Version: types.Int64Unknown(), ID: types.StringUnknown(),
	}
	require.False(t, r.write(ctx, &plan).HasError())
	require.Equal(t, "41", plan.ID.ValueString())
	require.Equal(t, int64(0), plan.Version.ValueInt64())
	require.Equal(t, 0, api.gets)
}

// ── Azure Function ───────────────────────────────────────────────────────────

func azureFunctionTestModel() azureFunctionCheckModel {
	return azureFunctionCheckModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue("proj"), TargetResourceID: types.StringValue("res"),
		TargetResourceType: types.StringValue("endpoint"), DisplayName: types.StringValue("fn gate"),
		FunctionURL: types.StringValue("https://contoso.example/api/gate"), FunctionKey: types.StringValue("k"),
		Method: types.StringValue("PUT"), Headers: types.StringValue(`{"a":"b"}`), QueryParameters: types.StringValue("x=1"),
		Body: types.StringValue(`{"c":1}`), CompletionEvent: types.StringValue("ApiResponse"),
		SuccessCriteria: types.StringValue("eq(root['ok'], 'true')"), VariableGroupName: types.StringValue("vars"),
		RetryInterval: types.Int64Value(30), Timeout: types.Int64Value(90), Version: types.Int64Unknown(),
	}
}

func TestAzureFunctionCheckExpandFlattenRoundTrip(t *testing.T) {
	in := azureFunctionTestModel()
	check, err := expandAzureFunctionCheck(&in)
	require.NoError(t, err)

	settings, err := taskCheckDecodeSettings(check)
	require.NoError(t, err)
	require.Equal(t, azureFunctionCheckDefinition, settings.Definition)
	require.Equal(t, "false", settings.Inputs["waitForCompletion"], "ApiResponse is waitForCompletion=false")
	require.Equal(t, "eq(root['ok'], 'true')", settings.Inputs["successCriteria"])

	check.Id = ptrInt(5)
	out := azureFunctionCheckModel{ProjectID: in.ProjectID}
	require.NoError(t, flattenAzureFunctionCheck(&out, check))
	in.ID = types.StringValue("5")
	in.Version = out.Version
	require.Equal(t, in, out)
}

func TestAzureFunctionCheckDefaultsAndCallback(t *testing.T) {
	in := azureFunctionCheckModel{
		ProjectID: types.StringValue("proj"), TargetResourceID: types.StringValue("res"), TargetResourceType: types.StringValue("endpoint"),
		DisplayName: types.StringValue("fn"), FunctionURL: types.StringValue("https://contoso.example"),
		Method: types.StringValue("POST"), CompletionEvent: types.StringValue("Callback"), SuccessCriteria: types.StringNull(),
		FunctionKey: types.StringNull(), Headers: types.StringNull(), QueryParameters: types.StringNull(), Body: types.StringNull(),
		VariableGroupName: types.StringNull(), RetryInterval: types.Int64Value(0), Timeout: types.Int64Value(1440),
	}
	check, err := expandAzureFunctionCheck(&in)
	require.NoError(t, err)
	settings, err := taskCheckDecodeSettings(check)
	require.NoError(t, err)
	require.Equal(t, map[string]string{"function": "https://contoso.example", "method": "POST", "waitForCompletion": "true"}, settings.Inputs,
		"only what is set is sent")
	require.Nil(t, settings.RetryInterval)
	require.Nil(t, settings.LinkedVariableGroup)

	check.Id = ptrInt(1)
	var out azureFunctionCheckModel
	require.NoError(t, flattenAzureFunctionCheck(&out, check))
	require.Equal(t, "Callback", out.CompletionEvent.ValueString())
	require.True(t, out.Headers.IsNull())
	require.True(t, out.FunctionKey.IsNull())
	require.True(t, out.VariableGroupName.IsNull())
	require.Equal(t, int64(0), out.RetryInterval.ValueInt64())
}

func TestAzureFunctionCheckValidate(t *testing.T) {
	m := azureFunctionTestModel()
	require.Empty(t, azureFunctionCheckValidate(&m), "ApiResponse accepts success_criteria")

	m.CompletionEvent = types.StringValue("Callback")
	require.Len(t, azureFunctionCheckValidate(&m), 1, "Callback rejects success_criteria")

	m.CompletionEvent = types.StringNull()
	require.Len(t, azureFunctionCheckValidate(&m), 1, "the default completion event is Callback")

	m.CompletionEvent = types.StringUnknown()
	require.Empty(t, azureFunctionCheckValidate(&m), "an unknown completion event cannot be judged yet")

	m.CompletionEvent = types.StringValue("Callback")
	m.SuccessCriteria = types.StringNull()
	require.Empty(t, azureFunctionCheckValidate(&m))
}

// The service can lag after a write: state must come from the write's own response, and when
// that carries no settings the read is polled until it does.
func TestAzureFunctionCheckWriteSurvivesAStaleRead(t *testing.T) {
	ctx := context.Background()
	api := &taskCheckFakeAPI{
		writeResponse: func(w *pipelineschecksextras.CheckConfiguration) *pipelineschecksextras.CheckConfiguration {
			return &pipelineschecksextras.CheckConfiguration{Id: w.Id}
		},
	}
	r := &AzureFunctionCheckResource{client: &client.AggregatedClient{PipelinesChecksClientExtras: api}}
	plan := azureFunctionTestModel()

	written, err := expandAzureFunctionCheck(&plan)
	require.NoError(t, err)
	written.Id = ptrInt(41)
	api.readQueue = []readResult{{err: taskCheckFakeNotFound()}, {check: written}}

	require.False(t, r.write(ctx, &plan).HasError())
	require.Equal(t, "41", plan.ID.ValueString())
	require.Equal(t, "fn gate", plan.DisplayName.ValueString())
	require.Equal(t, 2, api.gets)
}

// ── Azure Monitor ────────────────────────────────────────────────────────────

func azureMonitorTestModel() azureMonitorCheckModel {
	return azureMonitorCheckModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue("proj"), TargetResourceID: types.StringValue("res"),
		TargetResourceType: types.StringValue("endpoint"), DisplayName: types.StringValue("monitor gate"),
		AzureServiceConnectionID: types.StringValue("11111111-1111-1111-1111-111111111111"),
		ResourceGroupName:        types.StringValue("rg-contoso"), FilterType: types.StringValue("alertrule"),
		FilterResource: types.StringNull(), FilterAlertRule: types.StringValue("cpu-high"),
		Severity: azureMonitorCheckSetOf([]string{"Sev1", "Sev0"}), TimeRange: types.StringValue("7d"),
		AlertState: azureMonitorCheckSetOf([]string{"New", "Closed"}), MonitorCondition: azureMonitorCheckSetOf([]string{"Resolved", "Fired"}),
		VariableGroupName: types.StringValue("vars"), RetryInterval: types.Int64Value(15), Timeout: types.Int64Value(120), Version: types.Int64Unknown(),
	}
}

func TestAzureMonitorCheckExpandFlattenRoundTrip(t *testing.T) {
	ctx := context.Background()
	in := azureMonitorTestModel()
	check, err := expandAzureMonitorCheck(ctx, &in)
	require.NoError(t, err)

	settings, err := taskCheckDecodeSettings(check)
	require.NoError(t, err)
	require.Equal(t, azureMonitorCheckDefinition, settings.Definition)
	require.Equal(t, "Sev0,Sev1", settings.Inputs["severity"], "multi-select inputs are comma-joined in lexical order")
	require.Equal(t, "Closed,New", settings.Inputs["alertState"])
	require.Equal(t, "Fired,Resolved", settings.Inputs["monitorCondition"])
	require.Equal(t, "cpu-high", settings.Inputs["alertRule"])
	require.NotContains(t, settings.Inputs, "resource", "the filter that is not selected is not sent")

	check.Id = ptrInt(8)
	out := azureMonitorCheckModel{ProjectID: in.ProjectID}
	require.NoError(t, flattenAzureMonitorCheck(&out, check))
	in.ID = types.StringValue("8")
	in.Version = out.Version
	require.True(t, in.Severity.Equal(out.Severity))
	require.True(t, in.AlertState.Equal(out.AlertState))
	require.True(t, in.MonitorCondition.Equal(out.MonitorCondition))
	in.Severity, in.AlertState, in.MonitorCondition = out.Severity, out.AlertState, out.MonitorCondition
	require.Equal(t, in, out)
}

func TestAzureMonitorCheckFlattenAppliesTheServiceDefaultsToAbsentInputs(t *testing.T) {
	check := &pipelineschecksextras.CheckConfiguration{
		Id: ptrInt(2), Resource: &pipelineschecksextras.Resource{Id: ptrString("r"), Type: ptrString("endpoint")},
		Settings: map[string]interface{}{"displayName": "x", "inputs": map[string]interface{}{"connectedServiceNameARM": "c", "ResourceGroupName": "rg"}},
	}
	var out azureMonitorCheckModel
	require.NoError(t, flattenAzureMonitorCheck(&out, check))
	require.Equal(t, "none", out.FilterType.ValueString())
	require.Equal(t, "1h", out.TimeRange.ValueString())
	require.Len(t, out.Severity.Elements(), 5)
	require.Len(t, out.AlertState.Elements(), 2)
	require.Len(t, out.MonitorCondition.Elements(), 1)
	require.True(t, out.FilterResource.IsNull())
	require.True(t, out.FilterAlertRule.IsNull())
}

func TestAzureMonitorCheckFlattenTrimsTheServicesPaddedOptionValue(t *testing.T) {
	// The service lists the Fired option as "Fired " with a trailing space.
	check := &pipelineschecksextras.CheckConfiguration{
		Id: ptrInt(2), Resource: &pipelineschecksextras.Resource{Id: ptrString("r"), Type: ptrString("endpoint")},
		Settings: map[string]interface{}{"displayName": "x", "inputs": map[string]interface{}{"monitorCondition": "Fired ,Resolved"}},
	}
	var out azureMonitorCheckModel
	require.NoError(t, flattenAzureMonitorCheck(&out, check))
	require.True(t, out.MonitorCondition.Equal(azureMonitorCheckSetOf([]string{"Fired", "Resolved"})))
}

func TestAzureMonitorCheckValidate(t *testing.T) {
	str := types.StringValue
	null := types.StringNull()
	cases := []struct {
		name     string
		filter   types.String
		resource types.String
		rule     types.String
		problems []string
	}{
		{"none with nothing", str("none"), null, null, nil},
		{"default filter with nothing", null, null, null, nil},
		{"none rejects a resource", str("none"), str("vm"), null, []string{"filter_resource"}},
		{"none rejects a rule", null, null, str("r"), []string{"filter_alert_rule"}},
		{"resource needs a resource", str("resource"), null, null, []string{"filter_resource"}},
		{"resource with a resource", str("resource"), str("vm"), null, nil},
		{"resource rejects a rule", str("resource"), str("vm"), str("r"), []string{"filter_alert_rule"}},
		{"alertrule needs a rule", str("alertrule"), null, null, []string{"filter_alert_rule"}},
		{"alertrule with a rule", str("alertrule"), null, str("r"), nil},
		{"alertrule rejects a resource", str("alertrule"), str("vm"), str("r"), []string{"filter_resource"}},
		{"empty resource counts as missing", str("resource"), str(""), null, []string{"filter_resource"}},
		{"unknown filter cannot be judged", types.StringUnknown(), str("vm"), null, nil},
		{"unknown resource satisfies the requirement", str("resource"), types.StringUnknown(), null, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := azureMonitorTestModel()
			m.FilterType, m.FilterResource, m.FilterAlertRule = tc.filter, tc.resource, tc.rule
			var got []string
			for _, p := range azureMonitorCheckValidate(&m) {
				got = append(got, p.attr)
			}
			require.Equal(t, tc.problems, got)
		})
	}
}

func TestAzureMonitorCheckWriteSurvivesAStaleRead(t *testing.T) {
	ctx := context.Background()
	api := &taskCheckFakeAPI{
		writeResponse: func(w *pipelineschecksextras.CheckConfiguration) *pipelineschecksextras.CheckConfiguration {
			return &pipelineschecksextras.CheckConfiguration{Id: w.Id}
		},
	}
	r := &AzureMonitorCheckResource{client: &client.AggregatedClient{PipelinesChecksClientExtras: api}}
	plan := azureMonitorTestModel()
	written, err := expandAzureMonitorCheck(ctx, &plan)
	require.NoError(t, err)
	written.Id = ptrInt(41)
	api.readQueue = []readResult{{err: taskCheckFakeNotFound()}, {check: written}}

	require.False(t, r.write(ctx, &plan).HasError())
	require.Equal(t, "41", plan.ID.ValueString())
	require.Equal(t, "rg-contoso", plan.ResourceGroupName.ValueString())
}

// ── Evaluate artifact ────────────────────────────────────────────────────────

func TestEvaluateArtifactCheckExpandFlattenRoundTrip(t *testing.T) {
	in := evaluateArtifactCheckModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue("proj"), TargetResourceID: types.StringValue("res"),
		TargetResourceType: types.StringValue("endpoint"), DisplayName: types.StringValue("artifact gate"),
		PolicyContent: types.StringValue("allowlist = {\n  \"registry.contoso.example\"\n}\n"),
		Timeout:       types.Int64Value(45), Version: types.Int64Unknown(),
	}
	check, err := expandEvaluateArtifactCheck(&in)
	require.NoError(t, err)
	settings, err := taskCheckDecodeSettings(check)
	require.NoError(t, err)
	require.Equal(t, evaluateArtifactCheckDefinition, settings.Definition)
	require.Equal(t, map[string]string{"PolicyContent": in.PolicyContent.ValueString()}, settings.Inputs)

	check.Id = ptrInt(77)
	out := evaluateArtifactCheckModel{ProjectID: in.ProjectID}
	require.NoError(t, flattenEvaluateArtifactCheck(&out, check))
	in.ID = types.StringValue("77")
	in.Version = out.Version
	require.Equal(t, in, out)
}

func TestEvaluateArtifactCheckWriteBuildsStateFromTheWriteResponse(t *testing.T) {
	api := &taskCheckFakeAPI{}
	r := &EvaluateArtifactCheckResource{client: &client.AggregatedClient{PipelinesChecksClientExtras: api}}
	plan := evaluateArtifactCheckModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue("proj"), TargetResourceID: types.StringValue("res"),
		TargetResourceType: types.StringValue("endpoint"), DisplayName: types.StringValue("artifact gate"),
		PolicyContent: types.StringValue("p"), Timeout: types.Int64Value(1440), Version: types.Int64Unknown(),
	}
	require.False(t, r.write(context.Background(), &plan).HasError())
	require.Equal(t, "41", plan.ID.ValueString())
	require.Equal(t, 0, api.gets)
}

// ── helpers ──────────────────────────────────────────────────────────────────

func ptrInt(v int) *int { return &v }

func ptrString(v string) *string { return &v }
