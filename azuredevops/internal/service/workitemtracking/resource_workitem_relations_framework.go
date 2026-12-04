package workitemtracking

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// workItemURLRegexp captures the id of a work item URL.
var workItemURLRegexp = regexp.MustCompile(`(?i)/_apis/wit/workitems/(\d+)/?$`)

// workItemIDFromURL returns the work item id a work item URL points at, or "".
func workItemIDFromURL(raw string) string {
	if m := workItemURLRegexp.FindStringSubmatch(raw); m != nil {
		return m[1]
	}
	return ""
}

// workItemRelationModel is one element of the relation set.
type workItemRelationModel struct {
	Rel     types.String `tfsdk:"rel"`
	Target  types.String `tfsdk:"target"`
	Name    types.String `tfsdk:"name"`
	Comment types.String `tfsdk:"comment"`
}

// workItemAttachmentModel is one element of the attachment set.
type workItemAttachmentModel struct {
	FileName      types.String `tfsdk:"file_name"`
	ContentBase64 types.String `tfsdk:"content_base64"`
	Comment       types.String `tfsdk:"comment"`
}

// workItemRelationKey identifies a link: its type and where it points. A work item
// target is the id, anything else the URI.
func workItemRelationKey(rel, target string) string {
	return strings.ToLower(rel) + "|" + target
}

func workItemServerRelationKey(rel workitemtracking.WorkItemRelation) string {
	url := converter.ToString(rel.Url, "")
	target := url
	if id := workItemIDFromURL(url); id != "" {
		target = id
	}
	return workItemRelationKey(converter.ToString(rel.Rel, ""), target)
}

func workItemRelationAttribute(rel workitemtracking.WorkItemRelation, name string) (string, bool) {
	if rel.Attributes == nil {
		return "", false
	}
	v, ok := (*rel.Attributes)[name]
	if !ok || v == nil {
		return "", false
	}
	return workItemFieldString(v), true
}

// workItemParentFromRelations returns the id of the hierarchy-reverse link target.
func workItemParentFromRelations(rels []workitemtracking.WorkItemRelation) (int64, bool) {
	for _, rel := range rels {
		if strings.EqualFold(converter.ToString(rel.Rel, ""), workItemRelParent) {
			if id, err := strconv.ParseInt(workItemIDFromURL(converter.ToString(rel.Url, "")), 10, 64); err == nil {
				return id, true
			}
		}
	}
	return 0, false
}

func workItemOptionalString(s string, ok bool) types.String {
	if !ok || s == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
}

// workItemRelationElements decodes the relation set; an unknown or null set is empty.
func workItemRelationElements(set types.Set) []workItemRelationModel {
	var out []workItemRelationModel
	if set.IsNull() || set.IsUnknown() {
		return out
	}
	for _, elem := range set.Elements() {
		obj, ok := elem.(types.Object)
		if !ok {
			continue
		}
		a := obj.Attributes()
		out = append(out, workItemRelationModel{
			Rel:     workItemStringAttr(a["rel"]),
			Target:  workItemStringAttr(a["target"]),
			Name:    workItemStringAttr(a["name"]),
			Comment: workItemStringAttr(a["comment"]),
		})
	}
	return out
}

func workItemAttachmentElements(set types.Set) []workItemAttachmentModel {
	var out []workItemAttachmentModel
	if set.IsNull() || set.IsUnknown() {
		return out
	}
	for _, elem := range set.Elements() {
		obj, ok := elem.(types.Object)
		if !ok {
			continue
		}
		a := obj.Attributes()
		out = append(out, workItemAttachmentModel{
			FileName:      workItemStringAttr(a["file_name"]),
			ContentBase64: workItemStringAttr(a["content_base64"]),
			Comment:       workItemStringAttr(a["comment"]),
		})
	}
	return out
}

func workItemStringAttr(v attr.Value) types.String {
	if s, ok := v.(types.String); ok {
		return s
	}
	return types.StringNull()
}

// workItemFlattenManagedRelations reads back only the links the configuration manages:
// a link the service holds that no element declares (a child created through another
// work item's parent_id, say) is not ours and never shows as drift.
func workItemFlattenManagedRelations(prior types.Set, rels []workitemtracking.WorkItemRelation) types.Set {
	elemType := types.ObjectType{AttrTypes: workItemRelationAttrTypes}
	if prior.IsNull() || prior.IsUnknown() {
		return types.SetNull(elemType)
	}
	consumed := make(map[int]bool)
	vals := make([]attr.Value, 0)
	for _, want := range workItemRelationElements(prior) {
		key := workItemRelationKey(want.Rel.ValueString(), want.Target.ValueString())
		for i, rel := range rels {
			if consumed[i] || workItemServerRelationKey(rel) != key {
				continue
			}
			consumed[i] = true
			comment, ok := workItemRelationAttribute(rel, "comment")
			obj, d := types.ObjectValue(workItemRelationAttrTypes, map[string]attr.Value{
				"rel":     want.Rel,
				"target":  want.Target,
				"name":    want.Name,
				"comment": workItemOptionalString(comment, ok),
			})
			if !d.HasError() {
				vals = append(vals, obj)
			}
			break
		}
	}
	set, d := types.SetValue(elemType, vals)
	if d.HasError() {
		return types.SetNull(elemType)
	}
	return set
}

// workItemFlattenManagedAttachments reads back the declared attachments the work item
// still holds, matched by file name. Content is not downloaded: it is kept as declared.
func workItemFlattenManagedAttachments(prior types.Set, rels []workitemtracking.WorkItemRelation) types.Set {
	elemType := types.ObjectType{AttrTypes: workItemAttachmentAttrTypes}
	if prior.IsNull() || prior.IsUnknown() {
		return types.SetNull(elemType)
	}
	consumed := make(map[int]bool)
	vals := make([]attr.Value, 0)
	for _, want := range workItemAttachmentElements(prior) {
		for i, rel := range rels {
			if consumed[i] || !strings.EqualFold(converter.ToString(rel.Rel, ""), workItemRelAttachment) {
				continue
			}
			if name, _ := workItemRelationAttribute(rel, "name"); name != want.FileName.ValueString() {
				continue
			}
			consumed[i] = true
			comment, ok := workItemRelationAttribute(rel, "comment")
			obj, d := types.ObjectValue(workItemAttachmentAttrTypes, map[string]attr.Value{
				"file_name":      want.FileName,
				"content_base64": want.ContentBase64,
				"comment":        workItemOptionalString(comment, ok),
			})
			if !d.HasError() {
				vals = append(vals, obj)
			}
			break
		}
	}
	set, d := types.SetValue(elemType, vals)
	if d.HasError() {
		return types.SetNull(elemType)
	}
	return set
}

// ── write side ────────────────────────────────────────────────────────────────

// workItemRelationPatch accumulates the link operations of one write. Removals are
// emitted highest index first because each remove shifts the indexes after it.
type workItemRelationPatch struct {
	remove []int
	add    []webapi.JsonPatchOperation
}

func (p *workItemRelationPatch) operations() []webapi.JsonPatchOperation {
	idx := append([]int(nil), p.remove...)
	sort.Sort(sort.Reverse(sort.IntSlice(idx)))
	ops := make([]webapi.JsonPatchOperation, 0, len(idx)+len(p.add))
	for _, i := range idx {
		ops = append(ops, webapi.JsonPatchOperation{
			Op:   &webapi.OperationValues.Remove,
			Path: converter.String(fmt.Sprintf("/relations/%d", i)),
		})
	}
	return append(ops, p.add...)
}

func workItemAddRelationOp(rel, url string, attributes map[string]interface{}) webapi.JsonPatchOperation {
	value := map[string]interface{}{"rel": rel, "url": url}
	if len(attributes) > 0 {
		value["attributes"] = attributes
	}
	return webapi.JsonPatchOperation{
		Op:    &webapi.OperationValues.Add,
		Path:  converter.String("/relations/-"),
		Value: value,
	}
}

// workItemRelationTargetURL is the URL a link to target is written with.
func workItemRelationTargetURL(orgURL, target string) string {
	if _, err := strconv.Atoi(target); err == nil {
		return workItemAPIURL(orgURL, target)
	}
	return target
}

// workItemPlanParentLinks removes the parent link when parent_id changed and adds the new one.
func workItemPlanParentLinks(p *workItemRelationPatch, orgURL string, plan, prior *workItemModel, current []workitemtracking.WorkItemRelation) {
	var oldID, newID int64
	if prior != nil && !prior.ParentID.IsNull() {
		oldID = prior.ParentID.ValueInt64()
	}
	if !plan.ParentID.IsNull() && !plan.ParentID.IsUnknown() {
		newID = plan.ParentID.ValueInt64()
	}
	if prior != nil && oldID == newID {
		return
	}
	if oldID > 0 {
		for i, rel := range current {
			if strings.EqualFold(converter.ToString(rel.Rel, ""), workItemRelParent) {
				p.remove = append(p.remove, i)
			}
		}
	}
	if newID > 0 {
		p.add = append(p.add, workItemAddRelationOp(workItemRelParent, workItemAPIURL(orgURL, strconv.FormatInt(newID, 10)), nil))
	}
}

func workItemRelationAttributes(name, comment types.String) map[string]interface{} {
	attrs := map[string]interface{}{}
	if !name.IsNull() && !name.IsUnknown() && name.ValueString() != "" {
		attrs["name"] = name.ValueString()
	}
	if !comment.IsNull() && !comment.IsUnknown() && comment.ValueString() != "" {
		attrs["comment"] = comment.ValueString()
	}
	return attrs
}

// workItemPlanRelations plans the changes of the relation set against prior (nil on
// create). A link the service already holds is neither re-added nor an error.
func workItemPlanRelations(p *workItemRelationPatch, orgURL string, plan, prior types.Set, current []workitemtracking.WorkItemRelation) {
	if plan.IsNull() || plan.IsUnknown() {
		return // unmanaged: leave every link alone
	}
	want := workItemRelationElements(plan)
	had := workItemRelationElements(prior)
	removed := workItemDiffRelations(had, want)
	added := workItemDiffRelations(want, had)

	taken := make(map[int]bool)
	for _, r := range p.remove {
		taken[r] = true
	}
	for _, el := range removed {
		key := workItemRelationKey(el.Rel.ValueString(), el.Target.ValueString())
		for i, rel := range current {
			if !taken[i] && workItemServerRelationKey(rel) == key {
				taken[i] = true
				p.remove = append(p.remove, i)
				break
			}
		}
	}
	remaining := make(map[string]int)
	for i, rel := range current {
		if !taken[i] {
			remaining[workItemServerRelationKey(rel)]++
		}
	}
	for _, el := range added {
		key := workItemRelationKey(el.Rel.ValueString(), el.Target.ValueString())
		if remaining[key] > 0 {
			remaining[key]--
			continue
		}
		p.add = append(p.add, workItemAddRelationOp(el.Rel.ValueString(),
			workItemRelationTargetURL(orgURL, el.Target.ValueString()),
			workItemRelationAttributes(el.Name, el.Comment)))
	}
}

func workItemDiffRelations(from, minus []workItemRelationModel) []workItemRelationModel {
	var out []workItemRelationModel
	for _, a := range from {
		found := false
		for _, b := range minus {
			if a.Rel.Equal(b.Rel) && a.Target.Equal(b.Target) && a.Name.Equal(b.Name) && a.Comment.Equal(b.Comment) {
				found = true
				break
			}
		}
		if !found {
			out = append(out, a)
		}
	}
	return out
}

func workItemDiffAttachments(from, minus []workItemAttachmentModel) []workItemAttachmentModel {
	var out []workItemAttachmentModel
	for _, a := range from {
		found := false
		for _, b := range minus {
			if a.FileName.Equal(b.FileName) && a.ContentBase64.Equal(b.ContentBase64) && a.Comment.Equal(b.Comment) {
				found = true
				break
			}
		}
		if !found {
			out = append(out, a)
		}
	}
	return out
}

// workItemPlanAttachments uploads the attachments to add and plans their links, and
// the removal of the links of attachments no longer declared.
func workItemPlanAttachments(ctx context.Context, clients *client.AggregatedClient, p *workItemRelationPatch, project string, plan, prior types.Set, current []workitemtracking.WorkItemRelation) error {
	if plan.IsNull() || plan.IsUnknown() {
		return nil
	}
	want := workItemAttachmentElements(plan)
	had := workItemAttachmentElements(prior)

	taken := make(map[int]bool)
	for _, r := range p.remove {
		taken[r] = true
	}
	for _, el := range workItemDiffAttachments(had, want) {
		for i, rel := range current {
			if taken[i] || !strings.EqualFold(converter.ToString(rel.Rel, ""), workItemRelAttachment) {
				continue
			}
			if name, _ := workItemRelationAttribute(rel, "name"); name == el.FileName.ValueString() {
				taken[i] = true
				p.remove = append(p.remove, i)
				break
			}
		}
	}
	for _, el := range workItemDiffAttachments(want, had) {
		content, err := base64.StdEncoding.DecodeString(el.ContentBase64.ValueString())
		if err != nil {
			return fmt.Errorf("attachment %q: content_base64 is not valid base64: %w", el.FileName.ValueString(), err)
		}
		ref, err := clients.WorkItemTrackingClient.CreateAttachment(ctx, workitemtracking.CreateAttachmentArgs{
			UploadStream: bytes.NewReader(content),
			Project:      converter.String(project),
			FileName:     converter.String(el.FileName.ValueString()),
		})
		if err != nil {
			return fmt.Errorf("uploading attachment %q: %w", el.FileName.ValueString(), err)
		}
		if ref == nil || ref.Url == nil {
			return fmt.Errorf("uploading attachment %q: the service returned no attachment URL", el.FileName.ValueString())
		}
		p.add = append(p.add, workItemAddRelationOp(workItemRelAttachment, *ref.Url,
			workItemRelationAttributes(types.StringNull(), el.Comment)))
	}
	return nil
}
