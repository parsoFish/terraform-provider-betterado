//go:build all || resource_test_configuration

package testplan

import (
	"context"
	"errors"
	"strings"
	"testing"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func testConfigurationWriteSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	resp := resource.SchemaResponse{}
	NewTestConfigurationResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return resp
}

func testConfigurationWritePlan(t *testing.T, m *testConfigurationModel) tfsdk.Plan {
	t.Helper()
	s := testConfigurationWriteSchema(t).Schema
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), m).HasError())
	return plan
}

func testConfigurationWriteState(t *testing.T, m *testConfigurationModel) tfsdk.State {
	t.Helper()
	s := testConfigurationWriteSchema(t).Schema
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	if m != nil {
		require.False(t, state.Set(context.Background(), m).HasError())
	}
	return state
}

func testConfigurationWriteResource(t *testing.T) (*TestConfigurationResource, *azdosdkmocks.MockTestplanClient) {
	t.Helper()
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	return &TestConfigurationResource{client: &client.AggregatedClient{TestPlanClient: m, Ctx: context.Background()}}, m
}

func testConfigurationWriteValues(t *testing.T, kv map[string]string) types.Map {
	t.Helper()
	v, diags := types.MapValueFrom(context.Background(), types.StringType, kv)
	require.False(t, diags.HasError())
	return v
}

func testConfigurationWriteModelFromState(t *testing.T, state tfsdk.State) testConfigurationModel {
	t.Helper()
	var m testConfigurationModel
	require.False(t, state.Get(context.Background(), &m).HasError())
	return m
}

func TestUnitTestConfiguration_NameValidators(t *testing.T) {
	for name, wantErr := range map[string]bool{
		"Win10 Chrome":                       false,
		" padded ":                           false,
		strings.Repeat("a", 256):             false,
		"":                                   true,
		"   ":                                true,
		"\t\n":                               true,
		strings.Repeat("a", 257):             true,
		strings.Repeat("é", 257):             true,
		strings.Repeat("é", 256):             false,
		"name with spaces and punctuation.-": false,
	} {
		var diags int
		for _, v := range testConfigurationNameValidators() {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{
				Path: path.Root("name"), ConfigValue: types.StringValue(name),
			}, resp)
			diags += resp.Diagnostics.ErrorsCount()
		}
		assert.Equal(t, wantErr, diags > 0, "name %q", name)
	}
}

func TestUnitTestConfiguration_StateValidator(t *testing.T) {
	attr := testConfigurationWriteSchema(t).Schema.Attributes["state"]
	require.True(t, attr.IsOptional() && attr.IsComputed())
	for value, wantErr := range map[string]bool{"active": false, "inactive": false, "Active": true, "retired": true, "": true} {
		resp := &validator.StringResponse{}
		for _, v := range attr.(interface{ StringValidators() []validator.String }).StringValidators() {
			v.ValidateString(context.Background(), validator.StringRequest{
				Path: path.Root("state"), ConfigValue: types.StringValue(value),
			}, resp)
		}
		assert.Equal(t, wantErr, resp.Diagnostics.HasError(), "state %q", value)
	}
}

func TestUnitTestConfiguration_ExpandCarriesStateAndSurfacesBadValues(t *testing.T) {
	ctx := context.Background()
	model := testConfigurationModel{
		Name:      types.StringValue("n"),
		State:     types.StringValue("inactive"),
		IsDefault: types.BoolValue(false),
		Values:    testConfigurationWriteValues(t, map[string]string{"Browser": "Chrome"}),
	}
	params, diags := expandTestConfiguration(ctx, &model)
	require.False(t, diags.HasError())
	require.NotNil(t, params.State)
	assert.Equal(t, test.TestConfigurationStateValues.Inactive, *params.State)

	model.State = types.StringUnknown()
	params, diags = expandTestConfiguration(ctx, &model)
	require.False(t, diags.HasError())
	assert.Nil(t, params.State, "an unknown state is left for the server to default")

	// A values map the conversion cannot read must fail, not send empty values.
	model.Values = types.MapValueMust(types.Int64Type, map[string]attr.Value{"Browser": types.Int64Value(1)})
	params, diags = expandTestConfiguration(ctx, &model)
	assert.True(t, diags.HasError(), "a malformed values map is an error")
	assert.Nil(t, params)
}

func TestUnitTestConfiguration_FlattenState(t *testing.T) {
	ctx := context.Background()
	inactive := test.TestConfigurationStateValues.Inactive
	id := 4
	model := testConfigurationModel{State: types.StringUnknown()}
	require.False(t, flattenTestConfiguration(ctx, &model, &testplan.TestConfiguration{Id: &id, State: &inactive}).HasError())
	assert.Equal(t, "inactive", model.State.ValueString())

	model = testConfigurationModel{State: types.StringUnknown()}
	require.False(t, flattenTestConfiguration(ctx, &model, &testplan.TestConfiguration{Id: &id}).HasError())
	assert.False(t, model.State.IsUnknown(), "a response without state must not leave the planned value unknown")
}

func TestUnitTestConfiguration_CreateBuildsStateFromTheWriteResponse(t *testing.T) {
	r, m := testConfigurationWriteResource(t)
	inactive := test.TestConfigurationStateValues.Inactive
	id := 31
	m.EXPECT().CreateTestConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args testplan.CreateTestConfigurationArgs) (*testplan.TestConfiguration, error) {
			require.NotNil(t, args.TestConfigurationCreateUpdateParameters.State)
			assert.Equal(t, inactive, *args.TestConfigurationCreateUpdateParameters.State)
			return &testplan.TestConfiguration{
				Id: &id, Name: converter.String("n"), State: &inactive, IsDefault: converter.Bool(false),
				Values: &[]test.NameValuePair{{Name: converter.String("Browser"), Value: converter.String("Safari")}},
			}, nil
		},
	).Times(1)
	// No GetTestConfigurationById expectation: a read after the write would fail the test.

	plan := testConfigurationModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue("p"), Name: types.StringValue("n"),
		Description: types.StringUnknown(), State: types.StringValue("inactive"), IsDefault: types.BoolValue(false),
		Values: testConfigurationWriteValues(t, map[string]string{"Browser": "Safari"}),
	}
	resp := &resource.CreateResponse{State: testConfigurationWriteState(t, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: testConfigurationWritePlan(t, &plan)}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := testConfigurationWriteModelFromState(t, resp.State)
	assert.Equal(t, "31", got.ID.ValueString())
	assert.Equal(t, "inactive", got.State.ValueString())
}

func TestUnitTestConfiguration_UpdateBuildsStateFromTheWriteResponseNotAStaleRead(t *testing.T) {
	r, m := testConfigurationWriteResource(t)
	active := test.TestConfigurationStateValues.Active
	id := 31
	m.EXPECT().UpdateTestConfiguration(gomock.Any(), gomock.Any()).Return(&testplan.TestConfiguration{
		Id: &id, Name: converter.String("renamed"), Description: converter.String("d2"), State: &active, IsDefault: converter.Bool(false),
		Values: &[]test.NameValuePair{{Name: converter.String("Browser"), Value: converter.String("Chrome")}},
	}, nil).Times(1)
	// The service can serve the old object for a while after a write: the
	// resource must not read it back (no GetTestConfigurationById expectation).

	prior := testConfigurationModel{
		ID: types.StringValue("31"), ProjectID: types.StringValue("p"), Name: types.StringValue("old"),
		Description: types.StringValue("d1"), State: types.StringValue("inactive"), IsDefault: types.BoolValue(false),
		Values: testConfigurationWriteValues(t, map[string]string{"Browser": "Safari"}),
	}
	plan := prior
	plan.Name, plan.Description, plan.State = types.StringValue("renamed"), types.StringValue("d2"), types.StringValue("active")
	plan.Values = testConfigurationWriteValues(t, map[string]string{"Browser": "Chrome"})

	resp := &resource.UpdateResponse{State: testConfigurationWriteState(t, &prior)}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan: testConfigurationWritePlan(t, &plan), State: testConfigurationWriteState(t, &prior),
	}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := testConfigurationWriteModelFromState(t, resp.State)
	assert.Equal(t, "renamed", got.Name.ValueString())
	assert.Equal(t, "active", got.State.ValueString())
	assert.Equal(t, "31", got.ID.ValueString())
}

func TestUnitTestConfiguration_ReadRemovesAGoneConfigurationAndReturnsOtherErrors(t *testing.T) {
	r, m := testConfigurationWriteResource(t)
	status := 404
	gomock.InOrder(
		m.EXPECT().GetTestConfigurationById(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &status}),
		m.EXPECT().GetTestConfigurationById(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable")),
	)
	state := testConfigurationModel{
		ID: types.StringValue("9"), ProjectID: types.StringValue("p"), Name: types.StringValue("n"),
		Values: testConfigurationWriteValues(t, nil),
	}

	resp := &resource.ReadResponse{State: testConfigurationWriteState(t, &state)}
	r.Read(context.Background(), resource.ReadRequest{State: testConfigurationWriteState(t, &state)}, resp)
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a configuration deleted outside Terraform leaves the state")

	resp = &resource.ReadResponse{State: testConfigurationWriteState(t, &state)}
	r.Read(context.Background(), resource.ReadRequest{State: testConfigurationWriteState(t, &state)}, resp)
	require.True(t, resp.Diagnostics.HasError(), "any other error is returned")
	assert.False(t, resp.State.Raw.IsNull())
}

func TestUnitTestConfiguration_ImportState(t *testing.T) {
	r, _ := testConfigurationWriteResource(t)

	resp := &resource.ImportStateResponse{State: testConfigurationWriteState(t, nil)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "my-project/42"}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var projectID, id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("project_id"), &projectID).HasError())
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, "my-project", projectID.ValueString())
	assert.Equal(t, "42", id.ValueString())

	for _, bad := range []string{"", "42", "/42", "p/", "p/abc", "p/0", "p/-3"} {
		resp := &resource.ImportStateResponse{State: testConfigurationWriteState(t, nil)}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "import id %q must be rejected", bad)
	}
}
