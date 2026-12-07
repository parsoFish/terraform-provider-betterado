//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func layoutDSTestConfig() map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"process_id":        strCfg(testWitProcessID),
		"work_item_type_id": strCfg(testWitRefName),
	}
}

func layoutDSTestModel(t *testing.T, resp *datasource.ReadResponse) formLayoutDataSourceModel {
	t.Helper()
	var model formLayoutDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	return model
}

func TestUnitLayoutDataSource_ReadsPagesSystemControlsAndExtensions(t *testing.T) {
	mock, agg := witMock(t)
	mock.EXPECT().GetFormLayout(gomock.Any(), gomock.Any()).Times(0) // refuses system types with VS403115
	mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.GetProcessWorkItemTypeArgs) (*workitemtrackingprocess.ProcessWorkItemType, error) {
			assert.Equal(t, testWitProcessID, args.ProcessId.String())
			assert.Equal(t, testWitRefName, *args.WitRefName)
			require.NotNil(t, args.Expand)
			assert.Equal(t, workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout, *args.Expand)
			return layoutWorkItemType(), nil
		},
	)
	ds := configureDS(t, NewLayoutDataSource(), agg)

	resp := runDataSourceRead(t, ds, layoutDSTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	model := layoutDSTestModel(t, resp)
	assert.Equal(t, testWitProcessID+"/"+testWitRefName, model.ID.ValueString())
	require.Len(t, model.Pages.Elements(), 1)
	page := model.Pages.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("page1"), page["id"])
	assert.Equal(t, types.BoolValue(true), page["inherited"])
	section := page["sections"].(types.List).Elements()[0].(types.Object).Attributes()
	group := section["groups"].(types.List).Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("group1"), group["id"])
	control := group["controls"].(types.List).Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("System.Description"), control["id"])
	assert.Equal(t, types.StringValue("HtmlFieldControl"), control["control_type"])

	require.Len(t, model.SystemControls.Elements(), 1)
	assert.Equal(t, types.StringValue("System.Title"), model.SystemControls.Elements()[0].(types.Object).Attributes()["id"])
	require.Len(t, model.Extensions.Elements(), 1)
	assert.Equal(t, types.StringValue("ext.one"), model.Extensions.Elements()[0].(types.Object).Attributes()["id"])
}

func TestUnitLayoutDataSource_EmptyLayoutIsEmptyLists(t *testing.T) {
	mock, agg := witMock(t)
	mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(&workitemtrackingprocess.ProcessWorkItemType{}, nil)
	resp := runDataSourceRead(t, configureDS(t, NewLayoutDataSource(), agg), layoutDSTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	model := layoutDSTestModel(t, resp)
	for name, list := range map[string]types.List{"pages": model.Pages, "system_controls": model.SystemControls, "extensions": model.Extensions} {
		assert.False(t, list.IsNull(), "%s is a known list", name)
		assert.Empty(t, list.Elements(), name)
	}
}

func TestUnitLayoutDataSource_Errors(t *testing.T) {
	cases := map[string]struct {
		err     error
		summary string
	}{
		"404": {notFoundErr(), "Not found"},
		"500 ProcessWorkItemTypeNotFoundException": {azuredevops.WrappedError{
			StatusCode: converter.Int(http.StatusInternalServerError),
			TypeKey:    converter.String(witProcessWorkItemTypeNotFoundKey),
		}, "Not found"},
		"other error": {errors.New("boom"), "Read error"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			mock, agg := witMock(t)
			mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, tc.err)
			resp := runDataSourceRead(t, configureDS(t, NewLayoutDataSource(), agg), layoutDSTestConfig())
			assert.Equal(t, []string{tc.summary}, errorSummaries(resp))
		})
	}
	t.Run("malformed process id", func(t *testing.T) {
		_, agg := witMock(t)
		cfg := layoutDSTestConfig()
		cfg["process_id"] = strCfg("nope")
		resp := runDataSourceRead(t, configureDS(t, NewLayoutDataSource(), agg), cfg)
		assert.Equal(t, []string{"Invalid process id"}, errorSummaries(resp))
	})
}

// ── fields ───────────────────────────────────────────────────────────────────

func TestUnitFieldsDataSource_ReadsFields(t *testing.T) {
	mock, agg := witMock(t)
	system := workitemtrackingprocess.CustomizationTypeValues.System
	fieldType := workitemtrackingprocess.FieldTypeValues.String
	mock.EXPECT().GetAllWorkItemTypeFields(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.GetAllWorkItemTypeFieldsArgs) (*[]workitemtrackingprocess.ProcessWorkItemTypeField, error) {
			assert.Equal(t, testWitProcessID, args.ProcessId.String())
			assert.Equal(t, testWitRefName, *args.WitRefName)
			return &[]workitemtrackingprocess.ProcessWorkItemTypeField{
				{
					ReferenceName: strPtr("System.Title"), Name: strPtr("Title"), Type: &fieldType, Description: strPtr("the title"),
					Customization: &system, IsLocked: boolPtr(false), Required: boolPtr(true), Url: strPtr("https://example.invalid/f"),
				},
				{
					ReferenceName: strPtr("Custom.Size"), Name: strPtr("Size"), DefaultValue: "M",
					AllowedValues: &[]interface{}{"S", "M", 3},
				},
			}, nil
		},
	)
	ds := configureDS(t, NewFieldsDataSource(), agg)

	resp := runDataSourceRead(t, ds, layoutDSTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model workItemTypeFieldsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, testWitProcessID+"/"+testWitRefName, model.ID.ValueString())
	require.Len(t, model.Fields.Elements(), 2, "fields keep the service order")

	title := model.Fields.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("System.Title"), title["reference_name"])
	assert.Equal(t, types.StringValue("string"), title["type"])
	assert.Equal(t, types.StringValue("system"), title["customization"])
	assert.Equal(t, types.BoolValue(true), title["required"])
	assert.Equal(t, types.BoolValue(false), title["is_locked"])
	assert.True(t, title["read_only"].IsNull(), "a property the service omitted is null, not false")
	assert.True(t, title["default_value"].IsNull())
	assert.Empty(t, title["allowed_values"].(types.List).Elements())

	size := model.Fields.Elements()[1].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("M"), size["default_value"])
	assert.Equal(t,
		[]string{"S", "M", "3"},
		[]string{
			size["allowed_values"].(types.List).Elements()[0].(types.String).ValueString(),
			size["allowed_values"].(types.List).Elements()[1].(types.String).ValueString(),
			size["allowed_values"].(types.List).Elements()[2].(types.String).ValueString(),
		})
}

func TestUnitFieldsDataSource_NoFieldsIsEmptyList(t *testing.T) {
	mock, agg := witMock(t)
	mock.EXPECT().GetAllWorkItemTypeFields(gomock.Any(), gomock.Any()).Return(nil, nil)
	resp := runDataSourceRead(t, configureDS(t, NewFieldsDataSource(), agg), layoutDSTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model workItemTypeFieldsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.False(t, model.Fields.IsNull())
	assert.Empty(t, model.Fields.Elements())
}

func TestUnitFieldsDataSource_Errors(t *testing.T) {
	cases := map[string]struct {
		err     error
		summary string
	}{
		"404":         {notFoundErr(), "Not found"},
		"other error": {errors.New("boom"), "Read error"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			mock, agg := witMock(t)
			mock.EXPECT().GetAllWorkItemTypeFields(gomock.Any(), gomock.Any()).Return(nil, tc.err)
			resp := runDataSourceRead(t, configureDS(t, NewFieldsDataSource(), agg), layoutDSTestConfig())
			assert.Equal(t, []string{tc.summary}, errorSummaries(resp))
		})
	}
}
