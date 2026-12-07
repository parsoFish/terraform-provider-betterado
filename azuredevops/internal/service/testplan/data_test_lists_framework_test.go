//go:build all || testplan

package testplan

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// testListsReadDataSource runs Read of a data source with the given configuration model and
// returns the response; the state model is read back with testListsState.
func testListsReadDataSource(t *testing.T, ds datasource.DataSource, config any) (*datasource.ReadResponse, tfsdk.State) {
	t.Helper()
	ctx := context.Background()
	schemaResp := &datasource.SchemaResponse{}
	ds.Schema(ctx, datasource.SchemaRequest{}, schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	raw := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	require.False(t, raw.Set(ctx, config).HasError())
	cfg := tfsdk.Config{Schema: schemaResp.Schema, Raw: raw.Raw}

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: cfg}, resp)
	return resp, resp.State
}

func testListsConfigure(t *testing.T, ds datasource.DataSource, agg *client.AggregatedClient) {
	t.Helper()
	resp := &datasource.ConfigureResponse{}
	ds.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: agg}, resp)
	require.False(t, resp.Diagnostics.HasError())
}

func testListsSchemaHas(t *testing.T, ds datasource.DataSource, typeName string, attrs ...string) {
	t.Helper()
	meta := &datasource.MetadataResponse{}
	ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, meta)
	assert.Equal(t, typeName, meta.TypeName)
	schemaResp := &datasource.SchemaResponse{}
	ds.Schema(context.Background(), datasource.SchemaRequest{}, schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	for _, a := range attrs {
		_, ok := schemaResp.Schema.Attributes[a]
		assert.True(t, ok, "attribute %q must exist", a)
	}
}

// ── betterado_test_settings_list ──────────────────────────────────────────────

type testListsSettingsFake struct {
	settings []test.TestSettings2
	err      error
	project  string
}

func (f *testListsSettingsFake) ListTestSettings(_ context.Context, project string) ([]test.TestSettings2, error) {
	f.project = project
	return f.settings, f.err
}

func TestUnitTestSettingsList_Schema(t *testing.T) {
	testListsSchemaHas(t, NewTestSettingsListDataSource(), "betterado_test_settings_list", "id", "project_id", "test_settings")
}

func TestUnitTestSettingsList_ReadFlattensEverySetting(t *testing.T) {
	created := azuredevops.Time{Time: time.Date(2026, 6, 12, 13, 10, 32, 0, time.UTC)}
	fake := &testListsSettingsFake{settings: []test.TestSettings2{
		{
			TestSettingsId: converter.Int(213), TestSettingsName: converter.String("Local Test Run"),
			Description: converter.String("default"), IsPublic: converter.Bool(true),
			MachineRoles: converter.String("<roles/>"), TestSettingsContent: converter.String("<TestSettings/>"),
			CreatedDate: &created, LastUpdatedDate: &created,
		},
		{TestSettingsId: converter.Int(214), TestSettingsName: converter.String("Fabrikam run"), AreaPath: converter.String("Fabrikam")},
	}}
	ds := NewTestSettingsListDataSource()
	testListsConfigure(t, ds, &client.AggregatedClient{TestSettingsListClient: fake, Ctx: context.Background()})

	resp, state := testListsReadDataSource(t, ds, &testSettingsListModel{ProjectID: types.StringValue("Fabrikam")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got testSettingsListModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.Equal(t, "Fabrikam", fake.project)
	assert.Equal(t, "Fabrikam", got.ID.ValueString())
	require.Len(t, got.TestSettings, 2)
	first := got.TestSettings[0]
	assert.Equal(t, "213", first.ID.ValueString())
	assert.Equal(t, "Local Test Run", first.Name.ValueString())
	assert.True(t, first.IsPublic.ValueBool())
	assert.Equal(t, "<roles/>", first.MachineRoles.ValueString())
	assert.Equal(t, "<TestSettings/>", first.Content.ValueString())
	assert.Equal(t, "2026-06-12T13:10:32Z", first.CreatedDate.ValueString())
	second := got.TestSettings[1]
	assert.Equal(t, "Fabrikam", second.AreaPath.ValueString())
	assert.False(t, second.IsPublic.ValueBool())
	assert.Equal(t, "", second.CreatedDate.ValueString())
}

func TestUnitTestSettingsList_ReadSurfacesAnError(t *testing.T) {
	ds := NewTestSettingsListDataSource()
	testListsConfigure(t, ds, &client.AggregatedClient{TestSettingsListClient: &testListsSettingsFake{err: errors.New("denied")}, Ctx: context.Background()})
	resp, _ := testListsReadDataSource(t, ds, &testSettingsListModel{ProjectID: types.StringValue("Fabrikam")})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}

// ── betterado_test_variables ──────────────────────────────────────────────────

func TestUnitTestVariables_Schema(t *testing.T) {
	testListsSchemaHas(t, NewTestVariablesDataSource(), "betterado_test_variables", "id", "project_id", "variables")
}

func TestUnitTestVariables_ReadFollowsTheContinuationToken(t *testing.T) {
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	project := "Fabrikam"
	token := "next"
	tp.EXPECT().GetTestVariables(gomock.Any(), testplan.GetTestVariablesArgs{Project: &project}).Return(&testplan.GetTestVariablesResponseValue{
		Value:             []testplan.TestVariable{{Id: converter.Int(1), Name: converter.String("Browser"), Description: converter.String("browsers"), Values: &[]string{"Chrome", "Safari"}}},
		ContinuationToken: token,
	}, nil)
	tp.EXPECT().GetTestVariables(gomock.Any(), testplan.GetTestVariablesArgs{Project: &project, ContinuationToken: &token}).Return(&testplan.GetTestVariablesResponseValue{
		Value: []testplan.TestVariable{{Id: converter.Int(2), Name: converter.String("Empty")}},
	}, nil)
	ds := NewTestVariablesDataSource()
	testListsConfigure(t, ds, &client.AggregatedClient{TestPlanClient: tp, Ctx: context.Background()})

	resp, state := testListsReadDataSource(t, ds, &testVariablesModel{ProjectID: types.StringValue(project)})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got testVariablesModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	require.Len(t, got.Variables, 2)
	assert.Equal(t, "1", got.Variables[0].ID.ValueString())
	assert.Equal(t, "Browser", got.Variables[0].Name.ValueString())
	var values []string
	require.False(t, got.Variables[0].AllowedValues.ElementsAs(context.Background(), &values, false).HasError())
	assert.Equal(t, []string{"Chrome", "Safari"}, values)
	assert.Equal(t, "Empty", got.Variables[1].Name.ValueString())
	assert.Empty(t, got.Variables[1].AllowedValues.Elements())
	assert.False(t, got.Variables[1].AllowedValues.IsNull())
}

func TestUnitTestVariables_ReadSurfacesAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	tp.EXPECT().GetTestVariables(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	ds := NewTestVariablesDataSource()
	testListsConfigure(t, ds, &client.AggregatedClient{TestPlanClient: tp, Ctx: context.Background()})
	resp, _ := testListsReadDataSource(t, ds, &testVariablesModel{ProjectID: types.StringValue("Fabrikam")})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitTestVariables_PaginationIsBounded(t *testing.T) {
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	tp.EXPECT().GetTestVariables(gomock.Any(), gomock.Any()).
		Return(&testplan.GetTestVariablesResponseValue{ContinuationToken: "again"}, nil).Times(testVariablesMaxPages)
	_, err := listTestVariablesAllPages(context.Background(), tp, "Fabrikam")
	require.Error(t, err)
}

// ── betterado_test_suites ─────────────────────────────────────────────────────

func TestUnitTestSuites_Schema(t *testing.T) {
	testListsSchemaHas(t, NewTestSuitesDataSource(), "betterado_test_suites", "id", "project_id", "plan_id", "suites")
}

func TestUnitTestSuites_ReadFlattensEverySuiteAcrossPages(t *testing.T) {
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	project, planID, flat, token := "Fabrikam", 7, false, "page2"
	static, dynamic := testplan.TestSuiteType("staticTestSuite"), testplan.TestSuiteType("dynamicTestSuite")
	tp.EXPECT().GetTestSuitesForPlan(gomock.Any(), testplan.GetTestSuitesForPlanArgs{Project: &project, PlanId: &planID, AsTreeView: &flat}).
		Return(&testplan.GetTestSuitesForPlanResponseValue{
			Value:             []testplan.TestSuite{{Id: converter.Int(10), Name: converter.String("root"), SuiteType: &static, HasChildren: converter.Bool(true), Revision: converter.Int(3)}},
			ContinuationToken: token,
		}, nil)
	tp.EXPECT().GetTestSuitesForPlan(gomock.Any(), testplan.GetTestSuitesForPlanArgs{Project: &project, PlanId: &planID, AsTreeView: &flat, ContinuationToken: &token}).
		Return(&testplan.GetTestSuitesForPlanResponseValue{
			Value: []testplan.TestSuite{{
				Id: converter.Int(11), Name: converter.String("bugs"), SuiteType: &dynamic, QueryString: converter.String("SELECT 1"),
				ParentSuite: &testplan.TestSuiteReference{Id: converter.Int(10)}, RequirementId: converter.Int(99),
			}},
		}, nil)
	ds := NewTestSuitesDataSource()
	testListsConfigure(t, ds, &client.AggregatedClient{TestPlanClient: tp, Ctx: context.Background()})

	resp, state := testListsReadDataSource(t, ds, &testSuitesModel{ProjectID: types.StringValue(project), PlanID: types.StringValue("7")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got testSuitesModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.Equal(t, "Fabrikam/7", got.ID.ValueString())
	require.Len(t, got.Suites, 2)
	assert.Equal(t, "10", got.Suites[0].ID.ValueString())
	assert.Equal(t, "", got.Suites[0].ParentSuiteID.ValueString())
	assert.True(t, got.Suites[0].HasChildren.ValueBool())
	assert.Equal(t, int64(3), got.Suites[0].Revision.ValueInt64())
	assert.Equal(t, "10", got.Suites[1].ParentSuiteID.ValueString())
	assert.Equal(t, "dynamicTestSuite", got.Suites[1].SuiteType.ValueString())
	assert.Equal(t, "SELECT 1", got.Suites[1].QueryString.ValueString())
	assert.Equal(t, "99", got.Suites[1].RequirementID.ValueString())
}

func TestUnitTestSuites_ReadRejectsANonNumericPlan(t *testing.T) {
	ds := NewTestSuitesDataSource()
	testListsConfigure(t, ds, &client.AggregatedClient{Ctx: context.Background()})
	resp, _ := testListsReadDataSource(t, ds, &testSuitesModel{ProjectID: types.StringValue("Fabrikam"), PlanID: types.StringValue("abc")})
	require.True(t, resp.Diagnostics.HasError())
}

func TestUnitTestSuites_ReadSurfacesAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	tp.EXPECT().GetTestSuitesForPlan(gomock.Any(), gomock.Any()).Return(nil, errors.New("no plan"))
	ds := NewTestSuitesDataSource()
	testListsConfigure(t, ds, &client.AggregatedClient{TestPlanClient: tp, Ctx: context.Background()})
	resp, _ := testListsReadDataSource(t, ds, &testSuitesModel{ProjectID: types.StringValue("Fabrikam"), PlanID: types.StringValue("7")})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no plan")
}

// ── betterado_test_suite_entries ──────────────────────────────────────────────

func TestUnitTestSuiteEntries_Schema(t *testing.T) {
	testListsSchemaHas(t, NewTestSuiteEntriesDataSource(), "betterado_test_suite_entries", "id", "project_id", "suite_id", "entry_type", "entries")
}

func TestUnitTestSuiteEntries_ReadOrdersBySequenceNumber(t *testing.T) {
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	project, suiteID := "Fabrikam", 10
	tc, suite := testplan.SuiteEntryTypes("testCase"), testplan.SuiteEntryTypes("suite")
	tp.EXPECT().GetSuiteEntries(gomock.Any(), testplan.GetSuiteEntriesArgs{Project: &project, SuiteId: &suiteID}).Return(&[]testplan.SuiteEntry{
		{Id: converter.Int(3), SequenceNumber: converter.Int(2), SuiteEntryType: &suite, SuiteId: converter.Int(10)},
		{Id: converter.Int(8), SequenceNumber: converter.Int(1), SuiteEntryType: &tc, SuiteId: converter.Int(10)},
	}, nil)
	ds := NewTestSuiteEntriesDataSource()
	testListsConfigure(t, ds, &client.AggregatedClient{TestPlanClient: tp, Ctx: context.Background()})

	resp, state := testListsReadDataSource(t, ds, &testSuiteEntriesModel{ProjectID: types.StringValue(project), SuiteID: types.StringValue("10")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got testSuiteEntriesModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.Equal(t, "Fabrikam/10", got.ID.ValueString())
	require.Len(t, got.Entries, 2)
	assert.Equal(t, "8", got.Entries[0].ID.ValueString())
	assert.Equal(t, "testCase", got.Entries[0].EntryType.ValueString())
	assert.Equal(t, int64(1), got.Entries[0].SequenceNumber.ValueInt64())
	assert.Equal(t, "10", got.Entries[0].SuiteID.ValueString())
	assert.Equal(t, "3", got.Entries[1].ID.ValueString())
}

func TestUnitTestSuiteEntries_ReadPassesTheTypeFilter(t *testing.T) {
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	project, suiteID := "Fabrikam", 10
	suite := testplan.SuiteEntryTypes("suite")
	tp.EXPECT().GetSuiteEntries(gomock.Any(), testplan.GetSuiteEntriesArgs{Project: &project, SuiteId: &suiteID, SuiteEntryType: &suite}).
		Return(&[]testplan.SuiteEntry{}, nil)
	ds := NewTestSuiteEntriesDataSource()
	testListsConfigure(t, ds, &client.AggregatedClient{TestPlanClient: tp, Ctx: context.Background()})

	resp, state := testListsReadDataSource(t, ds, &testSuiteEntriesModel{ProjectID: types.StringValue(project), SuiteID: types.StringValue("10"), EntryType: types.StringValue("suite")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got testSuiteEntriesModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.Empty(t, got.Entries)
	assert.Equal(t, "suite", got.EntryType.ValueString())
}

func TestUnitTestSuiteEntries_ReadRejectsANonNumericSuite(t *testing.T) {
	ds := NewTestSuiteEntriesDataSource()
	testListsConfigure(t, ds, &client.AggregatedClient{Ctx: context.Background()})
	resp, _ := testListsReadDataSource(t, ds, &testSuiteEntriesModel{ProjectID: types.StringValue("Fabrikam"), SuiteID: types.StringValue("x")})
	require.True(t, resp.Diagnostics.HasError())
}

// ── betterado_test_sub_result_attachments ─────────────────────────────────────

func TestUnitTestSubResultAttachments_Schema(t *testing.T) {
	testListsSchemaHas(t, NewTestSubResultAttachmentsDataSource(), "betterado_test_sub_result_attachments",
		"id", "project_id", "run_id", "result_id", "sub_result_id", "attachments")
}

func TestUnitTestSubResultAttachments_ReadFlattensTheMetadata(t *testing.T) {
	ctrl := gomock.NewController(t)
	tc := azdosdkmocks.NewMockTestClient(ctrl)
	project, runID, resultID, subID := "Fabrikam", 4, 100001, 2
	created := azuredevops.Time{Time: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)}
	general := test.AttachmentType("generalAttachment")
	size := uint64(2048)
	tc.EXPECT().GetTestSubResultAttachments(gomock.Any(), test.GetTestSubResultAttachmentsArgs{
		Project: &project, RunId: &runID, TestCaseResultId: &resultID, TestSubResultId: &subID,
	}).Return(&[]test.TestAttachment{{
		Id: converter.Int(5), FileName: converter.String("trace.log"), Size: &size, CreatedDate: &created,
		Comment: converter.String("first"), AttachmentType: &general, Url: converter.String("https://example.invalid/a/5"),
	}}, nil)
	ds := NewTestSubResultAttachmentsDataSource()
	testListsConfigure(t, ds, &client.AggregatedClient{TestClient: tc, Ctx: context.Background()})

	resp, state := testListsReadDataSource(t, ds, &testSubResultAttachmentsModel{
		ProjectID: types.StringValue(project), RunID: types.StringValue("4"), ResultID: types.StringValue("100001"), SubResultID: types.StringValue("2"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got testSubResultAttachmentsModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.Equal(t, "Fabrikam/4/100001/2", got.ID.ValueString())
	require.Len(t, got.Attachments, 1)
	a := got.Attachments[0]
	assert.Equal(t, "5", a.ID.ValueString())
	assert.Equal(t, "trace.log", a.FileName.ValueString())
	assert.Equal(t, int64(2048), a.Size.ValueInt64())
	assert.Equal(t, "2026-12-04T10:00:00Z", a.CreatedDate.ValueString())
	assert.Equal(t, "first", a.Comment.ValueString())
	assert.Equal(t, "generalAttachment", a.AttachmentType.ValueString())
}

func TestUnitTestSubResultAttachments_ReadAcceptsNoAttachments(t *testing.T) {
	ctrl := gomock.NewController(t)
	tc := azdosdkmocks.NewMockTestClient(ctrl)
	tc.EXPECT().GetTestSubResultAttachments(gomock.Any(), gomock.Any()).Return(&[]test.TestAttachment{}, nil)
	ds := NewTestSubResultAttachmentsDataSource()
	testListsConfigure(t, ds, &client.AggregatedClient{TestClient: tc, Ctx: context.Background()})
	resp, state := testListsReadDataSource(t, ds, &testSubResultAttachmentsModel{
		ProjectID: types.StringValue("Fabrikam"), RunID: types.StringValue("4"), ResultID: types.StringValue("1"), SubResultID: types.StringValue("1"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got testSubResultAttachmentsModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.Empty(t, got.Attachments)
}

func TestUnitTestSubResultAttachments_ReadRejectsNonNumericIds(t *testing.T) {
	for name, m := range map[string]testSubResultAttachmentsModel{
		"run":    {ProjectID: types.StringValue("F"), RunID: types.StringValue("x"), ResultID: types.StringValue("1"), SubResultID: types.StringValue("1")},
		"result": {ProjectID: types.StringValue("F"), RunID: types.StringValue("1"), ResultID: types.StringValue("x"), SubResultID: types.StringValue("1")},
		"sub":    {ProjectID: types.StringValue("F"), RunID: types.StringValue("1"), ResultID: types.StringValue("1"), SubResultID: types.StringValue("x")},
	} {
		t.Run(name, func(t *testing.T) {
			ds := NewTestSubResultAttachmentsDataSource()
			testListsConfigure(t, ds, &client.AggregatedClient{Ctx: context.Background()})
			resp, _ := testListsReadDataSource(t, ds, &m)
			require.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestUnitTestSubResultAttachments_ReadSurfacesAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	tc := azdosdkmocks.NewMockTestClient(ctrl)
	tc.EXPECT().GetTestSubResultAttachments(gomock.Any(), gomock.Any()).Return(nil, errors.New("run is gone"))
	ds := NewTestSubResultAttachmentsDataSource()
	testListsConfigure(t, ds, &client.AggregatedClient{TestClient: tc, Ctx: context.Background()})
	resp, _ := testListsReadDataSource(t, ds, &testSubResultAttachmentsModel{
		ProjectID: types.StringValue("Fabrikam"), RunID: types.StringValue("4"), ResultID: types.StringValue("1"), SubResultID: types.StringValue("1"),
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "run is gone")
}
