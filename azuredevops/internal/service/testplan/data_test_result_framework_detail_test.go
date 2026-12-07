//go:build all || resource_test_run

package testplan

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func testResultDetailTime(s string) *azuredevops.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return &azuredevops.Time{Time: t}
}

func testResultDetailFullResult() *test.TestCaseResult {
	ref := func(id, name string) *test.ShallowReference {
		return &test.ShallowReference{Id: converter.String(id), Name: converter.String(name)}
	}
	identity := func(id, name string) *webapi.IdentityRef {
		return &webapi.IdentityRef{
			Id:          converter.String(id),
			DisplayName: converter.String(name),
			UniqueName:  converter.String(name + "@example.invalid"),
			Descriptor:  converter.String("aad." + id),
		}
	}
	buildRef := &test.BuildReference{
		Id:           converter.Int(129),
		BranchName:   converter.String("refs/heads/main"),
		BuildSystem:  converter.String("Azure Pipelines"),
		DefinitionId: converter.Int(5),
		Number:       converter.String("20260101.1"),
		RepositoryId: converter.String("repo-1"),
		Uri:          converter.String("vstfs:///Build/Build/129"),
	}
	return &test.TestCaseResult{
		Id:                   converter.Int(7),
		AfnStripId:           converter.Int(11),
		Area:                 ref("area-1", "Proj\\Area"),
		AssociatedBugs:       &[]test.ShallowReference{*ref("42", "Bug 42"), *ref("43", "Bug 43")},
		AutomatedTestId:      converter.String("auto-id"),
		AutomatedTestName:    converter.String("Suite.Login"),
		AutomatedTestStorage: converter.String("login.dll"),
		AutomatedTestType:    converter.String("UnitTest"),
		AutomatedTestTypeId:  converter.String("type-id"),
		Build:                ref("129", "20260101.1"),
		BuildReference:       buildRef,
		Comment:              converter.String("a comment"),
		CompletedDate:        testResultDetailTime("2026-01-02T03:04:05Z"),
		ComputerName:         converter.String("agent-1"),
		Configuration:        ref("2", "Windows 10"),
		CreatedDate:          testResultDetailTime("2026-01-01T00:00:00Z"),
		CustomFields: &[]test.CustomTestField{
			{FieldName: converter.String("plain"), Value: "text"},
			{FieldName: converter.String("number"), Value: float64(3)},
			{FieldName: converter.String("empty"), Value: nil},
		},
		FailingSince: &test.FailingSince{
			Build: buildRef,
			Date:  testResultDetailTime("2025-12-31T10:00:00Z"),
			Release: &test.ReleaseReference{
				Id: converter.Int(9), Name: converter.String("Release-9"), Attempt: converter.Int(2),
				DefinitionId: converter.Int(3), EnvironmentId: converter.Int(4),
				EnvironmentName:           converter.String("prod"),
				EnvironmentDefinitionId:   converter.Int(8),
				EnvironmentDefinitionName: converter.String("prod-def"),
				CreationDate:              testResultDetailTime("2025-12-30T00:00:00Z"),
				EnvironmentCreationDate:   testResultDetailTime("2025-12-30T01:00:00Z"),
			},
		},
		IterationDetails: &[]test.TestIterationDetailsModel{{
			Id:            converter.Int(1),
			Comment:       converter.String("iter comment"),
			Outcome:       converter.String("Passed"),
			ErrorMessage:  converter.String("none"),
			DurationInMs:  func() *float64 { v := 12.5; return &v }(),
			StartedDate:   testResultDetailTime("2026-01-01T00:00:00Z"),
			CompletedDate: testResultDetailTime("2026-01-01T00:00:01Z"),
			ActionResults: &[]test.TestActionResultModel{{
				ActionPath: converter.String("00000002"), IterationId: converter.Int(1),
				StepIdentifier: converter.String("2"), Outcome: converter.String("Passed"),
				SharedStepModel: &test.SharedStepModel{Id: converter.Int(77), Revision: converter.Int(3)},
			}},
			Parameters: &[]test.TestResultParameterModel{{
				ParameterName: converter.String("user"), Value: converter.String("bob"),
				ActionPath: converter.String("00000002"), IterationId: converter.Int(1),
			}},
			Attachments: &[]test.TestCaseResultAttachmentModel{{
				Id: converter.Int(5), Name: converter.String("log.txt"), Size: func() *uint64 { v := uint64(2048); return &v }(),
				ActionPath: converter.String("00000002"), IterationId: converter.Int(1),
			}},
		}},
		LastUpdatedBy:   identity("u-1", "Updater"),
		LastUpdatedDate: testResultDetailTime("2026-01-03T00:00:00Z"),
		Owner:           identity("u-2", "Owner"),
	}
}

func TestUnitTestResultDetail_Flatten_populatesEveryField(t *testing.T) {
	model := &testResultDataModel{}
	diags := testResultFlattenDetail(context.Background(), model, testResultDetailFullResult())
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, int64(11), model.AfnStripID.ValueInt64())
	assert.Equal(t, "auto-id", model.AutomatedTestID.ValueString())
	assert.Equal(t, "Suite.Login", model.AutomatedTestName.ValueString())
	assert.Equal(t, "login.dll", model.AutomatedTestStorage.ValueString())
	assert.Equal(t, "UnitTest", model.AutomatedTestType.ValueString())
	assert.Equal(t, "type-id", model.AutomatedTestTypeID.ValueString())
	assert.Equal(t, "a comment", model.Comment.ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", model.CompletedDate.ValueString())
	assert.Equal(t, "agent-1", model.ComputerName.ValueString())
	assert.Equal(t, "2026-01-01T00:00:00Z", model.CreatedDate.ValueString())
	assert.Equal(t, "2026-01-03T00:00:00Z", model.LastUpdatedDate.ValueString())

	assert.Equal(t, "area-1", model.Area.Attributes()["id"].(interface{ ValueString() string }).ValueString())
	assert.Equal(t, 2, len(model.AssociatedBugs.Elements()))
	assert.Equal(t, "Windows 10", model.Configuration.Attributes()["name"].(interface{ ValueString() string }).ValueString())
	assert.Equal(t, "20260101.1", model.Build.Attributes()["name"].(interface{ ValueString() string }).ValueString())
	assert.Equal(t, "Updater", model.LastUpdatedBy.Attributes()["display_name"].(interface{ ValueString() string }).ValueString())
	assert.Equal(t, "Owner", model.Owner.Attributes()["display_name"].(interface{ ValueString() string }).ValueString())
	assert.Equal(t, "refs/heads/main", model.BuildReference.Attributes()["branch_name"].(interface{ ValueString() string }).ValueString())
	assert.False(t, model.FailingSince.IsNull())
	assert.False(t, model.FailingSince.Attributes()["release"].IsNull())
	assert.False(t, model.FailingSince.Attributes()["build"].IsNull())
	assert.Equal(t, 3, len(model.CustomFields.Elements()))
	assert.Equal(t, 1, len(model.IterationDetails.Elements()))
}

func TestUnitTestResultDetail_Flatten_absentFieldsAreNull(t *testing.T) {
	model := &testResultDataModel{}
	diags := testResultFlattenDetail(context.Background(), model, &test.TestCaseResult{Id: converter.Int(1)})
	require.False(t, diags.HasError(), "%v", diags)

	assert.True(t, model.AfnStripID.IsNull())
	assert.True(t, model.Area.IsNull())
	assert.True(t, model.AssociatedBugs.IsNull())
	assert.True(t, model.AutomatedTestName.IsNull())
	assert.True(t, model.Build.IsNull())
	assert.True(t, model.BuildReference.IsNull())
	assert.True(t, model.CompletedDate.IsNull())
	assert.True(t, model.CustomFields.IsNull())
	assert.True(t, model.FailingSince.IsNull())
	assert.True(t, model.IterationDetails.IsNull())
	assert.True(t, model.LastUpdatedBy.IsNull())
	assert.True(t, model.Owner.IsNull())
}

func TestUnitTestResultDetail_customFieldValueEncoding(t *testing.T) {
	cases := map[string]struct {
		in   interface{}
		want string
		null bool
	}{
		"string": {in: "text", want: "text"},
		"number": {in: float64(3), want: "3"},
		"bool":   {in: true, want: "true"},
		"object": {in: map[string]interface{}{"a": "b"}, want: `{"a":"b"}`},
		"nil":    {in: nil, null: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := testResultCustomFieldValue(tc.in)
			require.NoError(t, err)
			assert.Equal(t, tc.null, got.IsNull())
			if !tc.null {
				assert.Equal(t, tc.want, got.ValueString())
			}
		})
	}
	_, err := testResultCustomFieldValue(make(chan int))
	assert.Error(t, err)
}

func testResultDetailReadConfig(t *testing.T, ds *TestResultDataSource) (datasource.ReadRequest, datasource.ReadResponse) {
	t.Helper()
	ctx := context.Background()
	var sresp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError())
	require.False(t, sresp.Schema.ValidateImplementation(ctx).HasError())

	objType, ok := sresp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	values := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}
	values["project_id"] = tftypes.NewValue(tftypes.String, "proj")
	values["run_id"] = tftypes.NewValue(tftypes.String, "10")
	values["result_id"] = tftypes.NewValue(tftypes.String, "7")
	raw := tftypes.NewValue(objType, values)

	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: sresp.Schema, Raw: raw}}
	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sresp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	return req, resp
}

func TestUnitTestResultDetail_Read_setsDetailAttributes(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testClient := azdosdkmocks.NewMockTestClient(ctrl)
	clients := &client.AggregatedClient{TestClient: testClient, Ctx: context.Background()}
	ds := &TestResultDataSource{client: clients}

	projectID, runID, resultID := "proj", 10, 7
	details := test.ResultDetails("iterations,workItems")
	testClient.EXPECT().
		GetTestResultById(clients.Ctx, test.GetTestResultByIdArgs{
			Project: &projectID, RunId: &runID, TestCaseResultId: &resultID, DetailsToInclude: &details,
		}).
		Return(testResultDetailFullResult(), nil).
		Times(1)

	req, resp := testResultDetailReadConfig(t, ds)
	ds.Read(context.Background(), req, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model testResultDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "7", model.ID.ValueString())
	assert.Equal(t, "agent-1", model.ComputerName.ValueString())
	assert.Equal(t, 2, len(model.AssociatedBugs.Elements()))
	assert.Equal(t, 1, len(model.IterationDetails.Elements()))
}

func TestUnitTestResultDetail_Read_serviceErrorIsReturned(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	testClient := azdosdkmocks.NewMockTestClient(ctrl)
	clients := &client.AggregatedClient{TestClient: testClient, Ctx: context.Background()}
	ds := &TestResultDataSource{client: clients}

	testClient.EXPECT().GetTestResultById(gomock.Any(), gomock.Any()).
		Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("boom")}).
		Times(1)

	req, resp := testResultDetailReadConfig(t, ds)
	ds.Read(context.Background(), req, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Error reading test result")
}
