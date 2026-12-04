//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func witCatalogStr(s string) *string { return &s }
func witCatalogPtrBool(b bool) *bool { return &b }
func witCatalogInt(i int) *int       { return &i }

func witCatalogNotFound() error {
	code := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &code}
}

func witCatalogMock(t *testing.T) (*azdosdkmocks.MockWorkitemtrackingClient, *client.AggregatedClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(gomock.NewController(t))
	return mock, &client.AggregatedClient{WorkItemTrackingClient: mock}
}

// witCatalogRead configures ds with the mock client and runs Read against a
// config in which every attribute is null unless named in cfg, so the real
// schema, config decoding and state encoding are exercised.
func witCatalogRead(t *testing.T, ds datasource.DataSource, agg *client.AggregatedClient, cfg map[string]tftypes.Value) (*datasource.ReadResponse, tfsdk.State) {
	t.Helper()
	ctx := context.Background()

	var cfgResp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{ProviderData: agg}, &cfgResp)
	require.False(t, cfgResp.Diagnostics.HasError(), "%v", cfgResp.Diagnostics)

	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)

	all := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		all[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range cfg {
		_, known := objType.AttributeTypes[name]
		require.True(t, known, "test sets unknown attribute %q", name)
		all[name] = v
	}

	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, all)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, req, resp)
	return resp, resp.State
}

func witCatalogStrCfg(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }
func witCatalogIntCfg(i int64) tftypes.Value  { return tftypes.NewValue(tftypes.Number, i) }

func witCatalogErrorText(resp *datasource.ReadResponse) string {
	text := ""
	for _, d := range resp.Diagnostics.Errors() {
		text += d.Summary() + ": " + d.Detail() + "\n"
	}
	return text
}

// ── icons ────────────────────────────────────────────────────────────────────

func TestUnitWorkItemIconsDataSource_ListsIcons(t *testing.T) {
	mock, agg := witCatalogMock(t)
	mock.EXPECT().GetWorkItemIcons(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemIcon{
		{Id: witCatalogStr("icon_clipboard"), Url: witCatalogStr("https://x/icon_clipboard")},
		{Id: witCatalogStr("icon_crown"), Url: witCatalogStr("https://x/icon_crown")},
	}, nil)

	resp, state := witCatalogRead(t, NewWorkItemIconsDataSource(), agg, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model workItemIconsModel
	require.False(t, state.Get(context.Background(), &model).HasError())
	assert.Equal(t, "all", model.ID.ValueString())
	require.Len(t, model.Icons, 2)
	assert.Equal(t, "icon_clipboard", model.Icons[0].ID.ValueString())
	assert.Equal(t, "https://x/icon_crown", model.Icons[1].URL.ValueString())
}

func TestUnitWorkItemIconsDataSource_ReadsOneIconByName(t *testing.T) {
	mock, agg := witCatalogMock(t)
	mock.EXPECT().GetWorkItemIconJson(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetWorkItemIconJsonArgs) (*workitemtracking.WorkItemIcon, error) {
			require.NotNil(t, args.Icon)
			assert.Equal(t, "icon_crown", *args.Icon)
			return &workitemtracking.WorkItemIcon{Id: witCatalogStr("icon_crown"), Url: witCatalogStr("https://x/icon_crown")}, nil
		},
	)

	resp, state := witCatalogRead(t, NewWorkItemIconsDataSource(), agg, map[string]tftypes.Value{"name": witCatalogStrCfg("icon_crown")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model workItemIconsModel
	require.False(t, state.Get(context.Background(), &model).HasError())
	assert.Equal(t, "icon_crown", model.ID.ValueString())
	require.Len(t, model.Icons, 1)
	assert.Equal(t, "icon_crown", model.Icons[0].ID.ValueString())
}

func TestUnitWorkItemIconsDataSource_ListErrorIsReported(t *testing.T) {
	mock, agg := witCatalogMock(t)
	mock.EXPECT().GetWorkItemIcons(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp, _ := witCatalogRead(t, NewWorkItemIconsDataSource(), agg, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, witCatalogErrorText(resp), "boom")
}

// ── relation types ───────────────────────────────────────────────────────────

func witCatalogRelationType() workitemtracking.WorkItemRelationType {
	return workitemtracking.WorkItemRelationType{
		ReferenceName: witCatalogStr("System.LinkTypes.Hierarchy-Forward"),
		Name:          witCatalogStr("Child"),
		Url:           witCatalogStr("https://x/relations/child"),
		Attributes: &map[string]interface{}{
			"usage":                    "workItemLink",
			"topology":                 "tree",
			"directional":              true,
			"editable":                 false,
			"enabled":                  true,
			"acyclic":                  true,
			"singleTarget":             false,
			"remote":                   false,
			"isForward":                true,
			"oppositeEndReferenceName": "System.LinkTypes.Hierarchy-Reverse",
		},
	}
}

func TestUnitWorkItemRelationTypesDataSource_ListsRelationTypes(t *testing.T) {
	mock, agg := witCatalogMock(t)
	mock.EXPECT().GetRelationTypes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemRelationType{
		witCatalogRelationType(),
		{ReferenceName: witCatalogStr("AttachedFile"), Name: witCatalogStr("Attached File"), Attributes: &map[string]interface{}{"usage": "resourceLink"}},
	}, nil)

	resp, state := witCatalogRead(t, NewWorkItemRelationTypesDataSource(), agg, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model workItemRelationTypesModel
	require.False(t, state.Get(context.Background(), &model).HasError())
	assert.Equal(t, "all", model.ID.ValueString())
	require.Len(t, model.RelationTypes, 2)

	child := model.RelationTypes[0]
	assert.Equal(t, "System.LinkTypes.Hierarchy-Forward", child.ReferenceName.ValueString())
	assert.Equal(t, "Child", child.Name.ValueString())
	assert.Equal(t, "workItemLink", child.Usage.ValueString())
	assert.Equal(t, "tree", child.Topology.ValueString())
	assert.True(t, child.Directional.ValueBool())
	assert.False(t, child.Editable.ValueBool())
	assert.True(t, child.Enabled.ValueBool())
	assert.True(t, child.Acyclic.ValueBool())
	assert.False(t, child.SingleTarget.ValueBool())
	assert.False(t, child.Remote.ValueBool())
	assert.True(t, child.IsForward.ValueBool())
	assert.Equal(t, "System.LinkTypes.Hierarchy-Reverse", child.OppositeEndReferenceName.ValueString())

	attached := model.RelationTypes[1]
	assert.Equal(t, "resourceLink", attached.Usage.ValueString())
	assert.True(t, attached.Topology.IsNull(), "a property the service omits is null")
	assert.True(t, attached.Directional.IsNull())
}

func TestUnitWorkItemRelationTypesDataSource_ReadsOneByReferenceName(t *testing.T) {
	mock, agg := witCatalogMock(t)
	relationType := witCatalogRelationType()
	mock.EXPECT().GetRelationType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetRelationTypeArgs) (*workitemtracking.WorkItemRelationType, error) {
			require.NotNil(t, args.Relation)
			assert.Equal(t, "System.LinkTypes.Hierarchy-Forward", *args.Relation)
			return &relationType, nil
		},
	)

	resp, state := witCatalogRead(t, NewWorkItemRelationTypesDataSource(), agg,
		map[string]tftypes.Value{"reference_name": witCatalogStrCfg("System.LinkTypes.Hierarchy-Forward")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model workItemRelationTypesModel
	require.False(t, state.Get(context.Background(), &model).HasError())
	assert.Equal(t, "System.LinkTypes.Hierarchy-Forward", model.ID.ValueString())
	require.Len(t, model.RelationTypes, 1)
}

func TestUnitWorkItemRelationTypesDataSource_RefusesAnAttributeOfTheWrongType(t *testing.T) {
	mock, agg := witCatalogMock(t)
	mock.EXPECT().GetRelationTypes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemRelationType{
		{ReferenceName: witCatalogStr("X"), Attributes: &map[string]interface{}{"directional": "yes"}},
	}, nil)

	resp, _ := witCatalogRead(t, NewWorkItemRelationTypesDataSource(), agg, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, witCatalogErrorText(resp), `attribute "directional" is string`)
}

// ── tags ─────────────────────────────────────────────────────────────────────

func TestUnitWorkItemTagsDataSource_ListsTags(t *testing.T) {
	mock, agg := witCatalogMock(t)
	tagID := uuid.MustParse("fe987cf4-1c5d-46ee-8221-75a57f8a383e")
	updated := azuredevops.Time{Time: witCatalogParseTime(t, "2026-12-04T10:13:59.187Z")}
	mock.EXPECT().GetTags(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetTagsArgs) (*[]workitemtracking.WorkItemTagDefinition, error) {
			require.NotNil(t, args.Project)
			assert.Equal(t, "proj", *args.Project)
			return &[]workitemtracking.WorkItemTagDefinition{
				{Id: &tagID, Name: witCatalogStr("one"), Url: witCatalogStr("https://x/tags/1"), LastUpdated: &updated},
				{Name: witCatalogStr("bare")},
			}, nil
		},
	)

	resp, state := witCatalogRead(t, NewWorkItemTagsDataSource(), agg, map[string]tftypes.Value{"project_id": witCatalogStrCfg("proj")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model workItemTagsModel
	require.False(t, state.Get(context.Background(), &model).HasError())
	assert.Equal(t, "proj", model.ID.ValueString())
	require.Len(t, model.Tags, 2)
	assert.Equal(t, tagID.String(), model.Tags[0].ID.ValueString())
	assert.Equal(t, "one", model.Tags[0].Name.ValueString())
	assert.Equal(t, "2026-12-04T10:13:59.187Z", model.Tags[0].LastUpdated.ValueString())
	assert.True(t, model.Tags[1].ID.IsNull())
	assert.True(t, model.Tags[1].LastUpdated.IsNull())
}

func TestUnitWorkItemTagsDataSource_EmptyProjectGivesEmptyList(t *testing.T) {
	mock, agg := witCatalogMock(t)
	mock.EXPECT().GetTags(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemTagDefinition{}, nil)

	resp, state := witCatalogRead(t, NewWorkItemTagsDataSource(), agg, map[string]tftypes.Value{"project_id": witCatalogStrCfg("proj")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model workItemTagsModel
	require.False(t, state.Get(context.Background(), &model).HasError())
	assert.False(t, model.Tags == nil)
	assert.Empty(t, model.Tags)
}

func TestUnitWorkItemTagsDataSource_ErrorIsReported(t *testing.T) {
	mock, agg := witCatalogMock(t)
	mock.EXPECT().GetTags(gomock.Any(), gomock.Any()).Return(nil, witCatalogNotFound())

	resp, _ := witCatalogRead(t, NewWorkItemTagsDataSource(), agg, map[string]tftypes.Value{"project_id": witCatalogStrCfg("gone")})
	require.True(t, resp.Diagnostics.HasError(), "a missing project is an error for a data source")
	assert.Contains(t, witCatalogErrorText(resp), `"gone"`)
}

// ── templates ────────────────────────────────────────────────────────────────

func TestUnitWorkItemTemplatesDataSource_ListsTemplatesOfATeam(t *testing.T) {
	mock, agg := witCatalogMock(t)
	templateID := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	mock.EXPECT().GetTemplates(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetTemplatesArgs) (*[]workitemtracking.WorkItemTemplateReference, error) {
			require.NotNil(t, args.Project)
			require.NotNil(t, args.Team)
			require.NotNil(t, args.Workitemtypename)
			assert.Equal(t, "proj", *args.Project)
			assert.Equal(t, "team", *args.Team)
			assert.Equal(t, "Task", *args.Workitemtypename)
			return &[]workitemtracking.WorkItemTemplateReference{
				{Id: &templateID, Name: witCatalogStr("tpl"), Description: witCatalogStr("d"), WorkItemTypeName: witCatalogStr("Task"), Url: witCatalogStr("https://x/t")},
			}, nil
		},
	)

	resp, state := witCatalogRead(t, NewWorkItemTemplatesDataSource(), agg, map[string]tftypes.Value{
		"project_id":          witCatalogStrCfg("proj"),
		"team_id":             witCatalogStrCfg("team"),
		"work_item_type_name": witCatalogStrCfg("Task"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model workItemTemplatesModel
	require.False(t, state.Get(context.Background(), &model).HasError())
	assert.Equal(t, "proj/team", model.ID.ValueString())
	require.Len(t, model.Templates, 1)
	assert.Equal(t, templateID.String(), model.Templates[0].ID.ValueString())
	assert.Equal(t, "tpl", model.Templates[0].Name.ValueString())
	assert.Equal(t, "d", model.Templates[0].Description.ValueString())
	assert.Equal(t, "Task", model.Templates[0].WorkItemTypeName.ValueString())
}

func TestUnitWorkItemTemplatesDataSource_NoTypeFilterSendsNone(t *testing.T) {
	mock, agg := witCatalogMock(t)
	mock.EXPECT().GetTemplates(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetTemplatesArgs) (*[]workitemtracking.WorkItemTemplateReference, error) {
			assert.Nil(t, args.Workitemtypename)
			return &[]workitemtracking.WorkItemTemplateReference{}, nil
		},
	)

	resp, state := witCatalogRead(t, NewWorkItemTemplatesDataSource(), agg, map[string]tftypes.Value{
		"project_id": witCatalogStrCfg("proj"),
		"team_id":    witCatalogStrCfg("team"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model workItemTemplatesModel
	require.False(t, state.Get(context.Background(), &model).HasError())
	assert.Empty(t, model.Templates)
}

// ── recycle bin ──────────────────────────────────────────────────────────────

func TestUnitWorkItemRecyclebinDataSource_ListsDeletedWorkItemsInBatches(t *testing.T) {
	mock, agg := witCatalogMock(t)
	total := workItemRecyclebinBatchSize + 5
	refs := make([]workitemtracking.WorkItemDeleteShallowReference, 0, total)
	for i := 1; i <= total; i++ {
		refs = append(refs, workitemtracking.WorkItemDeleteShallowReference{Id: witCatalogInt(i)})
	}
	mock.EXPECT().GetDeletedWorkItemShallowReferences(gomock.Any(), gomock.Any()).Return(&refs, nil)

	var batches []int
	mock.EXPECT().GetDeletedWorkItems(gomock.Any(), gomock.Any()).Times(2).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetDeletedWorkItemsArgs) (*[]workitemtracking.WorkItemDeleteReference, error) {
			require.NotNil(t, args.Ids)
			batches = append(batches, len(*args.Ids))
			out := []workitemtracking.WorkItemDeleteReference{}
			for _, id := range *args.Ids {
				out = append(out, workitemtracking.WorkItemDeleteReference{
					Id: witCatalogInt(id), Name: witCatalogStr("wi"), Type: witCatalogStr("Task"), Project: witCatalogStr("proj"),
					DeletedBy: witCatalogStr("me"), DeletedDate: witCatalogStr("12/4/2026 10:42:22 AM"), Url: witCatalogStr("https://x"),
					Code: witCatalogInt(200),
				})
			}
			return &out, nil
		},
	)

	resp, state := witCatalogRead(t, NewWorkItemRecyclebinDataSource(), agg, map[string]tftypes.Value{"project_id": witCatalogStrCfg("proj")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []int{workItemRecyclebinBatchSize, 5}, batches)

	var model workItemRecyclebinModel
	require.False(t, state.Get(context.Background(), &model).HasError())
	assert.Equal(t, "proj", model.ID.ValueString())
	require.Len(t, model.Items, total)
	assert.EqualValues(t, 1, model.Items[0].ID.ValueInt64())
	assert.Equal(t, "Task", model.Items[0].Type.ValueString())
	assert.Equal(t, "me", model.Items[0].DeletedBy.ValueString())
	assert.True(t, model.Items[0].Fields.IsNull(), "fields are only read for one item")
}

func TestUnitWorkItemRecyclebinDataSource_EmptyBinMakesNoDetailCall(t *testing.T) {
	mock, agg := witCatalogMock(t)
	mock.EXPECT().GetDeletedWorkItemShallowReferences(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemDeleteShallowReference{}, nil)

	resp, state := witCatalogRead(t, NewWorkItemRecyclebinDataSource(), agg, map[string]tftypes.Value{"project_id": witCatalogStrCfg("proj")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model workItemRecyclebinModel
	require.False(t, state.Get(context.Background(), &model).HasError())
	assert.False(t, model.Items == nil)
	assert.Empty(t, model.Items)
}

func TestUnitWorkItemRecyclebinDataSource_SkipsAnItemDestroyedMeanwhileAndRefusesOtherFailures(t *testing.T) {
	mock, agg := witCatalogMock(t)
	mock.EXPECT().GetDeletedWorkItemShallowReferences(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemDeleteShallowReference{
		{Id: witCatalogInt(1)}, {Id: witCatalogInt(2)},
	}, nil).Times(2)
	gomock.InOrder(
		mock.EXPECT().GetDeletedWorkItems(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemDeleteReference{
			{Id: witCatalogInt(1), Name: witCatalogStr("kept"), Code: witCatalogInt(200)},
			{Id: witCatalogInt(2), Code: witCatalogInt(404), Message: witCatalogStr("destroyed")},
		}, nil),
		mock.EXPECT().GetDeletedWorkItems(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemDeleteReference{
			{Id: witCatalogInt(1), Code: witCatalogInt(403), Message: witCatalogStr("denied")},
		}, nil),
	)

	resp, state := witCatalogRead(t, NewWorkItemRecyclebinDataSource(), agg, map[string]tftypes.Value{"project_id": witCatalogStrCfg("proj")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model workItemRecyclebinModel
	require.False(t, state.Get(context.Background(), &model).HasError())
	require.Len(t, model.Items, 1)
	assert.Equal(t, "kept", model.Items[0].Name.ValueString())

	resp, _ = witCatalogRead(t, NewWorkItemRecyclebinDataSource(), agg, map[string]tftypes.Value{"project_id": witCatalogStrCfg("proj")})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, witCatalogErrorText(resp), "denied")
}

func TestUnitWorkItemRecyclebinDataSource_ReadsOneItemWithItsFields(t *testing.T) {
	mock, agg := witCatalogMock(t)
	fields := map[string]interface{}{
		"System.Title":                   "the title",
		"Microsoft.VSTS.Common.Priority": float64(2),
		"System.AssignedTo":              map[string]interface{}{"displayName": "me"},
	}
	mock.EXPECT().GetDeletedWorkItem(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetDeletedWorkItemArgs) (*workitemtracking.WorkItemDelete, error) {
			require.NotNil(t, args.Id)
			assert.Equal(t, 330, *args.Id)
			return &workitemtracking.WorkItemDelete{
				Id: witCatalogInt(330), Name: witCatalogStr("the title"), Type: witCatalogStr("Issue"),
				Resource: &workitemtracking.WorkItem{Fields: &fields},
			}, nil
		},
	)

	resp, state := witCatalogRead(t, NewWorkItemRecyclebinDataSource(), agg, map[string]tftypes.Value{
		"project_id":   witCatalogStrCfg("proj"),
		"work_item_id": witCatalogIntCfg(330),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model workItemRecyclebinModel
	require.False(t, state.Get(context.Background(), &model).HasError())
	assert.Equal(t, "proj/330", model.ID.ValueString())
	require.Len(t, model.Items, 1)
	got := map[string]string{}
	require.False(t, model.Items[0].Fields.ElementsAs(context.Background(), &got, false).HasError())
	assert.Equal(t, "the title", got["System.Title"])
	assert.Equal(t, "2", got["Microsoft.VSTS.Common.Priority"])
	assert.JSONEq(t, `{"displayName":"me"}`, got["System.AssignedTo"])
}

func TestUnitWorkItemRecyclebinDataSource_OneItemNotInTheBinIsAnError(t *testing.T) {
	mock, agg := witCatalogMock(t)
	mock.EXPECT().GetDeletedWorkItem(gomock.Any(), gomock.Any()).Return(nil, witCatalogNotFound())

	resp, _ := witCatalogRead(t, NewWorkItemRecyclebinDataSource(), agg, map[string]tftypes.Value{
		"project_id":   witCatalogStrCfg("proj"),
		"work_item_id": witCatalogIntCfg(9),
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, witCatalogErrorText(resp), "not in the recycle bin")
}

// ── project work item type ───────────────────────────────────────────────────

func TestUnitWorkItemTypeDataSource_ReadsTypeFieldsStatesAndTransitions(t *testing.T) {
	mock, agg := witCatalogMock(t)
	mock.EXPECT().GetWorkItemType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetWorkItemTypeArgs) (*workitemtracking.WorkItemType, error) {
			require.NotNil(t, args.Project)
			require.NotNil(t, args.Type)
			assert.Equal(t, "proj", *args.Project)
			assert.Equal(t, "Task", *args.Type)
			return &workitemtracking.WorkItemType{
				Name:          witCatalogStr("Task"),
				ReferenceName: witCatalogStr("Microsoft.VSTS.WorkItemTypes.Task"),
				Description:   witCatalogStr("Tracks work."),
				Color:         witCatalogStr("A4880A"),
				Icon:          &workitemtracking.WorkItemIcon{Id: witCatalogStr("icon_clipboard"), Url: witCatalogStr("https://x/icon")},
				IsDisabled:    witCatalogPtrBool(false),
				Url:           witCatalogStr("https://x/type"),
				Fields: &[]workitemtracking.WorkItemTypeFieldInstance{
					{Name: witCatalogStr("Title"), ReferenceName: witCatalogStr("System.Title"), AlwaysRequired: witCatalogPtrBool(true), AllowedValues: &[]string{"a", "b"}},
					{Name: witCatalogStr("Rev"), ReferenceName: witCatalogStr("System.Rev"), HelpText: witCatalogStr("h"), DefaultValue: witCatalogStr("1")},
				},
				States: &[]workitemtracking.WorkItemStateColor{
					{Name: witCatalogStr("New"), Color: witCatalogStr("b2b2b2"), Category: witCatalogStr("Proposed")},
				},
				Transitions: &map[string][]workitemtracking.WorkItemStateTransition{
					"New":    {{To: witCatalogStr("Active"), Actions: &[]string{"Start"}}, {To: witCatalogStr("Closed")}},
					"Active": {{To: witCatalogStr("New")}},
				},
			}, nil
		},
	)

	resp, state := witCatalogRead(t, NewWorkItemTypeDataSource(), agg, map[string]tftypes.Value{
		"project_id": witCatalogStrCfg("proj"),
		"name":       witCatalogStrCfg("Task"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model workItemTypeModel
	require.False(t, state.Get(context.Background(), &model).HasError())
	assert.Equal(t, "proj/Task", model.ID.ValueString())
	assert.Equal(t, "Microsoft.VSTS.WorkItemTypes.Task", model.ReferenceName.ValueString())
	assert.Equal(t, "A4880A", model.Color.ValueString())
	assert.Equal(t, "icon_clipboard", model.IconID.ValueString())
	assert.Equal(t, "https://x/icon", model.IconURL.ValueString())
	assert.False(t, model.IsDisabled.ValueBool())

	require.Len(t, model.Fields, 2)
	assert.Equal(t, "System.Title", model.Fields[0].ReferenceName.ValueString())
	assert.True(t, model.Fields[0].AlwaysRequired.ValueBool())
	var allowed []string
	require.False(t, model.Fields[0].AllowedValues.ElementsAs(context.Background(), &allowed, false).HasError())
	assert.Equal(t, []string{"a", "b"}, allowed)
	assert.Equal(t, "1", model.Fields[1].DefaultValue.ValueString())
	assert.Equal(t, 0, len(model.Fields[1].AllowedValues.Elements()))

	require.Len(t, model.States, 1)
	assert.Equal(t, "Proposed", model.States[0].Category.ValueString())

	require.Len(t, model.Transitions, 3)
	assert.Equal(t, "Active", model.Transitions[0].From.ValueString(), "transitions are ordered by source state")
	assert.Equal(t, "New", model.Transitions[1].From.ValueString())
	assert.Equal(t, "Active", model.Transitions[1].To.ValueString())
	var actions []string
	require.False(t, model.Transitions[1].Actions.ElementsAs(context.Background(), &actions, false).HasError())
	assert.Equal(t, []string{"Start"}, actions)
	assert.Equal(t, 0, len(model.Transitions[2].Actions.Elements()))
}

func TestUnitWorkItemTypeDataSource_ErrorIsReported(t *testing.T) {
	mock, agg := witCatalogMock(t)
	mock.EXPECT().GetWorkItemType(gomock.Any(), gomock.Any()).Return(nil, witCatalogNotFound())

	resp, _ := witCatalogRead(t, NewWorkItemTypeDataSource(), agg, map[string]tftypes.Value{
		"project_id": witCatalogStrCfg("proj"),
		"name":       witCatalogStrCfg("Nope"),
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, witCatalogErrorText(resp), `"Nope"`)
}

func TestUnitWorkItemCatalogDataSources_RefuseAnUnconfiguredClient(t *testing.T) {
	for name, ds := range map[string]datasource.DataSource{
		"icons":          NewWorkItemIconsDataSource(),
		"recyclebin":     NewWorkItemRecyclebinDataSource(),
		"relation_types": NewWorkItemRelationTypesDataSource(),
		"tags":           NewWorkItemTagsDataSource(),
		"templates":      NewWorkItemTemplatesDataSource(),
		"type":           NewWorkItemTypeDataSource(),
	} {
		t.Run(name, func(t *testing.T) {
			var resp datasource.ConfigureResponse
			ds.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: "not a client"}, &resp)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

func witCatalogParseTime(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339Nano, value)
	require.NoError(t, err)
	return parsed
}
