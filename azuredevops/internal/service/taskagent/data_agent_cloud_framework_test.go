//go:build all || data_source_agent_cloud

package taskagent

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

type agentCloudDataHarness struct {
	d      *AgentCloudDataSource
	mock   *azdosdkmocks.MockTaskagentClient
	schema datasource.SchemaResponse
}

func newAgentCloudDataHarness(t *testing.T) agentCloudDataHarness {
	t.Helper()
	mock := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
	sch := datasource.SchemaResponse{}
	NewAgentCloudDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)
	require.False(t, sch.Schema.ValidateImplementation(context.Background()).HasError())
	return agentCloudDataHarness{
		d:      &AgentCloudDataSource{client: &client.AggregatedClient{TaskAgentClient: mock, Ctx: context.Background()}},
		mock:   mock,
		schema: sch,
	}
}

// read runs the data source for a configuration naming either id or name.
func (h agentCloudDataHarness) read(t *testing.T, id types.Int64, name types.String) (*datasource.ReadResponse, agentCloudDataModel) {
	t.Helper()
	cfg := tfsdk.Config{Schema: h.schema.Schema}
	st := tfsdk.State{Schema: h.schema.Schema}
	null := agentCloudDataModel{
		ID: types.StringNull(), AgentCloudID: id, Name: name, Type: types.StringNull(),
		AcquireAgentEndpoint: types.StringNull(), ReleaseAgentEndpoint: types.StringNull(),
		GetAgentDefinitionEndpoint: types.StringNull(), GetAgentRequestStatusEndpoint: types.StringNull(),
		GetAccountParallelismEndpoint: types.StringNull(), AcquisitionTimeout: types.Int64Null(),
		MaxParallelism: types.Int64Null(), Internal: types.BoolNull(),
	}
	require.False(t, st.Set(context.Background(), null).HasError())
	cfg.Raw = st.Raw
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	var out agentCloudDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func agentCloudInternalAPI() *taskagent.TaskAgentCloud {
	return &taskagent.TaskAgentCloud{
		Id: &agentCloudTestUUID, AgentCloudId: converter.Int(1),
		Name: converter.String("Azure Pipelines"), Type: converter.String("Azure Pipelines"),
		Internal: converter.Bool(true),
	}
}

func TestUnitAgentCloudDataSource_ByID(t *testing.T) {
	h := newAgentCloudDataHarness(t)
	h.mock.EXPECT().GetAgentCloud(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.GetAgentCloudArgs) (*taskagent.TaskAgentCloud, error) {
			assert.Equal(t, 1, *a.AgentCloudId)
			return agentCloudInternalAPI(), nil
		},
	)
	resp, got := h.read(t, types.Int64Value(1), types.StringNull())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, agentCloudTestUUID.String(), got.ID.ValueString())
	assert.Equal(t, int64(1), got.AgentCloudID.ValueInt64())
	assert.Equal(t, "Azure Pipelines", got.Name.ValueString())
	assert.Equal(t, "Azure Pipelines", got.Type.ValueString())
	assert.True(t, got.Internal.ValueBool())
	assert.True(t, got.AcquireAgentEndpoint.IsNull())
	assert.True(t, got.MaxParallelism.IsNull())
}

func TestUnitAgentCloudDataSource_AllFields(t *testing.T) {
	h := newAgentCloudDataHarness(t)
	h.mock.EXPECT().GetAgentCloud(gomock.Any(), gomock.Any()).Return(agentCloudAPI(7), nil)
	resp, got := h.read(t, types.Int64Value(7), types.StringNull())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "https://cloud.example.invalid/acquire", got.AcquireAgentEndpoint.ValueString())
	assert.Equal(t, "https://cloud.example.invalid/release", got.ReleaseAgentEndpoint.ValueString())
	assert.Equal(t, "https://cloud.example.invalid/definitions", got.GetAgentDefinitionEndpoint.ValueString())
	assert.Equal(t, "https://cloud.example.invalid/status", got.GetAgentRequestStatusEndpoint.ValueString())
	assert.Equal(t, "https://cloud.example.invalid/parallelism", got.GetAccountParallelismEndpoint.ValueString())
	assert.Equal(t, int64(15), got.AcquisitionTimeout.ValueInt64())
	assert.Equal(t, int64(4), got.MaxParallelism.ValueInt64())
	assert.False(t, got.Internal.ValueBool())
}

func TestUnitAgentCloudDataSource_ByIDNotFound(t *testing.T) {
	h := newAgentCloudDataHarness(t)
	h.mock.EXPECT().GetAgentCloud(gomock.Any(), gomock.Any()).Return(nil, agentCloudNotFoundError())
	resp, _ := h.read(t, types.Int64Value(99), types.StringNull())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "agent cloud 99 does not exist")
}

func TestUnitAgentCloudDataSource_ByIDError(t *testing.T) {
	h := newAgentCloudDataHarness(t)
	h.mock.EXPECT().GetAgentCloud(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := h.read(t, types.Int64Value(1), types.StringNull())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitAgentCloudDataSource_ByName(t *testing.T) {
	cases := map[string]struct {
		clouds    []taskagent.TaskAgentCloud
		listErr   error
		name      string
		wantID    int64
		wantError string
	}{
		"case-insensitive match": {
			clouds: []taskagent.TaskAgentCloud{*agentCloudAPI(7), *agentCloudInternalAPI()},
			name:   "azure PIPELINES", wantID: 1,
		},
		"no match":   {clouds: []taskagent.TaskAgentCloud{*agentCloudAPI(7)}, name: "Fabrikam", wantError: `no agent cloud named "Fabrikam"`},
		"ambiguous":  {clouds: []taskagent.TaskAgentCloud{*agentCloudAPI(7), *agentCloudAPI(8)}, name: "contoso-cloud", wantError: "2 agent clouds are named"},
		"list error": {listErr: errors.New("boom"), name: "x", wantError: "boom"},
	}
	for label, tc := range cases {
		t.Run(label, func(t *testing.T) {
			h := newAgentCloudDataHarness(t)
			if tc.listErr != nil {
				h.mock.EXPECT().GetAgentClouds(gomock.Any(), gomock.Any()).Return(nil, tc.listErr)
			} else {
				h.mock.EXPECT().GetAgentClouds(gomock.Any(), gomock.Any()).Return(&tc.clouds, nil)
			}
			resp, got := h.read(t, types.Int64Null(), types.StringValue(tc.name))
			if tc.wantError != "" {
				require.True(t, resp.Diagnostics.HasError())
				assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tc.wantError)
				return
			}
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, tc.wantID, got.AgentCloudID.ValueInt64())
		})
	}
}

func TestUnitAgentCloudDataSource_NeitherSet(t *testing.T) {
	h := newAgentCloudDataHarness(t)
	resp, _ := h.read(t, types.Int64Null(), types.StringNull())
	require.True(t, resp.Diagnostics.HasError())
}
