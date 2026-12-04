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

func TestUnitWorkItemTypeStatesDataSource_ReadsStates(t *testing.T) {
	mock, agg := witTypeDSMock(t)
	mock.EXPECT().GetWorkItemTypeStates(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ any, args workitemtracking.GetWorkItemTypeStatesArgs) (*[]workitemtracking.WorkItemStateColor, error) {
			assert.Equal(t, witTypeDSProject, *args.Project)
			assert.Equal(t, "Bug", *args.Type)
			return &[]workitemtracking.WorkItemStateColor{
				{Name: witTypeDSStrPtr("New"), Color: witTypeDSStrPtr("b2b2b2"), Category: witTypeDSStrPtr("Proposed")},
				{Name: witTypeDSStrPtr("Closed"), Color: witTypeDSStrPtr("339933"), Category: witTypeDSStrPtr("Completed")},
			}, nil
		},
	)
	ds := witTypeDSConfigured(t, NewWorkItemTypeStatesDataSource(), agg)

	resp := witTypeDSRead(t, ds, map[string]string{"project_id": witTypeDSProject, "work_item_type": "Bug"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, witTypeDSProject+"/Bug", witTypeDSGet[string](t, resp, path.Root("id")))
	second := path.Root("states").AtListIndex(1)
	assert.Equal(t, "Closed", witTypeDSGet[string](t, resp, second.AtName("name")))
	assert.Equal(t, "339933", witTypeDSGet[string](t, resp, second.AtName("color")))
	assert.Equal(t, "Completed", witTypeDSGet[string](t, resp, second.AtName("category")))
	assert.Len(t, witTypeDSGet[types.List](t, resp, path.Root("states")).Elements(), 2)
}

func TestUnitWorkItemTypeStatesDataSource_UnknownTypeIsAnError(t *testing.T) {
	// The service answers an unknown type with HTTP 200 and an empty list.
	for name, states := range map[string]*[]workitemtracking.WorkItemStateColor{
		"empty": {},
		"nil":   nil,
	} {
		t.Run(name, func(t *testing.T) {
			mock, agg := witTypeDSMock(t)
			mock.EXPECT().GetWorkItemTypeStates(gomock.Any(), gomock.Any()).Return(states, nil)
			ds := witTypeDSConfigured(t, NewWorkItemTypeStatesDataSource(), agg)

			resp := witTypeDSRead(t, ds, map[string]string{"project_id": witTypeDSProject, "work_item_type": "Nope"})
			assert.Equal(t, []string{"Not found"}, witTypeDSSummaries(resp))
		})
	}
}

func TestUnitWorkItemTypeStatesDataSource_Errors(t *testing.T) {
	mock, agg := witTypeDSMock(t)
	mock.EXPECT().GetWorkItemTypeStates(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	ds := witTypeDSConfigured(t, NewWorkItemTypeStatesDataSource(), agg)

	resp := witTypeDSRead(t, ds, map[string]string{"project_id": witTypeDSProject, "work_item_type": "Bug"})
	assert.Equal(t, []string{"Read error"}, witTypeDSSummaries(resp))
}

func witTypeDSField() workitemtracking.WorkItemTypeFieldWithReferences {
	return workitemtracking.WorkItemTypeFieldWithReferences{
		Name:           witTypeDSStrPtr("State"),
		ReferenceName:  witTypeDSStrPtr("System.State"),
		AlwaysRequired: witTypeDSBoolPtr(true),
		HelpText:       witTypeDSStrPtr("New = for triage"),
		DefaultValue:   "New",
		AllowedValues:  &[]interface{}{"Active", "Closed", float64(3)},
		DependentFields: &[]workitemtracking.WorkItemFieldReference{
			{ReferenceName: witTypeDSStrPtr("System.Reason")},
			{ReferenceName: witTypeDSStrPtr("System.AssignedTo")},
		},
	}
}

func TestUnitWorkItemTypeFieldsDataSource_ReadsAllFields(t *testing.T) {
	mock, agg := witTypeDSMock(t)
	mock.EXPECT().GetWorkItemTypeFieldsWithReferences(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ any, args workitemtracking.GetWorkItemTypeFieldsWithReferencesArgs) (*[]workitemtracking.WorkItemTypeFieldWithReferences, error) {
			assert.Equal(t, witTypeDSProject, *args.Project)
			assert.Equal(t, "Bug", *args.Type)
			require.NotNil(t, args.Expand)
			assert.Equal(t, workitemtracking.WorkItemTypeFieldsExpandLevelValues.All, *args.Expand, "rules need the all expansion")
			return &[]workitemtracking.WorkItemTypeFieldWithReferences{
				witTypeDSField(),
				{ReferenceName: witTypeDSStrPtr("System.Id"), Name: witTypeDSStrPtr("ID")},
			}, nil
		},
	)
	ds := witTypeDSConfigured(t, NewWorkItemTypeFieldsDataSource(), agg)

	resp := witTypeDSRead(t, ds, map[string]string{"project_id": witTypeDSProject, "work_item_type": "Bug"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, witTypeDSProject+"/Bug", witTypeDSGet[string](t, resp, path.Root("id")))
	first := path.Root("fields").AtListIndex(0)
	assert.Equal(t, "System.State", witTypeDSGet[string](t, resp, first.AtName("reference_name")))
	assert.True(t, witTypeDSGet[bool](t, resp, first.AtName("always_required")))
	assert.Equal(t, "New = for triage", witTypeDSGet[string](t, resp, first.AtName("help_text")))
	assert.Equal(t, "New", witTypeDSGet[string](t, resp, first.AtName("default_value")))
	assert.Equal(t, []string{"Active", "Closed", "3"}, witTypeDSGet[[]string](t, resp, first.AtName("allowed_values")), "non-string values are rendered as JSON")
	assert.Equal(t, []string{"System.Reason", "System.AssignedTo"}, witTypeDSGet[[]string](t, resp, first.AtName("dependent_fields")))

	bare := path.Root("fields").AtListIndex(1)
	assert.False(t, witTypeDSGet[bool](t, resp, bare.AtName("always_required")))
	assert.Equal(t, "", witTypeDSGet[string](t, resp, bare.AtName("default_value")))
	assert.Empty(t, witTypeDSGet[[]string](t, resp, bare.AtName("allowed_values")))
	assert.Empty(t, witTypeDSGet[[]string](t, resp, bare.AtName("dependent_fields")))
}

func TestUnitWorkItemTypeFieldsDataSource_ReadsOneField(t *testing.T) {
	mock, agg := witTypeDSMock(t)
	mock.EXPECT().GetWorkItemTypeFieldWithReferences(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ any, args workitemtracking.GetWorkItemTypeFieldWithReferencesArgs) (*workitemtracking.WorkItemTypeFieldWithReferences, error) {
			assert.Equal(t, "System.State", *args.Field)
			require.NotNil(t, args.Expand)
			assert.Equal(t, workitemtracking.WorkItemTypeFieldsExpandLevelValues.All, *args.Expand)
			f := witTypeDSField()
			return &f, nil
		},
	)
	ds := witTypeDSConfigured(t, NewWorkItemTypeFieldsDataSource(), agg)

	resp := witTypeDSRead(t, ds, map[string]string{"project_id": witTypeDSProject, "work_item_type": "Bug", "field_reference_name": "System.State"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, witTypeDSProject+"/Bug/System.State", witTypeDSGet[string](t, resp, path.Root("id")))
	assert.Len(t, witTypeDSGet[types.List](t, resp, path.Root("fields")).Elements(), 1)
	assert.Equal(t, "System.State", witTypeDSGet[string](t, resp, path.Root("fields").AtListIndex(0).AtName("reference_name")))
}

func TestUnitWorkItemTypeFieldsDataSource_Errors(t *testing.T) {
	t.Run("list fails", func(t *testing.T) {
		mock, agg := witTypeDSMock(t)
		mock.EXPECT().GetWorkItemTypeFieldsWithReferences(gomock.Any(), gomock.Any()).Return(nil, witTypeDSNotFoundErr())
		ds := witTypeDSConfigured(t, NewWorkItemTypeFieldsDataSource(), agg)

		resp := witTypeDSRead(t, ds, map[string]string{"project_id": witTypeDSProject, "work_item_type": "Nope"})
		assert.Equal(t, []string{"Not found"}, witTypeDSSummaries(resp))
	})
	t.Run("single field fails", func(t *testing.T) {
		mock, agg := witTypeDSMock(t)
		mock.EXPECT().GetWorkItemTypeFieldWithReferences(gomock.Any(), gomock.Any()).Return(nil, errors.New("TF51535: Cannot find field"))
		ds := witTypeDSConfigured(t, NewWorkItemTypeFieldsDataSource(), agg)

		resp := witTypeDSRead(t, ds, map[string]string{"project_id": witTypeDSProject, "work_item_type": "Bug", "field_reference_name": "Nope.Field"})
		assert.Equal(t, []string{"Read error"}, witTypeDSSummaries(resp))
	})
}

func TestUnitWorkItemTypeFieldsDataSource_RejectsBlankInput(t *testing.T) {
	_, agg := witTypeDSMock(t)
	ds := witTypeDSConfigured(t, NewWorkItemTypeFieldsDataSource(), agg)
	// Blank values are caught by the schema validators in the framework run
	// that precedes Read; here the validators are asserted to be declared.
	for _, attrName := range []string{"project_id", "work_item_type", "field_reference_name"} {
		assert.NotEmpty(t, witTypeDSValidators(t, ds, attrName), "%s must carry a validator", attrName)
	}
}
