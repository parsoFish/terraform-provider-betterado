package approvalsandchecks

// task_check_typed.go: the task definitions that have a typed resource and data source of their own.
// betterado_check_task, the generic type, refuses them (rule 1 of AGENTS.md: one type per object) so that
// the inputs the service echoes in clear text, such as the function key of an Invoke Azure Function check,
// reach the state only through the typed type that marks them (rule 5).

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// taskCheckTyped names the typed type that owns one task definition.
type taskCheckTyped struct {
	// Name is the type name shared by the typed resource and its data source.
	Name string
}

// taskCheckTypedDefinitions maps the lower-cased task definition id to the typed type that owns it.
var taskCheckTypedDefinitions = map[string]taskCheckTyped{
	strings.ToLower(azureFunctionCheckDefinition.ID):    {Name: "betterado_check_azure_function"},
	strings.ToLower(azureMonitorCheckDefinition.ID):     {Name: "betterado_check_azure_monitor"},
	strings.ToLower(evaluateArtifactCheckDefinition.ID): {Name: "betterado_check_evaluate_artifact"},
	strings.ToLower(restAPIInvokeDefinitionID):          {Name: "betterado_check_rest_api"},
	strings.ToLower(evaluateBranchProtectionDefId):      {Name: "betterado_check_branch_control"},
	strings.ToLower(evaluateBusinessHoursDefId):         {Name: "betterado_check_business_hours"},
}

// taskCheckTypedFor returns the typed type that owns the task definition, when there is one.
func taskCheckTypedFor(definitionID string) (taskCheckTyped, bool) {
	typed, ok := taskCheckTypedDefinitions[strings.ToLower(strings.TrimSpace(definitionID))]
	return typed, ok
}

// taskCheckRefuseTyped is the error for a task definition that has a typed type, naming it; nil when the
// generic type may manage the definition.
func taskCheckRefuseTyped(definitionID, kind string) error {
	typed, ok := taskCheckTypedFor(definitionID)
	if !ok {
		return nil
	}
	return fmt.Errorf("task definition %s has its own %s, %s: use it instead of betterado_check_task, which does not manage this definition "+
		"(the service returns some of its inputs, such as a function key, in clear text, and the typed %s keeps them out of plans and state)",
		definitionID, kind, typed.Name, kind)
}

var _ resource.ResourceWithValidateConfig = (*TaskCheckResource)(nil)

// ValidateConfig refuses, at plan time, a task definition that has a typed resource.
func (r *TaskCheckResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var definitionID types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("definition_id"), &definitionID)...)
	if resp.Diagnostics.HasError() || definitionID.IsNull() || definitionID.IsUnknown() {
		return
	}
	if err := taskCheckRefuseTyped(definitionID.ValueString(), "resource"); err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("definition_id"), "Task definition has a typed resource", err.Error())
	}
}

// taskCheckTypedDiagnostics wraps taskCheckRefuseTyped as a diagnostic.
func taskCheckTypedDiagnostics(definitionID, kind, summary string) diag.Diagnostics {
	var diags diag.Diagnostics
	if err := taskCheckRefuseTyped(definitionID, kind); err != nil {
		diags.AddError(summary, err.Error())
	}
	return diags
}
