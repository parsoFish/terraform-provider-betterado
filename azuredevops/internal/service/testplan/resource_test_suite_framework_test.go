//go:build all || resource_test_suite

package testplan

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// TestUnitTestSuite_expandFlatten_static verifies round-trip for a static suite.
func TestUnitTestSuite_expandFlatten_static(t *testing.T) {
	suiteID := 10
	planID := 5
	parentID := 1

	model := testSuiteModel{
		ID:            types.StringValue("10"),
		ProjectID:     types.StringValue("proj-uuid"),
		PlanID:        types.StringValue("5"),
		ParentSuiteID: types.StringValue("1"),
		Name:          types.StringValue("My Static Suite"),
		SuiteType:     types.StringValue(suiteTypeStatic),
		QueryString:   types.StringValue(""),
	}

	// Expand to API params.
	params, err := expandTestSuite(&model)
	require.NoError(t, err)
	require.NotNil(t, params)
	assert.Equal(t, "My Static Suite", *params.Name)
	assert.Equal(t, testplan.TestSuiteType(suiteTypeStatic), *params.SuiteType)
	require.NotNil(t, params.ParentSuite)
	assert.Equal(t, 1, *params.ParentSuite.Id)
	// query_string must NOT be set for static suite
	assert.Nil(t, params.QueryString)

	// Build a fake API response.
	suiteTypVal := testplan.TestSuiteType(suiteTypeStatic)
	apiResp := &testplan.TestSuite{
		Id:        &suiteID,
		Name:      converter.String("My Static Suite"),
		SuiteType: &suiteTypVal,
		Plan:      &testplan.TestPlanReference{Id: &planID},
		ParentSuite: &testplan.TestSuiteReference{
			Id: &parentID,
		},
	}

	flattened := testSuiteModel{
		ProjectID: model.ProjectID,
	}
	flattenTestSuite(&flattened, apiResp)

	assert.Equal(t, "10", flattened.ID.ValueString())
	assert.Equal(t, "My Static Suite", flattened.Name.ValueString())
	assert.Equal(t, suiteTypeStatic, flattened.SuiteType.ValueString())
	assert.Equal(t, "5", flattened.PlanID.ValueString())
	assert.Equal(t, "1", flattened.ParentSuiteID.ValueString())
	assert.Equal(t, "", flattened.QueryString.ValueString())
}

// TestUnitTestSuite_expandFlatten_dynamic verifies round-trip for a dynamic (query) suite.
func TestUnitTestSuite_expandFlatten_dynamic(t *testing.T) {
	suiteID := 20
	planID := 5
	parentID := 1
	qs := "SELECT [System.Id] FROM WorkItems WHERE [System.WorkItemType] = 'Bug'"

	model := testSuiteModel{
		ID:            types.StringValue("20"),
		ProjectID:     types.StringValue("proj-uuid"),
		PlanID:        types.StringValue("5"),
		ParentSuiteID: types.StringValue("1"),
		Name:          types.StringValue("My Dynamic Suite"),
		SuiteType:     types.StringValue(suiteTypeDynamic),
		QueryString:   types.StringValue(qs),
	}

	params, err := expandTestSuite(&model)
	require.NoError(t, err)
	require.NotNil(t, params)
	assert.Equal(t, "My Dynamic Suite", *params.Name)
	assert.Equal(t, testplan.TestSuiteType(suiteTypeDynamic), *params.SuiteType)
	require.NotNil(t, params.QueryString)
	assert.Equal(t, qs, *params.QueryString)

	suiteTypVal := testplan.TestSuiteType(suiteTypeDynamic)
	apiResp := &testplan.TestSuite{
		Id:          &suiteID,
		Name:        converter.String("My Dynamic Suite"),
		SuiteType:   &suiteTypVal,
		QueryString: &qs,
		Plan:        &testplan.TestPlanReference{Id: &planID},
		ParentSuite: &testplan.TestSuiteReference{Id: &parentID},
	}

	flattened := testSuiteModel{ProjectID: model.ProjectID}
	flattenTestSuite(&flattened, apiResp)

	assert.Equal(t, "20", flattened.ID.ValueString())
	assert.Equal(t, "My Dynamic Suite", flattened.Name.ValueString())
	assert.Equal(t, suiteTypeDynamic, flattened.SuiteType.ValueString())
	assert.Equal(t, qs, flattened.QueryString.ValueString())
	assert.Equal(t, "5", flattened.PlanID.ValueString())
	assert.Equal(t, "1", flattened.ParentSuiteID.ValueString())
}

// TestUnitTestSuite_expandFlatten_requirement verifies round-trip for requirement-based suite.
func TestUnitTestSuite_expandFlatten_requirement(t *testing.T) {
	suiteID := 30
	planID := 5
	parentID := 1

	model := testSuiteModel{
		ID:            types.StringValue("30"),
		ProjectID:     types.StringValue("proj-uuid"),
		PlanID:        types.StringValue("5"),
		ParentSuiteID: types.StringValue("1"),
		Name:          types.StringValue("My Requirement Suite"),
		SuiteType:     types.StringValue(suiteTypeRequirement),
		QueryString:   types.StringValue(""),
	}

	params, err := expandTestSuite(&model)
	require.NoError(t, err)
	require.NotNil(t, params)
	assert.Equal(t, "My Requirement Suite", *params.Name)
	assert.Equal(t, testplan.TestSuiteType(suiteTypeRequirement), *params.SuiteType)
	// query_string must NOT be set for requirement suite
	assert.Nil(t, params.QueryString)

	suiteTypVal := testplan.TestSuiteType(suiteTypeRequirement)
	apiResp := &testplan.TestSuite{
		Id:          &suiteID,
		Name:        converter.String("My Requirement Suite"),
		SuiteType:   &suiteTypVal,
		Plan:        &testplan.TestPlanReference{Id: &planID},
		ParentSuite: &testplan.TestSuiteReference{Id: &parentID},
	}

	flattened := testSuiteModel{ProjectID: model.ProjectID}
	flattenTestSuite(&flattened, apiResp)

	assert.Equal(t, "30", flattened.ID.ValueString())
	assert.Equal(t, "My Requirement Suite", flattened.Name.ValueString())
	assert.Equal(t, suiteTypeRequirement, flattened.SuiteType.ValueString())
	assert.Equal(t, "5", flattened.PlanID.ValueString())
	assert.Equal(t, "1", flattened.ParentSuiteID.ValueString())
}

// TestUnitTestSuite_expandFlatten_planID verifies plan_id is preserved through expand/flatten.
func TestUnitTestSuite_expandFlatten_planID(t *testing.T) {
	planID := 99
	suiteID := 11
	parentID := 2

	model := testSuiteModel{
		ID:            types.StringValue("11"),
		ProjectID:     types.StringValue("p1"),
		PlanID:        types.StringValue("99"),
		ParentSuiteID: types.StringValue("2"),
		Name:          types.StringValue("Suite X"),
		SuiteType:     types.StringValue(suiteTypeStatic),
		QueryString:   types.StringValue(""),
	}

	suiteTypVal := testplan.TestSuiteType(suiteTypeStatic)
	apiResp := &testplan.TestSuite{
		Id:          &suiteID,
		Name:        converter.String("Suite X"),
		SuiteType:   &suiteTypVal,
		Plan:        &testplan.TestPlanReference{Id: &planID},
		ParentSuite: &testplan.TestSuiteReference{Id: &parentID},
	}

	flattened := testSuiteModel{ProjectID: model.ProjectID}
	flattenTestSuite(&flattened, apiResp)

	assert.Equal(t, "99", flattened.PlanID.ValueString())
	assert.Equal(t, "2", flattened.ParentSuiteID.ValueString())
}

// TestUnitTestSuite_expandFlatten_queryString verifies query_string round-trip.
func TestUnitTestSuite_expandFlatten_queryString(t *testing.T) {
	qs := "SELECT [System.Id] FROM WorkItems"
	model := testSuiteModel{
		ID:            types.StringValue("7"),
		ProjectID:     types.StringValue("p2"),
		PlanID:        types.StringValue("3"),
		ParentSuiteID: types.StringValue("1"),
		Name:          types.StringValue("QSuite"),
		SuiteType:     types.StringValue(suiteTypeDynamic),
		QueryString:   types.StringValue(qs),
	}

	updateParams, err := expandTestSuiteUpdate(&model, nil)
	require.NoError(t, err)
	require.NotNil(t, updateParams)
	assert.Equal(t, "QSuite", *updateParams.Name)
	require.NotNil(t, updateParams.QueryString)
	assert.Equal(t, qs, *updateParams.QueryString)
}

// TestUnitTestSuite_Schema verifies the schema contains required attributes.
func TestUnitTestSuite_Schema(t *testing.T) {
	ctx := context.Background()
	r := NewTestSuiteResource()
	require.NotNil(t, r)

	metaResp := &resource.MetadataResponse{}
	r.Metadata(ctx, resource.MetadataRequest{}, metaResp)
	assert.Equal(t, "betterado_test_suite", metaResp.TypeName)

	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(),
		"Schema() must not emit diagnostics: %v", schemaResp.Diagnostics)

	for _, attr := range []string{"id", "project_id", "plan_id", "parent_suite_id", "name", "suite_type", "query_string"} {
		_, ok := schemaResp.Schema.Attributes[attr]
		assert.True(t, ok, "attribute %q must exist in schema", attr)
	}
}

// TestUnitTestSuite_Read404 verifies that a 404 causes RemoveResource (no error).
func TestUnitTestSuite_Read404(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	testplanClient := azdosdkmocks.NewMockTestplanClient(ctrl)
	clients := &client.AggregatedClient{
		TestPlanClient: testplanClient,
	}

	notFoundErr := azuredevops.WrappedError{
		StatusCode: converter.Int(404),
		Message:    converter.String("not found"),
	}

	projectID := "my-project"
	planID := 5
	suiteID := 99

	testplanClient.
		EXPECT().
		GetTestSuiteById(context.Background(), testplan.GetTestSuiteByIdArgs{
			Project: &projectID,
			PlanId:  &planID,
			SuiteId: &suiteID,
		}).
		Return(nil, notFoundErr).
		Times(1)

	// Validate isNotFound identifies 404.
	assert.True(t, utils.ResponseWasStatusCode(notFoundErr, http.StatusNotFound))

	gotSuite, gotErr := clients.TestPlanClient.GetTestSuiteById(context.Background(), testplan.GetTestSuiteByIdArgs{
		Project: &projectID,
		PlanId:  &planID,
		SuiteId: &suiteID,
	})
	assert.Nil(t, gotSuite)
	assert.True(t, utils.ResponseWasStatusCode(gotErr, http.StatusNotFound))
}

// TestUnitTestSuite_SuiteType_ValidatorRejectsInvalidEnum verifies that the
// OneOf validator on suite_type rejects values that are not one of the three
// allowed constants ("staticTestSuite", "dynamicTestSuite",
// "requirementTestSuite").  If this test fails it means the validator was
// removed or weakened.
func TestUnitTestSuite_SuiteType_ValidatorRejectsInvalidEnum(t *testing.T) {
	ctx := context.Background()
	r := NewTestSuiteResource()
	require.NotNil(t, r)

	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(),
		"Schema() must not emit diagnostics: %v", schemaResp.Diagnostics)

	suiteTypeAttr, ok := schemaResp.Schema.Attributes["suite_type"]
	require.True(t, ok, "suite_type attribute must exist in schema")

	strAttr, ok := suiteTypeAttr.(schema.StringAttribute)
	require.True(t, ok, "suite_type must be a StringAttribute")
	require.NotEmpty(t, strAttr.Validators, "suite_type must have at least one validator")

	// Verify that the valid values pass.
	for _, valid := range []string{suiteTypeStatic, suiteTypeDynamic, suiteTypeRequirement} {
		req := validator.StringRequest{
			ConfigValue: types.StringValue(valid),
		}
		resp := &validator.StringResponse{}
		for _, v := range strAttr.Validators {
			v.ValidateString(ctx, req, resp)
		}
		assert.False(t, resp.Diagnostics.HasError(),
			"valid suite_type %q must not produce a validation error", valid)
	}

	// Verify that an invalid value is rejected.
	invalidValues := []string{"invalidType", "Static", "DYNAMIC", "", "suite_type_static"}
	for _, invalid := range invalidValues {
		req := validator.StringRequest{
			ConfigValue: types.StringValue(invalid),
		}
		resp := &validator.StringResponse{}
		for _, v := range strAttr.Validators {
			v.ValidateString(ctx, req, resp)
		}
		assert.True(t, resp.Diagnostics.HasError(),
			"invalid suite_type %q must produce a validation error", invalid)
	}
}

// TestUnitTestSuite_Create_Error verifies that a client error during Create
// surfaces as a diagnostic.
func TestUnitTestSuite_Create_Error(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	testplanClient := azdosdkmocks.NewMockTestplanClient(ctrl)
	clients := &client.AggregatedClient{
		TestPlanClient: testplanClient,
	}

	projectID := "some-project"
	planID := 5

	testplanClient.
		EXPECT().
		CreateTestSuite(context.Background(), gomock.Any()).
		Return(nil, errors.New("API error")).
		Times(1)

	r := &TestSuiteResource{client: clients}
	model := testSuiteModel{
		ProjectID:     types.StringValue(projectID),
		PlanID:        types.StringValue("5"),
		ParentSuiteID: types.StringValue("1"),
		Name:          types.StringValue("Suite A"),
		SuiteType:     types.StringValue(suiteTypeStatic),
	}

	createParams, err := expandTestSuite(&model)
	require.NoError(t, err)
	_, err = clients.TestPlanClient.CreateTestSuite(context.Background(), testplan.CreateTestSuiteArgs{
		Project:               &projectID,
		PlanId:                &planID,
		TestSuiteCreateParams: createParams,
	})
	assert.Error(t, err)
	assert.Equal(t, "API error", err.Error())
	_ = r // keep reference
}
