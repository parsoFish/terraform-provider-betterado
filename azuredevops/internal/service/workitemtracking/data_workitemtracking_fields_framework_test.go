//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestUnitFieldsDataSource_ListsOrganizationFields(t *testing.T) {
	mock, agg := witReadMock(t)
	pick := uuid.MustParse(witReadTestQueryID)
	fieldType := workitemtracking.FieldTypeValues.String
	usage := workitemtracking.FieldUsageValues.WorkItem
	mock.EXPECT().GetWorkItemFields(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetWorkItemFieldsArgs) (*[]workitemtracking.WorkItemField2, error) {
			assert.Nil(t, args.Project, "no project means an organization-wide listing")
			assert.Nil(t, args.Expand)
			return &[]workitemtracking.WorkItemField2{
				{
					Name: witReadStrPtr("Title"), ReferenceName: witReadStrPtr("System.Title"), Type: &fieldType, Usage: &usage,
					ReadOnly: witReadBoolPtr(false), CanSortBy: witReadBoolPtr(true), IsQueryable: witReadBoolPtr(true),
					Url: witReadStrPtr("https://x/fields/System.Title"),
					SupportedOperations: &[]workitemtracking.WorkItemFieldOperation{
						{ReferenceName: witReadStrPtr("SupportedOperations.Equals")},
						{ReferenceName: witReadStrPtr("SupportedOperations.Contains")},
					},
				},
				{Name: witReadStrPtr("Pick"), ReferenceName: witReadStrPtr("Custom.Pick"), IsPicklist: witReadBoolPtr(true), PicklistId: &pick},
			}, nil
		},
	)
	ds := witReadConfigured(t, NewFieldsDataSource(), agg)

	resp, _ := witReadRun(t, ds, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model witFieldsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "organization", model.ID.ValueString())
	require.Len(t, model.Fields, 2)
	assert.Equal(t, "System.Title", model.Fields[0].ReferenceName.ValueString())
	assert.Equal(t, "string", model.Fields[0].Type.ValueString())
	assert.Equal(t, "workItem", model.Fields[0].Usage.ValueString())
	assert.True(t, model.Fields[0].CanSortBy.ValueBool())
	assert.Equal(t, []string{"SupportedOperations.Equals", "SupportedOperations.Contains"}, model.Fields[0].SupportedOperations)
	assert.Equal(t, "", model.Fields[0].PicklistID.ValueString())
	assert.Equal(t, witReadTestQueryID, model.Fields[1].PicklistID.ValueString())
	assert.True(t, model.Fields[1].IsPicklist.ValueBool())
	assert.Empty(t, model.Fields[1].SupportedOperations)
}

func TestUnitFieldsDataSource_ProjectAndExpandArePassed(t *testing.T) {
	mock, agg := witReadMock(t)
	mock.EXPECT().GetWorkItemFields(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetWorkItemFieldsArgs) (*[]workitemtracking.WorkItemField2, error) {
			require.NotNil(t, args.Project)
			assert.Equal(t, witReadTestProject, *args.Project)
			require.NotNil(t, args.Expand)
			assert.Equal(t, workitemtracking.GetFieldsExpandValues.ExtensionFields, *args.Expand)
			return &[]workitemtracking.WorkItemField2{}, nil
		},
	)
	ds := witReadConfigured(t, NewFieldsDataSource(), agg)

	resp, _ := witReadRun(t, ds, map[string]tftypes.Value{
		"project_id": witReadStrCfg(witReadTestProject),
		"expand":     witReadStrCfg("extensionFields"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model witFieldsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, witReadTestProject, model.ID.ValueString())
	assert.NotNil(t, model.Fields, "an empty listing is an empty list, not null")
	assert.Empty(t, model.Fields)
}

func TestUnitFieldsDataSource_ServiceErrorIsReturned(t *testing.T) {
	mock, agg := witReadMock(t)
	mock.EXPECT().GetWorkItemFields(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	ds := witReadConfigured(t, NewFieldsDataSource(), agg)

	resp, _ := witReadRun(t, ds, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitFieldsDataSource_NotConfiguredIsAnError(t *testing.T) {
	resp, _ := witReadRun(t, NewFieldsDataSource(), nil)
	require.True(t, resp.Diagnostics.HasError())
}
