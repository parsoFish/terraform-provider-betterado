//go:build all || approvalsandchecks

package approvalsandchecks

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// taskCheckSecretMarker is a value no test fixture contains by chance: it stands for the function key or a
// header a check holds, and must appear nowhere a typed-less path puts it.
const taskCheckSecretMarker = "zz-secret-8f3a91c2-marker"

// taskCheckTypedFixtures is one task definition per typed type, and the type that must be named for it.
var taskCheckTypedFixtures = map[string]string{
	"537fdb7a-a601-4537-aa70-92645a2b5ce4": "betterado_check_azure_function",
	"99a72e7f-25e4-4576-bf38-22a42b995ed8": "betterado_check_azure_monitor",
	"1b4fdd02-b979-480d-9a7e-0b7af7fe471f": "betterado_check_evaluate_artifact",
	"9c3e8943-130d-4c78-ac63-8af81df62dfb": "betterado_check_rest_api",
	"86b05a0c-73e6-4f7d-b3cf-e38f3b39a75b": "betterado_check_branch_control",
	"445fde2f-6c39-441c-807f-8a59ff2e075f": "betterado_check_business_hours",
}

// taskCheckUntypedDefinition is a task definition no typed type owns (Query work items).
const taskCheckUntypedDefinition = "f1e4b0e6-017e-4819-8a48-ef19ae96e289"

func taskCheckTypedValidate(t *testing.T, definitionID types.String) []string {
	t.Helper()
	r := &TaskCheckResource{}
	var sch resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &sch)
	raw := checkConfigTestObject(t, sch.Schema.Type().TerraformType(context.Background()), map[string]interface{}{
		"definition_id": taskCheckConfigString(definitionID),
	})
	resp := &resource.ValidateConfigResponse{}
	r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: sch.Schema, Raw: raw}}, resp)
	var details []string
	for _, e := range resp.Diagnostics.Errors() {
		details = append(details, e.Detail())
	}
	return details
}

func taskCheckConfigString(v types.String) interface{} {
	switch {
	case v.IsUnknown():
		return tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
	case v.IsNull():
		return nil
	}
	return v.ValueString()
}

func TestTaskCheckResource_RefusesAtPlanTimeATaskDefinitionThatHasATypedResource(t *testing.T) {
	for id, typed := range taskCheckTypedFixtures {
		for _, spelling := range []string{id, "  " + id + " ", upper(id)} {
			errs := taskCheckTypedValidate(t, types.StringValue(spelling))
			require.Len(t, errs, 1, "definition %q", spelling)
			assert.Contains(t, errs[0], typed, "the error names the typed resource to use")
		}
	}
	assert.Empty(t, taskCheckTypedValidate(t, types.StringValue(taskCheckUntypedDefinition)), "a definition no typed type owns is accepted")
	assert.Empty(t, taskCheckTypedValidate(t, types.StringUnknown()), "an unknown definition cannot be judged yet")
	assert.Empty(t, taskCheckTypedValidate(t, types.StringNull()))
}

func upper(s string) string {
	out := []rune(s)
	for i, r := range out {
		if r >= 'a' && r <= 'z' {
			out[i] = r - 32
		}
	}
	return string(out)
}

func TestTaskCheckResource_TheTypedDefinitionsAreTheOnesTheTypedTypesRun(t *testing.T) {
	want := map[string]bool{}
	for _, id := range []string{
		azureFunctionCheckDefinition.ID, azureMonitorCheckDefinition.ID, evaluateArtifactCheckDefinition.ID,
		restAPIInvokeDefinitionID, evaluateBranchProtectionDefId, evaluateBusinessHoursDefId,
	} {
		want[id] = true
		_, ok := taskCheckTypedFixtures[id]
		assert.True(t, ok, "%s is a typed definition", id)
	}
	assert.Len(t, taskCheckTypedFixtures, len(want))
}

func taskCheckSecretAzureFunctionCheck(t *testing.T) *pipelineschecksextras.CheckConfiguration {
	t.Helper()
	in := azureFunctionTestModel()
	in.FunctionKey = types.StringValue(taskCheckSecretMarker)
	in.Headers = types.StringValue(`{"X-Api-Key":"` + taskCheckSecretMarker + `"}`)
	check, err := expandAzureFunctionCheck(&in)
	require.NoError(t, err)
	check.Id = ptrInt(41)
	return check
}

// stateText is everything the state of a data source or resource holds, as one string.
func taskCheckStateText(state tfsdk.State) string { return state.Raw.String() }

func TestTaskCheckDataSource_RefusesACheckOfATypedDefinitionAndPutsNothingInTheState(t *testing.T) {
	d := &TaskCheckDataSource{client: &client.AggregatedClient{PipelinesChecksClientExtras: &taskCheckFakeAPI{stored: taskCheckSecretAzureFunctionCheck(t)}}}

	resp, state := checkConfigTestRead(t, d, map[string]interface{}{"project_id": "proj", "id": "41"})

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "betterado_check_azure_function", "names the typed data source")
	for _, diag := range resp.Diagnostics {
		assert.NotContains(t, diag.Summary()+diag.Detail(), taskCheckSecretMarker)
	}
	assert.NotContains(t, taskCheckStateText(state), taskCheckSecretMarker)
	assert.NotContains(t, taskCheckStateText(state), "contoso", "nothing of the check reached the state")
}

func TestTaskCheckDataSource_ReadsACheckOfADefinitionNoTypedTypeOwns(t *testing.T) {
	check, err := taskCheckBuildConfiguration(
		taskCheckEnvelope{TargetResourceID: "res-1", TargetResourceType: "endpoint", Timeout: 300, Version: 1},
		taskCheckSettings{
			DisplayName: "work item gate",
			Definition:  taskCheckDefinitionRef{ID: taskCheckUntypedDefinition, Name: "queryWorkItems", Version: "0.280.0"},
			Inputs:      map[string]string{"queryId": "q-1", "maxThreshold": "0", "minThreshold": "0"},
		},
	)
	require.NoError(t, err)
	check.Id = ptrInt(42)
	d := &TaskCheckDataSource{client: &client.AggregatedClient{PipelinesChecksClientExtras: &taskCheckFakeAPI{stored: check}}}

	resp, state := checkConfigTestRead(t, d, map[string]interface{}{"project_id": "proj", "id": "42"})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Contains(t, taskCheckStateText(state), "queryWorkItems")
	assert.Contains(t, taskCheckStateText(state), "q-1")
}

func TestTaskCheckResource_AReadOfATypedCheckFailsWithoutPuttingItInTheState(t *testing.T) {
	api := &taskCheckFakeAPI{stored: taskCheckSecretAzureFunctionCheck(t)}
	r := &TaskCheckResource{client: &client.AggregatedClient{PipelinesChecksClientExtras: api}}
	var sch resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &sch)
	raw := checkConfigTestObject(t, sch.Schema.Type().TerraformType(context.Background()), map[string]interface{}{
		"id": "41", "project_id": "proj",
	})
	state := tfsdk.State{Schema: sch.Schema, Raw: raw}
	resp := &resource.ReadResponse{State: state}

	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)

	require.True(t, resp.Diagnostics.HasError(), "an import of a typed check is refused")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "betterado_check_azure_function")
	assert.NotContains(t, taskCheckStateText(resp.State), taskCheckSecretMarker)
	for _, diag := range resp.Diagnostics {
		assert.NotContains(t, diag.Summary()+diag.Detail(), taskCheckSecretMarker)
	}
}

func TestTaskCheckResource_AWriteOfATypedDefinitionSendsNothing(t *testing.T) {
	api := &taskCheckFakeAPI{}
	r := &TaskCheckResource{client: &client.AggregatedClient{PipelinesChecksClientExtras: api}}
	inputs, d := types.MapValueFrom(context.Background(), types.StringType, map[string]string{"key": taskCheckSecretMarker})
	require.False(t, d.HasError())
	plan := taskCheckModel{
		ProjectID: types.StringValue("proj"), TargetResourceID: types.StringValue("res"), TargetResourceType: types.StringValue("endpoint"),
		DisplayName: types.StringValue("gate"), DefinitionID: types.StringValue(azureFunctionCheckDefinition.ID),
		DefinitionName: types.StringValue("AzureFunction"), DefinitionVersion: types.StringValue("2.282.0"), Inputs: inputs,
		RetryInterval: types.Int64Value(0), Timeout: types.Int64Value(1440), Version: types.Int64Unknown(), ID: types.StringUnknown(),
	}

	diags := r.write(context.Background(), &plan)

	require.True(t, diags.HasError())
	assert.Zero(t, api.writes, "nothing is sent to the service")
	for _, diag := range diags {
		assert.NotContains(t, diag.Summary()+diag.Detail(), taskCheckSecretMarker)
	}
}

var _ datasource.DataSource = (*TaskCheckDataSource)(nil)
