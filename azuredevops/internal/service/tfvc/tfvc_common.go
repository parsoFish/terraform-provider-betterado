package tfvc

// tfvc_common.go — helpers shared by the TFVC branch resource and the TFVC
// branch and changeset data sources: provider client access and the flattening
// of the identity, branch and mapping models.

import (
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// tfvcClientFrom extracts the aggregated client from provider data.
func tfvcClientFrom(providerData any) (*client.AggregatedClient, diag.Diagnostics) {
	var d diag.Diagnostics
	if providerData == nil {
		return nil, d
	}
	agg, ok := providerData.(*client.AggregatedClient)
	if !ok {
		d.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", providerData))
		return nil, d
	}
	return agg, d
}

// tfvcString converts an optional API string to a framework value.
func tfvcString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// tfvcBool converts an optional API bool to a framework value.
func tfvcBool(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}

// tfvcInt64 converts an optional API int to a framework value.
func tfvcInt64(i *int) types.Int64 {
	if i == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*i))
}

// tfvcTime renders an API time as RFC 3339 in UTC.
func tfvcTime(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

// tfvcIdentityTypes is the attribute type of an identity reference.
var tfvcIdentityTypes = map[string]attr.Type{
	"display_name": types.StringType,
	"id":           types.StringType,
	"unique_name":  types.StringType,
}

// tfvcIdentity flattens an identity reference; null when the service sent none.
func tfvcIdentity(ref *webapi.IdentityRef) (types.Object, diag.Diagnostics) {
	if ref == nil {
		return types.ObjectNull(tfvcIdentityTypes), nil
	}
	return types.ObjectValue(tfvcIdentityTypes, map[string]attr.Value{
		"display_name": tfvcString(ref.DisplayName),
		"id":           tfvcString(ref.Id),
		"unique_name":  tfvcString(ref.UniqueName),
	})
}

// tfvcMappingTypes is the attribute type of a branch mapping.
var tfvcMappingTypes = map[string]attr.Type{
	"server_item": types.StringType,
	"depth":       types.StringType,
	"type":        types.StringType,
}

// tfvcBranchView is the flattened branch both the data source and the resource
// read.
type tfvcBranchView struct {
	Path            types.String
	Description     types.String
	IsDeleted       types.Bool
	CreatedDate     types.String
	Owner           types.Object
	Mappings        types.List
	ParentPath      types.String
	RelatedBranches types.List
	ChildPaths      types.List
}

// tfvcStringList builds a list of strings from branch references.
func tfvcStringList(paths []string) (types.List, diag.Diagnostics) {
	values := make([]attr.Value, 0, len(paths))
	for _, p := range paths {
		values = append(values, types.StringValue(p))
	}
	return types.ListValue(types.StringType, values)
}

// tfvcBranchChildPaths lists the paths of every descendant of a branch,
// depth first.
func tfvcBranchChildPaths(children *[]git.TfvcBranch) []string {
	out := []string{}
	if children == nil {
		return out
	}
	for i := range *children {
		child := &(*children)[i]
		if child.Path != nil {
			out = append(out, *child.Path)
		}
		out = append(out, tfvcBranchChildPaths(child.Children)...)
	}
	return out
}

// tfvcFlattenBranch converts a branch the service returned.
func tfvcFlattenBranch(b *git.TfvcBranch) (tfvcBranchView, diag.Diagnostics) {
	var diags diag.Diagnostics
	view := tfvcBranchView{
		Path:        tfvcString(b.Path),
		Description: tfvcString(b.Description),
		IsDeleted:   tfvcBool(b.IsDeleted),
		CreatedDate: tfvcTime(b.CreatedDate),
		ParentPath:  types.StringNull(),
	}
	var d diag.Diagnostics
	view.Owner, d = tfvcIdentity(b.Owner)
	diags.Append(d...)

	mappings := []attr.Value{}
	if b.Mappings != nil {
		for _, m := range *b.Mappings {
			obj, md := types.ObjectValue(tfvcMappingTypes, map[string]attr.Value{
				"server_item": tfvcString(m.ServerItem),
				"depth":       tfvcString(m.Depth),
				"type":        tfvcString(m.Type),
			})
			diags.Append(md...)
			mappings = append(mappings, obj)
		}
	}
	view.Mappings, d = types.ListValue(types.ObjectType{AttrTypes: tfvcMappingTypes}, mappings)
	diags.Append(d...)

	if b.Parent != nil {
		view.ParentPath = tfvcString(b.Parent.Path)
	}
	related := []string{}
	if b.RelatedBranches != nil {
		for _, r := range *b.RelatedBranches {
			if r.Path != nil {
				related = append(related, *r.Path)
			}
		}
	}
	view.RelatedBranches, d = tfvcStringList(related)
	diags.Append(d...)
	view.ChildPaths, d = tfvcStringList(tfvcBranchChildPaths(b.Children))
	diags.Append(d...)
	return view, diags
}

// tfvcFlattenBranchRef converts a branch reference, which carries no mappings,
// parent or children.
func tfvcFlattenBranchRef(b *git.TfvcBranchRef) (tfvcBranchView, diag.Diagnostics) {
	return tfvcFlattenBranch(&git.TfvcBranch{
		Path: b.Path, Description: b.Description, IsDeleted: b.IsDeleted,
		CreatedDate: b.CreatedDate, Owner: b.Owner,
	})
}
