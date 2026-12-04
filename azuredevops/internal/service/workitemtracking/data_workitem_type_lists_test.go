//go:build all || workitemtracking

package workitemtracking

import (
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const witTypeDSProject = "demo-project"

func TestUnitWorkItemTypesDataSource_ReadsTypes(t *testing.T) {
	mock, agg := witTypeDSMock(t)
	mock.EXPECT().GetWorkItemTypes(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ any, args workitemtracking.GetWorkItemTypesArgs) (*[]workitemtracking.WorkItemType, error) {
			require.NotNil(t, args.Project)
			assert.Equal(t, witTypeDSProject, *args.Project)
			return &[]workitemtracking.WorkItemType{
				{
					Name:          witTypeDSStrPtr("Bug"),
					ReferenceName: witTypeDSStrPtr("Microsoft.VSTS.WorkItemTypes.Bug"),
					Description:   witTypeDSStrPtr("A defect"),
					Color:         witTypeDSStrPtr("CC293D"),
					Icon:          &workitemtracking.WorkItemIcon{Id: witTypeDSStrPtr("icon_insect"), Url: witTypeDSStrPtr("https://x/icon_insect")},
					IsDisabled:    witTypeDSBoolPtr(false),
					XmlForm:       witTypeDSStrPtr("<FORM/>"),
				},
				{Name: witTypeDSStrPtr("Retired"), IsDisabled: witTypeDSBoolPtr(true)},
			}, nil
		},
	)
	ds := witTypeDSConfigured(t, NewWorkItemTypesDataSource(), agg)

	resp := witTypeDSRead(t, ds, map[string]string{"project_id": witTypeDSProject})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, witTypeDSProject, witTypeDSGet[string](t, resp, path.Root("id")))
	first := path.Root("work_item_types").AtListIndex(0)
	assert.Equal(t, "Bug", witTypeDSGet[string](t, resp, first.AtName("name")))
	assert.Equal(t, "Microsoft.VSTS.WorkItemTypes.Bug", witTypeDSGet[string](t, resp, first.AtName("reference_name")))
	assert.Equal(t, "CC293D", witTypeDSGet[string](t, resp, first.AtName("color")))
	assert.Equal(t, "icon_insect", witTypeDSGet[string](t, resp, first.AtName("icon_id")))
	assert.Equal(t, "https://x/icon_insect", witTypeDSGet[string](t, resp, first.AtName("icon_url")))
	assert.False(t, witTypeDSGet[bool](t, resp, first.AtName("is_disabled")))
	assert.Equal(t, "<FORM/>", witTypeDSGet[string](t, resp, first.AtName("xml_form")))

	second := path.Root("work_item_types").AtListIndex(1)
	assert.True(t, witTypeDSGet[bool](t, resp, second.AtName("is_disabled")))
	assert.Equal(t, "", witTypeDSGet[string](t, resp, second.AtName("icon_id")), "a type without an icon reads as empty")
}

func TestUnitWorkItemTypesDataSource_NoTypesIsEmptyList(t *testing.T) {
	mock, agg := witTypeDSMock(t)
	mock.EXPECT().GetWorkItemTypes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkItemType{}, nil)
	ds := witTypeDSConfigured(t, NewWorkItemTypesDataSource(), agg)

	resp := witTypeDSRead(t, ds, map[string]string{"project_id": witTypeDSProject})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, witTypeDSGet[types.List](t, resp, path.Root("work_item_types")).Elements())
}

func TestUnitWorkItemTypesDataSource_Errors(t *testing.T) {
	cases := map[string]struct {
		err     error
		summary string
	}{
		"not found":   {witTypeDSNotFoundErr(), "Not found"},
		"other error": {errors.New("boom"), "Read error"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			mock, agg := witTypeDSMock(t)
			mock.EXPECT().GetWorkItemTypes(gomock.Any(), gomock.Any()).Return(nil, tc.err)
			ds := witTypeDSConfigured(t, NewWorkItemTypesDataSource(), agg)

			resp := witTypeDSRead(t, ds, map[string]string{"project_id": witTypeDSProject})
			assert.Equal(t, []string{tc.summary}, witTypeDSSummaries(resp))
		})
	}
}

func witTypeDSCategory(name, ref, def string, members ...string) workitemtracking.WorkItemTypeCategory {
	refs := []workitemtracking.WorkItemTypeReference{}
	for _, m := range members {
		refs = append(refs, workitemtracking.WorkItemTypeReference{Name: witTypeDSStrPtr(m)})
	}
	return workitemtracking.WorkItemTypeCategory{
		Name:                witTypeDSStrPtr(name),
		ReferenceName:       witTypeDSStrPtr(ref),
		DefaultWorkItemType: &workitemtracking.WorkItemTypeReference{Name: witTypeDSStrPtr(def)},
		WorkItemTypes:       &refs,
	}
}

func TestUnitWorkItemTypeCategoriesDataSource_ReadsCategories(t *testing.T) {
	mock, agg := witTypeDSMock(t)
	mock.EXPECT().GetWorkItemTypeCategories(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ any, args workitemtracking.GetWorkItemTypeCategoriesArgs) (*[]workitemtracking.WorkItemTypeCategory, error) {
			assert.Equal(t, witTypeDSProject, *args.Project)
			return &[]workitemtracking.WorkItemTypeCategory{
				witTypeDSCategory("Requirement Category", "Microsoft.RequirementCategory", "User Story", "User Story", "Issue"),
				{Name: witTypeDSStrPtr("Empty Category"), ReferenceName: witTypeDSStrPtr("Custom.Empty")},
			}, nil
		},
	)
	ds := witTypeDSConfigured(t, NewWorkItemTypeCategoriesDataSource(), agg)

	resp := witTypeDSRead(t, ds, map[string]string{"project_id": witTypeDSProject})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	first := path.Root("categories").AtListIndex(0)
	assert.Equal(t, "Requirement Category", witTypeDSGet[string](t, resp, first.AtName("name")))
	assert.Equal(t, "Microsoft.RequirementCategory", witTypeDSGet[string](t, resp, first.AtName("reference_name")))
	assert.Equal(t, "User Story", witTypeDSGet[string](t, resp, first.AtName("default_work_item_type")))
	assert.Equal(t, []string{"User Story", "Issue"}, witTypeDSGet[[]string](t, resp, first.AtName("work_item_types")))

	second := path.Root("categories").AtListIndex(1)
	assert.Equal(t, "", witTypeDSGet[string](t, resp, second.AtName("default_work_item_type")))
	assert.Empty(t, witTypeDSGet[[]string](t, resp, second.AtName("work_item_types")))
}

func TestUnitWorkItemTypeCategoriesDataSource_ReportsErrors(t *testing.T) {
	mock, agg := witTypeDSMock(t)
	mock.EXPECT().GetWorkItemTypeCategories(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	ds := witTypeDSConfigured(t, NewWorkItemTypeCategoriesDataSource(), agg)

	resp := witTypeDSRead(t, ds, map[string]string{"project_id": witTypeDSProject})
	assert.Equal(t, []string{"Read error"}, witTypeDSSummaries(resp))
}

func TestUnitWorkItemTypeCategoryDataSource_ReadsOneCategory(t *testing.T) {
	mock, agg := witTypeDSMock(t)
	mock.EXPECT().GetWorkItemTypeCategory(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ any, args workitemtracking.GetWorkItemTypeCategoryArgs) (*workitemtracking.WorkItemTypeCategory, error) {
			assert.Equal(t, witTypeDSProject, *args.Project)
			assert.Equal(t, "Microsoft.BugCategory", *args.Category)
			c := witTypeDSCategory("Bug Category", "Microsoft.BugCategory", "Bug", "Bug")
			return &c, nil
		},
	)
	ds := witTypeDSConfigured(t, NewWorkItemTypeCategoryDataSource(), agg)

	resp := witTypeDSRead(t, ds, map[string]string{"project_id": witTypeDSProject, "reference_name": "Microsoft.BugCategory"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, witTypeDSProject+"/Microsoft.BugCategory", witTypeDSGet[string](t, resp, path.Root("id")))
	assert.Equal(t, "Bug Category", witTypeDSGet[string](t, resp, path.Root("name")))
	assert.Equal(t, "Microsoft.BugCategory", witTypeDSGet[string](t, resp, path.Root("reference_name")), "the configured value is kept")
	assert.Equal(t, "Bug", witTypeDSGet[string](t, resp, path.Root("default_work_item_type")))
	assert.Equal(t, []string{"Bug"}, witTypeDSGet[[]string](t, resp, path.Root("work_item_types")))
}

func TestUnitWorkItemTypeCategoryDataSource_Errors(t *testing.T) {
	cases := map[string]struct {
		err     error
		summary string
	}{
		"not found":   {witTypeDSNotFoundErr(), "Not found"},
		"other error": {errors.New("boom"), "Read error"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			mock, agg := witTypeDSMock(t)
			mock.EXPECT().GetWorkItemTypeCategory(gomock.Any(), gomock.Any()).Return(nil, tc.err)
			ds := witTypeDSConfigured(t, NewWorkItemTypeCategoryDataSource(), agg)

			resp := witTypeDSRead(t, ds, map[string]string{"project_id": witTypeDSProject, "reference_name": "Nope"})
			assert.Equal(t, []string{tc.summary}, witTypeDSSummaries(resp))
		})
	}
}
