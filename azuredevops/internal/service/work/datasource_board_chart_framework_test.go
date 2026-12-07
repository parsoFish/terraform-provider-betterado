//go:build all || work

package work

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func boardChartDataTestSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewBoardChartDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp.Schema
}

func boardChartDataTestRead(t *testing.T, mock *azdosdkmocks.MockWorkClient) *datasource.ReadResponse {
	t.Helper()
	s := boardChartDataTestSchema(t)
	cfgModel := boardChartModel{
		ID: types.StringNull(), ProjectID: types.StringValue(boardChartTestProject), TeamID: types.StringValue(boardChartTestTeam),
		Board: types.StringValue(boardChartTestBoard), Name: types.StringValue(boardChartTestName),
		StartDate: types.StringNull(), HideIncomingColumn: types.BoolNull(), HideOutgoingColumn: types.BoolNull(),
	}
	cfg := tfsdk.Config{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	st := tfsdk.State{Schema: s, Raw: cfg.Raw}
	require.False(t, st.Set(context.Background(), &cfgModel).HasError())
	d := &BoardChartDataSource{client: &client.AggregatedClient{WorkClient: mock}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: cfg.Raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: st.Raw}}, resp)
	return resp
}

func TestBoardChartDataSource_Schema(t *testing.T) {
	s := boardChartDataTestSchema(t)
	for _, n := range []string{"project_id", "team_id", "board", "name"} {
		assert.True(t, s.Attributes[n].IsRequired(), n)
	}
	for _, n := range []string{"id", "start_date", "hide_incoming_column", "hide_outgoing_column"} {
		assert.True(t, s.Attributes[n].IsComputed(), n)
	}
}

func TestBoardChartDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBoardChart(gomock.Any(), gomock.Any()).Return(boardChartTestAPIChart(boardChartTestStart, true, false), nil)
	resp := boardChartDataTestRead(t, mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got boardChartModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, boardChartTestProject+"/"+boardChartTestTeam+"/Stories/cumulativeFlow", got.ID.ValueString())
	assert.Equal(t, boardChartTestStart, got.StartDate.ValueString())
	assert.True(t, got.HideIncomingColumn.ValueBool())
	assert.False(t, got.HideOutgoingColumn.ValueBool())
}

func TestBoardChartDataSource_Read_ErrorsAreReturned(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusInternalServerError} {
		ctrl := gomock.NewController(t)
		mock := azdosdkmocks.NewMockWorkClient(ctrl)
		mock.EXPECT().GetBoardChart(gomock.Any(), gomock.Any()).Return(nil, boardChartTestHTTPError(status))
		resp := boardChartDataTestRead(t, mock)
		assert.True(t, resp.Diagnostics.HasError(), "status %d", status)
	}
}
