//go:build all || data_test_cases

package testplan

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func newTestCasesDataSourceFor(c testplan.Client) *TestCasesDataSource {
	return &TestCasesDataSource{client: &client.AggregatedClient{TestPlanClient: c, Ctx: context.Background()}}
}

func testCasesConfig(projectID string, planID, suiteID int64) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"project_id": tftypes.NewValue(tftypes.String, projectID),
		"plan_id":    tftypes.NewValue(tftypes.Number, planID),
		"suite_id":   tftypes.NewValue(tftypes.Number, suiteID),
	}
}

func TestUnitTestCasesDataSource_Schema(t *testing.T) {
	sch := testDataSourceSchema(t, NewTestCasesDataSource()).Schema
	for _, attr := range []string{"id", "project_id", "plan_id", "suite_id", "test_cases"} {
		_, ok := sch.Attributes[attr]
		assert.True(t, ok, "attribute %q must exist", attr)
	}
	for _, required := range []string{"project_id", "plan_id", "suite_id"} {
		assert.True(t, sch.Attributes[required].IsRequired(), "%s must be required", required)
	}
}

func TestUnitTestCasesDataSource_ReadFollowsContinuationAndFlattens(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTestplanClient(ctrl)
	first := testplan.GetTestCaseListResponseValue{
		Value: []testplan.TestCase{{
			Order:    converter.Int(1),
			WorkItem: &testplan.WorkItemDetails{Id: converter.Int(900), Name: converter.String("Login works")},
			PointAssignments: &[]testplan.PointAssignment{{
				Id: converter.Int(55), ConfigurationId: converter.Int(213), ConfigurationName: converter.String("Windows 10"),
				Tester: &webapi.IdentityRef{Id: converter.String("tester-guid"), DisplayName: converter.String("Test Er")},
			}},
		}},
		ContinuationToken: "page-2",
	}
	second := testplan.GetTestCaseListResponseValue{
		Value: []testplan.TestCase{{Order: converter.Int(2), WorkItem: &testplan.WorkItemDetails{Id: converter.Int(901), Name: converter.String("Logout works")}}},
	}
	gomock.InOrder(
		mock.EXPECT().GetTestCaseList(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args testplan.GetTestCaseListArgs) (*testplan.GetTestCaseListResponseValue, error) {
				require.Equal(t, "proj-1", *args.Project)
				require.Equal(t, 5, *args.PlanId)
				require.Equal(t, 6, *args.SuiteId)
				require.Nil(t, args.ContinuationToken)
				return &first, nil
			},
		),
		mock.EXPECT().GetTestCaseList(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args testplan.GetTestCaseListArgs) (*testplan.GetTestCaseListResponseValue, error) {
				require.Equal(t, "page-2", *args.ContinuationToken)
				return &second, nil
			},
		),
	)

	resp := testDataSourceRead(t, newTestCasesDataSourceFor(mock), testCasesConfig("proj-1", 5, 6))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proj-1/5/6", testDataSourceString(t, resp, "id"))

	var list types.List
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("test_cases"), &list).HasError())
	var items []testCasesItemModel
	require.False(t, list.ElementsAs(context.Background(), &items, false).HasError())
	require.Len(t, items, 2)

	assert.Equal(t, "900", items[0].WorkItemID.ValueString())
	assert.Equal(t, "Login works", items[0].WorkItemName.ValueString())
	assert.EqualValues(t, 1, items[0].Order.ValueInt64())
	var points []testCasesPointModel
	require.False(t, items[0].PointAssignments.ElementsAs(context.Background(), &points, false).HasError())
	require.Len(t, points, 1)
	assert.Equal(t, "55", points[0].ID.ValueString())
	assert.Equal(t, "213", points[0].ConfigurationID.ValueString())
	assert.Equal(t, "Windows 10", points[0].ConfigurationName.ValueString())
	assert.Equal(t, "tester-guid", points[0].TesterID.ValueString())
	assert.Equal(t, "Test Er", points[0].TesterName.ValueString())

	assert.Equal(t, "901", items[1].WorkItemID.ValueString())
	assert.Empty(t, items[1].PointAssignments.Elements(), "a case without points has an empty list")
}

func TestUnitTestCasesDataSource_ReadReportsAPIErrors(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTestplanClient(ctrl)
	mock.EXPECT().GetTestCaseList(gomock.Any(), gomock.Any()).Return(nil, errors.New("suite not found"))

	resp := testDataSourceRead(t, newTestCasesDataSourceFor(mock), testCasesConfig("proj-1", 5, 6))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "suite not found")
}

func TestUnitTestCasesDataSource_ReadBoundsRunawayPaging(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTestplanClient(ctrl)
	mock.EXPECT().GetTestCaseList(gomock.Any(), gomock.Any()).
		Return(&testplan.GetTestCaseListResponseValue{ContinuationToken: "again"}, nil).
		Times(testCasesMaxPages)

	resp := testDataSourceRead(t, newTestCasesDataSourceFor(mock), testCasesConfig("proj-1", 5, 6))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "continuation tokens")
}
