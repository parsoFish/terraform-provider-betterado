//go:build all || taskagent_org_extras

package taskagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var taskGroupsTestID = uuid.MustParse("3dc37e79-a0cb-4b4c-b91c-bfe8d5957dba")

func taskGroupsTestConfig(project string) taskGroupsDataModel {
	return taskGroupsDataModel{
		ID: types.StringNull(), ProjectID: types.StringValue(project), TaskIDFilter: types.StringNull(),
		IncludeDeleted: types.BoolNull(), Expanded: types.BoolNull(), QueryOrder: types.StringNull(), Top: types.Int64Null(),
		IDs: types.SetNull(types.StringType), Names: types.SetNull(types.StringType),
	}
}

func taskGroupsTestAPI(id uuid.UUID, name string) taskagent.TaskGroup {
	created := azuredevops.Time{Time: time.Date(2026, 6, 18, 21, 52, 42, 0, time.UTC)}
	return taskagent.TaskGroup{
		Id: &id, Name: converter.String(name), FriendlyName: converter.String(name + " friendly"),
		Description: converter.String("steps"), Category: converter.String("Deploy"), Author: converter.String("platform-team"),
		DefinitionType: converter.String("metaTask"), InstanceNameFormat: converter.String("Deploy: $(target)"),
		Revision: converter.Int(3), Deleted: converter.Bool(false), CreatedOn: &created, ModifiedOn: &created,
		Version:    &taskagent.TaskVersion{Major: converter.Int(1), Minor: converter.Int(0), Patch: converter.Int(2)},
		RunsOn:     &[]string{"Agent"},
		Tasks:      &[]taskagent.TaskGroupStep{{}, {}},
		Comment:    converter.String("first"),
		ModifiedBy: nil,
	}
}

func newTaskGroupsDataSourceUnderTest(mock *azdosdkmocks.MockTaskagentClient) datasource.DataSource {
	return &taskGroupsDataSource{client: &client.AggregatedClient{TaskAgentClient: mock, Ctx: context.Background()}}
}

func TestUnitTaskGroupsDataSource_ListWithFilters(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	filter := uuid.MustParse("e213ff0f-5d5c-4791-802d-52ea3e7be1f1")
	order := taskagent.TaskGroupQueryOrderValues.CreatedOnDescending
	groups := []taskagent.TaskGroup{taskGroupsTestAPI(taskGroupsTestID, "deploy-steps"), {Name: converter.String("bare")}}
	mock.EXPECT().GetTaskGroups(gomock.Any(), taskagent.GetTaskGroupsArgs{
		Project: converter.String("Fabrikam"), TaskIdFilter: &filter, Deleted: converter.Bool(true), Expanded: converter.Bool(false),
		QueryOrder: &order, Top: converter.Int(5),
	}).Return(&groups, nil)

	cfg := taskGroupsTestConfig("Fabrikam")
	cfg.TaskIDFilter = types.StringValue(filter.String())
	cfg.IncludeDeleted, cfg.Expanded = types.BoolValue(true), types.BoolValue(false)
	cfg.QueryOrder, cfg.Top = types.StringValue("createdOnDescending"), types.Int64Value(5)

	resp, got := orgExtrasReadDataSource(t, newTaskGroupsDataSourceUnderTest(mock), cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "Fabrikam", got.ID.ValueString())
	require.Len(t, got.TaskGroups, 2)

	row := got.TaskGroups[0]
	assert.Equal(t, taskGroupsTestID.String(), row.ID.ValueString())
	assert.Equal(t, "deploy-steps", row.Name.ValueString())
	assert.Equal(t, "1.0.2", row.Version.ValueString())
	assert.Equal(t, int64(3), row.Revision.ValueInt64())
	assert.Equal(t, int64(2), row.TaskCount.ValueInt64())
	assert.Equal(t, "2026-06-18T21:52:42Z", row.CreatedOn.ValueString())
	assert.Equal(t, []string{"Agent"}, orgExtrasStrings(t, row.RunsOn))

	bare := got.TaskGroups[1]
	assert.True(t, bare.Version.IsNull())
	assert.True(t, bare.TaskCount.IsNull())
	assert.True(t, bare.CreatedOn.IsNull())
	assert.True(t, bare.RunsOn.IsNull())
}

func TestUnitTaskGroupsDataSource_ListEmpty(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	mock.EXPECT().GetTaskGroups(gomock.Any(), taskagent.GetTaskGroupsArgs{Project: converter.String("Fabrikam")}).Return(&[]taskagent.TaskGroup{}, nil)
	resp, got := orgExtrasReadDataSource(t, newTaskGroupsDataSourceUnderTest(mock), taskGroupsTestConfig("Fabrikam"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.NotNil(t, got.TaskGroups)
	assert.Empty(t, got.TaskGroups)
}

func TestUnitTaskGroupsDataSource_FilterByIDsAndNames(t *testing.T) {
	other := uuid.MustParse("6f785e04-cf39-454f-876e-9cfb5df21bb4")
	groups := []taskagent.TaskGroup{
		taskGroupsTestAPI(taskGroupsTestID, "deploy-steps"),
		taskGroupsTestAPI(other, "build-steps"),
		{Name: converter.String("no-id")},
	}
	names := func(rows []taskGroupsRowModel) []string {
		out := make([]string, 0, len(rows))
		for _, r := range rows {
			out = append(out, r.Name.ValueString())
		}
		return out
	}
	set := func(values ...string) types.Set {
		elems := make([]attr.Value, 0, len(values))
		for _, v := range values {
			elems = append(elems, types.StringValue(v))
		}
		return types.SetValueMust(types.StringType, elems)
	}

	cases := map[string]struct {
		ids, names types.Set
		want       []string
	}{
		"ids only":      {set(taskGroupsTestID.String()), types.SetNull(types.StringType), []string{"deploy-steps"}},
		"ids upper":     {set("3DC37E79-A0CB-4B4C-B91C-BFE8D5957DBA"), types.SetNull(types.StringType), []string{"deploy-steps"}},
		"names only":    {types.SetNull(types.StringType), set("build-steps", "no-id"), []string{"build-steps", "no-id"}},
		"both must hit": {set(taskGroupsTestID.String(), other.String()), set("build-steps"), []string{"build-steps"}},
		"no match":      {set("00000000-0000-0000-0000-000000000001"), types.SetNull(types.StringType), []string{}},
		"no filter":     {types.SetNull(types.StringType), types.SetNull(types.StringType), []string{"deploy-steps", "build-steps", "no-id"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
			listed := append([]taskagent.TaskGroup(nil), groups...)
			mock.EXPECT().GetTaskGroups(gomock.Any(), taskagent.GetTaskGroupsArgs{Project: converter.String("Fabrikam")}).Return(&listed, nil)

			cfg := taskGroupsTestConfig("Fabrikam")
			cfg.IDs, cfg.Names = tc.ids, tc.names
			resp, got := orgExtrasReadDataSource(t, newTaskGroupsDataSourceUnderTest(mock), cfg)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, tc.want, names(got.TaskGroups))
		})
	}
}

func TestUnitTaskGroupsDataSource_Errors(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	mock.EXPECT().GetTaskGroups(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := orgExtrasReadDataSource(t, newTaskGroupsDataSourceUnderTest(mock), taskGroupsTestConfig("Fabrikam"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "Fabrikam")
}

func TestUnitTaskGroupsDataSource_IDsExcludeTop(t *testing.T) {
	ds := newTaskGroupsDataSourceUnderTest(nil)
	schemaResp := datasource.SchemaResponse{}
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)

	cfg := taskGroupsTestConfig("Fabrikam")
	cfg.IDs = types.SetValueMust(types.StringType, []attr.Value{types.StringValue(taskGroupsTestID.String())})
	cfg.Top = types.Int64Value(2)
	st := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, st.Set(context.Background(), cfg).HasError())
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: st.Raw}

	attr, ok := schemaResp.Schema.Attributes["ids"].(schema.SetAttribute)
	require.True(t, ok)
	var failed bool
	for _, v := range attr.SetValidators() {
		vr := &validator.SetResponse{}
		v.ValidateSet(context.Background(), validator.SetRequest{Path: path.Root("ids"), PathExpression: path.MatchRoot("ids"), Config: config, ConfigValue: cfg.IDs}, vr)
		failed = failed || vr.Diagnostics.HasError()
	}
	assert.True(t, failed, "ids together with top is rejected")
}
