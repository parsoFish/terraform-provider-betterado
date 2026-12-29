package release

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
)

// ImportState imports a release definition by "<project id or name>/<definition id>". The state always holds the
// project's ID: with a name in it, a configuration that has the ID would plan to replace the definition.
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
	if _, err := uuid.Parse(projectID); err != nil {
		if r.client == nil {
			resp.Diagnostics.AddError("Client not configured", "betterado_release_definition import: provider client not yet wired")
			return
		}
		project, err := r.client.CoreClient.GetProject(ctx, core.GetProjectArgs{ProjectId: &projectID})
		if err != nil {
			resp.Diagnostics.AddError("Error resolving the project", fmt.Sprintf("looking up project %q: %s", projectID, err))
			return
		}
		if project == nil || project.Id == nil {
			resp.Diagnostics.AddError("Error resolving the project", fmt.Sprintf("project %q was not found", projectID))
			return
		}
		projectID = project.Id.String()
	}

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
