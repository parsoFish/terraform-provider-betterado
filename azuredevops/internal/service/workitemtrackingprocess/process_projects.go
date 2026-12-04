package workitemtrackingprocess

// process_projects.go — shared flattening of the projects that use a process
// (ProcessInfo.Projects, returned with the 'projects' expand option).

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
)

var processProjectAttrTypes = map[string]attr.Type{
	"id":          types.StringType,
	"name":        types.StringType,
	"description": types.StringType,
	"url":         types.StringType,
}

var processProjectObjectType = types.ObjectType{AttrTypes: processProjectAttrTypes}

// flattenProcessProjects converts the API project references into the list
// stored in state. A nil or empty input yields a known, empty list: the API
// omits the property for a process no project uses.
func flattenProcessProjects(refs *[]workitemtrackingprocess.ProjectReference) (types.List, diag.Diagnostics) {
	if refs == nil || len(*refs) == 0 {
		return types.ListValueMust(processProjectObjectType, []attr.Value{}), nil
	}

	var diags diag.Diagnostics
	objs := make([]attr.Value, 0, len(*refs))
	for _, p := range *refs {
		attrs := map[string]attr.Value{
			"id":          types.StringNull(),
			"name":        types.StringNull(),
			"description": types.StringNull(),
			"url":         types.StringNull(),
		}
		if p.Id != nil {
			attrs["id"] = types.StringValue(p.Id.String())
		}
		if p.Name != nil {
			attrs["name"] = types.StringValue(*p.Name)
		}
		if p.Description != nil {
			attrs["description"] = types.StringValue(*p.Description)
		}
		if p.Url != nil {
			attrs["url"] = types.StringValue(*p.Url)
		}
		obj, d := types.ObjectValue(processProjectAttrTypes, attrs)
		diags.Append(d...)
		objs = append(objs, obj)
	}
	list, d := types.ListValue(processProjectObjectType, objs)
	diags.Append(d...)
	return list, diags
}
