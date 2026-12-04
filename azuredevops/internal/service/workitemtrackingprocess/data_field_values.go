package workitemtrackingprocess

// data_field_values.go — allowed-value conversion for the
// betterado_workitemtrackingprocess_field data source.

import (
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
)

// fieldAllowedValueString renders one value the service returned. The service
// types them as JSON values: strings stay as they are, numbers lose a trailing ".0".
func fieldAllowedValueString(v interface{}) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprintf("%v", t)
	}
}

// fieldAllowedValuesSet maps the allowed values of a field to a known set: a
// field without allowed values has an empty set, never null.
func fieldAllowedValuesSet(field *workitemtrackingprocess.ProcessWorkItemTypeField) (types.Set, diag.Diagnostics) {
	elems := []attr.Value{}
	if field != nil && field.AllowedValues != nil {
		for _, v := range *field.AllowedValues {
			elems = append(elems, types.StringValue(fieldAllowedValueString(v)))
		}
	}
	return types.SetValue(types.StringType, elems)
}
