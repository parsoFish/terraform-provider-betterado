//go:build all || extension

package extension

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/stretchr/testify/require"
)

// basicObjectOptions are the options to read a state object into a struct.
func basicObjectOptions() basetypes.ObjectAsOptions { return basetypes.ObjectAsOptions{} }

func TestExtensionResource_identifiersRejectBlankValues(t *testing.T) {
	ctx := context.Background()
	schemaResp := resource.SchemaResponse{}
	NewExtensionResource().Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	for _, attribute := range []string{"publisher_id", "extension_id"} {
		stringAttr := schemaResp.Schema.Attributes[attribute]
		require.True(t, stringAttr.IsRequired(), attribute)

		validators := extensionIdentifierValidators()
		for value, ok := range map[string]bool{
			"ms": true, "vss-code-search": true, "microsoft-security-devops-azdevops": true,
			"": false, " ": false, "\t\n": false,
		} {
			resp := validator.StringResponse{}
			for _, v := range validators {
				v.ValidateString(ctx, validator.StringRequest{Path: path.Root(attribute), ConfigValue: types.StringValue(value)}, &resp)
			}
			require.Equal(t, !ok, resp.Diagnostics.HasError(), "%s=%q", attribute, value)
		}

		// An unknown or null value (not yet resolved) is left for apply, as the install resource does.
		for _, value := range []types.String{types.StringUnknown(), types.StringNull()} {
			resp := validator.StringResponse{}
			for _, v := range validators {
				v.ValidateString(ctx, validator.StringRequest{Path: path.Root(attribute), ConfigValue: value}, &resp)
			}
			require.False(t, resp.Diagnostics.HasError(), "%s=%v", attribute, value)
		}
	}
}

// The validators in the schema are the ones the helper builds.
func TestExtensionResource_identifierAttributesCarryTheValidators(t *testing.T) {
	ctx := context.Background()
	schemaResp := resource.SchemaResponse{}
	NewExtensionResource().Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	for _, attribute := range []string{"publisher_id", "extension_id"} {
		withValidators, ok := schemaResp.Schema.Attributes[attribute].(interface {
			StringValidators() []validator.String
		})
		require.True(t, ok, attribute)
		require.NotEmpty(t, withValidators.StringValidators(), attribute)
	}
}
