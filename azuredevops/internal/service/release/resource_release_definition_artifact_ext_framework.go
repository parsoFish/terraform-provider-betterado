package release

// resource_release_definition_artifact_ext_framework.go — schema, expand and flatten helpers for
// the artifact attributes added on top of the base betterado_release_definition resource: the
// artifact type validator, the retained flag and the artifact source reference names.

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
)

// releaseDefinitionArtifactTypes is the artifact type catalog the service serves
// (GET {project}/_apis/release/artifacts/types). The service matches a type
// case-insensitively and answers any other value with VS402864 at apply time.
var releaseDefinitionArtifactTypes = []string{
	"Build",
	"Git",
	"GitHub",
	"TFVC",
	"PackageManagement",
	"GitHubRelease",
	"AzureContainerRepository",
	"DockerHub",
	"Jenkins",
}

// releaseDefinitionApplyArtifactReferenceNames sets the name half of each artifact source
// reference from definition_reference_names. Every name must belong to a key of
// definition_reference: a name without an id would create a reference the service rejects.
func releaseDefinitionApplyArtifactReferenceNames(artifact *releaseapi.Artifact, names map[string]string) error {
	if len(names) == 0 {
		return nil
	}
	if artifact.DefinitionReference == nil {
		return fmt.Errorf("artifact %q: definition_reference_names needs the matching definition_reference keys", releaseDefinitionArtifactAlias(artifact))
	}
	refs := *artifact.DefinitionReference
	for key, name := range names {
		ref, ok := refs[key]
		if !ok {
			return fmt.Errorf("artifact %q: definition_reference_names key %q has no matching definition_reference key", releaseDefinitionArtifactAlias(artifact), key)
		}
		nameCopy := name
		ref.Name = &nameCopy
		refs[key] = ref
	}
	return nil
}

// releaseDefinitionFlattenArtifactReferenceNames returns the names of the artifact source references
// that have one, apart from the keys the service adds (existing holds the artifact's prior names). The service leaves most names empty
// when the definition was written with ids only.
func releaseDefinitionFlattenArtifactReferenceNames(artifact releaseapi.Artifact, existing map[string]string) (types.Map, diag.Diagnostics) {
	names := map[string]attr.Value{}
	if artifact.DefinitionReference != nil {
		for key, ref := range *artifact.DefinitionReference {
			if releaseDefinitionHiddenReference(key, existing) || ref.Name == nil || *ref.Name == "" {
				continue
			}
			names[key] = types.StringValue(*ref.Name)
		}
	}
	return types.MapValue(types.StringType, names)
}

func releaseDefinitionArtifactAlias(artifact *releaseapi.Artifact) string {
	if artifact.Alias == nil {
		return ""
	}
	return *artifact.Alias
}
