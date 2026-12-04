//go:build all || data_hub_license

package taskagent

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentusage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// taskagent23FakeUsageClient serves canned licence and usage answers and records the arguments.
type taskagent23FakeUsageClient struct {
	license     *taskagent.TaskHubLicenseDetails
	usage       *taskagent.ResourceUsage
	err         error
	licenseArgs taskagentusage.GetHubLicenseArgs
	usageArgs   taskagentusage.GetResourceUsageArgs
}

func (f *taskagent23FakeUsageClient) GetHubLicense(_ context.Context, args taskagentusage.GetHubLicenseArgs) (*taskagent.TaskHubLicenseDetails, error) {
	f.licenseArgs = args
	return f.license, f.err
}

func (f *taskagent23FakeUsageClient) GetResourceUsage(_ context.Context, args taskagentusage.GetResourceUsageArgs) (*taskagent.ResourceUsage, error) {
	f.usageArgs = args
	return f.usage, f.err
}

func hubLicenseDataSourceFixture(fake *taskagent23FakeUsageClient) *HubLicenseDataSource {
	return &HubLicenseDataSource{client: &client.AggregatedClient{TaskAgentUsageClient: fake, Ctx: context.Background()}}
}

func hubLicenseConfig(hub string) hubLicenseDataModel {
	return hubLicenseDataModel{
		ID: types.StringNull(), HubName: types.StringValue(hub),
		IncludeEnterpriseUsersCount: types.BoolNull(), IncludeHostedAgentMinutes: types.BoolNull(),
	}
}

func TestUnitHubLicenseDataSource_Read_FlattensTheCounts(t *testing.T) {
	fake := &taskagent23FakeUsageClient{license: &taskagent.TaskHubLicenseDetails{
		EnterpriseUsersCount: converter.Int(4), FailedToReachAllProviders: converter.Bool(true),
		FreeHostedLicenseCount: converter.Int(1), FreeLicenseCount: converter.Int(2), HasLicenseCountEverUpdated: converter.Bool(true),
		HostedAgentMinutesFreeCount: converter.Int(1800), HostedAgentMinutesUsedCount: converter.Int(60), HostedLicensesArePremium: converter.Bool(true),
		MsdnUsersCount: converter.Int(3), PurchasedHostedLicenseCount: converter.Int(5), PurchasedLicenseCount: converter.Int(6),
		TotalHostedLicenseCount: converter.Int(7), TotalLicenseCount: converter.Int(8), TotalPrivateLicenseCount: converter.Int(9),
	}}

	resp := taskagent23ReadDataSource(t, hubLicenseDataSourceFixture(fake), hubLicenseConfig("Build"))
	var got hubLicenseDataModel
	taskagent23State(t, resp, &got)

	assert.Equal(t, "Build", *fake.licenseArgs.HubName)
	assert.Nil(t, fake.licenseArgs.IncludeEnterpriseUsersCount)
	assert.Equal(t, "Build", got.ID.ValueString())
	assert.Equal(t, int64(4), got.EnterpriseUsersCount.ValueInt64())
	assert.True(t, got.FailedToReachAllProviders.ValueBool())
	assert.Equal(t, int64(1), got.FreeHostedLicenseCount.ValueInt64())
	assert.Equal(t, int64(2), got.FreeLicenseCount.ValueInt64())
	assert.True(t, got.HasLicenseCountEverUpdated.ValueBool())
	assert.Equal(t, int64(1800), got.HostedAgentMinutesFreeCount.ValueInt64())
	assert.Equal(t, int64(60), got.HostedAgentMinutesUsedCount.ValueInt64())
	assert.True(t, got.HostedLicensesArePremium.ValueBool())
	assert.Equal(t, int64(3), got.MsdnUsersCount.ValueInt64())
	assert.Equal(t, int64(5), got.PurchasedHostedLicenseCount.ValueInt64())
	assert.Equal(t, int64(6), got.PurchasedLicenseCount.ValueInt64())
	assert.Equal(t, int64(7), got.TotalHostedLicenseCount.ValueInt64())
	assert.Equal(t, int64(8), got.TotalLicenseCount.ValueInt64())
	assert.Equal(t, int64(9), got.TotalPrivateLicenseCount.ValueInt64())
}

func TestUnitHubLicenseDataSource_Read_PassesTheOptionalFlags(t *testing.T) {
	fake := &taskagent23FakeUsageClient{license: &taskagent.TaskHubLicenseDetails{}}
	cfg := hubLicenseConfig("Release")
	cfg.IncludeEnterpriseUsersCount = types.BoolValue(true)
	cfg.IncludeHostedAgentMinutes = types.BoolValue(false)

	resp := taskagent23ReadDataSource(t, hubLicenseDataSourceFixture(fake), cfg)
	var got hubLicenseDataModel
	taskagent23State(t, resp, &got)

	require.NotNil(t, fake.licenseArgs.IncludeEnterpriseUsersCount)
	assert.True(t, *fake.licenseArgs.IncludeEnterpriseUsersCount)
	require.NotNil(t, fake.licenseArgs.IncludeHostedAgentMinutes)
	assert.False(t, *fake.licenseArgs.IncludeHostedAgentMinutes)
	assert.True(t, got.TotalLicenseCount.IsNull(), "a count the service omits is null")
}

func TestUnitHubLicenseDataSource_Read_ReturnsTheApiError(t *testing.T) {
	fake := &taskagent23FakeUsageClient{err: errors.New("forbidden")}
	resp := taskagent23ReadDataSource(t, hubLicenseDataSourceFixture(fake), hubLicenseConfig("Build"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "forbidden")
}

func TestUnitHubLicenseDataSource_Read_RejectsAnEmptyAnswer(t *testing.T) {
	resp := taskagent23ReadDataSource(t, hubLicenseDataSourceFixture(&taskagent23FakeUsageClient{}), hubLicenseConfig("Build"))
	require.True(t, resp.Diagnostics.HasError())
}

func TestUnitHubLicenseDataSource_SchemaRejectsABadHubName(t *testing.T) {
	schemaResp := datasource.SchemaResponse{}
	(&HubLicenseDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)

	assert.True(t, taskagent23StringValid(t, schemaResp.Schema, "hub_name", "Build"))
	assert.True(t, taskagent23StringValid(t, schemaResp.Schema, "hub_name", "Release"))
	assert.False(t, taskagent23StringValid(t, schemaResp.Schema, "hub_name", ""))
	assert.False(t, taskagent23StringValid(t, schemaResp.Schema, "hub_name", "Build/../x"))
	assert.False(t, taskagent23StringValid(t, schemaResp.Schema, "hub_name", "a b"))
}
