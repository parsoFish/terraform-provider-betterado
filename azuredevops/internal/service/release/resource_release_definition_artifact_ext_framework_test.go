//go:build all || resource_release_definition

package release

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// releaseDefinitionArtifactTypeValidatorFromSchema returns the validator the schema declares on artifact[].type.
func releaseDefinitionArtifactTypeValidatorFromSchema(t *testing.T) validator.String {
	t.Helper()
	resp := resource.SchemaResponse{}
	(&releaseDefinitionFrameworkResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	artifact, ok := resp.Schema.Attributes["artifact"].(schema.ListNestedAttribute)
	require.True(t, ok, "artifact is a list nested attribute")
	typeAttr, ok := artifact.NestedObject.Attributes["type"].(schema.StringAttribute)
	require.True(t, ok, "artifact.type is a string attribute")
	require.Len(t, typeAttr.Validators, 1, "artifact.type declares exactly the catalog validator")
	return typeAttr.Validators[0]
}

// TestReleaseDefinitionArtifact_typeValidator covers release-072: the type is checked against the
// service's artifact type catalog at plan time, case-insensitively like the service.
func TestReleaseDefinitionArtifact_typeValidator(t *testing.T) {
	ctx := context.Background()
	v := releaseDefinitionArtifactTypeValidatorFromSchema(t)

	for _, ok := range []string{
		"Build", "Git", "GitHub", "TFVC", "PackageManagement", "GitHubRelease", "AzureContainerRepository", "DockerHub", "Jenkins",
		"build", "JENKINS",
	} {
		resp := validator.StringResponse{}
		v.ValidateString(ctx, validator.StringRequest{Path: path.Root("artifact"), ConfigValue: types.StringValue(ok)}, &resp)
		assert.False(t, resp.Diagnostics.HasError(), "%q must be accepted: %s", ok, resp.Diagnostics)
	}
	for _, bad := range []string{"Nuget", "Custom", "ExternalTFSBuild", "bogus", ""} {
		resp := validator.StringResponse{}
		v.ValidateString(ctx, validator.StringRequest{Path: path.Root("artifact"), ConfigValue: types.StringValue(bad)}, &resp)
		assert.True(t, resp.Diagnostics.HasError(), "%q must be rejected", bad)
	}
	// Unset and unknown values are not judged.
	for _, skip := range []types.String{types.StringNull(), types.StringUnknown()} {
		resp := validator.StringResponse{}
		v.ValidateString(ctx, validator.StringRequest{Path: path.Root("artifact"), ConfigValue: skip}, &resp)
		assert.False(t, resp.Diagnostics.HasError())
	}
}

// TestReleaseDefinitionArtifact_namesAndRetained covers release-099 and release-101.
func TestReleaseDefinitionArtifact_namesAndRetained(t *testing.T) {
	ctx := context.Background()
	defRefMap := types.MapValueMust(types.StringType, map[string]attr.Value{
		"definition": types.StringValue("42"),
		"project":    types.StringValue("proj-123"),
	})
	names := types.MapValueMust(types.StringType, map[string]attr.Value{
		"definition": types.StringValue("my-build"),
		"project":    types.StringValue("Fabrikam"),
	})
	obj := types.ObjectValueMust(artifactAttrTypes, map[string]attr.Value{
		"alias":                      types.StringValue("_build"),
		"type":                       types.StringValue("Build"),
		"is_primary":                 types.BoolValue(true),
		"definition_reference":       defRefMap,
		"is_retained":                types.BoolUnknown(),
		"definition_reference_names": names,
	})
	list := types.ListValueMust(types.ObjectType{AttrTypes: artifactAttrTypes}, []attr.Value{obj})

	artifacts, err := expandArtifactsFramework(ctx, list)
	require.NoError(t, err)
	require.Len(t, artifacts, 1)
	refs := *artifacts[0].DefinitionReference
	assert.Equal(t, "42", *refs["definition"].Id)
	assert.Equal(t, "my-build", *refs["definition"].Name)
	assert.Equal(t, "Fabrikam", *refs["project"].Name)

	// The service echoes the names, adds computed keys without a usable name and reports isRetained.
	echoed := artifacts[0]
	(*echoed.DefinitionReference)["artifactSourceDefinitionUrl"] = releaseapi.ArtifactSourceReference{Id: converter.String("https://example.invalid"), Name: converter.String("")}
	echoed.IsRetained = converter.Bool(true)
	flat, diags := flattenArtifactsFramework(&[]releaseapi.Artifact{echoed}, types.ListNull(types.ObjectType{AttrTypes: artifactAttrTypes}))
	require.False(t, diags.HasError(), "%s", diags)
	var models []artifactModel
	require.False(t, flat.ElementsAs(ctx, &models, false).HasError())
	assert.True(t, models[0].IsRetained.ValueBool())
	assert.True(t, models[0].DefinitionReferenceNames.Equal(names), "got %s", models[0].DefinitionReferenceNames)

	// Written with ids only the service leaves the names null: the map reads empty, not an error.
	bare := releaseapi.Artifact{
		Alias: converter.String("_build"),
		DefinitionReference: &map[string]releaseapi.ArtifactSourceReference{
			"definition": {Id: converter.String("42"), Name: nil},
		},
	}
	flat, diags = flattenArtifactsFramework(&[]releaseapi.Artifact{bare}, types.ListNull(types.ObjectType{AttrTypes: artifactAttrTypes}))
	require.False(t, diags.HasError(), "%s", diags)
	require.False(t, flat.ElementsAs(ctx, &models, false).HasError())
	assert.False(t, models[0].IsRetained.ValueBool())
	assert.Empty(t, models[0].DefinitionReferenceNames.Elements())
}

func TestReleaseDefinitionArtifact_namesNeedAMatchingReference(t *testing.T) {
	ctx := context.Background()
	obj := types.ObjectValueMust(artifactAttrTypes, map[string]attr.Value{
		"alias":                types.StringValue("_build"),
		"type":                 types.StringValue("Build"),
		"is_primary":           types.BoolValue(true),
		"definition_reference": types.MapValueMust(types.StringType, map[string]attr.Value{"definition": types.StringValue("42")}),
		"is_retained":          types.BoolUnknown(),
		"definition_reference_names": types.MapValueMust(types.StringType, map[string]attr.Value{
			"project": types.StringValue("Fabrikam"),
		}),
	})
	list := types.ListValueMust(types.ObjectType{AttrTypes: artifactAttrTypes}, []attr.Value{obj})

	_, err := expandArtifactsFramework(ctx, list)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "project")
}
