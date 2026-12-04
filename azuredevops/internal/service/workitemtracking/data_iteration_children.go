package workitemtracking

import (
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// iterationChildAttrTypes is the attribute type map of a node in the betterado_iteration
// data source's children list.
var iterationChildAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"node_id":      types.Int64Type,
	"name":         types.StringType,
	"project_id":   types.StringType,
	"path":         types.StringType,
	"has_children": types.BoolType,
	"attributes":   types.MapType{ElemType: types.StringType},
}

// iterationAttributesToMap renders a classification node's attribute dictionary as a
// string map (start and finish dates for an iteration); non-string values are rendered
// as their JSON text. A node without attributes yields an empty map.
func iterationAttributesToMap(attrs *map[string]interface{}) (types.Map, error) {
	values := map[string]attr.Value{}
	if attrs != nil {
		for key, raw := range *attrs {
			switch v := raw.(type) {
			case string:
				values[key] = types.StringValue(v)
			default:
				encoded, err := json.Marshal(v)
				if err != nil {
					return types.MapNull(types.StringType), fmt.Errorf("encoding node attribute %q: %w", key, err)
				}
				values[key] = types.StringValue(string(encoded))
			}
		}
	}
	m, diags := types.MapValue(types.StringType, values)
	if diags.HasError() {
		return types.MapNull(types.StringType), fmt.Errorf("building attributes map: %s", diags.Errors()[0].Detail())
	}
	return m, nil
}

// iterationFlattenDescendants lists every node below the given children, depth first,
// as a flat list. The path of each entry places it in the tree; the schema cannot
// nest to an unbounded depth.
func iterationFlattenDescendants(projectID string, nodes *[]workitemtracking.WorkItemClassificationNode) (types.List, error) {
	objType := types.ObjectType{AttrTypes: iterationChildAttrTypes}
	items := make([]attr.Value, 0)
	if err := iterationAppendDescendants(projectID, nodes, &items); err != nil {
		return types.ListNull(objType), err
	}
	list, diags := types.ListValue(objType, items)
	if diags.HasError() {
		return types.ListNull(objType), fmt.Errorf("building children list: %s", diags.Errors()[0].Detail())
	}
	return list, nil
}

func iterationAppendDescendants(projectID string, nodes *[]workitemtracking.WorkItemClassificationNode, out *[]attr.Value) error {
	if nodes == nil {
		return nil
	}
	for i := range *nodes {
		n := &(*nodes)[i]
		identifier := ""
		if n.Identifier != nil {
			identifier = n.Identifier.String()
		}
		name := ""
		if n.Name != nil {
			name = *n.Name
		}
		nodeID := types.Int64Null()
		if n.Id != nil {
			nodeID = types.Int64Value(int64(*n.Id))
		}
		attrs, err := iterationAttributesToMap(n.Attributes)
		if err != nil {
			return err
		}
		obj, diags := types.ObjectValue(iterationChildAttrTypes, map[string]attr.Value{
			"id":           types.StringValue(identifier),
			"node_id":      nodeID,
			"name":         types.StringValue(name),
			"project_id":   types.StringValue(projectID),
			"path":         types.StringValue(classificationConvertNodePath(n.Path)),
			"has_children": types.BoolValue(converter.ToBool(n.HasChildren, false)),
			"attributes":   attrs,
		})
		if diags.HasError() {
			return fmt.Errorf("building child node %q: %s", name, diags.Errors()[0].Detail())
		}
		*out = append(*out, obj)
		if err := iterationAppendDescendants(projectID, n.Children, out); err != nil {
			return err
		}
	}
	return nil
}
