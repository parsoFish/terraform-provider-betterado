//go:build all || workitemtracking

package workitemtracking

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func witTemplateDataTestConfig(id string) workItemTemplateDataModel {
	return workItemTemplateDataModel{
		ID: types.StringValue(id), ProjectID: types.StringValue(witMiscTestProjectID), TeamID: types.StringValue(witMiscTestTeamID),
		Name: types.StringNull(), Description: types.StringNull(), WorkItemTypeName: types.StringNull(),
		Fields: types.MapNull(types.StringType),
	}
}

func TestWorkItemTemplateDataSource_Read(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(witTemplateTestAPI("tmpl", "desc", map[string]string{"System.Title": "x"}), nil)

	var got workItemTemplateDataModel
	resp := witMiscTestDataSourceRead(t, &WorkItemTemplateDataSource{client: c}, witTemplateDataTestConfig(witMiscTestObjectID), &got)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "tmpl", got.Name.ValueString())
	assert.Equal(t, "desc", got.Description.ValueString())
	assert.Equal(t, "Task", got.WorkItemTypeName.ValueString())
	assert.Len(t, got.Fields.Elements(), 1)
}

func TestWorkItemTemplateDataSource_NoFieldsIsEmptyMap(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(witTemplateTestAPI("tmpl", "", nil), nil)

	var got workItemTemplateDataModel
	resp := witMiscTestDataSourceRead(t, &WorkItemTemplateDataSource{client: c}, witTemplateDataTestConfig(witMiscTestObjectID), &got)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, got.Fields.IsNull())
	assert.Empty(t, got.Fields.Elements())
}

func TestWorkItemTemplateDataSource_ErrorsAreReturned(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(nil, witMiscTestNotFound())
	resp := witMiscTestDataSourceRead(t, &WorkItemTemplateDataSource{client: c}, witTemplateDataTestConfig(witMiscTestObjectID), nil)
	assert.True(t, resp.Diagnostics.HasError(), "a template that does not exist is an error, not an empty result")
}
