//go:build all || security

package security

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/permissionsreport"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type permissionsReportsFakeClient struct {
	reports []permissionsreport.Report
	err     error
	gotID   *uuid.UUID
}

func (f *permissionsReportsFakeClient) ListPermissionsReports(context.Context) ([]permissionsreport.Report, error) {
	return f.reports, f.err
}

func (f *permissionsReportsFakeClient) GetPermissionsReport(_ context.Context, id uuid.UUID) (*permissionsreport.Report, error) {
	f.gotID = &id
	if f.err != nil {
		return nil, f.err
	}
	return &f.reports[0], nil
}

func permissionsReportsTestRead(t *testing.T, fake *permissionsReportsFakeClient, reportID, status types.String) (*datasource.ReadResponse, permissionsReportsDataModel) {
	t.Helper()
	d := NewPermissionsReportsDataSource()
	d.(datasource.DataSourceWithConfigure).Configure(context.Background(),
		datasource.ConfigureRequest{ProviderData: &client.AggregatedClient{PermissionsReportClient: fake, Ctx: context.Background()}},
		&datasource.ConfigureResponse{})
	sr := &datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, sr)
	require.False(t, sr.Diagnostics.HasError())
	require.False(t, sr.Schema.ValidateImplementation(context.Background()).HasError())
	null := tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)
	plan := tfsdk.Plan{Schema: sr.Schema, Raw: null}
	in := permissionsReportsDataModel{
		ID:       types.StringNull(),
		ReportID: reportID,
		Status:   status,
		Reports:  types.ListNull(types.ObjectType{AttrTypes: permissionsReportEntryAttrTypes}),
	}
	require.False(t, plan.Set(context.Background(), &in).HasError())
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sr.Schema, Raw: null}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sr.Schema, Raw: plan.Raw}}, resp)
	var out permissionsReportsDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func permissionsReportsTestEntries(t *testing.T, m permissionsReportsDataModel) []permissionsReportEntryModel {
	t.Helper()
	var out []permissionsReportEntryModel
	require.False(t, m.Reports.ElementsAs(context.Background(), &out, false).HasError())
	return out
}

func permissionsReportsTestReports() []permissionsreport.Report {
	one, two := uuid.MustParse("11111111-2222-3333-4444-555555555555"), uuid.MustParse("66666666-7777-8888-9999-000000000000")
	return []permissionsreport.Report{
		{
			ID: &one, ReportName: converter.String("Report for Fabrikam"), ReportStatus: converter.String("completedSuccessfully"),
			ReportStatusLastUpdatedTime: converter.String("2026-12-01T10:00:00Z"), RequestedTime: converter.String("2026-12-01T09:59:00Z"), Requestor: converter.String("Fabrikam Admin"),
		},
		{ID: &two, ReportName: converter.String("Report for Contoso"), ReportStatus: converter.String("completedWithErrors"), Error: converter.String("too many identities")},
	}
}

func TestPermissionsReportsDataSource_Read_ListsEveryReport(t *testing.T) {
	resp, m := permissionsReportsTestRead(t, &permissionsReportsFakeClient{reports: permissionsReportsTestReports()}, types.StringNull(), types.StringNull())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "permissions-reports", m.ID.ValueString())
	entries := permissionsReportsTestEntries(t, m)
	require.Len(t, entries, 2)
	assert.Equal(t, "11111111-2222-3333-4444-555555555555", entries[0].ID.ValueString())
	assert.Equal(t, "completedSuccessfully", entries[0].Status.ValueString())
	assert.Equal(t, "Fabrikam Admin", entries[0].Requestor.ValueString())
	assert.Equal(t, "too many identities", entries[1].ReportCreationError.ValueString())
}

func TestPermissionsReportsDataSource_Read_EmptyListIsAnEmptyListNotNull(t *testing.T) {
	resp, m := permissionsReportsTestRead(t, &permissionsReportsFakeClient{}, types.StringNull(), types.StringNull())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, m.Reports.IsNull())
	assert.Empty(t, m.Reports.Elements())
}

func TestPermissionsReportsDataSource_Read_StatusFilter(t *testing.T) {
	resp, m := permissionsReportsTestRead(t, &permissionsReportsFakeClient{reports: permissionsReportsTestReports()}, types.StringNull(), types.StringValue("completedWithErrors"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	entries := permissionsReportsTestEntries(t, m)
	require.Len(t, entries, 1)
	assert.Equal(t, "66666666-7777-8888-9999-000000000000", entries[0].ID.ValueString())
}

func TestPermissionsReportsDataSource_Read_ByIDUsesTheGetRoute(t *testing.T) {
	fake := &permissionsReportsFakeClient{reports: permissionsReportsTestReports()}
	resp, m := permissionsReportsTestRead(t, fake, types.StringValue("11111111-2222-3333-4444-555555555555"), types.StringNull())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.NotNil(t, fake.gotID)
	assert.Equal(t, "11111111-2222-3333-4444-555555555555", fake.gotID.String())
	assert.Equal(t, "11111111-2222-3333-4444-555555555555", m.ID.ValueString())
	assert.Len(t, permissionsReportsTestEntries(t, m), 1)
}

func TestPermissionsReportsDataSource_Read_ErrorsAreReturned(t *testing.T) {
	resp, _ := permissionsReportsTestRead(t, &permissionsReportsFakeClient{err: errors.New("boom")}, types.StringNull(), types.StringNull())
	require.True(t, resp.Diagnostics.HasError())
	resp, _ = permissionsReportsTestRead(t, &permissionsReportsFakeClient{err: errors.New("not found")}, types.StringValue("11111111-2222-3333-4444-555555555555"), types.StringNull())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not found")
}
