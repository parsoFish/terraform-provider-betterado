//go:build all || approvalsandchecks

package approvalsandchecks

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func checkConfigTestEntryIDs(t *testing.T, got checkConfigurationsDataModel) []string {
	t.Helper()
	var entries []checkConfigEntry
	require.False(t, got.Checks.ElementsAs(context.Background(), &entries, false).HasError())
	ids := make([]string, 0, len(entries))
	for _, e := range entries {
		ids = append(ids, e.ID.ValueString())
	}
	return ids
}

func TestUnitCheckConfigurationsData_ListsOnAResourceOrderedByID(t *testing.T) {
	c, mock := checkConfigTestClient(t)
	var asked pipelineschecksextras.GetCheckConfigurationsOnResourceArgs
	mock.EXPECT().GetCheckConfigurationsOnResource(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a pipelineschecksextras.GetCheckConfigurationsOnResourceArgs) (*[]pipelineschecksextras.CheckConfiguration, error) {
			list := []pipelineschecksextras.CheckConfiguration{
				checkConfigTestCheck(30, "Third", "environment", "7"),
				checkConfigTestCheck(4, "First", "environment", "7"),
				checkConfigTestCheck(12, "Second", "environment", "7"),
			}
			asked = a
			return &list, nil
		},
	)
	ds := &CheckConfigurationsDataSource{client: c}

	resp, state := checkConfigTestRead(t, ds, map[string]interface{}{
		"project_id": checkConfigTestProject, "target_resource_id": "7", "target_resource_type": "environment",
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got checkConfigurationsDataModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.Equal(t, []string{"4", "12", "30"}, checkConfigTestEntryIDs(t, got), "ordered by numeric id, not by the order the service answered in")
	assert.Equal(t, checkConfigTestProject+"/environment/7", got.ID.ValueString())

	assert.Equal(t, "environment", *asked.ResourceType)
	assert.Equal(t, "7", *asked.ResourceId)
	assert.Equal(t, checkConfigTestProject, *asked.Project)
	require.NotNil(t, asked.Expand)
	assert.Equal(t, pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings, *asked.Expand)
}

func TestUnitCheckConfigurationsData_NoChecksIsAnEmptyList(t *testing.T) {
	c, mock := checkConfigTestClient(t)
	empty := []pipelineschecksextras.CheckConfiguration{}
	mock.EXPECT().GetCheckConfigurationsOnResource(gomock.Any(), gomock.Any()).Return(&empty, nil)
	resp, state := checkConfigTestRead(t, &CheckConfigurationsDataSource{client: c}, map[string]interface{}{
		"project_id": checkConfigTestProject, "target_resource_id": "7", "target_resource_type": "queue",
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got checkConfigurationsDataModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.False(t, got.Checks.IsNull(), "no checks is an empty list, never null")
	assert.Empty(t, got.Checks.Elements())
}

func TestUnitCheckConfigurationsData_ServiceErrorIsReturned(t *testing.T) {
	c, mock := checkConfigTestClient(t)
	mock.EXPECT().GetCheckConfigurationsOnResource(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := checkConfigTestRead(t, &CheckConfigurationsDataSource{client: c}, map[string]interface{}{
		"project_id": checkConfigTestProject, "target_resource_id": "7", "target_resource_type": "queue",
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitCheckConfigurationsData_ACheckWithoutAnIDFailsTheRead(t *testing.T) {
	c, mock := checkConfigTestClient(t)
	list := []pipelineschecksextras.CheckConfiguration{{}}
	mock.EXPECT().GetCheckConfigurationsOnResource(gomock.Any(), gomock.Any()).Return(&list, nil)
	resp, _ := checkConfigTestRead(t, &CheckConfigurationsDataSource{client: c}, map[string]interface{}{
		"project_id": checkConfigTestProject, "target_resource_id": "7", "target_resource_type": "queue",
	})
	require.True(t, resp.Diagnostics.HasError())
}

func checkConfigTestQueryResources(pairs ...[2]string) tftypes.Value {
	objType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"id": tftypes.String, "type": tftypes.String}}
	vals := make([]tftypes.Value, 0, len(pairs))
	for _, p := range pairs {
		vals = append(vals, tftypes.NewValue(objType, map[string]tftypes.Value{
			"id": tftypes.NewValue(tftypes.String, p[0]), "type": tftypes.NewValue(tftypes.String, p[1]),
		}))
	}
	return tftypes.NewValue(tftypes.List{ElementType: objType}, vals)
}

func TestUnitCheckConfigurationsQueryData_QueriesSeveralResources(t *testing.T) {
	c, mock := checkConfigTestClient(t)
	var asked pipelineschecksextras.QueryCheckConfigurationsOnResourcesArgs
	mock.EXPECT().QueryCheckConfigurationsOnResources(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a pipelineschecksextras.QueryCheckConfigurationsOnResourcesArgs) (*[]pipelineschecksextras.CheckConfiguration, error) {
			list := []pipelineschecksextras.CheckConfiguration{
				checkConfigTestCheck(9, "On queue", "queue", "5"),
				checkConfigTestCheck(2, "On environment", "environment", "7"),
			}
			asked = a
			return &list, nil
		},
	)
	ds := &CheckConfigurationsQueryDataSource{client: c}

	resp, state := checkConfigTestRead(t, ds, map[string]interface{}{
		"project_id": checkConfigTestProject,
		"resources":  checkConfigTestQueryResources([2]string{"7", "environment"}, [2]string{"5", "queue"}),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got checkConfigurationsQueryDataModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	var entries []checkConfigEntry
	require.False(t, got.Checks.ElementsAs(context.Background(), &entries, false).HasError())
	require.Len(t, entries, 2)
	assert.Equal(t, "2", entries[0].ID.ValueString())
	assert.Equal(t, "environment", entries[0].TargetResourceType.ValueString(), "each check says which queried resource it belongs to")
	assert.Equal(t, "5", entries[1].TargetResourceID.ValueString())
	assert.Len(t, got.Resources, 2)
	assert.NotEmpty(t, got.ID.ValueString())

	require.NotNil(t, asked.Resources)
	require.Len(t, *asked.Resources, 2)
	assert.Equal(t, "7", *(*asked.Resources)[0].Id)
	assert.Equal(t, "environment", *(*asked.Resources)[0].Type)
	assert.Equal(t, "queue", *(*asked.Resources)[1].Type)
	assert.Equal(t, checkConfigTestProject, *asked.Project)
	require.NotNil(t, asked.Expand)
}

func TestUnitCheckConfigurationsQueryData_IDDependsOnTheQuery(t *testing.T) {
	ids := map[string]bool{}
	for _, pairs := range [][][2]string{{{"7", "environment"}}, {{"7", "queue"}}, {{"8", "environment"}}} {
		c, mock := checkConfigTestClient(t)
		empty := []pipelineschecksextras.CheckConfiguration{}
		mock.EXPECT().QueryCheckConfigurationsOnResources(gomock.Any(), gomock.Any()).Return(&empty, nil)
		resp, state := checkConfigTestRead(t, &CheckConfigurationsQueryDataSource{client: c}, map[string]interface{}{
			"project_id": checkConfigTestProject, "resources": checkConfigTestQueryResources(pairs...),
		})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got checkConfigurationsQueryDataModel
		require.False(t, state.Get(context.Background(), &got).HasError())
		ids[got.ID.ValueString()] = true
		assert.False(t, got.Checks.IsNull())
	}
	assert.Len(t, ids, 3, "different queries must not share an id")
}

func TestUnitCheckConfigurationsQueryData_ServiceErrorIsReturned(t *testing.T) {
	c, mock := checkConfigTestClient(t)
	mock.EXPECT().QueryCheckConfigurationsOnResources(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := checkConfigTestRead(t, &CheckConfigurationsQueryDataSource{client: c}, map[string]interface{}{
		"project_id": checkConfigTestProject, "resources": checkConfigTestQueryResources([2]string{"7", "queue"}),
	})
	require.True(t, resp.Diagnostics.HasError())
}

func TestUnitCheckConfigurationsQueryData_SchemaRequiresAtLeastOneResource(t *testing.T) {
	var sch datasource.SchemaResponse
	(&CheckConfigurationsQueryDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError())
	res, ok := sch.Schema.Attributes["resources"]
	require.True(t, ok)
	assert.True(t, res.IsRequired())
}

func checkConfigTestStringRejected(t *testing.T, validators []validator.String, value string) bool {
	t.Helper()
	for _, v := range validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("x"), ConfigValue: types.StringValue(value)}, resp)
		if resp.Diagnostics.HasError() {
			return true
		}
	}
	return false
}

func TestUnitCheckConfigurationData_Validators(t *testing.T) {
	var sch datasource.SchemaResponse
	(&CheckConfigurationDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	id := sch.Schema.Attributes["id"].(dsschema.StringAttribute)
	for _, ok := range []string{"1", "41", "0007"} {
		assert.False(t, checkConfigTestStringRejected(t, id.Validators, ok), "id %q must be accepted", ok)
	}
	for _, bad := range []string{"", "forty", "-1", "4 1", "1.5"} {
		assert.True(t, checkConfigTestStringRejected(t, id.Validators, bad), "id %q must be rejected", bad)
	}
	project := sch.Schema.Attributes["project_id"].(dsschema.StringAttribute)
	assert.True(t, checkConfigTestStringRejected(t, project.Validators, "  "))
	assert.False(t, checkConfigTestStringRejected(t, project.Validators, checkConfigTestProject))
}

func TestUnitCheckConfigurationsQueryData_RejectsAnEmptyResourceList(t *testing.T) {
	var sch datasource.SchemaResponse
	(&CheckConfigurationsQueryDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	res := sch.Schema.Attributes["resources"].(dsschema.ListNestedAttribute)
	require.NotEmpty(t, res.Validators)
	for _, tc := range []struct {
		n        int
		rejected bool
	}{{0, true}, {1, false}, {3, false}} {
		elems := make([]attr.Value, tc.n)
		for i := range elems {
			elems[i] = types.StringValue("x")
		}
		resp := &validator.ListResponse{}
		res.Validators[0].ValidateList(context.Background(), validator.ListRequest{
			Path: path.Root("resources"), ConfigValue: types.ListValueMust(types.StringType, elems),
		}, resp)
		assert.Equal(t, tc.rejected, resp.Diagnostics.HasError(), "%d resources", tc.n)
	}
}
