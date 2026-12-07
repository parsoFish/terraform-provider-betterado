//go:build all || taskagent_org_extras

package taskagent

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestUnitAgentCloudsDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	id := uuid.MustParse("2b4049f2-4eb1-4b48-a149-36bbe335d98c")
	clouds := []taskagent.TaskAgentCloud{
		{
			Id: &id, AgentCloudId: converter.Int(1), Name: converter.String("Azure Pipelines"),
			Type: converter.String("Azure Pipelines"), Internal: converter.Bool(true),
		},
		{
			AgentCloudId: converter.Int(2), Name: converter.String("Contoso Cloud"), Type: converter.String("custom"),
			AcquireAgentEndpoint: converter.String("https://cloud.contoso.example/acquire"), AcquisitionTimeout: converter.Int(120),
			MaxParallelism: converter.Int(8), SharedSecret: converter.String("never-exposed"),
		},
	}
	mock.EXPECT().GetAgentClouds(gomock.Any(), taskagent.GetAgentCloudsArgs{}).Return(&clouds, nil)

	ds := &agentCloudsDataSource{client: &client.AggregatedClient{TaskAgentClient: mock, Ctx: context.Background()}}
	resp, got := orgExtrasReadDataSource(t, ds, agentCloudsDataModel{ID: types.StringNull()})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, agentCloudsDataSourceID, got.ID.ValueString())
	require.Len(t, got.AgentClouds, 2)

	assert.Equal(t, id.String(), got.AgentClouds[0].ID.ValueString())
	assert.Equal(t, int64(1), got.AgentClouds[0].AgentCloudID.ValueInt64())
	assert.True(t, got.AgentClouds[0].Internal.ValueBool())
	assert.True(t, got.AgentClouds[0].AcquireAgentEndpoint.IsNull())

	assert.True(t, got.AgentClouds[1].ID.IsNull())
	assert.Equal(t, "https://cloud.contoso.example/acquire", got.AgentClouds[1].AcquireAgentEndpoint.ValueString())
	assert.Equal(t, int64(120), got.AgentClouds[1].AcquisitionTimeout.ValueInt64())
	assert.Equal(t, int64(8), got.AgentClouds[1].MaxParallelism.ValueInt64())
}

func TestUnitAgentCloudsDataSource_ReadError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	mock.EXPECT().GetAgentClouds(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	ds := &agentCloudsDataSource{client: &client.AggregatedClient{TaskAgentClient: mock, Ctx: context.Background()}}
	resp, _ := orgExtrasReadDataSource(t, ds, agentCloudsDataModel{ID: types.StringNull()})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
