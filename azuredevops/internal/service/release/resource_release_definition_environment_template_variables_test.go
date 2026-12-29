//go:build all || resource_release_definition_environment_template

package release

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func releaseEnvTemplateTestVariables(t *testing.T, env types.Object, vars map[string]variableValueModel) types.Object {
	t.Helper()
	values := map[string]attr.Value{}
	for name, v := range vars {
		values[name] = types.ObjectValueMust(variableValueAttrTypes, map[string]attr.Value{
			"value": v.Value, "is_secret": v.IsSecret, "allow_override": types.BoolValue(false),
		})
	}
	attrs := env.Attributes()
	attrs["variables"] = types.MapValueMust(types.ObjectType{AttrTypes: variableValueAttrTypes}, values)
	return types.ObjectValueMust(stageAttrTypes, attrs)
}

// TestReleaseEnvTemplate_VariablesKeepTheirState: a template is replaced on any difference, so its variables are read as
// in 3.0.0: a value in the state wins over what the service shows, which is no reason to replace it.
func TestReleaseEnvTemplate_VariablesKeepTheirState(t *testing.T) {
	id := uuid.New()
	prior := releaseEnvTemplateTestVariables(t, releaseEnvTemplateTestEnvironment(t, ""), map[string]variableValueModel{
		"PLAIN":  {Value: types.StringValue("configured"), IsSecret: types.BoolValue(false)},
		"SECRET": {Value: types.StringValue("s3cret"), IsSecret: types.BoolValue(true)},
	})
	model, diags := flattenReleaseEnvTemplate(context.Background(), &releaseapi.ReleaseDefinitionEnvironmentTemplate{
		Id: &id, Name: converter.String("t"),
		Environment: &releaseapi.ReleaseDefinitionEnvironment{
			Name: converter.String(""), Rank: converter.Int(1),
			Variables: &map[string]releaseapi.ConfigurationVariableValue{
				"PLAIN":  {Value: converter.String("normalised")},
				"SECRET": {IsSecret: converter.Bool(true)},
				"ADDED":  {Value: converter.String("new")},
			},
		},
	}, "p", prior)
	require.False(t, diags.HasError(), "%s", diags)
	got := releaseDefinitionVariableModels(model.Environment.Attributes()["variables"].(types.Map))
	assert.Equal(t, "configured", got["PLAIN"].Value.ValueString())
	assert.Equal(t, "s3cret", got["SECRET"].Value.ValueString())
	assert.Equal(t, "new", got["ADDED"].Value.ValueString())
}

// TestReleaseEnvTemplate_ExpandSendsAnEmptySecret: a new template has no stored secret to lose; the body is as in 3.0.0.
func TestReleaseEnvTemplate_ExpandSendsAnEmptySecret(t *testing.T) {
	tpl, err := expandReleaseEnvTemplate(context.Background(), &releaseEnvTemplateModel{
		Name: types.StringValue("t"),
		Environment: releaseEnvTemplateTestVariables(t, releaseEnvTemplateTestEnvironment(t, ""), map[string]variableValueModel{
			"SECRET": {Value: types.StringValue(""), IsSecret: types.BoolValue(true)},
		}),
	})
	require.NoError(t, err)
	value := (*tpl.Environment.Variables)["SECRET"].Value
	require.NotNil(t, value)
	assert.Empty(t, *value)
}
