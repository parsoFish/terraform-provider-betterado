//go:build all || policytype

package policytype

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// policyTypeReadData runs a data source's Read over a configuration model and
// returns the response, with the state decoded into out when Read succeeded.
func policyTypeReadData(t *testing.T, ds datasource.DataSource, configModel, out any) *datasource.ReadResponse {
	t.Helper()
	var sch datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)

	st := tfsdk.State{Schema: sch.Schema}
	require.False(t, st.Set(context.Background(), configModel).HasError())
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: st.Raw}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sch.Schema, Raw: st.Raw}}, resp)
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), out).HasError())
	}
	return resp
}

func policyTypeNewMock(t *testing.T) (*azdosdkmocks.MockPolicyClient, *client.AggregatedClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
	return mock, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()}
}

func policyTypeStr(s string) *string { return &s }

func TestUnitPolicyType_ReadsTheTypeByID(t *testing.T) {
	mock, agg := policyTypeNewMock(t)
	typeID := uuid.MustParse("fa4e907d-c16b-4a4c-9dfa-4906e5d171dd")
	mock.EXPECT().GetPolicyType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args policy.GetPolicyTypeArgs) (*policy.PolicyType, error) {
			assert.Equal(t, "proj", *args.Project)
			assert.Equal(t, typeID, *args.TypeId)
			return &policy.PolicyType{Id: &typeID, DisplayName: policyTypeStr("Minimum number of reviewers"), Description: policyTypeStr("needs reviewers")}, nil
		},
	)

	var out policyTypeDataSourceModel
	resp := policyTypeReadData(t, &PolicyTypeDataSource{client: agg}, policyTypeDataSourceModel{
		ID: types.StringValue(typeID.String()), ProjectID: types.StringValue("proj"),
		DisplayName: types.StringNull(), Description: types.StringNull(),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, typeID.String(), out.ID.ValueString())
	assert.Equal(t, "Minimum number of reviewers", out.DisplayName.ValueString())
	assert.Equal(t, "needs reviewers", out.Description.ValueString())
}

func TestUnitPolicyType_AbsentDescriptionIsNull(t *testing.T) {
	mock, agg := policyTypeNewMock(t)
	typeID := uuid.New()
	mock.EXPECT().GetPolicyType(gomock.Any(), gomock.Any()).Return(&policy.PolicyType{Id: &typeID, DisplayName: policyTypeStr("X")}, nil)

	var out policyTypeDataSourceModel
	resp := policyTypeReadData(t, &PolicyTypeDataSource{client: agg}, policyTypeDataSourceModel{
		ID: types.StringValue(typeID.String()), ProjectID: types.StringValue("proj"),
		DisplayName: types.StringNull(), Description: types.StringNull(),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, out.Description.IsNull())
}

func TestUnitPolicyType_RejectsAnIDThatIsNotAGUIDWithoutCallingTheAPI(t *testing.T) {
	_, agg := policyTypeNewMock(t) // strict mock: any call fails the test
	var out policyTypeDataSourceModel
	resp := policyTypeReadData(t, &PolicyTypeDataSource{client: agg}, policyTypeDataSourceModel{
		ID: types.StringValue("not-a-guid"), ProjectID: types.StringValue("proj"),
		DisplayName: types.StringNull(), Description: types.StringNull(),
	}, &out)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not-a-guid")
}

func TestUnitPolicyType_NotFoundIsAnError(t *testing.T) {
	mock, agg := policyTypeNewMock(t)
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
	mock.EXPECT().GetPolicyType(gomock.Any(), gomock.Any()).Return(nil, notFound)

	var out policyTypeDataSourceModel
	resp := policyTypeReadData(t, &PolicyTypeDataSource{client: agg}, policyTypeDataSourceModel{
		ID: types.StringValue(uuid.NewString()), ProjectID: types.StringValue("proj"),
		DisplayName: types.StringNull(), Description: types.StringNull(),
	}, &out)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
}

func TestUnitPolicyType_OtherErrorsAreReturned(t *testing.T) {
	mock, agg := policyTypeNewMock(t)
	mock.EXPECT().GetPolicyType(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))

	var out policyTypeDataSourceModel
	resp := policyTypeReadData(t, &PolicyTypeDataSource{client: agg}, policyTypeDataSourceModel{
		ID: types.StringValue(uuid.NewString()), ProjectID: types.StringValue("proj"),
		DisplayName: types.StringNull(), Description: types.StringNull(),
	}, &out)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "503 unavailable")
}

func TestUnitPolicyTypes_ListsEveryType(t *testing.T) {
	mock, agg := policyTypeNewMock(t)
	a, b := uuid.New(), uuid.New()
	mock.EXPECT().GetPolicyTypes(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args policy.GetPolicyTypesArgs) (*[]policy.PolicyType, error) {
			assert.Equal(t, "proj", *args.Project)
			return &[]policy.PolicyType{
				{Id: &a, DisplayName: policyTypeStr("Build"), Description: policyTypeStr("needs a build")},
				{Id: &b, DisplayName: policyTypeStr("Status")},
			}, nil
		},
	)

	var out policyTypesDataSourceModel
	resp := policyTypeReadData(t, &PolicyTypesDataSource{client: agg}, policyTypesDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proj", out.ID.ValueString())
	require.Len(t, out.PolicyTypes, 2)
	assert.Equal(t, a.String(), out.PolicyTypes[0].ID.ValueString())
	assert.Equal(t, "Build", out.PolicyTypes[0].DisplayName.ValueString())
	assert.Equal(t, "needs a build", out.PolicyTypes[0].Description.ValueString())
	assert.Equal(t, "Status", out.PolicyTypes[1].DisplayName.ValueString())
	assert.True(t, out.PolicyTypes[1].Description.IsNull())
}

func TestUnitPolicyTypes_NoTypesIsAnEmptyList(t *testing.T) {
	mock, agg := policyTypeNewMock(t)
	mock.EXPECT().GetPolicyTypes(gomock.Any(), gomock.Any()).Return(&[]policy.PolicyType{}, nil)

	var out policyTypesDataSourceModel
	resp := policyTypeReadData(t, &PolicyTypesDataSource{client: agg}, policyTypesDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, out.PolicyTypes)
	assert.NotNil(t, out.PolicyTypes)
}

func TestUnitPolicyTypes_ErrorsAreReturned(t *testing.T) {
	mock, agg := policyTypeNewMock(t)
	mock.EXPECT().GetPolicyTypes(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	var out policyTypesDataSourceModel
	resp := policyTypeReadData(t, &PolicyTypesDataSource{client: agg}, policyTypesDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"),
	}, &out)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitPolicyConfigurations_FlattensEveryField(t *testing.T) {
	mock, agg := policyTypeNewMock(t)
	typeID := uuid.New()
	created := time.Date(2026, 12, 4, 8, 2, 7, 0, time.UTC)
	mock.EXPECT().GetPolicyConfigurations(gomock.Any(), gomock.Any()).Return(&policy.GetPolicyConfigurationsResponseValue{
		Value: []policy.PolicyConfiguration{{
			Id:                  converter.Int(375),
			Type:                &policy.PolicyTypeRef{Id: &typeID, DisplayName: policyTypeStr("Minimum number of reviewers")},
			Revision:            converter.Int(3),
			IsEnabled:           converter.Bool(true),
			IsBlocking:          converter.Bool(false),
			IsEnterpriseManaged: converter.Bool(false),
			CreatedBy:           &webapi.IdentityRef{DisplayName: policyTypeStr("someone")},
			CreatedDate:         &azuredevops.Time{Time: created},
			Settings:            map[string]interface{}{"minimumApproverCount": 2, "allowDownvotes": true},
		}},
	}, nil)

	var out policyConfigurationsDataSourceModel
	resp := policyTypeReadData(t, &PolicyConfigurationsDataSource{client: agg}, policyConfigurationsDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"), PolicyTypeID: types.StringNull(), Scope: types.StringNull(),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proj", out.ID.ValueString())
	require.Len(t, out.Configurations, 1)
	c := out.Configurations[0]
	assert.Equal(t, "375", c.ID.ValueString())
	assert.Equal(t, typeID.String(), c.PolicyTypeID.ValueString())
	assert.Equal(t, "Minimum number of reviewers", c.PolicyTypeName.ValueString())
	assert.EqualValues(t, 3, c.Revision.ValueInt64())
	assert.True(t, c.Enabled.ValueBool())
	assert.False(t, c.Blocking.ValueBool())
	assert.False(t, c.IsEnterpriseManaged.ValueBool())
	assert.Equal(t, "someone", c.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T08:02:07Z", c.CreatedDate.ValueString())
	assert.JSONEq(t, `{"minimumApproverCount":2,"allowDownvotes":true}`, c.SettingsJSON.ValueString())
	assert.Equal(t, `{"allowDownvotes":true,"minimumApproverCount":2}`, c.SettingsJSON.ValueString(), "keys are sorted so the value is stable between reads")
}

func TestUnitPolicyConfigurations_PassesTheTypeAndScopeFilters(t *testing.T) {
	mock, agg := policyTypeNewMock(t)
	typeID := uuid.New()
	mock.EXPECT().GetPolicyConfigurations(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args policy.GetPolicyConfigurationsArgs) (*policy.GetPolicyConfigurationsResponseValue, error) {
			assert.Equal(t, "proj", *args.Project)
			require.NotNil(t, args.PolicyType)
			assert.Equal(t, typeID, *args.PolicyType)
			require.NotNil(t, args.Scope)
			assert.Equal(t, "a-scope", *args.Scope)
			return &policy.GetPolicyConfigurationsResponseValue{}, nil
		},
	)

	var out policyConfigurationsDataSourceModel
	resp := policyTypeReadData(t, &PolicyConfigurationsDataSource{client: agg}, policyConfigurationsDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"),
		PolicyTypeID: types.StringValue(typeID.String()), Scope: types.StringValue("a-scope"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, out.Configurations)
	assert.NotNil(t, out.Configurations)
}

func TestUnitPolicyConfigurations_NoFilterSendsNoFilter(t *testing.T) {
	mock, agg := policyTypeNewMock(t)
	mock.EXPECT().GetPolicyConfigurations(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args policy.GetPolicyConfigurationsArgs) (*policy.GetPolicyConfigurationsResponseValue, error) {
			assert.Nil(t, args.PolicyType)
			assert.Nil(t, args.Scope)
			assert.Nil(t, args.ContinuationToken)
			return &policy.GetPolicyConfigurationsResponseValue{}, nil
		},
	)
	var out policyConfigurationsDataSourceModel
	resp := policyTypeReadData(t, &PolicyConfigurationsDataSource{client: agg}, policyConfigurationsDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"), PolicyTypeID: types.StringNull(), Scope: types.StringNull(),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestUnitPolicyConfigurations_RejectsATypeThatIsNotAGUIDWithoutCallingTheAPI(t *testing.T) {
	_, agg := policyTypeNewMock(t) // strict mock
	var out policyConfigurationsDataSourceModel
	resp := policyTypeReadData(t, &PolicyConfigurationsDataSource{client: agg}, policyConfigurationsDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"), PolicyTypeID: types.StringValue("nope"), Scope: types.StringNull(),
	}, &out)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "nope")
}

func TestUnitPolicyConfigurations_FollowsTheContinuationToken(t *testing.T) {
	mock, agg := policyTypeNewMock(t)
	gomock.InOrder(
		mock.EXPECT().GetPolicyConfigurations(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args policy.GetPolicyConfigurationsArgs) (*policy.GetPolicyConfigurationsResponseValue, error) {
				assert.Nil(t, args.ContinuationToken, "the first page carries no token")
				return &policy.GetPolicyConfigurationsResponseValue{
					Value:             []policy.PolicyConfiguration{{Id: converter.Int(1)}, {Id: converter.Int(2)}},
					ContinuationToken: "3",
				}, nil
			},
		),
		mock.EXPECT().GetPolicyConfigurations(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args policy.GetPolicyConfigurationsArgs) (*policy.GetPolicyConfigurationsResponseValue, error) {
				require.NotNil(t, args.ContinuationToken)
				assert.Equal(t, "3", *args.ContinuationToken)
				return &policy.GetPolicyConfigurationsResponseValue{Value: []policy.PolicyConfiguration{{Id: converter.Int(3)}}}, nil
			},
		),
	)

	var out policyConfigurationsDataSourceModel
	resp := policyTypeReadData(t, &PolicyConfigurationsDataSource{client: agg}, policyConfigurationsDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"), PolicyTypeID: types.StringNull(), Scope: types.StringNull(),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, out.Configurations, 3)
	assert.Equal(t, "3", out.Configurations[2].ID.ValueString())
}

func TestUnitPolicyConfigurations_ARepeatedContinuationTokenIsAnError(t *testing.T) {
	mock, agg := policyTypeNewMock(t)
	mock.EXPECT().GetPolicyConfigurations(gomock.Any(), gomock.Any()).Return(
		&policy.GetPolicyConfigurationsResponseValue{ContinuationToken: "7"}, nil,
	).Times(2)

	var out policyConfigurationsDataSourceModel
	resp := policyTypeReadData(t, &PolicyConfigurationsDataSource{client: agg}, policyConfigurationsDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"), PolicyTypeID: types.StringNull(), Scope: types.StringNull(),
	}, &out)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "twice")
}

func TestUnitPolicyConfigurations_DeletedConfigurationsAreDropped(t *testing.T) {
	mock, agg := policyTypeNewMock(t)
	mock.EXPECT().GetPolicyConfigurations(gomock.Any(), gomock.Any()).Return(&policy.GetPolicyConfigurationsResponseValue{
		Value: []policy.PolicyConfiguration{
			{Id: converter.Int(1), IsDeleted: converter.Bool(true)},
			{Id: converter.Int(2), IsDeleted: converter.Bool(false)},
		},
	}, nil)

	var out policyConfigurationsDataSourceModel
	resp := policyTypeReadData(t, &PolicyConfigurationsDataSource{client: agg}, policyConfigurationsDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"), PolicyTypeID: types.StringNull(), Scope: types.StringNull(),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, out.Configurations, 1)
	assert.Equal(t, "2", out.Configurations[0].ID.ValueString())
}

func TestUnitPolicyConfigurations_AbsentFieldsAreNull(t *testing.T) {
	mock, agg := policyTypeNewMock(t)
	mock.EXPECT().GetPolicyConfigurations(gomock.Any(), gomock.Any()).Return(&policy.GetPolicyConfigurationsResponseValue{
		Value: []policy.PolicyConfiguration{{Id: converter.Int(9)}},
	}, nil)

	var out policyConfigurationsDataSourceModel
	resp := policyTypeReadData(t, &PolicyConfigurationsDataSource{client: agg}, policyConfigurationsDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"), PolicyTypeID: types.StringNull(), Scope: types.StringNull(),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	c := out.Configurations[0]
	assert.True(t, c.SettingsJSON.IsNull())
	assert.True(t, c.CreatedDate.IsNull())
	assert.True(t, c.PolicyTypeID.IsNull())
	assert.True(t, c.Enabled.IsNull())
}

func TestUnitPolicyConfigurations_ErrorsAreReturned(t *testing.T) {
	mock, agg := policyTypeNewMock(t)
	mock.EXPECT().GetPolicyConfigurations(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	var out policyConfigurationsDataSourceModel
	resp := policyTypeReadData(t, &PolicyConfigurationsDataSource{client: agg}, policyConfigurationsDataSourceModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"), PolicyTypeID: types.StringNull(), Scope: types.StringNull(),
	}, &out)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
