//go:build all || work

package work

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func boardColumnSuggestedValuesTestSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewBoardColumnSuggestedValuesDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp.Schema
}

func boardColumnSuggestedValuesTestRead(t *testing.T, mock *azdosdkmocks.MockWorkClient, project types.String) *datasource.ReadResponse {
	t.Helper()
	s := boardColumnSuggestedValuesTestSchema(t)
	raw := tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
	cfgModel := boardColumnSuggestedValuesModel{
		ID: types.StringNull(), ProjectID: project,
		Values: types.ListNull(types.ObjectType{AttrTypes: boardColumnSuggestedValueAttrTypes}),
	}
	st := tfsdk.State{Schema: s, Raw: raw}
	require.False(t, st.Set(context.Background(), &cfgModel).HasError())
	d := &BoardColumnSuggestedValuesDataSource{client: &client.AggregatedClient{WorkClient: mock}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: st.Raw}}, resp)
	return resp
}

func boardColumnSuggestedValuesTestNames(t *testing.T, resp *datasource.ReadResponse) []string {
	t.Helper()
	var got boardColumnSuggestedValuesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	var rows []struct {
		Name types.String `tfsdk:"name"`
	}
	require.False(t, got.Values.ElementsAs(context.Background(), &rows, false).HasError())
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Name.ValueString())
	}
	return out
}

func TestBoardColumnSuggestedValuesDataSource_Schema(t *testing.T) {
	s := boardColumnSuggestedValuesTestSchema(t)
	assert.True(t, s.Attributes["project_id"].IsOptional())
	assert.True(t, s.Attributes["values"].IsComputed())
	assert.True(t, s.Attributes["id"].IsComputed())
}

func TestBoardColumnSuggestedValuesDataSource_Read_Project(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetColumnSuggestedValues(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args work.GetColumnSuggestedValuesArgs) (*[]work.BoardSuggestedValue, error) {
			require.NotNil(t, args.Project)
			assert.Equal(t, boardChartTestProject, *args.Project)
			return &[]work.BoardSuggestedValue{{Name: converter.String("Active")}, {Name: converter.String("Closed")}, {Name: converter.String("New")}}, nil
		},
	)
	resp := boardColumnSuggestedValuesTestRead(t, mock, types.StringValue(boardChartTestProject))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"Active", "Closed", "New"}, boardColumnSuggestedValuesTestNames(t, resp))
	var got boardColumnSuggestedValuesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, boardChartTestProject, got.ID.ValueString())
}

func TestBoardColumnSuggestedValuesDataSource_Read_OrganizationWhenNoProject(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetColumnSuggestedValues(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args work.GetColumnSuggestedValuesArgs) (*[]work.BoardSuggestedValue, error) {
			assert.Nil(t, args.Project)
			return &[]work.BoardSuggestedValue{}, nil
		},
	)
	resp := boardColumnSuggestedValuesTestRead(t, mock, types.StringNull())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, boardColumnSuggestedValuesTestNames(t, resp))
	var got boardColumnSuggestedValuesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, boardColumnSuggestedValuesOrganizationID, got.ID.ValueString())
}

func TestBoardColumnSuggestedValuesDataSource_Read_ErrorIsReturned(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetColumnSuggestedValues(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := boardColumnSuggestedValuesTestRead(t, mock, types.StringValue(boardChartTestProject))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
