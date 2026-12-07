//go:build all || work

package work

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func boardCardSettingsTestRead(t *testing.T, mock *azdosdkmocks.MockWorkClient) (*datasource.ReadResponse, boardCardSettingsDataSourceModel) {
	t.Helper()
	ctx := context.Background()
	d := &BoardCardSettingsDataSource{client: &client.AggregatedClient{WorkClient: mock, Ctx: ctx}}
	var schemaResp datasource.SchemaResponse
	d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	s := schemaResp.Schema
	cfg := tfsdk.Config{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	in := boardCardSettingsDataSourceModel{
		ID:        types.StringNull(),
		ProjectID: types.StringValue(boardCardSettingsTestProjectID),
		TeamID:    types.StringValue(boardCardSettingsTestTeamID),
		Board:     types.StringValue(boardCardSettingsTestBoard),
		Cards:     types.ListNull(boardCardSettingsFieldObjectType),
	}
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	require.False(t, state.Set(ctx, &in).HasError())
	cfg.Raw = state.Raw
	resp := &datasource.ReadResponse{State: state}
	d.Read(ctx, datasource.ReadRequest{Config: cfg}, resp)
	var out boardCardSettingsDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(ctx, &out).HasError())
	}
	return resp, out
}

func TestBoardCardSettingsDataSource_Read_FlattensEveryField(t *testing.T) {
	t.Parallel()
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	cards := map[string][]adowork.FieldSetting{
		"User Story": {boardCardSettingsTestField("System.Title", ""), boardCardSettingsTestField("System.AssignedTo", "AvatarAndFullName")},
		"Bug":        {boardCardSettingsTestField("System.Title", "")},
	}
	mock.EXPECT().GetBoardCardSettings(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adowork.GetBoardCardSettingsArgs) (*adowork.BoardCardSettings, error) {
			assert.Equal(t, boardCardSettingsTestProjectID, *args.Project)
			assert.Equal(t, boardCardSettingsTestTeamID, *args.Team)
			assert.Equal(t, boardCardSettingsTestBoard, *args.Board)
			return &adowork.BoardCardSettings{Cards: &cards}, nil
		},
	)

	resp, out := boardCardSettingsTestRead(t, mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, boardCardSettingsTestProjectID+"/"+boardCardSettingsTestTeamID+"/"+boardCardSettingsTestBoard, out.ID.ValueString())

	var models []boardCardSettingsFieldModel
	require.False(t, out.Cards.ElementsAs(context.Background(), &models, false).HasError())
	require.Len(t, models, 3)
	// Types in alphabetical order, fields in the service's order.
	assert.Equal(t, "Bug", models[0].WorkItemType.ValueString())
	assert.Equal(t, "User Story", models[1].WorkItemType.ValueString())
	assert.Equal(t, "System.Title", models[1].FieldIdentifier.ValueString())
	assert.True(t, models[1].DisplayFormat.IsNull())
	assert.Equal(t, "System.AssignedTo", models[2].FieldIdentifier.ValueString())
	assert.Equal(t, "AvatarAndFullName", models[2].DisplayFormat.ValueString())
}

func TestBoardCardSettingsDataSource_Read_NoCardsIsAnEmptyList(t *testing.T) {
	t.Parallel()
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetBoardCardSettings(gomock.Any(), gomock.Any()).Return(&adowork.BoardCardSettings{}, nil)

	resp, out := boardCardSettingsTestRead(t, mock)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, out.Cards.IsNull())
	assert.Empty(t, out.Cards.Elements())
}

func TestBoardCardSettingsDataSource_Read_ErrorIsReturned(t *testing.T) {
	t.Parallel()
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetBoardCardSettings(gomock.Any(), gomock.Any()).Return(nil, boardCardSettingsTestHTTPError(http.StatusNotFound))

	resp, _ := boardCardSettingsTestRead(t, mock)
	require.True(t, resp.Diagnostics.HasError(), "a data source for a board that is not there is an error, not an empty answer")
}
