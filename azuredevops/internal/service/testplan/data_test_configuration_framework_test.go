//go:build all || data_test_configuration

package testplan

import (
	"context"
	"errors"
	"testing"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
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

func testConfigurationDataSchema(t *testing.T) datasource.SchemaResponse {
	t.Helper()
	resp := datasource.SchemaResponse{}
	NewTestConfigurationDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func testConfigurationDataRead(t *testing.T, m *azdosdkmocks.MockTestplanClient, in testConfigurationDataModel) (*datasource.ReadResponse, testConfigurationDataModel) {
	t.Helper()
	ctx := context.Background()
	s := testConfigurationDataSchema(t).Schema
	in.Values = types.MapNull(types.StringType)
	cfg := tfsdk.Config{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	require.False(t, state.Set(ctx, &in).HasError())
	cfg.Raw = state.Raw

	d := &TestConfigurationDataSource{client: &client.AggregatedClient{TestPlanClient: m, Ctx: ctx}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}}
	d.Read(ctx, datasource.ReadRequest{Config: cfg}, resp)
	var out testConfigurationDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(ctx, &out).HasError())
	}
	return resp, out
}

func testConfigurationDataInput(id, name string) testConfigurationDataModel {
	in := testConfigurationDataModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"), ConfigurationID: types.StringNull(),
		Name: types.StringNull(), Description: types.StringNull(), State: types.StringNull(), IsDefault: types.BoolNull(),
	}
	if id != "" {
		in.ConfigurationID = types.StringValue(id)
	}
	if name != "" {
		in.Name = types.StringValue(name)
	}
	return in
}

func testConfigurationDataFixture(id int, name string, isDefault bool) testplan.TestConfiguration {
	active := test.TestConfigurationStateValues.Active
	return testplan.TestConfiguration{
		Id: &id, Name: converter.String(name), Description: converter.String("d-" + name), IsDefault: &isDefault, State: &active,
		Values: &[]test.NameValuePair{{Name: converter.String("Operating System"), Value: converter.String("Windows 10")}},
	}
}

func TestUnitTestConfigurationData_Schema(t *testing.T) {
	d := NewTestConfigurationDataSource()
	meta := datasource.MetadataResponse{}
	d.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_test_configuration", meta.TypeName)

	attrs := testConfigurationDataSchema(t).Schema.Attributes
	assert.True(t, attrs["project_id"].IsRequired())
	assert.True(t, attrs["configuration_id"].IsOptional() && attrs["configuration_id"].IsComputed())
	assert.True(t, attrs["name"].IsOptional() && attrs["name"].IsComputed())
	for _, name := range []string{"id", "description", "state", "is_default", "values"} {
		require.Contains(t, attrs, name)
		assert.True(t, attrs[name].IsComputed(), name)
	}
}

func TestUnitTestConfigurationData_ReadByID(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	fixture := testConfigurationDataFixture(213, "Windows 10", true)
	m.EXPECT().GetTestConfigurationById(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args testplan.GetTestConfigurationByIdArgs) (*testplan.TestConfiguration, error) {
			assert.Equal(t, "proj", *args.Project)
			assert.Equal(t, 213, *args.TestConfigurationId)
			return &fixture, nil
		},
	)

	resp, out := testConfigurationDataRead(t, m, testConfigurationDataInput("213", ""))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "213", out.ID.ValueString())
	assert.Equal(t, "Windows 10", out.Name.ValueString())
	assert.Equal(t, "d-Windows 10", out.Description.ValueString())
	assert.Equal(t, "active", out.State.ValueString())
	assert.True(t, out.IsDefault.ValueBool())
	vals := map[string]string{}
	require.False(t, out.Values.ElementsAs(context.Background(), &vals, false).HasError())
	assert.Equal(t, map[string]string{"Operating System": "Windows 10"}, vals)
}

func TestUnitTestConfigurationData_ReadByNamePagesAndMatchesCaseInsensitively(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	first := testConfigurationDataFixture(1, "Other", false)
	second := testConfigurationDataFixture(2, "Windows 10", true)
	gomock.InOrder(
		m.EXPECT().GetTestConfigurations(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args testplan.GetTestConfigurationsArgs) (*testplan.GetTestConfigurationsResponseValue, error) {
				assert.Nil(t, args.ContinuationToken)
				return &testplan.GetTestConfigurationsResponseValue{Value: []testplan.TestConfiguration{first}, ContinuationToken: "next"}, nil
			},
		),
		m.EXPECT().GetTestConfigurations(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args testplan.GetTestConfigurationsArgs) (*testplan.GetTestConfigurationsResponseValue, error) {
				require.NotNil(t, args.ContinuationToken)
				assert.Equal(t, "next", *args.ContinuationToken)
				return &testplan.GetTestConfigurationsResponseValue{Value: []testplan.TestConfiguration{second}}, nil
			},
		),
	)

	resp, out := testConfigurationDataRead(t, m, testConfigurationDataInput("", "windows 10"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "2", out.ConfigurationID.ValueString())
	assert.Equal(t, "Windows 10", out.Name.ValueString())
}

func TestUnitTestConfigurationData_Errors(t *testing.T) {
	status := 404
	for name, tc := range map[string]struct {
		in    testConfigurationDataModel
		setup func(m *azdosdkmocks.MockTestplanClient)
	}{
		"id not found": {testConfigurationDataInput("9", ""), func(m *azdosdkmocks.MockTestplanClient) {
			m.EXPECT().GetTestConfigurationById(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &status})
		}},
		"id returns nothing": {testConfigurationDataInput("9", ""), func(m *azdosdkmocks.MockTestplanClient) {
			m.EXPECT().GetTestConfigurationById(gomock.Any(), gomock.Any()).Return(nil, nil)
		}},
		"id service error": {testConfigurationDataInput("9", ""), func(m *azdosdkmocks.MockTestplanClient) {
			m.EXPECT().GetTestConfigurationById(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		}},
		"id not numeric": {testConfigurationDataInput("abc", ""), func(*azdosdkmocks.MockTestplanClient) {}},
		"name absent": {testConfigurationDataInput("", "nope"), func(m *azdosdkmocks.MockTestplanClient) {
			m.EXPECT().GetTestConfigurations(gomock.Any(), gomock.Any()).Return(&testplan.GetTestConfigurationsResponseValue{}, nil)
		}},
		"list service error": {testConfigurationDataInput("", "nope"), func(m *azdosdkmocks.MockTestplanClient) {
			m.EXPECT().GetTestConfigurations(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
			tc.setup(m)
			resp, _ := testConfigurationDataRead(t, m, tc.in)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}
