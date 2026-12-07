//go:build all || work

package work

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	boardDSTestProjectID = "6ddb680c-093d-4953-9561-2266eb7af800"
	boardDSTestTeamID    = "11111111-2222-3333-4444-555555555555"
	boardDSTestBoardID   = "2ebb6a06-96b8-4a33-bbfa-08ec0c73b775"
	boardDSTestColumnID  = "e3c32f63-e78e-4c3d-ba7b-9cfdf376363e"
)

func boardDSTestSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewBoardDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

// boardDSTestRead runs Read with the given configuration values; an empty
// idOrName value leaves the attribute null.
func boardDSTestRead(t *testing.T, mock *azdosdkmocks.MockWorkClient, projectID, teamID, id, name string) *datasource.ReadResponse {
	t.Helper()
	s := boardDSTestSchema(t)
	obj := s.Type().TerraformType(context.Background()).(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for k, typ := range obj.AttributeTypes {
		vals[k] = tftypes.NewValue(typ, nil)
	}
	set := func(k, v string) {
		if v != "" {
			vals[k] = tftypes.NewValue(tftypes.String, v)
		}
	}
	set("project_id", projectID)
	set("team_id", teamID)
	set("id", id)
	set("name", name)
	raw := tftypes.NewValue(obj, vals)

	d := &BoardDataSource{client: &client.AggregatedClient{WorkClient: mock, Ctx: context.Background()}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(obj, nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: raw}}, resp)
	return resp
}

func boardDSTestBoard() *adowork.Board {
	boardID := uuid.MustParse(boardDSTestBoardID)
	colID := uuid.MustParse(boardDSTestColumnID)
	rowID := uuid.MustParse("00000000-0000-0000-0000-000000000000")
	incoming := adowork.BoardColumnTypeValues.Incoming
	inProgress := adowork.BoardColumnTypeValues.InProgress
	allowed := map[string]map[string][]string{
		"Incoming":   {"User Story": {"New"}},
		"InProgress": {"User Story": {"Active", "New", "Resolved"}},
	}
	return &adowork.Board{
		Id:              &boardID,
		Name:            converter.String("Stories"),
		Url:             converter.String("https://x/boards/Stories"),
		Revision:        converter.Int(7),
		CanEdit:         converter.Bool(true),
		IsValid:         converter.Bool(true),
		AllowedMappings: &allowed,
		Fields: &adowork.BoardFields{
			ColumnField: &adowork.FieldReference{ReferenceName: converter.String("WEF_X_Kanban.Column")},
			RowField:    &adowork.FieldReference{ReferenceName: converter.String("WEF_X_Kanban.Lane")},
			DoneField:   &adowork.FieldReference{ReferenceName: converter.String("WEF_X_Kanban.Column.Done")},
		},
		Columns: &[]adowork.BoardColumn{
			{
				Id:            &colID,
				Name:          converter.String("New"),
				ColumnType:    &incoming,
				ItemLimit:     converter.Int(0),
				StateMappings: &map[string]string{"User Story": "New"},
			},
			{
				Name:          converter.String("Active"),
				ColumnType:    &inProgress,
				ItemLimit:     converter.Int(5),
				IsSplit:       converter.Bool(true),
				Description:   converter.String("work in flight"),
				StateMappings: &map[string]string{"User Story": "Active", "Bug": "Active"},
			},
		},
		Rows: &[]adowork.BoardRow{
			{Id: &rowID},
			{Id: &rowID, Name: converter.String("Expedite"), Color: converter.String("FFFF0000")},
		},
	}
}

func TestBoardDataSource_Schema(t *testing.T) {
	s := boardDSTestSchema(t)
	for _, n := range []string{"project_id", "team_id"} {
		require.Contains(t, s.Attributes, n)
		assert.True(t, s.Attributes[n].IsRequired(), n)
	}
	for _, n := range []string{"id", "name"} {
		require.Contains(t, s.Attributes, n)
		assert.True(t, s.Attributes[n].IsOptional(), n)
		assert.True(t, s.Attributes[n].IsComputed(), n)
	}
	for _, n := range []string{"revision", "can_edit", "is_valid", "allowed_mappings", "fields", "columns", "rows"} {
		require.Contains(t, s.Attributes, n, n)
		assert.True(t, s.Attributes[n].IsComputed(), n)
		assert.False(t, s.Attributes[n].IsOptional(), n)
		assert.False(t, s.Attributes[n].IsRequired(), n)
	}
}

func TestBoardDataSource_Read_ByIDFlattensEveryField(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBoard(gomock.Any(), adowork.GetBoardArgs{
		Project: converter.String(boardDSTestProjectID),
		Team:    converter.String(boardDSTestTeamID),
		Id:      converter.String(boardDSTestBoardID),
	}).Return(boardDSTestBoard(), nil)

	resp := boardDSTestRead(t, mock, boardDSTestProjectID, boardDSTestTeamID, boardDSTestBoardID, "")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got boardDSModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, boardDSTestBoardID, got.ID.ValueString())
	assert.Equal(t, "Stories", got.Name.ValueString())
	assert.Equal(t, int64(7), got.Revision.ValueInt64())
	assert.True(t, got.CanEdit.ValueBool())
	assert.True(t, got.IsValid.ValueBool())

	var mappings map[string]map[string][]string
	require.False(t, got.AllowedMappings.ElementsAs(context.Background(), &mappings, false).HasError())
	assert.Equal(t, map[string][]string{"User Story": {"Active", "New", "Resolved"}}, mappings["InProgress"])
	assert.Equal(t, map[string][]string{"User Story": {"New"}}, mappings["Incoming"])

	var fields boardDSFieldsModel
	require.False(t, got.Fields.As(context.Background(), &fields, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, "WEF_X_Kanban.Column", fields.ColumnFieldReferenceName.ValueString())
	assert.Equal(t, "WEF_X_Kanban.Lane", fields.RowFieldReferenceName.ValueString())
	assert.Equal(t, "WEF_X_Kanban.Column.Done", fields.DoneFieldReferenceName.ValueString())

	var cols []boardDSColumnModel
	require.False(t, got.Columns.ElementsAs(context.Background(), &cols, false).HasError())
	require.Len(t, cols, 2)
	assert.Equal(t, boardDSTestColumnID, cols[0].ID.ValueString())
	assert.Equal(t, "New", cols[0].Name.ValueString())
	assert.Equal(t, "incoming", cols[0].ColumnType.ValueString())
	assert.Equal(t, int64(0), cols[0].ItemLimit.ValueInt64())
	assert.True(t, cols[0].IsSplit.IsNull(), "an absent isSplit stays null")
	assert.Equal(t, "Active", cols[1].Name.ValueString())
	assert.Equal(t, "inProgress", cols[1].ColumnType.ValueString())
	assert.Equal(t, int64(5), cols[1].ItemLimit.ValueInt64())
	assert.True(t, cols[1].IsSplit.ValueBool())
	assert.Equal(t, "work in flight", cols[1].Description.ValueString())
	assert.True(t, cols[1].ID.IsNull())
	var sm map[string]string
	require.False(t, cols[1].StateMappings.ElementsAs(context.Background(), &sm, false).HasError())
	assert.Equal(t, map[string]string{"User Story": "Active", "Bug": "Active"}, sm)

	var rows []boardDSRowModel
	require.False(t, got.Rows.ElementsAs(context.Background(), &rows, false).HasError())
	require.Len(t, rows, 2)
	assert.Equal(t, "00000000-0000-0000-0000-000000000000", rows[0].ID.ValueString())
	assert.True(t, rows[0].Name.IsNull(), "the default swimlane has no name")
	assert.True(t, rows[0].Color.IsNull())
	assert.Equal(t, "Expedite", rows[1].Name.ValueString())
	assert.Equal(t, "FFFF0000", rows[1].Color.ValueString())
}

func TestBoardDataSource_Read_ByNameKeepsConfiguredNameAndSetsID(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBoard(gomock.Any(), adowork.GetBoardArgs{
		Project: converter.String(boardDSTestProjectID),
		Team:    converter.String(boardDSTestTeamID),
		Id:      converter.String("stories"),
	}).Return(boardDSTestBoard(), nil)

	resp := boardDSTestRead(t, mock, boardDSTestProjectID, boardDSTestTeamID, "", "stories")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got boardDSModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, boardDSTestBoardID, got.ID.ValueString(), "the id is filled in from the response")
	assert.Equal(t, "stories", got.Name.ValueString(), "a configured name is kept as written when it matches ignoring case")
}

func TestBoardDataSource_Read_NilCollectionsAreEmptyNotNull(t *testing.T) {
	boardID := uuid.MustParse(boardDSTestBoardID)
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBoard(gomock.Any(), gomock.Any()).Return(&adowork.Board{Id: &boardID, Name: converter.String("Stories")}, nil)

	resp := boardDSTestRead(t, mock, boardDSTestProjectID, boardDSTestTeamID, "", "Stories")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got boardDSModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.Columns.IsNull())
	assert.Empty(t, got.Columns.Elements())
	assert.False(t, got.Rows.IsNull())
	assert.Empty(t, got.Rows.Elements())
	assert.False(t, got.AllowedMappings.IsNull())
	assert.Empty(t, got.AllowedMappings.Elements())
	assert.True(t, got.Fields.IsNull())
	assert.True(t, got.Revision.IsNull())
	assert.True(t, got.CanEdit.IsNull())
	assert.True(t, got.IsValid.IsNull())
}

func TestBoardDataSource_Read_NameMismatchIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBoard(gomock.Any(), gomock.Any()).Return(boardDSTestBoard(), nil)

	resp := boardDSTestRead(t, mock, boardDSTestProjectID, boardDSTestTeamID, "", "Epics")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), `"Epics"`)
}

func TestBoardDataSource_Read_IDMismatchIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBoard(gomock.Any(), gomock.Any()).Return(boardDSTestBoard(), nil)

	resp := boardDSTestRead(t, mock, boardDSTestProjectID, boardDSTestTeamID, "cbdc632c-054e-455d-99ba-a90f03b3ec60", "")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "cbdc632c-054e-455d-99ba-a90f03b3ec60")
}

func TestBoardDataSource_Read_NeitherIDNorNameIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)

	resp := boardDSTestRead(t, mock, boardDSTestProjectID, boardDSTestTeamID, "", "")
	require.True(t, resp.Diagnostics.HasError())
}

func TestBoardDataSource_Read_APIErrorIsReturned(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBoard(gomock.Any(), gomock.Any()).Return(nil, errors.New("TF400497: boom"))

	resp := boardDSTestRead(t, mock, boardDSTestProjectID, boardDSTestTeamID, "", "Stories")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "TF400497: boom")
}

func TestBoardDataSource_Read_ResponseWithoutIDIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetBoard(gomock.Any(), gomock.Any()).Return(&adowork.Board{Name: converter.String("Stories")}, nil)

	resp := boardDSTestRead(t, mock, boardDSTestProjectID, boardDSTestTeamID, "", "Stories")
	require.True(t, resp.Diagnostics.HasError())
}

func TestBoardDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewBoardDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_board", resp.TypeName)
}
