//go:build all || workitemtracking

package workitemtracking

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func witTagDataTestConfig(id, name types.String) workItemTagDataModel {
	return workItemTagDataModel{
		ID: id, ProjectID: types.StringValue(witMiscTestProjectID), Name: name, LastUpdated: types.StringNull(),
	}
}

func TestWorkItemTagDataSource_ByName(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetTags(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemTagDefinition{witTagTestDef("other"), witTagTestDef("Wanted")}, nil)

	var got workItemTagDataModel
	resp := witMiscTestDataSourceRead(t, &WorkItemTagDataSource{client: c}, witTagDataTestConfig(types.StringNull(), types.StringValue("wanted")), &got)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, witTagTestID.String(), got.ID.ValueString())
	assert.Equal(t, "Wanted", got.Name.ValueString(), "the name matches case-insensitively and the server casing is kept")
	assert.Equal(t, "2026-03-04T05:06:07Z", got.LastUpdated.ValueString())
}

func TestWorkItemTagDataSource_ByID(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetTags(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemTagDefinition{witTagTestDef("Wanted")}, nil)

	var got workItemTagDataModel
	resp := witMiscTestDataSourceRead(t, &WorkItemTagDataSource{client: c}, witTagDataTestConfig(types.StringValue(witTagTestID.String()), types.StringNull()), &got)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "Wanted", got.Name.ValueString())
}

func TestWorkItemTagDataSource_NotFound(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetTags(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemTagDefinition{witTagTestDef("other")}, nil).Times(2)

	resp := witMiscTestDataSourceRead(t, &WorkItemTagDataSource{client: c}, witTagDataTestConfig(types.StringNull(), types.StringValue("absent")), nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "absent")

	resp = witMiscTestDataSourceRead(t, &WorkItemTagDataSource{client: c}, witTagDataTestConfig(types.StringValue("99999999-9999-9999-9999-999999999999"), types.StringNull()), nil)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestWorkItemTagDataSource_ListErrorIsReturned(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetTags(gomock.Any(), gomock.Any()).Return(nil, witMiscTestServerError())
	resp := witMiscTestDataSourceRead(t, &WorkItemTagDataSource{client: c}, witTagDataTestConfig(types.StringNull(), types.StringValue("x")), nil)
	assert.True(t, resp.Diagnostics.HasError())
}
