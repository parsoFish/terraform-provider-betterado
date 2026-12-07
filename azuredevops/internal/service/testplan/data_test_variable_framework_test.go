//go:build all || data_test_variable

package testplan

import (
	"context"
	"errors"
	"testing"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func testVariableDataSchema(t *testing.T) datasource.SchemaResponse {
	t.Helper()
	resp := datasource.SchemaResponse{}
	NewTestVariableDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func testVariableDataRead(t *testing.T, m *azdosdkmocks.MockTestplanClient, in testVariableDataModel) (*datasource.ReadResponse, testVariableDataModel) {
	t.Helper()
	ctx := context.Background()
	s := testVariableDataSchema(t).Schema
	in.AllowedValues = types.ListNull(types.StringType)
	cfg := tfsdk.Config{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	require.False(t, state.Set(ctx, &in).HasError())
	cfg.Raw = state.Raw

	d := &TestVariableDataSource{client: &client.AggregatedClient{TestPlanClient: m, Ctx: ctx}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}}
	d.Read(ctx, datasource.ReadRequest{Config: cfg}, resp)
	var out testVariableDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(ctx, &out).HasError())
	}
	return resp, out
}

func testVariableDataInput(id, name string) testVariableDataModel {
	in := testVariableDataModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"), VariableID: types.StringNull(),
		Name: types.StringNull(), Description: types.StringNull(),
	}
	if id != "" {
		in.VariableID = types.StringValue(id)
	}
	if name != "" {
		in.Name = types.StringValue(name)
	}
	return in
}

func testVariableDataFixture(id int, name string, values ...string) testplan.TestVariable {
	return testplan.TestVariable{Id: &id, Name: converter.String(name), Description: converter.String("d-" + name), Values: &values}
}

func TestUnitTestVariableData_Schema(t *testing.T) {
	d := NewTestVariableDataSource()
	meta := datasource.MetadataResponse{}
	d.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_test_variable", meta.TypeName)

	attrs := testVariableDataSchema(t).Schema.Attributes
	assert.True(t, attrs["project_id"].IsRequired())
	assert.True(t, attrs["variable_id"].IsOptional() && attrs["variable_id"].IsComputed())
	assert.True(t, attrs["name"].IsOptional() && attrs["name"].IsComputed())
	for _, name := range []string{"id", "description", "allowed_values"} {
		require.Contains(t, attrs, name)
		assert.True(t, attrs[name].IsComputed(), name)
	}
}

func TestUnitTestVariableData_ReadByID(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	fixture := testVariableDataFixture(425, "Operating System", "Windows 10", "Windows 7")
	m.EXPECT().GetTestVariableById(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args testplan.GetTestVariableByIdArgs) (*testplan.TestVariable, error) {
			assert.Equal(t, "proj", *args.Project)
			assert.Equal(t, 425, *args.TestVariableId)
			return &fixture, nil
		},
	)

	resp, out := testVariableDataRead(t, m, testVariableDataInput("425", ""))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "425", out.ID.ValueString())
	assert.Equal(t, "425", out.VariableID.ValueString())
	assert.Equal(t, "Operating System", out.Name.ValueString())
	assert.Equal(t, "d-Operating System", out.Description.ValueString())
	var values []string
	require.False(t, out.AllowedValues.ElementsAs(context.Background(), &values, false).HasError())
	assert.Equal(t, []string{"Windows 10", "Windows 7"}, values)
}

func TestUnitTestVariableData_ReadByNamePagesAndMatchesCaseInsensitively(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	first := testVariableDataFixture(1, "Other")
	second := testVariableDataFixture(2, "Browser", "Chrome")
	gomock.InOrder(
		m.EXPECT().GetTestVariables(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args testplan.GetTestVariablesArgs) (*testplan.GetTestVariablesResponseValue, error) {
				assert.Nil(t, args.ContinuationToken)
				return &testplan.GetTestVariablesResponseValue{Value: []testplan.TestVariable{first}, ContinuationToken: "next"}, nil
			},
		),
		m.EXPECT().GetTestVariables(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args testplan.GetTestVariablesArgs) (*testplan.GetTestVariablesResponseValue, error) {
				require.NotNil(t, args.ContinuationToken)
				assert.Equal(t, "next", *args.ContinuationToken)
				return &testplan.GetTestVariablesResponseValue{Value: []testplan.TestVariable{second}}, nil
			},
		),
	)

	resp, out := testVariableDataRead(t, m, testVariableDataInput("", "browser"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "2", out.VariableID.ValueString())
	assert.Equal(t, "Browser", out.Name.ValueString())
}

func TestUnitTestVariableData_Errors(t *testing.T) {
	status := 404
	for name, tc := range map[string]struct {
		in    testVariableDataModel
		setup func(m *azdosdkmocks.MockTestplanClient)
	}{
		"id not found": {testVariableDataInput("9", ""), func(m *azdosdkmocks.MockTestplanClient) {
			m.EXPECT().GetTestVariableById(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &status})
		}},
		"id returns nothing": {testVariableDataInput("9", ""), func(m *azdosdkmocks.MockTestplanClient) {
			m.EXPECT().GetTestVariableById(gomock.Any(), gomock.Any()).Return(nil, nil)
		}},
		"id service error": {testVariableDataInput("9", ""), func(m *azdosdkmocks.MockTestplanClient) {
			m.EXPECT().GetTestVariableById(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		}},
		"id not numeric": {testVariableDataInput("abc", ""), func(*azdosdkmocks.MockTestplanClient) {}},
		"name absent": {testVariableDataInput("", "nope"), func(m *azdosdkmocks.MockTestplanClient) {
			m.EXPECT().GetTestVariables(gomock.Any(), gomock.Any()).Return(&testplan.GetTestVariablesResponseValue{}, nil)
		}},
		"list service error": {testVariableDataInput("", "nope"), func(m *azdosdkmocks.MockTestplanClient) {
			m.EXPECT().GetTestVariables(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
			tc.setup(m)
			resp, _ := testVariableDataRead(t, m, tc.in)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}
