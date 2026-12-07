//go:build all || tfvc

package tfvc

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tfvc"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func tfvcLabelsTestConfig() tfvcLabelsModel {
	return tfvcLabelsModel{
		ID: types.StringNull(), ProjectID: types.StringNull(), Name: types.StringNull(), Owner: types.StringNull(),
		LabelScope: types.StringNull(), ItemLabelFilter: types.StringNull(), MaxResults: types.Int64Null(), ItemsPerLabel: types.Int64Null(),
		Labels: types.ListNull(types.ObjectType{AttrTypes: tfvcLabelAttrTypes}),
	}
}

func tfvcLabelsTestAPI(id int, name string) git.TfvcLabelRef {
	return git.TfvcLabelRef{
		Id: &id, Name: converter.String(name), Description: converter.String("a release"), LabelScope: converter.String("$/Contoso Web"),
		ModifiedDate: tfvcTestTime(), Owner: tfvcTestIdentity("Ann"),
	}
}

func TestTfvcLabelsDataSource_searchesTheLabels(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	var sent tfvc.GetLabelsArgs
	tfvcMock.EXPECT().GetLabels(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ interface{}, args tfvc.GetLabelsArgs) (*[]git.TfvcLabelRef, error) {
			sent = args
			return &[]git.TfvcLabelRef{tfvcLabelsTestAPI(3, "v1")}, nil
		},
	)
	cfg := tfvcLabelsTestConfig()
	cfg.ProjectID = types.StringValue(tfvcTestProject)
	cfg.Name = types.StringValue("v*")
	cfg.Owner = types.StringValue("Ann")
	cfg.LabelScope = types.StringValue("$/Contoso Web")
	cfg.ItemLabelFilter = types.StringValue("$/Contoso Web/a.txt")
	resp, got := tfvcTestRead(t, NewTfvcLabelsDataSource(), tfvcMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, tfvcTestProject, *sent.Project)
	assert.Equal(t, "v*", *sent.RequestData.Name)
	assert.Equal(t, "Ann", *sent.RequestData.Owner)
	assert.Equal(t, "$/Contoso Web", *sent.RequestData.LabelScope)
	assert.Equal(t, "$/Contoso Web/a.txt", *sent.RequestData.ItemLabelFilter)
	assert.Equal(t, tfvcPageSize, *sent.Top)

	assert.Equal(t, tfvcTestProject+"/labels", got.ID.ValueString())
	items := got.Labels.Elements()
	require.Len(t, items, 1)
	a := items[0].(types.Object).Attributes()
	assert.Equal(t, int64(3), a["label_id"].(types.Int64).ValueInt64())
	assert.Equal(t, "v1", a["name"].(types.String).ValueString())
	assert.Equal(t, "a release", a["description"].(types.String).ValueString())
	assert.Equal(t, "$/Contoso Web", a["label_scope"].(types.String).ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", a["modified_date"].(types.String).ValueString())
	assert.Equal(t, "Ann", a["owner"].(types.Object).Attributes()["display_name"].(types.String).ValueString())
	assert.Empty(t, a["items"].(types.List).Elements(), "no items are read unless asked for")
	assert.False(t, a["items"].(types.List).IsNull())
}

func TestTfvcLabelsDataSource_noLabelsIsAnEmptyList(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	tfvcMock.EXPECT().GetLabels(gomock.Any(), gomock.Any()).Return(&[]git.TfvcLabelRef{}, nil)
	resp, got := tfvcTestRead(t, NewTfvcLabelsDataSource(), tfvcMock, tfvcLabelsTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "labels", got.ID.ValueString())
	assert.False(t, got.Labels.IsNull())
	assert.Empty(t, got.Labels.Elements())
}

func TestTfvcLabelsDataSource_readsTheItemsOfEachLabel(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	tfvcMock.EXPECT().GetLabels(gomock.Any(), gomock.Any()).Return(&[]git.TfvcLabelRef{tfvcLabelsTestAPI(3, "v1"), tfvcLabelsTestAPI(4, "v2")}, nil)
	for _, id := range []string{"3", "4"} {
		tfvcMock.EXPECT().GetLabelItems(gomock.Any(), tfvc.GetLabelItemsArgs{LabelId: converter.String(id), Top: converter.Int(5)}).
			Return(&[]git.TfvcItem{tfvcItemTestAPI("$/Contoso Web/a.txt", false, 2)}, nil)
	}
	cfg := tfvcLabelsTestConfig()
	cfg.ItemsPerLabel = types.Int64Value(5)
	resp, got := tfvcTestRead(t, NewTfvcLabelsDataSource(), tfvcMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	for _, label := range got.Labels.Elements() {
		items := label.(types.Object).Attributes()["items"].(types.List).Elements()
		require.Len(t, items, 1)
		assert.Equal(t, "$/Contoso Web/a.txt", items[0].(types.Object).Attributes()["path"].(types.String).ValueString())
	}
}

func TestTfvcLabelsDataSource_errorsAreReturned(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	tfvcMock.EXPECT().GetLabels(gomock.Any(), gomock.Any()).Return(nil, assert.AnError)
	resp, _ := tfvcTestRead(t, NewTfvcLabelsDataSource(), tfvcMock, tfvcLabelsTestConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), assert.AnError.Error())

	tfvcMock = tfvcTestMock(t)
	tfvcMock.EXPECT().GetLabels(gomock.Any(), gomock.Any()).Return(&[]git.TfvcLabelRef{tfvcLabelsTestAPI(3, "v1")}, nil)
	tfvcMock.EXPECT().GetLabelItems(gomock.Any(), gomock.Any()).Return(nil, assert.AnError)
	cfg := tfvcLabelsTestConfig()
	cfg.ItemsPerLabel = types.Int64Value(5)
	resp, _ = tfvcTestRead(t, NewTfvcLabelsDataSource(), tfvcMock, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "label 3")
}
