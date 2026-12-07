//go:build all || taskagent_org_extras

package taskagent

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func taskDefinitionDataConfig(taskID string, version types.String) taskDefinitionDataModel {
	return taskDefinitionDataModel{
		taskDefinitionCoreModel: taskDefinitionCoreModel{
			ID: types.StringNull(), TaskID: types.StringValue(taskID), Version: version,
			Name: types.StringNull(), FriendlyName: types.StringNull(), Description: types.StringNull(), Category: types.StringNull(),
			Author: types.StringNull(), DefinitionType: types.StringNull(), HelpURL: types.StringNull(), HelpMarkdown: types.StringNull(),
			ReleaseNotes: types.StringNull(), IconURL: types.StringNull(), MinimumAgentVersion: types.StringNull(),
			InstanceNameFormat: types.StringNull(), ServerOwned: types.BoolNull(), ContentsUploaded: types.BoolNull(),
			Preview: types.BoolNull(), Deprecated: types.BoolNull(), Disabled: types.BoolNull(),
			RunsOn: types.ListNull(types.StringType), Visibility: types.ListNull(types.StringType),
		},
		PackageType: types.StringNull(), PackageLocation: types.StringNull(), SourceLocation: types.StringNull(),
		ContributionIdentifier: types.StringNull(), ContributionVersion: types.StringNull(), HostType: types.StringNull(),
		ShowEnvironmentVars: types.BoolNull(), Satisfies: types.ListNull(types.StringType), Demands: types.ListNull(types.StringType),
		ExecutionHandlers: types.ListNull(types.StringType),
	}
}

func newTaskDefinitionDataSourceUnderTest(f *orgExtrasFake) datasource.DataSource {
	return &taskDefinitionDataSource{client: orgExtrasAggregated(f)}
}

func TestUnitTaskDefinitionDataSource_ReadVersion(t *testing.T) {
	def := taskDefinitionTestAPI("Greeter", 1, 4, 2)
	def.Demands = &[]interface{}{"npm", map[string]interface{}{"name": "node", "value": "18"}}
	def.Satisfies = &[]string{"git"}
	def.Execution = &map[string]interface{}{"Node16": map[string]interface{}{"target": "index.js"}}
	def.PostJobExecution = &map[string]interface{}{"Node10": map[string]interface{}{"target": "post.js"}}
	def.Groups = &[]taskagent.TaskGroupDefinition{{Name: converter.String("advanced"), DisplayName: converter.String("Advanced"), IsExpanded: converter.Bool(false)}}
	def.OutputVariables = &[]taskagent.TaskOutputVariable{{Name: converter.String("greeting"), Description: converter.String("the greeting")}}
	def.Inputs = &[]taskagent.TaskInputDefinition{{
		Name: converter.String("message"), Label: converter.String("Message"), Type: converter.String("pickList"),
		DefaultValue: converter.String("hi"), Required: converter.Bool(true), GroupName: converter.String("advanced"),
		Options: &map[string]string{"hi": "Hi", "yo": "Yo"}, Aliases: &[]string{"msg"},
	}}

	f := &orgExtrasFake{t: t, getTask: func(_ context.Context, id uuid.UUID, version string) (*taskagent.TaskDefinition, error) {
		assert.Equal(t, taskDefinitionTestID, id)
		assert.Equal(t, "1.4.2", version)
		return def, nil
	}}
	resp, got := orgExtrasReadDataSource(t, newTaskDefinitionDataSourceUnderTest(f), taskDefinitionDataConfig(taskDefinitionTestID.String(), types.StringValue("1.4.2")))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, taskDefinitionTestID.String()+"/1.4.2", got.ID.ValueString())
	assert.Equal(t, "Greeter", got.Name.ValueString())
	assert.Equal(t, "1.4.2", got.Version.ValueString())
	assert.Equal(t, "Utility", got.Category.ValueString())
	assert.False(t, got.ServerOwned.ValueBool())
	assert.True(t, got.ContentsUploaded.ValueBool())
	assert.Equal(t, []string{"Agent", "DeploymentGroup"}, orgExtrasStrings(t, got.RunsOn))
	assert.Equal(t, []string{"Build", "Release"}, orgExtrasStrings(t, got.Visibility))
	assert.Equal(t, []string{"npm", `{"name":"node","value":"18"}`}, orgExtrasStrings(t, got.Demands))
	assert.Equal(t, []string{"git"}, orgExtrasStrings(t, got.Satisfies))
	assert.Equal(t, []string{"Node10", "Node16"}, orgExtrasStrings(t, got.ExecutionHandlers))

	require.Len(t, got.Inputs, 1)
	assert.Equal(t, "message", got.Inputs[0].Name.ValueString())
	assert.True(t, got.Inputs[0].Required.ValueBool())
	assert.Equal(t, "Yo", got.Inputs[0].Options.Elements()["yo"].(types.String).ValueString())
	assert.True(t, got.Inputs[0].Properties.IsNull())
	assert.Equal(t, []string{"msg"}, orgExtrasStrings(t, got.Inputs[0].Aliases))
	require.Len(t, got.Groups, 1)
	assert.Equal(t, "Advanced", got.Groups[0].DisplayName.ValueString())
	require.Len(t, got.OutputVariables, 1)
	assert.Equal(t, "greeting", got.OutputVariables[0].Name.ValueString())
}

func TestUnitTaskDefinitionDataSource_ReadLatestWhenVersionUnset(t *testing.T) {
	f := &orgExtrasFake{t: t, listTasks: func(_ context.Context, id uuid.UUID) ([]taskagent.TaskDefinition, error) {
		assert.Equal(t, taskDefinitionTestID, id)
		return []taskagent.TaskDefinition{
			*taskDefinitionTestAPI("Greeter", 1, 9, 0),
			*taskDefinitionTestAPI("Greeter", 2, 0, 1),
			*taskDefinitionTestAPI("Greeter", 2, 0, 0),
		}, nil
	}}
	resp, got := orgExtrasReadDataSource(t, newTaskDefinitionDataSourceUnderTest(f), taskDefinitionDataConfig(taskDefinitionTestID.String(), types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "2.0.1", got.Version.ValueString())
	assert.Empty(t, got.Inputs)
	assert.NotNil(t, got.Inputs)
	assert.Empty(t, got.Demands.Elements())
}

func TestUnitTaskDefinitionDataSource_Errors(t *testing.T) {
	notFound := http.StatusNotFound
	cases := map[string]struct {
		f       *orgExtrasFake
		version types.String
		want    string
	}{
		"unknown version": {
			f: &orgExtrasFake{t: t, getTask: func(context.Context, uuid.UUID, string) (*taskagent.TaskDefinition, error) {
				return nil, azuredevops.WrappedError{StatusCode: &notFound, Message: converter.String("No task definition found")}
			}},
			version: types.StringValue("9.9.9"), want: "version 9.9.9",
		},
		"unknown task": {
			f: &orgExtrasFake{t: t, listTasks: func(context.Context, uuid.UUID) ([]taskagent.TaskDefinition, error) {
				return nil, azuredevops.WrappedError{StatusCode: &notFound}
			}},
			version: types.StringNull(), want: "does not exist",
		},
		"task without versions": {
			f:       &orgExtrasFake{t: t, listTasks: func(context.Context, uuid.UUID) ([]taskagent.TaskDefinition, error) { return nil, nil }},
			version: types.StringNull(), want: "has no version",
		},
		"service error": {
			f: &orgExtrasFake{t: t, listTasks: func(context.Context, uuid.UUID) ([]taskagent.TaskDefinition, error) {
				return nil, errors.New("boom")
			}},
			version: types.StringNull(), want: "boom",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resp, _ := orgExtrasReadDataSource(t, newTaskDefinitionDataSourceUnderTest(tc.f), taskDefinitionDataConfig(taskDefinitionTestID.String(), tc.version))
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tc.want)
		})
	}
}

func TestUnitTaskDefinitionVersionOrdering(t *testing.T) {
	v := func(a, b, c int) *taskagent.TaskVersion {
		return &taskagent.TaskVersion{Major: &a, Minor: &b, Patch: &c}
	}
	assert.True(t, taskDefinitionVersionLess(v(1, 2, 3), v(1, 2, 4)))
	assert.True(t, taskDefinitionVersionLess(v(1, 9, 9), v(2, 0, 0)))
	assert.True(t, taskDefinitionVersionLess(v(1, 2, 9), v(1, 10, 0)), "10 is greater than 2, as a number")
	assert.False(t, taskDefinitionVersionLess(v(2, 0, 0), v(2, 0, 0)))
	assert.True(t, taskDefinitionVersionLess(nil, v(0, 0, 1)))
	assert.Equal(t, "0.0.0", taskDefinitionVersionString(&taskagent.TaskVersion{}))
}

// The service leaves a flag out when it is false: an uploaded task reads as false, not as unset.
func TestUnitTaskDefinitionCoreFromAPI_AbsentFlagsAreFalse(t *testing.T) {
	def := taskDefinitionTestAPI("Greeter", 1, 0, 0)
	def.ServerOwned, def.ContentsUploaded, def.Preview, def.Deprecated, def.Disabled = nil, nil, nil, nil, nil
	core, diags := taskDefinitionCoreFromAPI(context.Background(), taskDefinitionTestID, def)
	require.False(t, diags.HasError())
	for name, flag := range map[string]types.Bool{
		"server_owned": core.ServerOwned, "contents_uploaded": core.ContentsUploaded, "preview": core.Preview,
		"deprecated": core.Deprecated, "disabled": core.Disabled,
	} {
		assert.False(t, flag.IsNull(), name)
		assert.False(t, flag.ValueBool(), name)
	}
}
