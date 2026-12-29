//go:build all || resource_release_definition

package release

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/distributedtaskcommon"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// releaseDefinitionProcessRoundTrip reads an environment as the service would send it and writes it back.
func releaseDefinitionProcessRoundTrip(t *testing.T, env releaseapi.ReleaseDefinitionEnvironment) releaseapi.ReleaseDefinitionEnvironment {
	t.Helper()
	list, diags := flattenStagesFramework(context.Background(), []releaseapi.ReleaseDefinitionEnvironment{env}, types.ListNull(types.ObjectType{AttrTypes: stageAttrTypes}), flattenVariablesFramework)
	require.False(t, diags.HasError(), "%s", diags)
	expanded, err := expandStagesFramework(context.Background(), list)
	require.NoError(t, err)
	require.Len(t, expanded, 1)
	return expanded[0]
}

func releaseDefinitionProcessFullParameters() *distributedtaskcommon.ProcessParameters {
	return &distributedtaskcommon.ProcessParameters{
		Inputs: &[]distributedtaskcommon.TaskInputDefinitionBase{
			{
				Name:         converter.String("region"),
				DefaultValue: converter.String("west"),
				Type:         converter.String("pickList"),
				Aliases:      &[]string{"zone", "area"},
				GroupName:    converter.String("Placement"),
				HelpMarkDown: converter.String("Where the **release** goes."),
				Label:        converter.String("Region"),
				Options:      &map[string]string{"west": "West", "east": "East"},
				Properties:   &map[string]string{"EditableOptions": "True"},
				Required:     converter.Bool(true),
				Validation:   &distributedtaskcommon.TaskInputValidation{Expression: converter.String("isUrl()"), Message: converter.String("Not a url")},
				VisibleRule:  converter.String("mode = fast"),
			},
			{Name: converter.String("plain"), DefaultValue: converter.String(""), Type: converter.String("string"), Required: converter.Bool(false)},
		},
		DataSourceBindings: &[]distributedtaskcommon.DataSourceBindingBase{{
			DataSourceName: converter.String("ListRegions"),
			RequestContent: converter.String(`{"all":true}`),
			RequestVerb:    converter.String("POST"),
			ResultSelector: converter.String("jsonpath:$.value[*]"),
			ResultTemplate: converter.String(`{"Value":"{{{name}}}"}`),
			Target:         converter.String("region"),
		}},
		SourceDefinitions: &[]distributedtaskcommon.TaskSourceDefinitionBase{
			{
				AuthKey:     converter.String("auth"),
				Endpoint:    converter.String("/regions"),
				KeySelector: converter.String("jsonpath:$.key"),
				Selector:    converter.String("jsonpath:$.value[*]"),
				Target:      converter.String("region"),
			},
			{Target: converter.String("zone")},
		},
	}
}

// TestReleaseDefinitionProcess_everyAttributeRoundTrips: each attribute of an input, a data source binding and a source
// definition is written as configured and read back as written.
func TestReleaseDefinitionProcess_everyAttributeRoundTrips(t *testing.T) {
	env := releaseapi.ReleaseDefinitionEnvironment{Name: converter.String("Production"), ProcessParameters: releaseDefinitionProcessFullParameters()}
	got := releaseDefinitionProcessRoundTrip(t, env)
	require.NotNil(t, got.ProcessParameters)
	assert.Equal(t, releaseDefinitionProcessFullParameters(), got.ProcessParameters)
}

// TestReleaseDefinitionProcess_unsetAttributesReadAsNull: what the service omits is null, not an empty string or an
// empty collection, so a configuration that leaves it out has no diff.
func TestReleaseDefinitionProcess_unsetAttributesReadAsNull(t *testing.T) {
	flat, diags := flattenProcessParametersFramework(&distributedtaskcommon.ProcessParameters{
		Inputs: &[]distributedtaskcommon.TaskInputDefinitionBase{{
			Name: converter.String("region"), Type: converter.String("string"),
			Aliases: &[]string{}, GroupName: converter.String(""), Options: &map[string]string{}, Properties: &map[string]string{},
			Validation: &distributedtaskcommon.TaskInputValidation{},
		}},
		DataSourceBindings: &[]distributedtaskcommon.DataSourceBindingBase{{DataSourceName: converter.String("Plain"), RequestVerb: converter.String("")}},
		SourceDefinitions:  &[]distributedtaskcommon.TaskSourceDefinitionBase{{Target: converter.String("region"), Selector: converter.String("")}},
	})
	require.False(t, diags.HasError(), "%s", diags)
	var params []processParametersModel
	require.False(t, flat.ElementsAs(context.Background(), &params, false).HasError())
	require.Len(t, params, 1)

	var inputs []processParameterInputModel
	require.False(t, params[0].Input.ElementsAs(context.Background(), &inputs, false).HasError())
	require.Len(t, inputs, 1)
	input := inputs[0]
	assert.Equal(t, "region", input.Name.ValueString())
	assert.Equal(t, "", input.DefaultValue.ValueString(), "the default value keeps reading as an empty string")
	for name, null := range map[string]bool{
		"aliases": input.Aliases.IsNull(), "group_name": input.GroupName.IsNull(), "help_markdown": input.HelpMarkdown.IsNull(),
		"label": input.Label.IsNull(), "options": input.Options.IsNull(), "properties": input.Properties.IsNull(),
		"validation_expression": input.ValidationExpression.IsNull(),
		"validation_message":    input.ValidationMessage.IsNull(), "visible_rule": input.VisibleRule.IsNull(),
	} {
		assert.True(t, null, "%s", name)
	}

	var bindings []releaseDefinitionDataSourceBindingModel
	require.False(t, params[0].DataSourceBinding.ElementsAs(context.Background(), &bindings, false).HasError())
	require.Len(t, bindings, 1)
	assert.False(t, input.Required.IsNull(), "the service omits a false, which reads as false")
	assert.False(t, input.Required.ValueBool())
	assert.True(t, bindings[0].RequestVerb.IsNull())
	assert.True(t, bindings[0].RequestContent.IsNull())

	var sources []releaseDefinitionSourceDefinitionModel
	require.False(t, params[0].SourceDefinition.ElementsAs(context.Background(), &sources, false).HasError())
	require.Len(t, sources, 1)
	assert.Equal(t, "region", sources[0].Target.ValueString())
	assert.True(t, sources[0].Selector.IsNull())

	// Nothing the service omitted is written back.
	back := releaseDefinitionProcessRoundTrip(t, releaseapi.ReleaseDefinitionEnvironment{
		Name: converter.String("Production"),
		ProcessParameters: &distributedtaskcommon.ProcessParameters{
			Inputs: &[]distributedtaskcommon.TaskInputDefinitionBase{{Name: converter.String("region"), DefaultValue: converter.String(""), Type: converter.String("string")}},
		},
	})
	written := (*back.ProcessParameters.Inputs)[0]
	assert.Nil(t, written.Aliases)
	assert.Nil(t, written.Options)
	assert.Nil(t, written.Properties)
	assert.Equal(t, converter.Bool(false), written.Required, "an input without a flag is written as not required")
	assert.Nil(t, written.Validation)
	assert.Nil(t, written.Label)
	assert.Nil(t, back.ProcessParameters.SourceDefinitions)
}

// TestReleaseDefinitionProcess_validationIsWrittenWhenEitherHalfIsSet: an expression without a message (and the reverse)
// is still a validation.
func TestReleaseDefinitionProcess_validationIsWrittenWhenEitherHalfIsSet(t *testing.T) {
	back := releaseDefinitionProcessRoundTrip(t, releaseapi.ReleaseDefinitionEnvironment{
		Name: converter.String("Production"),
		ProcessParameters: &distributedtaskcommon.ProcessParameters{
			Inputs: &[]distributedtaskcommon.TaskInputDefinitionBase{
				{Name: converter.String("a"), DefaultValue: converter.String(""), Type: converter.String("string"), Validation: &distributedtaskcommon.TaskInputValidation{Expression: converter.String("isUrl()")}},
				{Name: converter.String("b"), DefaultValue: converter.String(""), Type: converter.String("string"), Validation: &distributedtaskcommon.TaskInputValidation{Message: converter.String("no")}},
			},
		},
	})
	inputs := *back.ProcessParameters.Inputs
	require.Len(t, inputs, 2)
	assert.Equal(t, "isUrl()", *inputs[0].Validation.Expression)
	assert.Nil(t, inputs[0].Validation.Message)
	assert.Nil(t, inputs[1].Validation.Expression)
	assert.Equal(t, "no", *inputs[1].Validation.Message)
}

// TestReleaseDefinitionProcess_schemaShape: the new attributes are optional, the service-decided one is also computed,
// and an existing attribute keeps its shape.
func TestReleaseDefinitionProcess_schemaShape(t *testing.T) {
	input := func(name string) []string { return []string{"stages", "process_parameters", "input", name} }
	for _, name := range []string{"aliases", "group_name", "help_markdown", "label", "options", "properties", "validation_expression", "validation_message", "visible_rule"} {
		a := releaseDefinitionStageParitySchemaAttribute(t, input(name)...)
		assert.True(t, a.IsOptional(), name)
		assert.False(t, a.IsComputed(), name)
	}
	required := releaseDefinitionStageParitySchemaAttribute(t, input("required")...)
	assert.True(t, required.IsOptional())
	assert.True(t, required.IsComputed())
	for _, name := range []string{"name", "default_value", "parameter_type"} {
		a := releaseDefinitionStageParitySchemaAttribute(t, input(name)...)
		assert.True(t, a.IsOptional(), name)
		assert.True(t, a.IsComputed(), name)
	}
	for _, name := range []string{"auth_key", "endpoint", "key_selector", "selector", "target"} {
		a := releaseDefinitionStageParitySchemaAttribute(t, "stages", "process_parameters", "source_definition", name)
		assert.True(t, a.IsOptional(), name)
	}
	for _, name := range []string{"request_content", "request_verb", "result_selector", "result_template", "target"} {
		a := releaseDefinitionStageParitySchemaAttribute(t, "stages", "process_parameters", "data_source_binding", name)
		assert.True(t, a.IsOptional(), name)
	}
}

// TestReleaseDefinitionProcess_emptyStringsAreRejected: the service omits an empty string, which could not be read back.
func TestReleaseDefinitionProcess_emptyStringsAreRejected(t *testing.T) {
	for _, names := range [][]string{
		{"stages", "process_parameters", "input", "label"},
		{"stages", "process_parameters", "input", "visible_rule"},
		{"stages", "process_parameters", "source_definition", "selector"},
		{"stages", "process_parameters", "data_source_binding", "request_verb"},
	} {
		a := releaseDefinitionStageParitySchemaAttribute(t, names...)
		assert.True(t, releaseDefinitionStageParityStringProblems(t, a, ""), "%v", names)
		assert.False(t, releaseDefinitionStageParityStringProblems(t, a, "x"), "%v", names)
	}
}

// TestReleaseDefinitionStage_scheduleAndRankValidators: the service rejects an empty stage name, a rank below 1, days
// outside the seven-day bitmask and a time outside the day.
func TestReleaseDefinitionStage_scheduleAndRankValidators(t *testing.T) {
	name := releaseDefinitionStageParitySchemaAttribute(t, "stages", "name")
	assert.True(t, releaseDefinitionStageParityStringProblems(t, name, ""))
	assert.False(t, releaseDefinitionStageParityStringProblems(t, name, "Production"))

	cases := []struct {
		name     string
		path     []string
		accepted []int64
		rejected []int64
	}{
		{"rank", []string{"stages", "rank"}, []int64{1, 2, 50}, []int64{0, -1}},
		{"stage schedule days_to_release", []string{"stages", "schedule", "days_to_release"}, []int64{1, 62, 127}, []int64{-1, 0, 128, 255}},
		{"stage schedule start_hours", []string{"stages", "schedule", "start_hours"}, []int64{0, 12, 23}, []int64{-1, 24}},
		{"stage schedule start_minutes", []string{"stages", "schedule", "start_minutes"}, []int64{0, 30, 59}, []int64{-1, 60}},
		{"trigger days_to_release", []string{"triggers", "schedule_trigger", "days_to_release"}, []int64{0, 1, 127}, []int64{-1, 128}},
		{"trigger start_hours", []string{"triggers", "schedule_trigger", "start_hours"}, []int64{0, 23}, []int64{-1, 24}},
		{"trigger start_minutes", []string{"triggers", "schedule_trigger", "start_minutes"}, []int64{0, 59}, []int64{-1, 60}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := releaseDefinitionStageParitySchemaAttribute(t, tc.path...)
			for _, value := range tc.accepted {
				assert.False(t, releaseDefinitionStageParityInt64Problems(t, a, value), "%d must be accepted", value)
			}
			for _, value := range tc.rejected {
				assert.True(t, releaseDefinitionStageParityInt64Problems(t, a, value), "%d must be rejected", value)
			}
		})
	}
}

// TestReleaseDefinitionStage_approverNamesAreComputedFromTheService: the display and unique name of an approver are read,
// never written, and null when the service sends no identity (an automated step).
func TestReleaseDefinitionStage_approverNamesAreComputedFromTheService(t *testing.T) {
	for _, stage := range []string{"pre_deploy_approval", "post_deploy_approval"} {
		for _, name := range []string{"display_name", "unique_name"} {
			a := releaseDefinitionStageParitySchemaAttribute(t, "stages", stage, "approver", name)
			assert.True(t, a.IsComputed(), "%s %s", stage, name)
			assert.False(t, a.IsOptional(), "%s %s", stage, name)
			assert.False(t, a.IsRequired(), "%s %s", stage, name)
		}
	}

	ctx := context.Background()
	flat, diags := flattenApprovalsFramework(&releaseapi.ReleaseDefinitionApprovals{
		Approvals: &[]releaseapi.ReleaseDefinitionApprovalStep{
			{
				Rank: converter.Int(1), IsAutomated: converter.Bool(false),
				Approver: &webapi.IdentityRef{Id: converter.String("2f4a1c9e-1d1c-4b53-9d4a-0a5b8f4f1a11"), DisplayName: converter.String("[Fabrikam]\\Release Approvers"), UniqueName: converter.String("vstfs:///Classification/TeamProject/x\\Release Approvers")},
			},
			{Rank: converter.Int(2), IsAutomated: converter.Bool(true)},
			{Rank: converter.Int(3), IsAutomated: converter.Bool(false), Approver: &webapi.IdentityRef{Id: converter.String("7c1f6a3e-2b5d-4c8e-8f0a-1a2b3c4d5e66"), DisplayName: converter.String("")}},
		},
	})
	require.False(t, diags.HasError(), "%s", diags)
	var approvals []approvalModel
	require.False(t, flat.ElementsAs(ctx, &approvals, false).HasError())
	require.Len(t, approvals, 1)
	var approvers []approverModel
	require.False(t, approvals[0].Approver.ElementsAs(ctx, &approvers, false).HasError())
	require.Len(t, approvers, 3)
	assert.Equal(t, "[Fabrikam]\\Release Approvers", approvers[0].DisplayName.ValueString())
	assert.Equal(t, "vstfs:///Classification/TeamProject/x\\Release Approvers", approvers[0].UniqueName.ValueString())
	assert.True(t, approvers[1].DisplayName.IsNull())
	assert.True(t, approvers[1].UniqueName.IsNull())
	assert.True(t, approvers[2].DisplayName.IsNull())

	// What was read is never written back: the write carries the id only.
	expanded, err := expandApprovalsFramework(ctx, flat)
	require.NoError(t, err)
	require.NotNil(t, expanded.Approvals)
	require.Len(t, *expanded.Approvals, 3)
	written := (*expanded.Approvals)[0].Approver
	require.NotNil(t, written)
	assert.Equal(t, "2f4a1c9e-1d1c-4b53-9d4a-0a5b8f4f1a11", *written.Id)
	assert.Nil(t, written.DisplayName)
	assert.Nil(t, written.UniqueName)
}
