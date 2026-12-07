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

const tfvcShelvesetsTestID = "wip;" + tfvcTestGUID

func tfvcShelvesetsTestConfig() tfvcShelvesetsModel {
	return tfvcShelvesetsModel{
		ID: types.StringNull(), Name: types.StringNull(), Owner: types.StringNull(), MaxResults: types.Int64Null(),
		MaxCommentLength: types.Int64Null(), ChangesPerShelveset: types.Int64Null(), IncludeWorkItems: types.BoolNull(),
		Shelvesets: types.ListNull(types.ObjectType{AttrTypes: tfvcShelvesetAttrTypes}),
	}
}

func tfvcShelvesetsTestAPI() git.TfvcShelvesetRef {
	return git.TfvcShelvesetRef{
		Id: converter.String(tfvcShelvesetsTestID), Name: converter.String("wip"), Owner: tfvcTestIdentity("Ann"),
		Comment: converter.String("parked"), CommentTruncated: converter.Bool(false), CreatedDate: tfvcTestTime(),
	}
}

func TestTfvcShelvesetsDataSource_searchesTheShelvesets(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	var sent tfvc.GetShelvesetsArgs
	tfvcMock.EXPECT().GetShelvesets(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ interface{}, args tfvc.GetShelvesetsArgs) (*[]git.TfvcShelvesetRef, error) {
			sent = args
			return &[]git.TfvcShelvesetRef{tfvcShelvesetsTestAPI()}, nil
		},
	)
	cfg := tfvcShelvesetsTestConfig()
	cfg.Name = types.StringValue("wip")
	cfg.Owner = types.StringValue("Ann")
	cfg.MaxCommentLength = types.Int64Value(20)
	resp, got := tfvcTestRead(t, NewTfvcShelvesetsDataSource(), tfvcMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "wip", *sent.RequestData.Name)
	assert.Equal(t, "Ann", *sent.RequestData.Owner)
	assert.Equal(t, 20, *sent.RequestData.MaxCommentLength)
	assert.Equal(t, tfvcPageSize, *sent.Top)

	assert.Equal(t, "shelvesets", got.ID.ValueString())
	items := got.Shelvesets.Elements()
	require.Len(t, items, 1)
	a := items[0].(types.Object).Attributes()
	assert.Equal(t, tfvcShelvesetsTestID, a["shelveset_id"].(types.String).ValueString())
	assert.Equal(t, "wip", a["name"].(types.String).ValueString())
	assert.Equal(t, "parked", a["comment"].(types.String).ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", a["created_date"].(types.String).ValueString())
	assert.Equal(t, "Ann", a["owner"].(types.Object).Attributes()["display_name"].(types.String).ValueString())
	assert.Empty(t, a["changes"].(types.List).Elements())
	assert.False(t, a["changes"].(types.List).IsNull())
	assert.Empty(t, a["work_items"].(types.List).Elements())
}

func TestTfvcShelvesetsDataSource_readsChangesAndWorkItems(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	tfvcMock.EXPECT().GetShelvesets(gomock.Any(), gomock.Any()).Return(&[]git.TfvcShelvesetRef{tfvcShelvesetsTestAPI()}, nil)
	changeType := git.VersionControlChangeTypeValues.Edit
	tfvcMock.EXPECT().GetShelvesetChanges(gomock.Any(), tfvc.GetShelvesetChangesArgs{ShelvesetId: converter.String(tfvcShelvesetsTestID), Top: converter.Int(10)}).
		Return(&[]git.TfvcChange{{
			ChangeType: &changeType, PendingVersion: converter.Int(6),
			Item: map[string]interface{}{"path": "$/Contoso Web/a.txt"},
		}, {ChangeType: &changeType}}, nil)
	tfvcMock.EXPECT().GetShelvesetWorkItems(gomock.Any(), tfvc.GetShelvesetWorkItemsArgs{ShelvesetId: converter.String(tfvcShelvesetsTestID)}).
		Return(&[]git.AssociatedWorkItem{{Id: converter.Int(12), Title: converter.String("Fix"), State: converter.String("Active"), WorkItemType: converter.String("Bug")}}, nil)

	cfg := tfvcShelvesetsTestConfig()
	cfg.ChangesPerShelveset = types.Int64Value(10)
	cfg.IncludeWorkItems = types.BoolValue(true)
	resp, got := tfvcTestRead(t, NewTfvcShelvesetsDataSource(), tfvcMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	a := got.Shelvesets.Elements()[0].(types.Object).Attributes()
	changes := a["changes"].(types.List).Elements()
	require.Len(t, changes, 2)
	c := changes[0].(types.Object).Attributes()
	assert.Equal(t, "edit", c["change_type"].(types.String).ValueString())
	assert.Equal(t, "$/Contoso Web/a.txt", c["path"].(types.String).ValueString())
	assert.Equal(t, int64(6), c["pending_version"].(types.Int64).ValueInt64())
	assert.True(t, changes[1].(types.Object).Attributes()["path"].(types.String).IsNull())
	work := a["work_items"].(types.List).Elements()
	require.Len(t, work, 1)
	w := work[0].(types.Object).Attributes()
	assert.Equal(t, int64(12), w["id"].(types.Int64).ValueInt64())
	assert.Equal(t, "Bug", w["work_item_type"].(types.String).ValueString())
}

func TestTfvcShelvesetsDataSource_noShelvesetsIsAnEmptyList(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	tfvcMock.EXPECT().GetShelvesets(gomock.Any(), gomock.Any()).Return(&[]git.TfvcShelvesetRef{}, nil)
	resp, got := tfvcTestRead(t, NewTfvcShelvesetsDataSource(), tfvcMock, tfvcShelvesetsTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, got.Shelvesets.IsNull())
	assert.Empty(t, got.Shelvesets.Elements())
}

func TestTfvcShelvesetsDataSource_errorsAreReturned(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	tfvcMock.EXPECT().GetShelvesets(gomock.Any(), gomock.Any()).Return(nil, assert.AnError)
	resp, _ := tfvcTestRead(t, NewTfvcShelvesetsDataSource(), tfvcMock, tfvcShelvesetsTestConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), assert.AnError.Error())

	tfvcMock = tfvcTestMock(t)
	tfvcMock.EXPECT().GetShelvesets(gomock.Any(), gomock.Any()).Return(&[]git.TfvcShelvesetRef{tfvcShelvesetsTestAPI()}, nil)
	tfvcMock.EXPECT().GetShelvesetChanges(gomock.Any(), gomock.Any()).Return(nil, assert.AnError)
	cfg := tfvcShelvesetsTestConfig()
	cfg.ChangesPerShelveset = types.Int64Value(1)
	resp, _ = tfvcTestRead(t, NewTfvcShelvesetsDataSource(), tfvcMock, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tfvcShelvesetsTestID)
}
