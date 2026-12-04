package workitemtracking

import (
	"context"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
)

// Root areas of the query hierarchy. A folder directly below one of them is configured
// through "area"; a folder below any other folder is configured through "parent_id".
const (
	wiqfAreaShared = "Shared Queries"
	wiqfAreaMy     = "My Queries"

	// wiqfPathSeparator separates the segments of a query hierarchy path.
	wiqfPathSeparator = "/"
)

// wiqfChildAttrTypes is the attribute type map of one entry of "children".
var wiqfChildAttrTypes = map[string]attr.Type{
	"id":        types.StringType,
	"name":      types.StringType,
	"is_folder": types.BoolType,
}

// wiqfChildObjectType is the object type of one entry of "children".
var wiqfChildObjectType = types.ObjectType{AttrTypes: wiqfChildAttrTypes}

// wiqfIsRootArea reports whether name is one of the two root areas.
func wiqfIsRootArea(name string) bool {
	return name == wiqfAreaShared || name == wiqfAreaMy
}

// wiqfParentPath returns the path of the folder that contains the item at itemPath, or
// "" when itemPath has no parent segment.
func wiqfParentPath(itemPath string) string {
	idx := strings.LastIndex(itemPath, wiqfPathSeparator)
	if idx < 0 {
		return ""
	}
	return itemPath[:idx]
}

// wiqfFormatTime renders an API timestamp as RFC 3339, or null when the API sent none.
func wiqfFormatTime(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

// wiqfIdentityName renders an identity reference as its display name, or null when absent.
func wiqfIdentityName(ref *workitemtracking.IdentityReference) types.String {
	if ref == nil || ref.DisplayName == nil {
		return types.StringNull()
	}
	return types.StringValue(*ref.DisplayName)
}

// wiqfFlattenChildren converts the child items of a folder into the "children" list value.
func wiqfFlattenChildren(ctx context.Context, children *[]workitemtracking.QueryHierarchyItem) (types.List, diag.Diagnostics) {
	elems := []attr.Value{}
	if children != nil {
		for _, c := range *children {
			id := types.StringNull()
			if c.Id != nil {
				id = types.StringValue(c.Id.String())
			}
			name := types.StringNull()
			if c.Name != nil {
				name = types.StringValue(*c.Name)
			}
			isFolder := types.BoolValue(c.IsFolder != nil && *c.IsFolder)
			obj, d := types.ObjectValue(wiqfChildAttrTypes, map[string]attr.Value{
				"id":        id,
				"name":      name,
				"is_folder": isFolder,
			})
			if d.HasError() {
				return types.ListNull(wiqfChildObjectType), d
			}
			elems = append(elems, obj)
		}
	}
	return types.ListValue(wiqfChildObjectType, elems)
}

// wiqfFlattenOptions tells wiqfFlattenFolder how much of the response is authoritative.
type wiqfFlattenOptions struct {
	// withChildren is true when the response was requested with a depth, so an absent
	// children list really means "no children". A write response carries no children: the
	// value already in the model is kept.
	withChildren bool
}

// wiqfFlattenFolder copies the API item into the shared folder fields of m (name, path,
// flags and audit metadata). Fields the response does not carry keep their current value,
// and any computed field still unknown afterwards becomes null/false so the state is
// always fully known. It does not derive parent_id or area from the path: that needs a
// lookup the callers own.
func wiqfFlattenFolder(ctx context.Context, q *workitemtracking.QueryHierarchyItem, m *wiqfFolderFields, opts wiqfFlattenOptions) diag.Diagnostics {
	var diags diag.Diagnostics
	if q == nil {
		return diags
	}
	if q.Id != nil {
		m.ID = types.StringValue(q.Id.String())
	}
	if q.Name != nil {
		m.Name = types.StringValue(*q.Name)
	}
	if q.Path != nil {
		m.Path = types.StringValue(*q.Path)
	}
	if q.IsPublic != nil {
		m.IsPublic = types.BoolValue(*q.IsPublic)
	}
	if q.IsDeleted != nil {
		m.IsDeleted = types.BoolValue(*q.IsDeleted)
	}
	if q.HasChildren != nil {
		m.HasChildren = types.BoolValue(*q.HasChildren)
	}
	if q.CreatedBy != nil {
		m.CreatedBy = wiqfIdentityName(q.CreatedBy)
	}
	if q.CreatedDate != nil {
		m.CreatedDate = wiqfFormatTime(q.CreatedDate)
	}
	if q.LastModifiedBy != nil {
		m.LastModifiedBy = wiqfIdentityName(q.LastModifiedBy)
	}
	if q.LastModifiedDate != nil {
		m.LastModifiedDate = wiqfFormatTime(q.LastModifiedDate)
	}
	if opts.withChildren {
		children, d := wiqfFlattenChildren(ctx, q.Children)
		diags.Append(d...)
		m.Children = children
		if q.HasChildren == nil {
			m.HasChildren = types.BoolValue(len(children.Elements()) > 0)
		}
	}
	diags.Append(m.settleUnknown(ctx)...)
	return diags
}

// wiqfFolderFields is the set of attributes shared by the resource model and the data
// source model.
type wiqfFolderFields struct {
	ID               types.String `tfsdk:"id"`
	Name             types.String `tfsdk:"name"`
	Path             types.String `tfsdk:"path"`
	IsPublic         types.Bool   `tfsdk:"is_public"`
	IsDeleted        types.Bool   `tfsdk:"is_deleted"`
	HasChildren      types.Bool   `tfsdk:"has_children"`
	Children         types.List   `tfsdk:"children"`
	CreatedBy        types.String `tfsdk:"created_by"`
	CreatedDate      types.String `tfsdk:"created_date"`
	LastModifiedBy   types.String `tfsdk:"last_modified_by"`
	LastModifiedDate types.String `tfsdk:"last_modified_date"`
}

// settleUnknown turns every still-unknown computed value into a known null (or empty
// list / false), because state must not hold unknowns after apply.
func (f *wiqfFolderFields) settleUnknown(_ context.Context) diag.Diagnostics {
	var diags diag.Diagnostics
	if f.Path.IsUnknown() {
		f.Path = types.StringNull()
	}
	if f.IsPublic.IsUnknown() {
		f.IsPublic = types.BoolNull()
	}
	if f.IsDeleted.IsUnknown() || f.IsDeleted.IsNull() {
		f.IsDeleted = types.BoolValue(false)
	}
	if f.HasChildren.IsUnknown() || f.HasChildren.IsNull() {
		f.HasChildren = types.BoolValue(false)
	}
	if f.Children.IsUnknown() || f.Children.IsNull() {
		empty, d := types.ListValue(wiqfChildObjectType, []attr.Value{})
		diags.Append(d...)
		f.Children = empty
	}
	if f.CreatedBy.IsUnknown() {
		f.CreatedBy = types.StringNull()
	}
	if f.CreatedDate.IsUnknown() {
		f.CreatedDate = types.StringNull()
	}
	if f.LastModifiedBy.IsUnknown() {
		f.LastModifiedBy = types.StringNull()
	}
	if f.LastModifiedDate.IsUnknown() {
		f.LastModifiedDate = types.StringNull()
	}
	return diags
}
