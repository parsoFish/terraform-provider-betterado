package workitemtrackingprocess

// behavior_flatten.go — the API-to-Terraform mapping shared by the
// betterado_workitemtrackingprocess_behavior resource and data source.

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
)

// behaviorColorPattern is what the service accepts for a behavior colour: six
// hexadecimal digits, with or without the leading '#'.
var behaviorColorPattern = regexp.MustCompile(`^#?[0-9a-fA-F]{6}$`)

// behaviorFieldAttrTypes is the element type of the computed `fields` list.
var behaviorFieldAttrTypes = map[string]attr.Type{
	"name":           types.StringType,
	"reference_name": types.StringType,
}

// behaviorFieldsType is the type of the computed `fields` list.
var behaviorFieldsType = types.ObjectType{AttrTypes: behaviorFieldAttrTypes}

// behaviorValues is a behavior as the Terraform models carry it.
type behaviorValues struct {
	ReferenceName types.String
	Name          types.String
	Color         types.String
	Inherits      types.String
	Customization types.String
	Description   types.String
	Rank          types.Int64
	Fields        types.List
}

// behaviorColorToAPI strips the optional leading '#': the service stores the
// colour as bare hexadecimal digits.
func behaviorColorToAPI(color string) string {
	return strings.TrimPrefix(color, "#")
}

// behaviorColorFromAPI maps the colour the service returned to state. The
// service echoes bare, upper-case digits; when that is the same colour the
// user wrote ("#ff0000" for "FF0000") the written form is kept, so the plan
// stays stable and apply does not report an inconsistent result.
func behaviorColorFromAPI(apiColor *string, written types.String) types.String {
	if apiColor == nil || *apiColor == "" {
		return types.StringNull()
	}
	if !written.IsNull() && !written.IsUnknown() &&
		strings.EqualFold(behaviorColorToAPI(written.ValueString()), *apiColor) {
		return written
	}
	return types.StringValue(*apiColor)
}

// behaviorFlatten maps an API behavior to Terraform values. written is the
// colour already in the plan or prior state (see behaviorColorFromAPI).
func behaviorFlatten(b *workitemtrackingprocess.ProcessBehavior, written types.String) (behaviorValues, error) {
	if b == nil {
		return behaviorValues{}, fmt.Errorf("empty behavior response")
	}
	if b.ReferenceName == nil || *b.ReferenceName == "" {
		return behaviorValues{}, fmt.Errorf("behavior response carries no reference name")
	}

	inherits := types.StringNull()
	if b.Inherits != nil {
		inherits = optionalString(b.Inherits.BehaviorRefName)
	}
	customization := types.StringNull()
	if b.Customization != nil {
		customization = types.StringValue(string(*b.Customization))
	}
	rank := types.Int64Null()
	if b.Rank != nil {
		rank = types.Int64Value(int64(*b.Rank))
	}

	elements := []attr.Value{}
	if b.Fields != nil {
		for _, f := range *b.Fields {
			obj, diags := types.ObjectValue(behaviorFieldAttrTypes, map[string]attr.Value{
				"name":           optionalString(f.Name),
				"reference_name": optionalString(f.ReferenceName),
			})
			if diags.HasError() {
				return behaviorValues{}, fmt.Errorf("building behavior field: %v", diags)
			}
			elements = append(elements, obj)
		}
	}
	fields, diags := types.ListValue(behaviorFieldsType, elements)
	if diags.HasError() {
		return behaviorValues{}, fmt.Errorf("building behavior fields: %v", diags)
	}

	return behaviorValues{
		ReferenceName: types.StringValue(*b.ReferenceName),
		Name:          optionalString(b.Name),
		Color:         behaviorColorFromAPI(b.Color, written),
		Inherits:      inherits,
		Customization: customization,
		Description:   optionalString(b.Description),
		Rank:          rank,
		Fields:        fields,
	}, nil
}

// behaviorResourceID is the Terraform id of a behavior: process and reference
// name, the same form the import accepts.
func behaviorResourceID(processID, referenceName string) string {
	return processID + "/" + referenceName
}
