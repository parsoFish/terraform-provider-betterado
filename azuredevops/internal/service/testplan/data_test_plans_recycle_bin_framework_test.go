//go:build all || test_09

package testplan

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/testplanrecyclebin"
)

// test09RecycleBinFake is a testplanrecyclebin.Client answering pages in order.
type test09RecycleBinFake struct {
	pages  []*testplanrecyclebin.Page
	err    error
	tokens []string
}

func (f *test09RecycleBinFake) ListDeletedTestPlans(_ context.Context, _, token string) (*testplanrecyclebin.Page, error) {
	f.tokens = append(f.tokens, token)
	if f.err != nil {
		return nil, f.err
	}
	page := f.pages[0]
	f.pages = f.pages[1:]
	return page, nil
}

func test09RecycleBinInput() testPlansRecycleBinDataModel {
	return testPlansRecycleBinDataModel{
		ID: types.StringNull(), ProjectID: types.StringValue("Fabrikam"),
		Plans: types.ListNull(types.ObjectType{AttrTypes: testPlansListAttrTypes}),
	}
}

func TestUnitTestPlansRecycleBinDataSource_Schema(t *testing.T) {
	ds := NewTestPlansRecycleBinDataSource()
	meta := datasource.MetadataResponse{}
	ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_test_plans_recycle_bin", meta.TypeName)

	s := datasource.SchemaResponse{}
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &s)
	require.False(t, s.Diagnostics.HasError(), "%v", s.Diagnostics)
	assert.True(t, s.Schema.Attributes["project_id"].IsRequired())
	assert.True(t, s.Schema.Attributes["plans"].IsComputed())
}

func TestUnitTestPlansRecycleBinDataSource_ReadPagesThroughDeletedPlans(t *testing.T) {
	fake := &test09RecycleBinFake{pages: []*testplanrecyclebin.Page{
		{Plans: []testplan.TestPlan{test09PlanFixture(31, "Gone one")}, ContinuationToken: "t2"},
		{Plans: []testplan.TestPlan{test09PlanFixture(32, "Gone two")}},
	}}
	ds := &TestPlansRecycleBinDataSource{client: &client.AggregatedClient{TestPlanRecycleBinClient: fake, Ctx: context.Background()}}

	in := test09RecycleBinInput()
	var out testPlansRecycleBinDataModel
	resp := test09DataRead(t, ds, &in, &out)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"", "t2"}, fake.tokens)
	assert.Equal(t, "Fabrikam", out.ID.ValueString())
	require.Len(t, out.Plans.Elements(), 2)
	assert.Equal(t, types.StringValue("31"), test09PlanElem(t, out.Plans, 0)["id"])
	assert.Equal(t, types.StringValue("Gone two"), test09PlanElem(t, out.Plans, 1)["name"])
}

func TestUnitTestPlansRecycleBinDataSource_ReadEmptyBinIsAnEmptyList(t *testing.T) {
	fake := &test09RecycleBinFake{pages: []*testplanrecyclebin.Page{{}}}
	ds := &TestPlansRecycleBinDataSource{client: &client.AggregatedClient{TestPlanRecycleBinClient: fake, Ctx: context.Background()}}

	in := test09RecycleBinInput()
	var out testPlansRecycleBinDataModel
	resp := test09DataRead(t, ds, &in, &out)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, out.Plans.IsNull())
	assert.Empty(t, out.Plans.Elements())
}

func TestUnitTestPlansRecycleBinDataSource_ReadReturnsTheAPIError(t *testing.T) {
	fake := &test09RecycleBinFake{err: errors.New("not served")}
	ds := &TestPlansRecycleBinDataSource{client: &client.AggregatedClient{TestPlanRecycleBinClient: fake, Ctx: context.Background()}}

	in := test09RecycleBinInput()
	var out testPlansRecycleBinDataModel
	resp := test09DataRead(t, ds, &in, &out)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not served")
}
