//go:build all || test_09

package testplan

import (
	"context"
	"errors"
	"testing"
	"time"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func test09PlansInput() testPlansDataModel {
	return testPlansDataModel{
		ID: types.StringNull(), ProjectID: types.StringValue("Fabrikam"), Owner: types.StringNull(),
		IncludePlanDetails: types.BoolNull(), FilterActivePlans: types.BoolNull(),
		Plans: types.ListNull(types.ObjectType{AttrTypes: testPlansListAttrTypes}),
	}
}

func test09PlanFixture(id int, name string) testplan.TestPlan {
	start := azuredevops.Time{Time: time.Date(2026, 3, 1, 9, 30, 0, 0, time.FixedZone("x", 3600))}
	return testplan.TestPlan{
		Id: converter.Int(id), Name: converter.String(name), State: converter.String("Active"),
		Description: converter.String("d-" + name), AreaPath: converter.String("Fabrikam\\Web"),
		Iteration: converter.String("Fabrikam\\Sprint 1"), StartDate: &start,
		Owner:     &webapi.IdentityRef{Id: converter.String("owner-1"), DisplayName: converter.String("Ada Owner")},
		RootSuite: &testplan.TestSuiteReference{Id: converter.Int(id + 1)}, Revision: converter.Int(4),
	}
}

func test09PlanElem(t *testing.T, list types.List, i int) map[string]attr.Value {
	t.Helper()
	require.Greater(t, len(list.Elements()), i)
	return list.Elements()[i].(types.Object).Attributes()
}

func TestUnitTestPlansDataSource_Schema(t *testing.T) {
	ds := NewTestPlansDataSource()
	meta := datasource.MetadataResponse{}
	ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_test_plans", meta.TypeName)

	s := datasource.SchemaResponse{}
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &s)
	require.False(t, s.Diagnostics.HasError(), "%v", s.Diagnostics)
	attrs := s.Schema.Attributes
	assert.True(t, attrs["project_id"].IsRequired())
	for _, name := range []string{"owner", "include_plan_details", "filter_active_plans"} {
		assert.True(t, attrs[name].IsOptional(), name)
	}
	assert.True(t, attrs["plans"].IsComputed())
}

func TestUnitTestPlansDataSource_ReadPassesFiltersAndPages(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	gomock.InOrder(
		m.EXPECT().GetTestPlans(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args testplan.GetTestPlansArgs) (*testplan.GetTestPlansResponseValue, error) {
				assert.Equal(t, "Fabrikam", *args.Project)
				assert.Equal(t, "ada", *args.Owner)
				assert.True(t, *args.IncludePlanDetails)
				assert.False(t, *args.FilterActivePlans)
				assert.Nil(t, args.ContinuationToken)
				return &testplan.GetTestPlansResponseValue{Value: []testplan.TestPlan{test09PlanFixture(10, "First")}, ContinuationToken: "next"}, nil
			},
		),
		m.EXPECT().GetTestPlans(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args testplan.GetTestPlansArgs) (*testplan.GetTestPlansResponseValue, error) {
				require.NotNil(t, args.ContinuationToken)
				assert.Equal(t, "next", *args.ContinuationToken)
				return &testplan.GetTestPlansResponseValue{Value: []testplan.TestPlan{test09PlanFixture(20, "Second")}}, nil
			},
		),
	)
	ds := &TestPlansDataSource{client: &client.AggregatedClient{TestPlanClient: m, Ctx: context.Background()}}

	in := test09PlansInput()
	in.Owner = types.StringValue("ada")
	in.IncludePlanDetails = types.BoolValue(true)
	in.FilterActivePlans = types.BoolValue(false)
	var out testPlansDataModel
	resp := test09DataRead(t, ds, &in, &out)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "Fabrikam", out.ID.ValueString())
	require.Len(t, out.Plans.Elements(), 2)
	first := test09PlanElem(t, out.Plans, 0)
	assert.Equal(t, types.StringValue("10"), first["id"])
	assert.Equal(t, types.StringValue("First"), first["name"])
	assert.Equal(t, types.StringValue("Active"), first["state"])
	assert.Equal(t, types.StringValue("Fabrikam\\Sprint 1"), first["iteration_path"])
	assert.Equal(t, types.StringValue("2026-03-01T08:30:00Z"), first["start_date"])
	assert.Equal(t, types.StringValue("owner-1"), first["owner_id"])
	assert.Equal(t, types.StringValue("Ada Owner"), first["owner_display_name"])
	assert.Equal(t, types.StringValue("11"), first["root_suite_id"])
	assert.Equal(t, types.Int64Value(4), first["revision"])
	// Absent values are null, not zero values.
	assert.True(t, first["end_date"].IsNull())
	assert.True(t, first["build_id"].IsNull())
	assert.True(t, first["updated_by_id"].IsNull())
	second := test09PlanElem(t, out.Plans, 1)
	assert.Equal(t, types.StringValue("20"), second["id"])
}

func TestUnitTestPlansDataSource_ReadOmitsUnsetFilters(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	m.EXPECT().GetTestPlans(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args testplan.GetTestPlansArgs) (*testplan.GetTestPlansResponseValue, error) {
			assert.Nil(t, args.Owner)
			assert.Nil(t, args.IncludePlanDetails)
			assert.Nil(t, args.FilterActivePlans)
			return &testplan.GetTestPlansResponseValue{}, nil
		},
	)
	ds := &TestPlansDataSource{client: &client.AggregatedClient{TestPlanClient: m, Ctx: context.Background()}}

	in := test09PlansInput()
	var out testPlansDataModel
	resp := test09DataRead(t, ds, &in, &out)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, out.Plans.IsNull())
	assert.Empty(t, out.Plans.Elements())
}

func TestUnitTestPlansDataSource_ReadReturnsTheAPIError(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	m.EXPECT().GetTestPlans(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))
	ds := &TestPlansDataSource{client: &client.AggregatedClient{TestPlanClient: m, Ctx: context.Background()}}

	in := test09PlansInput()
	var out testPlansDataModel
	resp := test09DataRead(t, ds, &in, &out)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}
