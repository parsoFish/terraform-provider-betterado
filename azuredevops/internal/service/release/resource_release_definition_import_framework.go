package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func (r *releaseDefinitionFrameworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Import format: "<project_id>/<definition_id>"
	idx := rdIndexOf(req.ID, "/")
	if idx < 0 || idx == 0 || idx == len(req.ID)-1 {
		resp.Diagnostics.AddError(
			"Invalid import ID",
			fmt.Sprintf("Expected format: <project_id>/<definition_id>, got: %q", req.ID),
		)
		return
	}

	// Populate a minimal model with typed null/empty values for every list and
	// map attribute. The framework requires that all types.List / types.Map
	// fields carry element-type information when written to state — otherwise
	// the type-system sees tftypes.DynamicPseudoType and panics with
	// "MISSING TYPE" during the post-import Read. The Read call that follows
	// ImportState will overwrite these placeholders with real values.
	model := releaseDefinitionModel{
		ProjectID:         types.StringValue(req.ID[:idx]),
		ID:                types.StringValue(req.ID[idx+1:]),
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
