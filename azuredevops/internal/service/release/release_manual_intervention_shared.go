package release

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// releaseManualInterventionModel is one manual intervention as the two data sources report it. The
// single-intervention data source carries the same fields at the top level.
type releaseManualInterventionModel struct {
	ID                     types.Int64  `tfsdk:"id"`
	Name                   types.String `tfsdk:"name"`
	Status                 types.String `tfsdk:"status"`
	Instructions           types.String `tfsdk:"instructions"`
	Comments               types.String `tfsdk:"comments"`
	Approver               types.String `tfsdk:"approver"`
	CreatedOn              types.String `tfsdk:"created_on"`
	ModifiedOn             types.String `tfsdk:"modified_on"`
	TaskInstanceID         types.String `tfsdk:"task_instance_id"`
	ReleaseDefinitionID    types.Int64  `tfsdk:"release_definition_id"`
	ReleaseDefinitionName  types.String `tfsdk:"release_definition_name"`
	ReleaseEnvironmentID   types.Int64  `tfsdk:"release_environment_id"`
	ReleaseEnvironmentName types.String `tfsdk:"release_environment_name"`
}

// releaseManualInterventionFlatten maps the service object to the model; an absent value is empty
// (or 0), never null.
func releaseManualInterventionFlatten(mi releaseapi.ManualIntervention) releaseManualInterventionModel {
	model := releaseManualInterventionModel{
		ID:                     types.Int64Value(int64(converter.ToInt(mi.Id, 0))),
		Name:                   types.StringValue(converter.ToString(mi.Name, "")),
		Status:                 types.StringValue(""),
		Instructions:           types.StringValue(converter.ToString(mi.Instructions, "")),
		Comments:               types.StringValue(converter.ToString(mi.Comments, "")),
		Approver:               types.StringValue(releaseRuntimeIdentityName(mi.Approver)),
		CreatedOn:              types.StringValue(releaseRuntimeTime(mi.CreatedOn)),
		ModifiedOn:             types.StringValue(releaseRuntimeTime(mi.ModifiedOn)),
		TaskInstanceID:         types.StringValue(""),
		ReleaseDefinitionID:    types.Int64Value(0),
		ReleaseDefinitionName:  types.StringValue(""),
		ReleaseEnvironmentID:   types.Int64Value(0),
		ReleaseEnvironmentName: types.StringValue(""),
	}
	if mi.Status != nil {
		model.Status = types.StringValue(string(*mi.Status))
	}
	if mi.TaskInstanceId != nil {
		model.TaskInstanceID = types.StringValue(mi.TaskInstanceId.String())
	}
	if mi.ReleaseDefinition != nil {
		model.ReleaseDefinitionID = types.Int64Value(int64(converter.ToInt(mi.ReleaseDefinition.Id, 0)))
		model.ReleaseDefinitionName = types.StringValue(converter.ToString(mi.ReleaseDefinition.Name, ""))
	}
	if mi.ReleaseEnvironment != nil {
		model.ReleaseEnvironmentID = types.Int64Value(int64(converter.ToInt(mi.ReleaseEnvironment.Id, 0)))
		model.ReleaseEnvironmentName = types.StringValue(converter.ToString(mi.ReleaseEnvironment.Name, ""))
	}
	return model
}

// releaseManualInterventionComputedAttributes are the computed attributes of one intervention except
// its id, which is the id of the data source for the single read and a nested attribute for the list.
func releaseManualInterventionComputedAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"name":                     releaseRuntimeComputedString("The name of the manual intervention task."),
		"status":                   releaseRuntimeComputedString("The status: unknown, pending, rejected, approved or canceled."),
		"instructions":             releaseRuntimeComputedString("The instructions shown to the approver."),
		"comments":                 releaseRuntimeComputedString("The comments the approver left."),
		"approver":                 releaseRuntimeComputedString("The display name of the identity that should resolve the intervention."),
		"created_on":               releaseRuntimeComputedString("The date and time the intervention was created in RFC3339 format."),
		"modified_on":              releaseRuntimeComputedString("The date and time the intervention was last modified in RFC3339 format."),
		"task_instance_id":         releaseRuntimeComputedString("The ID of the task instance that raised the intervention."),
		"release_definition_id":    releaseRuntimeComputedInt64("The ID of the release definition of the release."),
		"release_definition_name":  releaseRuntimeComputedString("The name of the release definition of the release."),
		"release_environment_id":   releaseRuntimeComputedInt64("The ID of the stage the intervention belongs to."),
		"release_environment_name": releaseRuntimeComputedString("The name of the stage the intervention belongs to."),
	}
}
