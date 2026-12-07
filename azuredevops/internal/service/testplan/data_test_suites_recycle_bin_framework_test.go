//go:build all || data_test_suites_recycle_bin

package testplan

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/testrecyclebin"
)

// testRecycleBinFake records the arguments of the last list call.
type testRecycleBinFake struct {
	suites []testplan.TestSuite
	err    error
	got    testrecyclebin.ListArgs
}

func (f *testRecycleBinFake) ListDeletedTestSuites(_ context.Context, args testrecyclebin.ListArgs) ([]testplan.TestSuite, error) {
	f.got = args
	return f.suites, f.err
}

func newTestSuitesRecycleBinDataSourceFor(c testrecyclebin.Client) *TestSuitesRecycleBinDataSource {
	return &TestSuitesRecycleBinDataSource{client: &client.AggregatedClient{TestRecycleBinClient: c, Ctx: context.Background()}}
}

func testSuitesRecycleBinConfig(projectID string, planID, suiteID *int64) map[string]tftypes.Value {
	config := map[string]tftypes.Value{"project_id": tftypes.NewValue(tftypes.String, projectID)}
	if planID != nil {
		config["plan_id"] = tftypes.NewValue(tftypes.Number, *planID)
	}
	if suiteID != nil {
		config["suite_id"] = tftypes.NewValue(tftypes.Number, *suiteID)
	}
	return config
}

func TestUnitTestSuitesRecycleBinDataSource_Schema(t *testing.T) {
	sch := testDataSourceSchema(t, NewTestSuitesRecycleBinDataSource()).Schema
	for _, attr := range []string{"id", "project_id", "plan_id", "suite_id", "suites"} {
		_, ok := sch.Attributes[attr]
		assert.True(t, ok, "attribute %q must exist", attr)
	}
	assert.True(t, sch.Attributes["project_id"].IsRequired())
	assert.True(t, sch.Attributes["plan_id"].IsOptional())
	assert.True(t, sch.Attributes["suite_id"].IsOptional())
}

func TestUnitTestSuitesRecycleBinDataSource_ReadProjectWide(t *testing.T) {
	static := testplan.TestSuiteTypeValues.StaticTestSuite
	fake := &testRecycleBinFake{suites: []testplan.TestSuite{{
		Id: converter.Int(11), Name: converter.String("Deleted suite"), SuiteType: &static,
		Plan: &testplan.TestPlanReference{Id: converter.Int(3), Name: converter.String("Old plan")},
	}}}

	resp := testDataSourceRead(t, newTestSuitesRecycleBinDataSourceFor(fake), testSuitesRecycleBinConfig("proj-1", nil, nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, testrecyclebin.ListArgs{Project: "proj-1"}, fake.got)
	assert.Equal(t, "proj-1", testDataSourceString(t, resp, "id"))

	var list types.List
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("suites"), &list).HasError())
	var items []testSuiteListItemModel
	require.False(t, list.ElementsAs(context.Background(), &items, false).HasError())
	require.Len(t, items, 1)
	assert.Equal(t, "11", items[0].ID.ValueString())
	assert.Equal(t, "Deleted suite", items[0].Name.ValueString())
	assert.Equal(t, "3", items[0].PlanID.ValueString())
}

func TestUnitTestSuitesRecycleBinDataSource_ReadScopedToAPlanAndSuite(t *testing.T) {
	fake := &testRecycleBinFake{}
	plan, suite := int64(7), int64(9)

	resp := testDataSourceRead(t, newTestSuitesRecycleBinDataSourceFor(fake), testSuitesRecycleBinConfig("proj-1", &plan, nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.NotNil(t, fake.got.PlanID)
	assert.Equal(t, 7, *fake.got.PlanID)
	assert.Nil(t, fake.got.SuiteID)
	assert.Equal(t, "proj-1/7", testDataSourceString(t, resp, "id"))

	resp = testDataSourceRead(t, newTestSuitesRecycleBinDataSourceFor(fake), testSuitesRecycleBinConfig("proj-1", &plan, &suite))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.NotNil(t, fake.got.SuiteID)
	assert.Equal(t, 9, *fake.got.SuiteID)
	assert.Equal(t, "proj-1/7/9", testDataSourceString(t, resp, "id"))

	var list types.List
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("suites"), &list).HasError())
	assert.False(t, list.IsNull(), "an empty recycle bin is an empty list, not null")
	assert.Empty(t, list.Elements())
}

func TestUnitTestSuitesRecycleBinDataSource_ReadReportsAPIErrors(t *testing.T) {
	fake := &testRecycleBinFake{err: errors.New("Test plan 1 not found.")}
	plan := int64(1)

	resp := testDataSourceRead(t, newTestSuitesRecycleBinDataSourceFor(fake), testSuitesRecycleBinConfig("proj-1", &plan, nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "Test plan 1 not found")
}
