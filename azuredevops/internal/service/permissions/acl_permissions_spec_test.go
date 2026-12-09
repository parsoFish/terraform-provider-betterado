//go:build all || permissions

package permissions

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// aclPermissionsSpecsUnderTest are the types that are an aclPermissionsSpec.
func aclPermissionsSpecsUnderTest() map[string]aclPermissionsSpec {
	return map[string]aclPermissionsSpec{
		"area":                            areaPermissionsSpec(),
		"build_definition":                buildDefinitionPermissionsSpec(),
		"build_folder":                    buildFolderPermissionsSpec(),
		"git":                             gitPermissionsSpec(),
		"iteration":                       iterationPermissionsSpec(),
		"library":                         libraryPermissionsSpec(),
		"project":                         projectPermissionsSpec(),
		"tagging":                         taggingPermissionsSpec(),
		"workitemquery":                   workitemqueryPermissionsSpec(),
		"release_definition":              releaseDefinitionPermissionsSpec(),
		"serviceendpoint":                 serviceendpointPermissionsSpec(),
		"servicehook":                     servicehookPermissionsSpec(),
		"variable_group":                  variableGroupPermissionsSpec(),
		"workitemtrackingprocess_process": witProcessPermissionsSpec(),
	}
}

// Every spec builds a resource and a data source whose schemas are valid, carry the attributes every type has and
// the spec's scope attributes, and are named as the spec says.
func TestACLPermissionsSpec_buildsValidSchemas(t *testing.T) {
	ctx := context.Background()
	shared := []string{"id", "principal", "permissions", "replace", "inherit_permissions", "effective_permissions", "inherited_permissions", "timeouts"}
	dataShared := []string{"id", "principal", "permissions", "inherit_permissions", "effective_permissions", "inherited_permissions"}

	for name, spec := range aclPermissionsSpecsUnderTest() {
		t.Run(name, func(t *testing.T) {
			res := newACLPermissionsResource(spec)
			var meta resource.MetadataResponse
			res.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, "betterado_"+name+"_permissions", meta.TypeName)

			var schemaResp resource.SchemaResponse
			res.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
			require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
			require.False(t, schemaResp.Schema.ValidateImplementation(ctx).HasError())
			for _, attribute := range shared {
				assert.Contains(t, schemaResp.Schema.Attributes, attribute)
			}

			ds := newACLPermissionsDataSource(spec)
			var dataSchema datasource.SchemaResponse
			ds.Schema(ctx, datasource.SchemaRequest{}, &dataSchema)
			require.False(t, dataSchema.Diagnostics.HasError(), "%v", dataSchema.Diagnostics)
			require.False(t, dataSchema.Schema.ValidateImplementation(ctx).HasError())
			for _, attribute := range dataShared {
				assert.Contains(t, dataSchema.Schema.Attributes, attribute)
			}

			require.NotEmpty(t, spec.Scope)
			for _, scope := range spec.Scope {
				assert.Contains(t, schemaResp.Schema.Attributes, scope.Name)
				assert.Contains(t, dataSchema.Schema.Attributes, scope.Name)
			}
		})
	}
}

// A spec that marks its id volatile leaves UseStateForUnknown off it: the token it holds can change in place.
func TestACLPermissionsSpec_aVolatileIDIsNotKeptWhenUnknown(t *testing.T) {
	ctx := context.Background()
	for name, spec := range aclPermissionsSpecsUnderTest() {
		idAttribute, ok := spec.resourceSchema(ctx).Attributes["id"].(schema.StringAttribute)
		require.True(t, ok, name)
		if spec.IDVolatile {
			assert.Empty(t, idAttribute.PlanModifiers, name)
		} else {
			assert.NotEmpty(t, idAttribute.PlanModifiers, name)
		}
	}
	assert.True(t, buildDefinitionPermissionsSpec().IDVolatile, "a build definition's token holds its folder")
}
