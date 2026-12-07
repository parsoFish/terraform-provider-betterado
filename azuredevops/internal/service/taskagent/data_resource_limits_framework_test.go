//go:build all || taskagent_org_extras

package taskagent

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentorgextras"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newResourceLimitsDataSourceUnderTest(f *orgExtrasFake) datasource.DataSource {
	return &resourceLimitsDataSource{client: orgExtrasAggregated(f)}
}

func TestUnitResourceLimitsDataSource_Read(t *testing.T) {
	host := uuid.MustParse("c7331e41-8ebd-4afb-a765-7929e93c660f")
	quota := uuid.MustParse("20aa9d42-d96c-4e16-8cda-742909822b47")
	f := &orgExtrasFake{t: t, resourceLimits: func(context.Context) ([]taskagentorgextras.ResourceLimit, error) {
		return []taskagentorgextras.ResourceLimit{
			{
				HostID: &host, ParallelismTag: converter.String("Private"), IsHosted: converter.Bool(true),
				IsPremium: converter.Bool(false), TotalCount: converter.Int(1), TotalMinutes: converter.Int(1800),
				ResourceLimitsData: map[string]string{"FreeCount": "1", "PurchasedCount": "0"},
			},
			{HostID: &host, ParallelismTag: converter.String("Quota"), QuotaID: &quota, IsHosted: converter.Bool(true), IsPremium: converter.Bool(true), TotalCount: converter.Int(0)},
		}, nil
	}}

	resp, got := orgExtrasReadDataSource(t, newResourceLimitsDataSourceUnderTest(f), resourceLimitsDataModel{ID: types.StringNull()})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, resourceLimitsDataSourceID, got.ID.ValueString())
	require.Len(t, got.Limits, 2)

	hosted := got.Limits[0]
	assert.Equal(t, host.String(), hosted.HostID.ValueString())
	assert.Equal(t, "Private", hosted.ParallelismTag.ValueString())
	assert.True(t, hosted.IsHosted.ValueBool())
	assert.Equal(t, int64(1800), hosted.TotalMinutes.ValueInt64())
	assert.True(t, hosted.QuotaID.IsNull())
	assert.Equal(t, "1", hosted.ResourceLimitsData.Elements()["FreeCount"].(types.String).ValueString())

	quotaRow := got.Limits[1]
	assert.Equal(t, quota.String(), quotaRow.QuotaID.ValueString())
	assert.True(t, quotaRow.TotalMinutes.IsNull())
	assert.True(t, quotaRow.ResourceLimitsData.IsNull())
}

func TestUnitResourceLimitsDataSource_ReadError(t *testing.T) {
	f := &orgExtrasFake{t: t, resourceLimits: func(context.Context) ([]taskagentorgextras.ResourceLimit, error) {
		return nil, errors.New("boom")
	}}
	resp, _ := orgExtrasReadDataSource(t, newResourceLimitsDataSourceUnderTest(f), resourceLimitsDataModel{ID: types.StringNull()})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
