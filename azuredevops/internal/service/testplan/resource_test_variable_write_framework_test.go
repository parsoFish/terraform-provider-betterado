//go:build all || resource_test_variable

package testplan

import (
	"context"
	"errors"
	"strings"
	"testing"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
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

func testVariableWriteSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	resp := resource.SchemaResponse{}
	NewTestVariableResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return resp
}

func testVariableWritePlan(t *testing.T, m *testVariableModel) tfsdk.Plan {
	t.Helper()
	s := testVariableWriteSchema(t).Schema
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), m).HasError())
	return plan
}

func testVariableWriteState(t *testing.T, m *testVariableModel) tfsdk.State {
	t.Helper()
	s := testVariableWriteSchema(t).Schema
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	if m != nil {
		require.False(t, state.Set(context.Background(), m).HasError())
	}
	return state
}

func testVariableWriteResource(t *testing.T) (*TestVariableResource, *azdosdkmocks.MockTestplanClient) {
	t.Helper()
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	return &TestVariableResource{client: &client.AggregatedClient{TestPlanClient: m, Ctx: context.Background()}}, m
}

func testVariableWriteList(t *testing.T, values ...string) types.List {
	t.Helper()
	if values == nil {
		values = []string{} // an empty list, not a null one
	}
	l, diags := types.ListValueFrom(context.Background(), types.StringType, values)
	require.False(t, diags.HasError())
	return l
}

func testVariableWriteStrings(t *testing.T, l types.List) []string {
	t.Helper()
	var out []string
	require.False(t, l.ElementsAs(context.Background(), &out, false).HasError())
	return out
}

func testVariableWriteModelFromState(t *testing.T, state tfsdk.State) testVariableModel {
	t.Helper()
	var m testVariableModel
	require.False(t, state.Get(context.Background(), &m).HasError())
	return m
}

func TestUnitTestVariable_NameValidators(t *testing.T) {
	for name, wantErr := range map[string]bool{
		"Operating System":       false,
		" padded ":               false,
		strings.Repeat("a", 256): false,
		"":                       true,
		"   ":                    true,
		"\t\n":                   true,
		strings.Repeat("a", 257): true,
		strings.Repeat("é", 257): true,
		strings.Repeat("é", 256): false,
	} {
		var diags int
		for _, v := range testVariableNameValidators() {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{
				Path: path.Root("name"), ConfigValue: types.StringValue(name),
			}, resp)
			diags += resp.Diagnostics.ErrorsCount()
		}
		assert.Equal(t, wantErr, diags > 0, "name %q", name)
	}
}

func TestUnitTestVariable_AllowedValuesValidators(t *testing.T) {
	validate := func(l types.List) bool {
		failed := false
		for _, v := range testVariableAllowedValuesValidators() {
			resp := &validator.ListResponse{}
			v.ValidateList(context.Background(), validator.ListRequest{Path: path.Root("allowed_values"), ConfigValue: l}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}
	for name, tc := range map[string]struct {
		values  []string
		wantErr bool
	}{
		"distinct":                     {[]string{"Chrome", "Safari"}, false},
		"unsorted":                     {[]string{"zeta", "alpha", "Mid"}, false},
		"empty list":                   {[]string{}, false},
		"empty value is accepted":      {[]string{"a", ""}, false},
		"blank value is accepted":      {[]string{"a", "  "}, false},
		"exact duplicate":              {[]string{"a", "b", "a"}, true},
		"duplicate differing in case":  {[]string{"a", "A"}, true},
		"256 characters":               {[]string{strings.Repeat("v", 256)}, false},
		"257 characters":               {[]string{strings.Repeat("v", 257)}, true},
		"256 multibyte characters":     {[]string{strings.Repeat("é", 256)}, false},
		"two distinct 256 char values": {[]string{strings.Repeat("v", 256), strings.Repeat("w", 256)}, false},
	} {
		assert.Equal(t, tc.wantErr, validate(testVariableWriteList(t, tc.values...)), name)
	}

	assert.False(t, validate(types.ListNull(types.StringType)), "null is not validated")
	assert.False(t, validate(types.ListUnknown(types.StringType)), "unknown is not validated")
	assert.False(t, validate(types.ListValueMust(types.StringType, []attr.Value{types.StringUnknown(), types.StringValue("a")})),
		"an unknown element cannot be judged yet")
}

func TestUnitTestVariable_ExpandSurfacesAnUnreadableValueList(t *testing.T) {
	ctx := context.Background()
	model := testVariableModel{
		Name:          types.StringValue("n"),
		Description:   types.StringNull(),
		AllowedValues: testVariableWriteList(t, "a", "b"),
	}
	params, diags := expandTestVariable(ctx, &model)
	require.False(t, diags.HasError())
	require.NotNil(t, params.Values)
	assert.Equal(t, []string{"a", "b"}, *params.Values)

	// A null element cannot become a string: that is an error, not an empty list sent to the API.
	model.AllowedValues = types.ListValueMust(types.StringType, []attr.Value{types.StringValue("a"), types.StringNull()})
	params, diags = expandTestVariable(ctx, &model)
	assert.True(t, diags.HasError(), "an unreadable allowed_values list is an error")
	assert.Nil(t, params)

	// An explicitly empty list is still sent as an empty list (it clears the values).
	model.AllowedValues = testVariableWriteList(t)
	params, diags = expandTestVariable(ctx, &model)
	require.False(t, diags.HasError())
	require.NotNil(t, params.Values)
	assert.Empty(t, *params.Values)

	// Unknown (not configured) leaves the values to the server.
	model.AllowedValues = types.ListUnknown(types.StringType)
	params, diags = expandTestVariable(ctx, &model)
	require.False(t, diags.HasError())
	assert.Nil(t, params.Values)
}

func TestUnitTestVariable_FlattenKeepsTheModelOrderOfTheSameValues(t *testing.T) {
	ctx := context.Background()
	id := 5
	api := &testplan.TestVariable{Id: &id, Name: converter.String("n"), Values: &[]string{"alpha", "Mid", "zeta"}}

	for name, tc := range map[string]struct {
		before types.List
		want   []string
	}{
		"same values, other order keep the model order": {testVariableWriteList(t, "zeta", "alpha", "Mid"), []string{"zeta", "alpha", "Mid"}},
		"different values take the service's":           {testVariableWriteList(t, "zeta", "alpha"), []string{"alpha", "Mid", "zeta"}},
		"same length, different value":                  {testVariableWriteList(t, "zeta", "alpha", "other"), []string{"alpha", "Mid", "zeta"}},
		"null takes the service's":                      {types.ListNull(types.StringType), []string{"alpha", "Mid", "zeta"}},
		"unknown takes the service's":                   {types.ListUnknown(types.StringType), []string{"alpha", "Mid", "zeta"}},
	} {
		model := testVariableModel{AllowedValues: tc.before}
		require.False(t, flattenTestVariable(ctx, &model, api).HasError(), name)
		assert.Equal(t, tc.want, testVariableWriteStrings(t, model.AllowedValues), name)
	}

	model := testVariableModel{AllowedValues: testVariableWriteList(t, "a")}
	require.False(t, flattenTestVariable(ctx, &model, &testplan.TestVariable{Id: &id}).HasError())
	assert.Empty(t, testVariableWriteStrings(t, model.AllowedValues))
	assert.False(t, model.AllowedValues.IsNull(), "a variable without values has an empty list, not null")
}

func TestUnitTestVariable_CreateKeepsConfiguredOrderWhenTheServiceSorts(t *testing.T) {
	r, m := testVariableWriteResource(t)
	id := 31
	m.EXPECT().CreateTestVariable(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args testplan.CreateTestVariableArgs) (*testplan.TestVariable, error) {
			assert.Equal(t, []string{"zeta", "alpha", "Mid"}, *args.TestVariableCreateUpdateParameters.Values)
			// The service stores the values as a set and returns them sorted.
			return &testplan.TestVariable{Id: &id, Name: converter.String("n"), Values: &[]string{"alpha", "Mid", "zeta"}}, nil
		},
	).Times(1)
	// No GetTestVariableById expectation: a read after the write would fail the test.

	plan := testVariableModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue("p"), Name: types.StringValue("n"),
		Description: types.StringUnknown(), AllowedValues: testVariableWriteList(t, "zeta", "alpha", "Mid"),
	}
	resp := &resource.CreateResponse{State: testVariableWriteState(t, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: testVariableWritePlan(t, &plan)}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := testVariableWriteModelFromState(t, resp.State)
	assert.Equal(t, "31", got.ID.ValueString())
	assert.Equal(t, []string{"zeta", "alpha", "Mid"}, testVariableWriteStrings(t, got.AllowedValues),
		"the planned order must survive the service's sort, or Terraform reports an inconsistent result")
}

func TestUnitTestVariable_CreateWithoutValuesTakesTheServicesValues(t *testing.T) {
	r, m := testVariableWriteResource(t)
	id := 32
	m.EXPECT().CreateTestVariable(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args testplan.CreateTestVariableArgs) (*testplan.TestVariable, error) {
			assert.Nil(t, args.TestVariableCreateUpdateParameters.Values)
			return &testplan.TestVariable{Id: &id, Name: converter.String("n"), Values: &[]string{}}, nil
		},
	)
	plan := testVariableModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue("p"), Name: types.StringValue("n"),
		Description: types.StringUnknown(), AllowedValues: types.ListUnknown(types.StringType),
	}
	resp := &resource.CreateResponse{State: testVariableWriteState(t, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: testVariableWritePlan(t, &plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, testVariableWriteStrings(t, testVariableWriteModelFromState(t, resp.State).AllowedValues))
}

func TestUnitTestVariable_CreateReturnsServiceErrors(t *testing.T) {
	r, m := testVariableWriteResource(t)
	m.EXPECT().CreateTestVariable(gomock.Any(), gomock.Any()).Return(nil, errors.New("Property 'Name' cannot be empty."))
	plan := testVariableModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue("p"), Name: types.StringValue("n"),
		Description: types.StringUnknown(), AllowedValues: types.ListUnknown(types.StringType),
	}
	resp := &resource.CreateResponse{State: testVariableWriteState(t, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: testVariableWritePlan(t, &plan)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a failed create leaves no state")
}

func TestUnitTestVariable_UpdateBuildsStateFromTheWriteResponseNotAStaleRead(t *testing.T) {
	r, m := testVariableWriteResource(t)
	id := 31
	m.EXPECT().UpdateTestVariable(gomock.Any(), gomock.Any()).Return(&testplan.TestVariable{
		Id: &id, Name: converter.String("renamed"), Description: converter.String("d2"), Values: &[]string{"b", "c"},
	}, nil).Times(1)
	// The service can serve the old object for a while after a write: the
	// resource must not read it back (no GetTestVariableById expectation).

	prior := testVariableModel{
		ID: types.StringValue("31"), ProjectID: types.StringValue("p"), Name: types.StringValue("old"),
		Description: types.StringValue("d1"), AllowedValues: testVariableWriteList(t, "a", "b"),
	}
	plan := prior
	plan.Name, plan.Description = types.StringValue("renamed"), types.StringValue("d2")
	plan.AllowedValues = testVariableWriteList(t, "c", "b")

	resp := &resource.UpdateResponse{State: testVariableWriteState(t, &prior)}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan: testVariableWritePlan(t, &plan), State: testVariableWriteState(t, &prior),
	}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := testVariableWriteModelFromState(t, resp.State)
	assert.Equal(t, "renamed", got.Name.ValueString())
	assert.Equal(t, "31", got.ID.ValueString())
	assert.Equal(t, []string{"c", "b"}, testVariableWriteStrings(t, got.AllowedValues))
}

func TestUnitTestVariable_ReadKeepsStateOrderAndRemovesAGoneVariable(t *testing.T) {
	r, m := testVariableWriteResource(t)
	status := 404
	id := 9
	gomock.InOrder(
		m.EXPECT().GetTestVariableById(gomock.Any(), gomock.Any()).Return(
			&testplan.TestVariable{Id: &id, Name: converter.String("n"), Values: &[]string{"alpha", "Mid", "zeta"}}, nil,
		),
		m.EXPECT().GetTestVariableById(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &status}),
		m.EXPECT().GetTestVariableById(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable")),
	)
	state := testVariableModel{
		ID: types.StringValue("9"), ProjectID: types.StringValue("p"), Name: types.StringValue("n"),
		Description: types.StringValue(""), AllowedValues: testVariableWriteList(t, "zeta", "alpha", "Mid"),
	}

	resp := &resource.ReadResponse{State: testVariableWriteState(t, &state)}
	r.Read(context.Background(), resource.ReadRequest{State: testVariableWriteState(t, &state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"zeta", "alpha", "Mid"}, testVariableWriteStrings(t, testVariableWriteModelFromState(t, resp.State).AllowedValues),
		"a refresh must not turn the configured order into a diff")

	resp = &resource.ReadResponse{State: testVariableWriteState(t, &state)}
	r.Read(context.Background(), resource.ReadRequest{State: testVariableWriteState(t, &state)}, resp)
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a variable deleted outside Terraform leaves the state")

	resp = &resource.ReadResponse{State: testVariableWriteState(t, &state)}
	r.Read(context.Background(), resource.ReadRequest{State: testVariableWriteState(t, &state)}, resp)
	require.True(t, resp.Diagnostics.HasError(), "any other error is returned")
	assert.False(t, resp.State.Raw.IsNull())
}

func TestUnitTestVariable_ImportState(t *testing.T) {
	r, _ := testVariableWriteResource(t)

	resp := &resource.ImportStateResponse{State: testVariableWriteState(t, nil)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "my-project/42"}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var projectID, id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("project_id"), &projectID).HasError())
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, "my-project", projectID.ValueString())
	assert.Equal(t, "42", id.ValueString())

	for _, bad := range []string{"", "42", "/42", "p/", "p/abc", "p/0", "p/-3"} {
		resp := &resource.ImportStateResponse{State: testVariableWriteState(t, nil)}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "import id %q must be rejected", bad)
	}
}
