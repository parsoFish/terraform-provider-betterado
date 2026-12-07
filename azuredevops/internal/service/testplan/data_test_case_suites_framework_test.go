//go:build all || data_test_case_suites

package testplan

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func newTestCaseSuitesDataSourceFor(c testplan.Client) *TestCaseSuitesDataSource {
	return &TestCaseSuitesDataSource{client: &client.AggregatedClient{TestPlanClient: c, Ctx: context.Background()}}
}

func testCaseSuitesConfig(testCaseID int64) map[string]tftypes.Value {
	return map[string]tftypes.Value{"test_case_id": tftypes.NewValue(tftypes.Number, testCaseID)}
}

func TestUnitTestCaseSuitesDataSource_Schema(t *testing.T) {
	sch := testDataSourceSchema(t, NewTestCaseSuitesDataSource()).Schema
	for _, attr := range []string{"id", "test_case_id", "suites"} {
		_, ok := sch.Attributes[attr]
		assert.True(t, ok, "attribute %q must exist", attr)
	}
	assert.True(t, sch.Attributes["test_case_id"].IsRequired())
}

func TestUnitTestCaseSuitesDataSource_ReadFlattensEverySuite(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTestplanClient(ctrl)
	projectID := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	static, dynamic := testplan.TestSuiteTypeValues.StaticTestSuite, testplan.TestSuiteTypeValues.DynamicTestSuite
	when := azuredevops.Time{Time: mustParseTime(t, "2026-12-01T10:00:00Z")}
	suites := []testplan.TestSuite{
		{
			Id: converter.Int(31), Name: converter.String("Smoke"), SuiteType: &static, Revision: converter.Int(4),
			Plan:        &testplan.TestPlanReference{Id: converter.Int(5), Name: converter.String("Release plan")},
			ParentSuite: &testplan.TestSuiteReference{Id: converter.Int(30), Name: converter.String("Release plan")},
			Project:     &core.TeamProjectReference{Id: &projectID}, HasChildren: converter.Bool(false), LastUpdatedDate: &when,
		},
		{Id: converter.Int(32), Name: converter.String("Open bugs"), SuiteType: &dynamic, QueryString: converter.String("SELECT * FROM WorkItems"), RequirementId: converter.Int(77)},
	}
	mock.EXPECT().GetSuitesByTestCaseId(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args testplan.GetSuitesByTestCaseIdArgs) (*[]testplan.TestSuite, error) {
			require.Equal(t, 1234, *args.TestCaseId)
			return &suites, nil
		},
	)

	resp := testDataSourceRead(t, newTestCaseSuitesDataSourceFor(mock), testCaseSuitesConfig(1234))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "1234", testDataSourceString(t, resp, "id"))

	var list types.List
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("suites"), &list).HasError())
	var items []testSuiteListItemModel
	require.False(t, list.ElementsAs(context.Background(), &items, false).HasError())
	require.Len(t, items, 2)

	assert.Equal(t, "31", items[0].ID.ValueString())
	assert.Equal(t, "Smoke", items[0].Name.ValueString())
	assert.Equal(t, "staticTestSuite", items[0].SuiteType.ValueString())
	assert.Equal(t, "5", items[0].PlanID.ValueString())
	assert.Equal(t, "Release plan", items[0].PlanName.ValueString())
	assert.Equal(t, "30", items[0].ParentSuiteID.ValueString())
	assert.Equal(t, projectID.String(), items[0].ProjectID.ValueString())
	assert.EqualValues(t, 4, items[0].Revision.ValueInt64())
	assert.False(t, items[0].HasChildren.ValueBool())
	assert.Equal(t, "2026-12-01T10:00:00Z", items[0].LastUpdatedDate.ValueString())

	assert.Equal(t, "dynamicTestSuite", items[1].SuiteType.ValueString())
	assert.Equal(t, "SELECT * FROM WorkItems", items[1].QueryString.ValueString())
	assert.Equal(t, "77", items[1].RequirementID.ValueString())
	assert.True(t, items[1].PlanID.IsNull(), "a reference the service omits stays null")
}

func TestUnitTestCaseSuitesDataSource_ReadWithNoSuitesIsAnEmptyList(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTestplanClient(ctrl)
	empty := []testplan.TestSuite{}
	mock.EXPECT().GetSuitesByTestCaseId(gomock.Any(), gomock.Any()).Return(&empty, nil)

	resp := testDataSourceRead(t, newTestCaseSuitesDataSourceFor(mock), testCaseSuitesConfig(9))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var list types.List
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("suites"), &list).HasError())
	assert.False(t, list.IsNull())
	assert.Empty(t, list.Elements())
}

func TestUnitTestCaseSuitesDataSource_ReadReportsAPIErrors(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTestplanClient(ctrl)
	mock.EXPECT().GetSuitesByTestCaseId(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))

	resp := testDataSourceRead(t, newTestCaseSuitesDataSourceFor(mock), testCaseSuitesConfig(9))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}
