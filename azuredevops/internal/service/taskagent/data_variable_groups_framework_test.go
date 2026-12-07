//go:build all || taskagent_library_reads

package taskagent

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentlibrary"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func variableGroupsListConfig(t *testing.T, set map[string]tftypes.Value) tfsdk.Config {
	t.Helper()
	if _, ok := set["project_id"]; !ok {
		set["project_id"] = taskAgentLibraryString(taskAgentLibraryTestProjectID)
	}
	return taskAgentLibraryConfig(t, NewVariableGroupsDataSource(), set)
}

func variableGroupsListSource(fake *taskAgentLibraryFake) *VariableGroupsDataSource {
	return &VariableGroupsDataSource{client: taskAgentLibraryClient(fake)}
}

func variableGroupsListGroup(id int, name string, variables ...string) taskagent.VariableGroup {
	vars := map[string]interface{}{}
	for _, v := range variables {
		vars[v] = map[string]interface{}{"value": "x"}
	}
	return taskagent.VariableGroup{
		Id:          &id,
		Name:        converter.String(name),
		Description: converter.String("about " + name),
		Variables:   &vars,
	}
}

func TestVariableGroupsDataSource_Read_listsEveryGroupAndNeverTheValues(t *testing.T) {
	fake := &taskAgentLibraryFake{t: t}
	fake.listVariableGroups = func(args *taskagentlibrary.ListVariableGroupsArgs) (*[]taskagent.VariableGroup, error) {
		assert.Equal(t, taskAgentLibraryTestProjectID, *args.Project)
		assert.Nil(t, args.GroupName)
		assert.Nil(t, args.ActionFilter)
		assert.Nil(t, args.QueryOrder)
		shared := variableGroupsListGroup(9, "shared-one", "ZED", "alpha")
		shared.IsShared = converter.Bool(true)
		kv := variableGroupsListGroup(4, "vault", "k")
		kv.Type = converter.String(azureKeyVaultType)
		return &[]taskagent.VariableGroup{shared, kv}, nil
	}
	ds := variableGroupsListSource(fake)

	resp := taskAgentLibraryRead(t, ds, variableGroupsListConfig(t, map[string]tftypes.Value{}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model variableGroupsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())

	assert.Equal(t, taskAgentLibraryTestProjectID, model.ID.ValueString())
	require.Len(t, model.VariableGroups, 2)
	first := model.VariableGroups[0]
	assert.Equal(t, int64(9), first.ID.ValueInt64())
	assert.Equal(t, "shared-one", first.Name.ValueString())
	assert.Equal(t, "about shared-one", first.Description.ValueString())
	assert.Equal(t, "Vsts", first.Type.ValueString(), "an ordinary group reports Vsts")
	assert.True(t, first.IsShared.ValueBool())
	require.Len(t, first.VariableNames, 2)
	assert.Equal(t, "ZED", first.VariableNames[0].ValueString(), "names are sorted: upper case before lower case")
	assert.Equal(t, "alpha", first.VariableNames[1].ValueString())
	assert.Equal(t, azureKeyVaultType, model.VariableGroups[1].Type.ValueString())
}

func TestVariableGroupsDataSource_Read_noGroupsIsAnEmptyList(t *testing.T) {
	fake := &taskAgentLibraryFake{t: t, listVariableGroups: func(*taskagentlibrary.ListVariableGroupsArgs) (*[]taskagent.VariableGroup, error) {
		return &[]taskagent.VariableGroup{}, nil
	}}
	resp := taskAgentLibraryRead(t, variableGroupsListSource(fake), variableGroupsListConfig(t, map[string]tftypes.Value{}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model variableGroupsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.NotNil(t, model.VariableGroups)
	assert.Empty(t, model.VariableGroups)
}

func TestVariableGroupsDataSource_Read_passesTheFilters(t *testing.T) {
	fake := &taskAgentLibraryFake{t: t, listVariableGroups: func(args *taskagentlibrary.ListVariableGroupsArgs) (*[]taskagent.VariableGroup, error) {
		assert.Equal(t, "app*", *args.GroupName)
		assert.Equal(t, taskagent.VariableGroupActionFilterValues.Manage, *args.ActionFilter)
		assert.Equal(t, taskagent.VariableGroupQueryOrderValues.IdAscending, *args.QueryOrder)
		return &[]taskagent.VariableGroup{}, nil
	}}
	resp := taskAgentLibraryRead(t, variableGroupsListSource(fake), variableGroupsListConfig(t, map[string]tftypes.Value{
		"name":          taskAgentLibraryString("app*"),
		"action_filter": taskAgentLibraryString("manage"),
		"query_order":   taskAgentLibraryString("idAscending"),
	}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestVariableGroupsDataSource_Read_byIDsAsksTheIDRoute(t *testing.T) {
	ctrl := gomock.NewController(t)
	taskMock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	taskMock.EXPECT().GetVariableGroupsById(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args taskagent.GetVariableGroupsByIdArgs) (*[]taskagent.VariableGroup, error) {
			assert.Equal(t, taskAgentLibraryTestProjectID, *args.Project)
			assert.Equal(t, []int{12, 3}, *args.GroupIds)
			return &[]taskagent.VariableGroup{variableGroupsListGroup(12, "twelve"), variableGroupsListGroup(3, "three")}, nil
		},
	)
	ds := &VariableGroupsDataSource{client: &client.AggregatedClient{TaskAgentClient: taskMock, Ctx: context.Background()}}

	resp := taskAgentLibraryRead(t, ds, variableGroupsListConfig(t, map[string]tftypes.Value{"ids": taskAgentLibraryNumberList(12, 3)}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model variableGroupsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	require.Len(t, model.VariableGroups, 2)
	assert.Equal(t, "twelve", model.VariableGroups[0].Name.ValueString())
	assert.Len(t, model.IDs, 2, "the ids of the configuration are kept")
}

func TestVariableGroupsDataSource_Read_apiErrorIsReported(t *testing.T) {
	fake := &taskAgentLibraryFake{t: t, listVariableGroups: func(*taskagentlibrary.ListVariableGroupsArgs) (*[]taskagent.VariableGroup, error) {
		return nil, errors.New("boom")
	}}
	resp := taskAgentLibraryRead(t, variableGroupsListSource(fake), variableGroupsListConfig(t, map[string]tftypes.Value{}))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestVariableGroupsDataSource_Schema_validators(t *testing.T) {
	ds := NewVariableGroupsDataSource()
	validate := func(set map[string]tftypes.Value, attr string) bool {
		return taskAgentLibraryValidateAttribute(t, ds, variableGroupsListConfig(t, set), attr).HasError()
	}

	assert.True(t, validate(map[string]tftypes.Value{"project_id": taskAgentLibraryString("not-a-uuid")}, "project_id"), "project_id must be a UUID")
	assert.False(t, validate(map[string]tftypes.Value{}, "project_id"))

	assert.False(t, validate(map[string]tftypes.Value{"action_filter": taskAgentLibraryString("use")}, "action_filter"))
	assert.True(t, validate(map[string]tftypes.Value{"action_filter": taskAgentLibraryString("everything")}, "action_filter"))
	assert.False(t, validate(map[string]tftypes.Value{"query_order": taskAgentLibraryString("idAscending")}, "query_order"))
	assert.True(t, validate(map[string]tftypes.Value{"query_order": taskAgentLibraryString("name")}, "query_order"))
	assert.True(t, validate(map[string]tftypes.Value{"name": taskAgentLibraryString("   ")}, "name"), "a blank name is rejected")
	assert.True(t, validate(map[string]tftypes.Value{"ids": taskAgentLibraryNumberList()}, "ids"), "an empty id list is rejected")
	assert.True(t, validate(map[string]tftypes.Value{"ids": taskAgentLibraryNumberList(0)}, "ids"), "an id below 1 is rejected")
	assert.False(t, validate(map[string]tftypes.Value{"ids": taskAgentLibraryNumberList(3, 4)}, "ids"))
}

func TestVariableGroupsDataSource_Schema_idsConflictWithTheFilters(t *testing.T) {
	ds := NewVariableGroupsDataSource()
	ids := taskAgentLibraryNumberList(5)
	for attr, value := range map[string]string{"name": "grp", "action_filter": "use", "query_order": "idAscending"} {
		with := map[string]tftypes.Value{"ids": ids, attr: taskAgentLibraryString(value)}
		assert.True(t, taskAgentLibraryValidateAttribute(t, ds, variableGroupsListConfig(t, with), attr).HasError(), "%s with ids must conflict", attr)
		alone := map[string]tftypes.Value{attr: taskAgentLibraryString(value)}
		assert.False(t, taskAgentLibraryValidateAttribute(t, ds, variableGroupsListConfig(t, alone), attr).HasError(), "%s alone is valid", attr)
	}
}
