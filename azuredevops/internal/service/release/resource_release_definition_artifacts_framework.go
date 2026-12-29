package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// -------------------------------------------------------------------------
// Artifacts expand/flatten
// -------------------------------------------------------------------------

// releaseDefinitionDefaultVersionKeys are the definition_reference keys that choose the version a release uses by
// default. The service adds them to an artifact written without them, so they are read back only for an
// artifact that sets them; an update keeps the others (releaseDefinitionKeepDefaultVersions).
var releaseDefinitionDefaultVersionKeys = map[string]bool{
	releaseDefinitionVersionTypeKey: true,
	"defaultVersionBranch":          true,
	"defaultVersionSpecific":        true,
	"defaultVersionTags":            true,
}

// releaseDefinitionHiddenReference reports whether a definition_reference key the service returned is kept out of the
// state: the URL it computes, and a default version that existing, the artifact's prior map, does not have.
func releaseDefinitionHiddenReference(key string, existing map[string]string) bool {
	if releaseDefinitionDefaultVersionKeys[key] {
		_, ok := existing[key]
		return !ok
	}
	return key == "artifactSourceDefinitionUrl"
}

// expandArtifactsFramework converts types.List (ListNestedAttribute of artifactModel) into
// []releaseapi.Artifact.
func expandArtifactsFramework(ctx context.Context, list types.List) ([]releaseapi.Artifact, error) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var models []artifactModel
	if d := list.ElementsAs(ctx, &models, false); d.HasError() {
		return nil, fmt.Errorf("decoding artifacts: %s", d)
	}
	result := make([]releaseapi.Artifact, 0, len(models))
	for _, m := range models {
		a := releaseapi.Artifact{
			Alias:     converter.String(m.Alias.ValueString()),
			Type:      converter.String(m.Type.ValueString()),
			IsPrimary: converter.Bool(m.IsPrimary.ValueBool()),
		}
		if !m.DefinitionReference.IsNull() && !m.DefinitionReference.IsUnknown() {
			var defRefMap map[string]string
			if d := m.DefinitionReference.ElementsAs(ctx, &defRefMap, false); d.HasError() {
				return nil, fmt.Errorf("decoding definition_reference: %s", d)
			}
			refs := make(map[string]releaseapi.ArtifactSourceReference, len(defRefMap))
			for k, v := range defRefMap {
				vCopy := v
				refs[k] = releaseapi.ArtifactSourceReference{Id: &vCopy}
			}
			a.DefinitionReference = &refs
		}
		if !m.DefinitionReferenceNames.IsNull() && !m.DefinitionReferenceNames.IsUnknown() {
			var names map[string]string
			if d := m.DefinitionReferenceNames.ElementsAs(ctx, &names, false); d.HasError() {
				return nil, fmt.Errorf("decoding definition_reference_names: %s", d)
			}
			if err := releaseDefinitionApplyArtifactReferenceNames(&a, names); err != nil {
				return nil, err
			}
		}
		result = append(result, a)
	}
	return result, nil
}

// flattenArtifactsFramework converts *[]releaseapi.Artifact into types.List, leaving out the
// definition_reference keys the service adds. existing is the prior state on a read and the plan after a write.
func flattenArtifactsFramework(artifacts *[]releaseapi.Artifact, existing types.List) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: artifactAttrTypes}
	if artifacts == nil || len(*artifacts) == 0 {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}
	existingRefs := releaseDefinitionArtifactMaps(existing, "definition_reference")
	existingNames := releaseDefinitionArtifactMaps(existing, "definition_reference_names")
	var diags diag.Diagnostics
	objs := make([]attr.Value, 0, len(*artifacts))
	for _, a := range *artifacts {
		alias := ""
		if a.Alias != nil {
			alias = *a.Alias
		}
		artType := "Build"
		if a.Type != nil {
			artType = *a.Type
		}
		isPrimary := false
		if a.IsPrimary != nil {
			isPrimary = *a.IsPrimary
		}
		defRefVals := map[string]attr.Value{}
		if a.DefinitionReference != nil {
			for k, v := range *a.DefinitionReference {
				if releaseDefinitionHiddenReference(k, existingRefs[alias]) {
					continue
				}
				id := ""
				if v.Id != nil {
					id = *v.Id
				}
				defRefVals[k] = types.StringValue(id)
			}
		}
		defRef, d := types.MapValue(types.StringType, defRefVals)
		diags.Append(d...)
		refNames, d := releaseDefinitionFlattenArtifactReferenceNames(a, existingNames[alias])
		diags.Append(d...)
		isRetained := a.IsRetained != nil && *a.IsRetained

		obj, d := types.ObjectValue(artifactAttrTypes, map[string]attr.Value{
			"alias":                      types.StringValue(alias),
			"type":                       types.StringValue(artType),
			"is_primary":                 types.BoolValue(isPrimary),
			"definition_reference":       defRef,
			"is_retained":                types.BoolValue(isRetained),
			"definition_reference_names": refNames,
		})
		diags.Append(d...)
		objs = append(objs, obj)
	}
	list, d := types.ListValue(elemType, objs)
	diags.Append(d...)
	return list, diags
}
