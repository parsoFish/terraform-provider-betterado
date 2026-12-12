//go:build all || workitemtracking

package workitemtracking

import (
	"context"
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
	mock.EXPECT().GetTag(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetTagArgs) (*workitemtracking.WorkItemTagDefinition, error) {
			assert.Equal(t, "wanted", *args.TagIdOrName)
			assert.Equal(t, witMiscTestProjectID, *args.Project)
			return witTagTestDefPtr("Wanted"), nil
		})

	var got workItemTagDataModel
	resp := witMiscTestDataSourceRead(t, &WorkItemTagDataSource{client: c}, witTagDataTestConfig(types.StringNull(), types.StringValue("wanted")), &got)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, witTagTestID.String(), got.ID.ValueString())
	assert.Equal(t, "Wanted", got.Name.ValueString(), "the server casing is kept")
	assert.Equal(t, "2026-03-04T05:06:07Z", got.LastUpdated.ValueString())
}

func TestWorkItemTagDataSource_ByID(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetTag(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetTagArgs) (*workitemtracking.WorkItemTagDefinition, error) {
			assert.Equal(t, witTagTestID.String(), *args.TagIdOrName)
			return witTagTestDefPtr("Wanted"), nil
		})

	var got workItemTagDataModel
	resp := witMiscTestDataSourceRead(t, &WorkItemTagDataSource{client: c}, witTagDataTestConfig(types.StringValue(witTagTestID.String()), types.StringNull()), &got)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, witTagTestID.String(), got.ID.ValueString())
	assert.Equal(t, "Wanted", got.Name.ValueString())
	assert.Equal(t, "2026-03-04T05:06:07Z", got.LastUpdated.ValueString())
}

func TestWorkItemTagDataSource_ByIDNotFound(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetTag(gomock.Any(), gomock.Any()).Return(nil, witMiscTestNotFound())
	resp := witMiscTestDataSourceRead(t, &WorkItemTagDataSource{client: c}, witTagDataTestConfig(types.StringValue(witTagTestID.String()), types.StringNull()), nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Work item tag not found", resp.Diagnostics.Errors()[0].Summary())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), witTagTestID.String())
}

func TestWorkItemTagDataSource_ByNameNotFound(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetTag(gomock.Any(), gomock.Any()).Return(nil, witMiscTestNotFound())
	mock.EXPECT().GetTags(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemTagDefinition{*witTagTestDefPtr("Other")}, nil)
	resp := witMiscTestDataSourceRead(t, &WorkItemTagDataSource{client: c}, witTagDataTestConfig(types.StringNull(), types.StringValue("absent")), nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Work item tag not found", resp.Diagnostics.Errors()[0].Summary())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "absent")
}

func TestWorkItemTagDataSource_ByNameFallsBackToTheListing(t *testing.T) {
	for label, directErr := range map[string]error{"not found": witMiscTestNotFound(), "refused": witMiscTestServerError()} {
		t.Run(label, func(t *testing.T) {
			c, mock := witMiscTestClient(t)
			mock.EXPECT().GetTag(gomock.Any(), gomock.Any()).Return(nil, directErr)
			mock.EXPECT().GetTags(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args workitemtracking.GetTagsArgs) (*[]workitemtracking.WorkItemTagDefinition, error) {
					assert.Equal(t, witMiscTestProjectID, *args.Project)
					return &[]workitemtracking.WorkItemTagDefinition{*witTagTestDefPtr("Area/Sub Tag")}, nil
				})

			var got workItemTagDataModel
			resp := witMiscTestDataSourceRead(t, &WorkItemTagDataSource{client: c}, witTagDataTestConfig(types.StringNull(), types.StringValue("area/sub tag")), &got)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, witTagTestID.String(), got.ID.ValueString())
			assert.Equal(t, "Area/Sub Tag", got.Name.ValueString())
		})
	}
}

func TestWorkItemTagDataSource_ByIDDoesNotReadTheListing(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetTag(gomock.Any(), gomock.Any()).Return(nil, witMiscTestServerError())
	resp := witMiscTestDataSourceRead(t, &WorkItemTagDataSource{client: c}, witTagDataTestConfig(types.StringValue(witTagTestID.String()), types.StringNull()), nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error reading work item tag", resp.Diagnostics.Errors()[0].Summary())
}

func TestWorkItemTagDataSource_OtherErrorIsReturned(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetTag(gomock.Any(), gomock.Any()).Return(nil, witMiscTestServerError())
	mock.EXPECT().GetTags(gomock.Any(), gomock.Any()).Return(nil, witMiscTestServerError())
	resp := witMiscTestDataSourceRead(t, &WorkItemTagDataSource{client: c}, witTagDataTestConfig(types.StringNull(), types.StringValue("x")), nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.NotEqual(t, "Work item tag not found", resp.Diagnostics.Errors()[0].Summary())
}
