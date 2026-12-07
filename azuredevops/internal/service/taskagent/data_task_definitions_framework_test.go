//go:build all || taskagent_library_reads

package taskagent

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentlibrary"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func taskDefinitionsListConfig(t *testing.T, set map[string]tftypes.Value) tfsdk.Config {
	t.Helper()
	return taskAgentLibraryConfig(t, NewTaskDefinitionsDataSource(), set)
}

func taskDefinitionsListEntry(name string, major, minor, patch int) taskagent.TaskDefinition {
	id := uuid.New()
	return taskagent.TaskDefinition{
		Id:                     &id,
		Name:                   converter.String(name),
		FriendlyName:           converter.String(name + " friendly"),
		Description:            converter.String("runs " + name),
		Category:               converter.String("Utility"),
		Author:                 converter.String("Contoso"),
		Version:                &taskagent.TaskVersion{Major: &major, Minor: &minor, Patch: &patch},
		DefinitionType:         converter.String("task"),
		MinimumAgentVersion:    converter.String("2.0.0"),
		ContributionIdentifier: converter.String("contoso.ext"),
		Visibility:             &[]string{"Build", "Release"},
		RunsOn:                 &[]string{"Agent"},
		ServerOwned:            converter.Bool(true),
	}
}

func taskDefinitionsListRead(t *testing.T, fake *taskAgentLibraryFake, set map[string]tftypes.Value) (taskDefinitionsDataModel, bool, string) {
	t.Helper()
	ds := &TaskDefinitionsDataSource{client: taskAgentLibraryClient(fake)}
	resp := taskAgentLibraryRead(t, ds, taskDefinitionsListConfig(t, set))
	if resp.Diagnostics.HasError() {
		return taskDefinitionsDataModel{}, true, resp.Diagnostics.Errors()[0].Detail()
	}
	var model taskDefinitionsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	return model, false, ""
}

func TestTaskDefinitionsDataSource_Read_listsTheCatalogueSorted(t *testing.T) {
	test := taskDefinitionsListEntry("Zeta", 1, 2, 3)
	test.Version.IsTest = converter.Bool(true)
	test.Preview = converter.Bool(true)
	fake := &taskAgentLibraryFake{t: t, listTaskDefinitions: func(args *taskagentlibrary.ListTaskDefinitionsArgs) (*[]taskagent.TaskDefinition, error) {
		assert.Nil(t, args.Visibility)
		assert.Nil(t, args.ScopeLocal)
		return &[]taskagent.TaskDefinition{test, taskDefinitionsListEntry("alpha", 0, 282, 2), {Name: converter.String("no id")}}, nil
	}}
	model, failed, detail := taskDefinitionsListRead(t, fake, map[string]tftypes.Value{})
	require.False(t, failed, detail)

	assert.Equal(t, taskDefinitionsDataSourceID, model.ID.ValueString())
	require.Len(t, model.TaskDefinitions, 2, "a definition without an id is skipped")
	first, second := model.TaskDefinitions[0], model.TaskDefinitions[1]
	assert.Equal(t, "alpha", first.Name.ValueString(), "sorted by name without regard to case")
	assert.Equal(t, "0.282.2", first.Version.ValueString())
	assert.Equal(t, "alpha friendly", first.FriendlyName.ValueString())
	assert.Equal(t, "Utility", first.Category.ValueString())
	assert.Equal(t, "contoso.ext", first.ContributionIdentifier.ValueString())
	assert.True(t, first.ServerOwned.ValueBool())
	assert.False(t, first.Preview.ValueBool())
	require.Len(t, first.Visibility, 2)
	assert.Equal(t, "Build", first.Visibility[0].ValueString())
	require.Len(t, first.RunsOn, 1)
	assert.Equal(t, "1.2.3-test", second.Version.ValueString(), "a test version is marked")
	assert.True(t, second.Preview.ValueBool())
	assert.Equal(t, "runs Zeta", second.Description.ValueString())
}

func TestTaskDefinitionsDataSource_Read_missingOptionalFieldsAreEmptyNotNull(t *testing.T) {
	id := uuid.New()
	fake := &taskAgentLibraryFake{t: t, listTaskDefinitions: func(*taskagentlibrary.ListTaskDefinitionsArgs) (*[]taskagent.TaskDefinition, error) {
		return &[]taskagent.TaskDefinition{{Id: &id, Name: converter.String("bare")}}, nil
	}}
	model, failed, detail := taskDefinitionsListRead(t, fake, map[string]tftypes.Value{})
	require.False(t, failed, detail)
	require.Len(t, model.TaskDefinitions, 1)
	item := model.TaskDefinitions[0]
	assert.Equal(t, "", item.Version.ValueString())
	assert.False(t, item.Version.IsNull())
	assert.NotNil(t, item.Visibility)
	assert.Empty(t, item.Visibility)
	assert.False(t, item.Deprecated.ValueBool())
}

func TestTaskDefinitionsDataSource_Read_filtersByNameAndPassesTheServerFilters(t *testing.T) {
	fake := &taskAgentLibraryFake{t: t, listTaskDefinitions: func(args *taskagentlibrary.ListTaskDefinitionsArgs) (*[]taskagent.TaskDefinition, error) {
		assert.Equal(t, []string{"Build", "Release"}, *args.Visibility)
		assert.False(t, *args.ScopeLocal)
		return &[]taskagent.TaskDefinition{
			taskDefinitionsListEntry("Bash", 3, 0, 0),
			taskDefinitionsListEntry("bash", 2, 0, 0),
			taskDefinitionsListEntry("CmdLine", 2, 0, 0),
		}, nil
	}}
	model, failed, detail := taskDefinitionsListRead(t, fake, map[string]tftypes.Value{
		"name":        taskAgentLibraryString("BASH"),
		"visibility":  taskAgentLibraryStringList("Build", "Release"),
		"scope_local": tftypes.NewValue(tftypes.Bool, false),
	})
	require.False(t, failed, detail)
	require.Len(t, model.TaskDefinitions, 2, "both versions of the task are listed")
	versions := []string{model.TaskDefinitions[0].Version.ValueString(), model.TaskDefinitions[1].Version.ValueString()}
	assert.ElementsMatch(t, []string{"3.0.0", "2.0.0"}, versions)
}

func TestTaskDefinitionsDataSource_Read_apiErrorIsReported(t *testing.T) {
	fake := &taskAgentLibraryFake{t: t, listTaskDefinitions: func(*taskagentlibrary.ListTaskDefinitionsArgs) (*[]taskagent.TaskDefinition, error) {
		return nil, errors.New("boom")
	}}
	_, failed, detail := taskDefinitionsListRead(t, fake, map[string]tftypes.Value{})
	require.True(t, failed)
	assert.Contains(t, detail, "boom")
}

func TestTaskDefinitionsDataSource_Schema_validators(t *testing.T) {
	ds := NewTaskDefinitionsDataSource()
	validate := func(set map[string]tftypes.Value, attr string) bool {
		return taskAgentLibraryValidateAttribute(t, ds, taskDefinitionsListConfig(t, set), attr).HasError()
	}
	assert.True(t, validate(map[string]tftypes.Value{"name": taskAgentLibraryString(" ")}, "name"))
	assert.False(t, validate(map[string]tftypes.Value{"name": taskAgentLibraryString("Bash")}, "name"))
	assert.True(t, validate(map[string]tftypes.Value{"visibility": taskAgentLibraryStringList()}, "visibility"))
	assert.True(t, validate(map[string]tftypes.Value{"visibility": taskAgentLibraryStringList("")}, "visibility"))
	assert.False(t, validate(map[string]tftypes.Value{"visibility": taskAgentLibraryStringList("Build")}, "visibility"))
}
