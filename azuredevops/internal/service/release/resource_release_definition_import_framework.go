package release

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ImportState imports a release definition by "<project id or name>/<definition id>". The state then holds
// the project's ID in the form the service writes it, whatever form was given.
func (r *releaseDefinitionFrameworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, definitionID, ok := strings.Cut(req.ID, "/")
	if !ok || projectID == "" || definitionID == "" {
		resp.Diagnostics.AddError(
			"Invalid import ID",
			fmt.Sprintf("Expected format: <project id or name>/<definition id>, got: %q", req.ID),
		)
		return
	}
	if _, err := strconv.Atoi(definitionID); err != nil {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("The definition id %q is not a number.", definitionID))
		return
	}
	project, err := uuid.Parse(projectID)
	if err != nil {
		if project, err = r.projectIDByName(ctx, projectID); err != nil {
			resp.Diagnostics.AddError("Error resolving the project", err.Error())
			return
		}
	}
	projectID = project.String()

	// Populate a minimal model with typed null/empty values for every list and
	// map attribute. The framework requires that all types.List / types.Map
	// fields carry element-type information when written to state — otherwise
	// the type-system sees tftypes.DynamicPseudoType and panics with
	// "MISSING TYPE" during the post-import Read. The Read call that follows
	// ImportState will overwrite these placeholders with real values.
	model := releaseDefinitionModel{
		ProjectID:         types.StringValue(projectID),
		ID:                types.StringValue(definitionID),
		Name:              types.StringValue(""),
		Path:              types.StringValue(`\`),
		Description:       types.StringValue(""),
		ReleaseNameFormat: types.StringValue(""),
		Revision:          types.Int64Value(0),
		Tags:              types.SetNull(types.StringType),
		Stages:            types.ListNull(types.ObjectType{AttrTypes: stageAttrTypes}),
		Variables:         types.MapNull(types.ObjectType{AttrTypes: variableValueAttrTypes}),
		VariableGroups:    types.ListNull(types.Int64Type),
		Artifact:          types.ListNull(types.ObjectType{AttrTypes: artifactAttrTypes}),
		Triggers:          types.ListNull(types.ObjectType{AttrTypes: triggerAttrTypes}),
		Properties:        types.MapNull(types.StringType),
		CreatedBy:         types.ObjectNull(releaseDefinitionIdentityAttrTypes),
		ModifiedBy:        types.ObjectNull(releaseDefinitionIdentityAttrTypes),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
