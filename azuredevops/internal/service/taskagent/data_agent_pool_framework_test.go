//go:build all || data_agent_pool

package taskagent

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func readPoolDataSource(t *testing.T, mock *azdosdkmocks.MockTaskagentClient, cfg agentPoolDataModel) (*datasource.ReadResponse, agentPoolDataModel) {
	t.Helper()
	d := &AgentPoolDataSource{client: &client.AggregatedClient{TaskAgentClient: mock, Ctx: context.Background()}}
	schemaResp := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	config := tfsdk.Config{Schema: schemaResp.Schema}
	st := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, st.Set(context.Background(), cfg).HasError())
	config.Raw = st.Raw

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	var got agentPoolDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func dataConfig(name types.String, poolID types.Int64) agentPoolDataModel {
	return agentPoolDataModel{
		ID: types.StringNull(), Name: name, PoolID: poolID,
		PoolType: types.StringNull(), AutoProvision: types.BoolNull(), AutoUpdate: types.BoolNull(),
		AgentCloudID: types.Int64Null(), AutoSize: types.BoolNull(), Options: types.StringNull(),
		Owner: nullIdentity(), CreatedBy: nullIdentity(), CreatedOn: types.StringNull(),
		IsHosted: types.BoolNull(), IsLegacy: types.BoolNull(), Size: types.Int64Null(),
		TargetSize: types.Int64Null(), Scope: types.StringNull(), Properties: types.MapNull(types.StringType),
	}
}

func TestUnitAgentPoolDataSource_ReadByID(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	// The live single-pool GET never returns autoSize; only the list does.
	single := apiPool(42, "by-id")
	single.AutoSize = nil
	mock.EXPECT().GetAgentPool(gomock.Any(), taskagent.GetAgentPoolArgs{PoolId: converter.Int(42)}).Return(single, nil)
	listed := []taskagent.TaskAgentPool{*apiPool(42, "by-id")}
	mock.EXPECT().GetAgentPools(gomock.Any(), taskagent.GetAgentPoolsArgs{PoolName: converter.String("by-id")}).Return(&listed, nil)

	resp, got := readPoolDataSource(t, mock, dataConfig(types.StringNull(), types.Int64Value(42)))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "42", got.ID.ValueString())
	assert.Equal(t, int64(42), got.PoolID.ValueInt64())
	assert.Equal(t, "by-id", got.Name.ValueString())
	assert.True(t, got.AutoSize.ValueBool())
	assert.Equal(t, "none", got.Options.ValueString())
	assert.Equal(t, "2026-07-02T12:41:08Z", got.CreatedOn.ValueString())
	assert.Equal(t, "Pool Owner", got.Owner.Attributes()["display_name"].(types.String).ValueString())
	assert.Equal(t, "c7331e41-8ebd-4afb-a765-7929e93c660f", got.Scope.ValueString())
}

func TestUnitAgentPoolDataSource_ReadByID_AutoSizeNotInList(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	single := apiPool(42, "by-id")
	single.AutoSize = nil
	mock.EXPECT().GetAgentPool(gomock.Any(), gomock.Any()).Return(single, nil)
	other := []taskagent.TaskAgentPool{*apiPool(43, "by-id")}
	mock.EXPECT().GetAgentPools(gomock.Any(), gomock.Any()).Return(&other, nil)

	resp, got := readPoolDataSource(t, mock, dataConfig(types.StringNull(), types.Int64Value(42)))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.AutoSize.IsNull(), "a pool the list does not show keeps auto_size null")
}

func TestUnitAgentPoolDataSource_ReadByID_ListErrorIsReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	single := apiPool(42, "by-id")
	single.AutoSize = nil
	mock.EXPECT().GetAgentPool(gomock.Any(), gomock.Any()).Return(single, nil)
	mock.EXPECT().GetAgentPools(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp, _ := readPoolDataSource(t, mock, dataConfig(types.StringNull(), types.Int64Value(42)))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitAgentPoolDataSource_ReadByName(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	pools := []taskagent.TaskAgentPool{*apiPool(7, "by-name")}
	mock.EXPECT().GetAgentPools(gomock.Any(), taskagent.GetAgentPoolsArgs{PoolName: converter.String("by-name")}).Return(&pools, nil)

	resp, got := readPoolDataSource(t, mock, dataConfig(types.StringValue("by-name"), types.Int64Null()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, int64(7), got.PoolID.ValueInt64())
	assert.Equal(t, "7", got.ID.ValueString())
}

func TestUnitAgentPoolDataSource_ReadByIDNotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	mock.EXPECT().GetAgentPool(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)})

	resp, _ := readPoolDataSource(t, mock, dataConfig(types.StringNull(), types.Int64Value(99999)))
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Agent pool not found", resp.Diagnostics.Errors()[0].Summary())
}
