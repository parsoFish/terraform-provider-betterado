//go:build all || data_test_configurations

package testplan

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func newTestConfigurationsDataSourceFor(c testplan.Client) *TestConfigurationsDataSource {
	return &TestConfigurationsDataSource{client: &client.AggregatedClient{TestPlanClient: c, Ctx: context.Background()}}
}

func testConfigurationsConfig(projectID string) map[string]tftypes.Value {
	return map[string]tftypes.Value{"project_id": tftypes.NewValue(tftypes.String, projectID)}
}

func TestUnitTestConfigurationsDataSource_Schema(t *testing.T) {
	ds := NewTestConfigurationsDataSource()
	sch := testDataSourceSchema(t, ds).Schema
	for _, attr := range []string{"id", "project_id", "configurations"} {
		_, ok := sch.Attributes[attr]
		assert.True(t, ok, "attribute %q must exist", attr)
	}
	assert.True(t, sch.Attributes["project_id"].IsRequired())
	assert.True(t, sch.Attributes["configurations"].IsComputed())
}

func TestUnitTestConfigurationsDataSource_ReadFollowsContinuationAndFlattens(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTestplanClient(ctrl)
	state := test.TestConfigurationStateValues.Active
	first := testplan.GetTestConfigurationsResponseValue{
		Value: []testplan.TestConfiguration{{
			Id: converter.Int(213), Name: converter.String("Windows 10"), Description: converter.String("Default operating system for testing"),
			IsDefault: converter.Bool(true), State: &state,
			Values: &[]test.NameValuePair{{Name: converter.String("Operating System"), Value: converter.String("Windows 10")}},
		}},
		ContinuationToken: "next-page",
	}
	second := testplan.GetTestConfigurationsResponseValue{
		Value: []testplan.TestConfiguration{{Id: converter.Int(300), Name: converter.String("Custom")}},
	}
	gomock.InOrder(
		mock.EXPECT().GetTestConfigurations(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args testplan.GetTestConfigurationsArgs) (*testplan.GetTestConfigurationsResponseValue, error) {
				require.Equal(t, "proj-1", *args.Project)
				require.Nil(t, args.ContinuationToken)
				return &first, nil
			},
		),
		mock.EXPECT().GetTestConfigurations(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args testplan.GetTestConfigurationsArgs) (*testplan.GetTestConfigurationsResponseValue, error) {
				require.NotNil(t, args.ContinuationToken)
				require.Equal(t, "next-page", *args.ContinuationToken)
				return &second, nil
			},
		),
	)

	resp := testDataSourceRead(t, newTestConfigurationsDataSourceFor(mock), testConfigurationsConfig("proj-1"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proj-1", testDataSourceString(t, resp, "id"))

	var list types.List
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("configurations"), &list).HasError())
	var items []testConfigurationsItemModel
	require.False(t, list.ElementsAs(context.Background(), &items, false).HasError())
	require.Len(t, items, 2)

	assert.Equal(t, "213", items[0].ID.ValueString())
	assert.Equal(t, "Windows 10", items[0].Name.ValueString())
	assert.Equal(t, "Default operating system for testing", items[0].Description.ValueString())
	assert.True(t, items[0].IsDefault.ValueBool())
	assert.Equal(t, "active", items[0].State.ValueString())
	values := map[string]string{}
	require.False(t, items[0].Values.ElementsAs(context.Background(), &values, false).HasError())
	assert.Equal(t, map[string]string{"Operating System": "Windows 10"}, values)

	assert.Equal(t, "300", items[1].ID.ValueString())
	assert.False(t, items[1].IsDefault.IsNull(), "a default flag the service omits is false")
	assert.False(t, items[1].IsDefault.ValueBool())
	assert.True(t, items[1].State.IsNull(), "a state the service omits stays null")
	assert.Empty(t, items[1].Values.Elements())
}

func TestUnitTestConfigurationsDataSource_ReadReportsAPIErrors(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTestplanClient(ctrl)
	mock.EXPECT().GetTestConfigurations(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))

	resp := testDataSourceRead(t, newTestConfigurationsDataSourceFor(mock), testConfigurationsConfig("proj-1"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}

func TestUnitTestConfigurationsDataSource_ReadBoundsRunawayPaging(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTestplanClient(ctrl)
	mock.EXPECT().GetTestConfigurations(gomock.Any(), gomock.Any()).
		Return(&testplan.GetTestConfigurationsResponseValue{ContinuationToken: "again"}, nil).
		Times(testConfigurationsMaxPages)

	resp := testDataSourceRead(t, newTestConfigurationsDataSourceFor(mock), testConfigurationsConfig("proj-1"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "continuation tokens")
}
