//go:build all || taskagent_org_extras

package taskagent

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func hubLicenseAPI(purchased, purchasedHosted int, premium bool) *taskagent.TaskHubLicenseDetails {
	return &taskagent.TaskHubLicenseDetails{
		FreeLicenseCount: converter.Int(1), FreeHostedLicenseCount: converter.Int(1),
		PurchasedLicenseCount: converter.Int(purchased), PurchasedHostedLicenseCount: converter.Int(purchasedHosted),
		HostedLicensesArePremium: converter.Bool(premium), TotalLicenseCount: converter.Int(2 + purchased),
		EnterpriseUsersCount: converter.Int(0), MsdnUsersCount: converter.Int(0), HasLicenseCountEverUpdated: converter.Bool(false),
		HostedAgentMinutesFreeCount: converter.Int(0), HostedAgentMinutesUsedCount: converter.Int(0),
		FailedToReachAllProviders: converter.Bool(false), TotalPrivateLicenseCount: converter.Int(1 + purchased),
		TotalHostedLicenseCount: converter.Int(1 + purchasedHosted),
	}
}

func hubLicensePlan(hub string, purchased, hosted types.Int64, premium types.Bool) taskHubLicenseModel {
	return taskHubLicenseModel{
		ID: types.StringUnknown(), HubName: types.StringValue(hub),
		EnterpriseUsersCount: types.Int64Unknown(), FailedToReachAllProviders: types.BoolUnknown(),
		FreeHostedLicenseCount: types.Int64Unknown(), FreeLicenseCount: types.Int64Unknown(),
		HasLicenseCountEverUpdated: types.BoolUnknown(), HostedAgentMinutesFreeCount: types.Int64Unknown(),
		HostedAgentMinutesUsedCount: types.Int64Unknown(), HostedLicensesArePremium: premium,
		MsdnUsersCount: types.Int64Unknown(), PurchasedHostedLicenseCount: hosted, PurchasedLicenseCount: purchased,
		TotalHostedLicenseCount: types.Int64Unknown(), TotalLicenseCount: types.Int64Unknown(), TotalPrivateLicenseCount: types.Int64Unknown(),
	}
}

func newTaskHubLicenseResourceUnderTest(f *orgExtrasFake) *taskHubLicenseResource {
	return &taskHubLicenseResource{client: orgExtrasAggregated(f), settleInterval: time.Millisecond, settleTimeout: 2 * time.Second}
}

func TestUnitTaskHubLicenseDataSource_Read(t *testing.T) {
	f := &orgExtrasFake{t: t, getHubLicense: func(_ context.Context, hub string) (*taskagent.TaskHubLicenseDetails, error) {
		assert.Equal(t, "build", hub)
		return hubLicenseAPI(2, 1, true), nil
	}}
	ds := &taskHubLicenseDataSource{client: orgExtrasAggregated(f)}
	cfg := hubLicensePlan("build", types.Int64Null(), types.Int64Null(), types.BoolNull())
	cfg.ID = types.StringNull()
	cfg.EnterpriseUsersCount, cfg.FailedToReachAllProviders = types.Int64Null(), types.BoolNull()
	cfg.FreeHostedLicenseCount, cfg.FreeLicenseCount = types.Int64Null(), types.Int64Null()
	cfg.HasLicenseCountEverUpdated, cfg.HostedAgentMinutesFreeCount = types.BoolNull(), types.Int64Null()
	cfg.HostedAgentMinutesUsedCount, cfg.MsdnUsersCount = types.Int64Null(), types.Int64Null()
	cfg.TotalHostedLicenseCount, cfg.TotalLicenseCount, cfg.TotalPrivateLicenseCount = types.Int64Null(), types.Int64Null(), types.Int64Null()

	resp, got := orgExtrasReadDataSource(t, ds, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "build", got.ID.ValueString())
	assert.Equal(t, int64(2), got.PurchasedLicenseCount.ValueInt64())
	assert.Equal(t, int64(1), got.PurchasedHostedLicenseCount.ValueInt64())
	assert.True(t, got.HostedLicensesArePremium.ValueBool())
	assert.Equal(t, int64(4), got.TotalLicenseCount.ValueInt64())
	assert.Equal(t, int64(1), got.FreeHostedLicenseCount.ValueInt64())
}

func TestUnitTaskHubLicenseDataSource_ReadError(t *testing.T) {
	f := &orgExtrasFake{t: t, getHubLicense: func(context.Context, string) (*taskagent.TaskHubLicenseDetails, error) {
		return nil, errors.New("boom")
	}}
	ds := &taskHubLicenseDataSource{client: orgExtrasAggregated(f)}
	cfg := hubLicensePlan("nope", types.Int64Null(), types.Int64Null(), types.BoolNull())
	resp, _ := orgExtrasReadDataSource(t, ds, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitTaskHubLicenseResource_CreateWritesOverlayAndSettles(t *testing.T) {
	current := hubLicenseAPI(0, 0, false)
	var written taskagent.TaskHubLicenseDetails
	reads := 0
	f := &orgExtrasFake{
		t: t,
		getHubLicense: func(context.Context, string) (*taskagent.TaskHubLicenseDetails, error) {
			reads++
			// read 1 is the pre-write read; reads 2 and 3 are stale; read 4 reflects the write
			if reads >= 4 {
				return hubLicenseAPI(3, 0, false), nil
			}
			return current, nil
		},
		putHubLicense: func(_ context.Context, hub string, d taskagent.TaskHubLicenseDetails) (*taskagent.TaskHubLicenseDetails, error) {
			assert.Equal(t, "build", hub)
			written = d
			return nil, nil
		},
	}
	r := newTaskHubLicenseResourceUnderTest(f)
	resp, got := orgExtrasCreate(t, r, hubLicensePlan("build", types.Int64Value(3), types.Int64Unknown(), types.BoolUnknown()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, written.PurchasedLicenseCount)
	assert.Equal(t, 3, *written.PurchasedLicenseCount)
	assert.Equal(t, 0, *written.PurchasedHostedLicenseCount, "unplanned values keep their current value")
	assert.Equal(t, 4, reads, "state is built from a read that reflects the write, not the first read")
	assert.Equal(t, "build", got.ID.ValueString())
	assert.Equal(t, int64(3), got.PurchasedLicenseCount.ValueInt64())
	assert.Equal(t, int64(5), got.TotalLicenseCount.ValueInt64())
}

func TestUnitTaskHubLicenseResource_CreateTimesOutWhenTheWriteNeverShows(t *testing.T) {
	f := &orgExtrasFake{
		t: t,
		getHubLicense: func(context.Context, string) (*taskagent.TaskHubLicenseDetails, error) {
			return hubLicenseAPI(0, 0, false), nil
		},
		putHubLicense: func(context.Context, string, taskagent.TaskHubLicenseDetails) (*taskagent.TaskHubLicenseDetails, error) {
			return nil, nil
		},
	}
	r := newTaskHubLicenseResourceUnderTest(f)
	r.settleTimeout = 30 * time.Millisecond
	resp, _ := orgExtrasCreate(t, r, hubLicensePlan("build", types.Int64Value(7), types.Int64Unknown(), types.BoolUnknown()))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "purchased_license_count is 0, want 7")
}

func TestUnitTaskHubLicenseResource_WriteError(t *testing.T) {
	f := &orgExtrasFake{
		t: t,
		getHubLicense: func(context.Context, string) (*taskagent.TaskHubLicenseDetails, error) {
			return hubLicenseAPI(0, 0, false), nil
		},
		putHubLicense: func(context.Context, string, taskagent.TaskHubLicenseDetails) (*taskagent.TaskHubLicenseDetails, error) {
			return nil, errors.New("forbidden")
		},
	}
	resp, _ := orgExtrasCreate(t, newTaskHubLicenseResourceUnderTest(f), hubLicensePlan("build", types.Int64Value(1), types.Int64Unknown(), types.BoolUnknown()))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "forbidden")
}

func TestUnitTaskHubLicenseResource_UpdateChangesPremium(t *testing.T) {
	var written taskagent.TaskHubLicenseDetails
	wrote := false
	f := &orgExtrasFake{
		t: t,
		getHubLicense: func(context.Context, string) (*taskagent.TaskHubLicenseDetails, error) {
			if wrote {
				return hubLicenseAPI(1, 0, true), nil
			}
			return hubLicenseAPI(1, 0, false), nil
		},
		putHubLicense: func(_ context.Context, _ string, d taskagent.TaskHubLicenseDetails) (*taskagent.TaskHubLicenseDetails, error) {
			written, wrote = d, true
			return nil, nil
		},
	}
	r := newTaskHubLicenseResourceUnderTest(f)
	prior := taskHubLicenseFromAPI("release", hubLicenseAPI(1, 0, false))
	resp, got := orgExtrasUpdate(t, r, prior, hubLicensePlan("release", types.Int64Value(1), types.Int64Value(0), types.BoolValue(true)))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, *written.HostedLicensesArePremium)
	assert.True(t, got.HostedLicensesArePremium.ValueBool())
}

func TestUnitTaskHubLicenseResource_ReadAndNotFound(t *testing.T) {
	prior := taskHubLicenseFromAPI("build", hubLicenseAPI(0, 0, false))

	f := &orgExtrasFake{t: t, getHubLicense: func(context.Context, string) (*taskagent.TaskHubLicenseDetails, error) {
		return hubLicenseAPI(4, 0, false), nil
	}}
	resp, got, removed := orgExtrasRead(t, newTaskHubLicenseResourceUnderTest(f), prior)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, removed)
	assert.Equal(t, int64(4), got.PurchasedLicenseCount.ValueInt64())

	notFound := http.StatusNotFound
	f.getHubLicense = func(context.Context, string) (*taskagent.TaskHubLicenseDetails, error) {
		return nil, azuredevops.WrappedError{StatusCode: &notFound}
	}
	resp, _, removed = orgExtrasRead(t, newTaskHubLicenseResourceUnderTest(f), prior)
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, removed, "a 404 removes the resource from the state")

	forbidden := http.StatusForbidden
	f.getHubLicense = func(context.Context, string) (*taskagent.TaskHubLicenseDetails, error) {
		return nil, azuredevops.WrappedError{StatusCode: &forbidden}
	}
	resp, _, removed = orgExtrasRead(t, newTaskHubLicenseResourceUnderTest(f), prior)
	assert.True(t, resp.Diagnostics.HasError(), "any other error is a diagnostic")
	assert.False(t, removed)
}

func TestUnitTaskHubLicenseResource_DeleteLeavesTheLicence(t *testing.T) {
	f := &orgExtrasFake{t: t} // any client call fails the test
	resp := orgExtrasDelete(t, newTaskHubLicenseResourceUnderTest(f), taskHubLicenseFromAPI("build", hubLicenseAPI(0, 0, false)))
	assert.False(t, resp.Diagnostics.HasError())
}
