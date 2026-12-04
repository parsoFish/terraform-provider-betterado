package workitemtracking

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// workItemModel is the Terraform state model for betterado_workitem.
type workItemModel struct {
	ID                    types.String `tfsdk:"id"`
	Title                 types.String `tfsdk:"title"`
	Description           types.String `tfsdk:"description"`
	ProjectID             types.String `tfsdk:"project_id"`
	Type                  types.String `tfsdk:"type"`
	State                 types.String `tfsdk:"state"`
	CustomFields          types.Map    `tfsdk:"custom_fields"`
	AdditionalFieldsJSON  types.String `tfsdk:"additional_fields_json"`
	Tags                  types.Set    `tfsdk:"tags"`
	AreaPath              types.String `tfsdk:"area_path"`
	IterationPath         types.String `tfsdk:"iteration_path"`
	ParentID              types.Int64  `tfsdk:"parent_id"`
	URL                   types.String `tfsdk:"url"`
	Relations             types.List   `tfsdk:"relations"`
	AssignedTo            types.String `tfsdk:"assigned_to"`
	BoardColumn           types.String `tfsdk:"board_column"`
	BoardLane             types.String `tfsdk:"board_lane"`
	BoardColumnDone       types.Bool   `tfsdk:"board_column_done"`
	Relation              types.Set    `tfsdk:"relation"`
	Attachment            types.Set    `tfsdk:"attachment"`
	DestroyOnDelete       types.Bool   `tfsdk:"destroy_on_delete"`
	BypassRules           types.Bool   `tfsdk:"bypass_rules"`
	SuppressNotifications types.Bool   `tfsdk:"suppress_notifications"`
	Reason                types.String `tfsdk:"reason"`
	CreatedBy             types.String `tfsdk:"created_by"`
	CreatedDate           types.String `tfsdk:"created_date"`
	ChangedBy             types.String `tfsdk:"changed_by"`
	ChangedDate           types.String `tfsdk:"changed_date"`
	CommentCount          types.Int64  `tfsdk:"comment_count"`
	Rev                   types.Int64  `tfsdk:"rev"`
	CommentVersionRef     types.Object `tfsdk:"comment_version_ref"`
	Fields                types.Map    `tfsdk:"fields"`
	StateChangeDate       types.String `tfsdk:"state_change_date"`
	RevisedDate           types.String `tfsdk:"revised_date"`
	AuthorizedAs          types.String `tfsdk:"authorized_as"`
	AuthorizedDate        types.String `tfsdk:"authorized_date"`
	Watermark             types.Int64  `tfsdk:"watermark"`
	TeamProject           types.String `tfsdk:"team_project"`
	AreaID                types.Int64  `tfsdk:"area_id"`
	IterationID           types.Int64  `tfsdk:"iteration_id"`
}

var (
	relationAttrTypes = map[string]attr.Type{
		"rel":        types.StringType,
		"url":        types.StringType,
		"attributes": types.MapType{ElemType: types.StringType},
	}
	workItemCommentVersionRefAttrTypes = map[string]attr.Type{
		"comment_id": types.Int64Type,
		"version":    types.Int64Type,
		"url":        types.StringType,
	}
	workItemRelationAttrTypes = map[string]attr.Type{
		"rel":     types.StringType,
		"target":  types.StringType,
		"name":    types.StringType,
		"comment": types.StringType,
	}
	workItemAttachmentAttrTypes = map[string]attr.Type{
		"file_name":      types.StringType,
		"content_base64": types.StringType,
		"comment":        types.StringType,
	}
)

// workItemNullModel returns a model whose every attribute is a correctly typed null,
// the starting point for import and for the data source.
func workItemNullModel() workItemModel {
	return workItemModel{
		CustomFields:      types.MapNull(types.StringType),
		Tags:              types.SetNull(types.StringType),
		Relations:         types.ListNull(types.ObjectType{AttrTypes: relationAttrTypes}),
		Relation:          types.SetNull(types.ObjectType{AttrTypes: workItemRelationAttrTypes}),
		Attachment:        types.SetNull(types.ObjectType{AttrTypes: workItemAttachmentAttrTypes}),
		CommentVersionRef: types.ObjectNull(workItemCommentVersionRefAttrTypes),
		Fields:            types.MapNull(types.StringType),
	}
}

// workItemApply copies a work item returned by the service (a read, or the response
// of a write) into the model. It never reads from the service itself.
func workItemApply(ctx context.Context, m *workItemModel, wi *workitemtracking.WorkItem) diag.Diagnostics {
	var diags diag.Diagnostics
	if wi == nil {
		return diags
	}
	if wi.Url != nil {
		m.URL = types.StringValue(*wi.Url)
	}
	if wi.Rev != nil {
		m.Rev = types.Int64Value(int64(*wi.Rev))
	}
	m.CommentVersionRef = workItemFlattenCommentVersionRef(wi.CommentVersionRef)

	if wi.Fields != nil {
		diags.Append(fwFlattenFields(ctx, m, wi.Fields)...)
	}

	var rels []workitemtracking.WorkItemRelation
	if wi.Relations != nil {
		rels = *wi.Relations
	}
	// The hierarchy link is ground truth for the parent; the System.Parent field is
	// only consulted when the response carries no such link.
	if id, ok := workItemParentFromRelations(rels); ok {
		m.ParentID = types.Int64Value(id)
	}
	m.Relations, diags = workItemFlattenRelationsList(rels, diags)
	m.Relation = workItemFlattenManagedRelations(m.Relation, rels)
	m.Attachment = workItemFlattenManagedAttachments(m.Attachment, rels)
	workItemNullUnknowns(m)
	return diags
}

// workItemNullUnknowns turns every attribute still unknown after an apply into null,
// so the framework never sees "(known after apply)" in the new state.
func workItemNullUnknowns(m *workItemModel) {
	for _, s := range []*types.String{
		&m.Description, &m.State, &m.AreaPath, &m.IterationPath, &m.URL, &m.AssignedTo,
		&m.BoardColumn, &m.BoardLane, &m.Reason, &m.CreatedBy, &m.CreatedDate, &m.ChangedBy,
		&m.ChangedDate, &m.StateChangeDate, &m.RevisedDate, &m.AuthorizedAs, &m.AuthorizedDate, &m.TeamProject,
	} {
		if s.IsUnknown() {
			*s = types.StringNull()
		}
	}
	for _, i := range []*types.Int64{&m.CommentCount, &m.Rev, &m.Watermark, &m.AreaID, &m.IterationID, &m.ParentID} {
		if i.IsUnknown() {
			*i = types.Int64Null()
		}
	}
	if m.BoardColumnDone.IsUnknown() {
		m.BoardColumnDone = types.BoolNull()
	}
	if m.CommentVersionRef.IsUnknown() {
		m.CommentVersionRef = types.ObjectNull(workItemCommentVersionRefAttrTypes)
	}
	if m.Fields.IsUnknown() {
		m.Fields = types.MapNull(types.StringType)
	}
}

func workItemFlattenCommentVersionRef(ref *workitemtracking.WorkItemCommentVersionRef) types.Object {
	if ref == nil {
		return types.ObjectNull(workItemCommentVersionRefAttrTypes)
	}
	obj, d := types.ObjectValue(workItemCommentVersionRefAttrTypes, map[string]attr.Value{
		"comment_id": workItemInt64Value(ref.CommentId),
		"version":    workItemInt64Value(ref.Version),
		"url":        types.StringPointerValue(ref.Url),
	})
	if d.HasError() {
		return types.ObjectNull(workItemCommentVersionRefAttrTypes)
	}
	return obj
}

func workItemInt64Value(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

// workItemFieldInt64 reads a JSON number out of a field bag value.
func workItemFieldInt64(value interface{}) (int64, bool) {
	switch v := value.(type) {
	case float64:
		return int64(v), true
	case int:
		return int64(v), true
	case int64:
		return v, true
	case json.Number:
		n, err := v.Int64()
		return n, err == nil
	}
	return 0, false
}

// workItemIdentityNames returns the unique name and display name of an identity field.
// The service returns an identity as an object, older shapes as a plain string.
func workItemIdentityNames(value interface{}) (unique, display string) {
	switch v := value.(type) {
	case string:
		return v, ""
	case map[string]interface{}:
		unique, _ = v["uniqueName"].(string)
		display, _ = v["displayName"].(string)
	}
	return unique, display
}

// workItemFlattenIdentity renders an identity field as a string. A prior value that
// names the same identity (unique name, display name or "Display <unique>", ignoring
// case) is kept as written, so a configured spelling does not read back differently.
func workItemFlattenIdentity(prior types.String, value interface{}) types.String {
	unique, display := workItemIdentityNames(value)
	if unique == "" && display == "" {
		return types.StringNull()
	}
	if !prior.IsNull() && !prior.IsUnknown() {
		p := strings.TrimSpace(prior.ValueString())
		candidates := []string{unique, display}
		if unique != "" && display != "" {
			candidates = append(candidates, display+" <"+unique+">")
		}
		for _, c := range candidates {
			if c != "" && strings.EqualFold(p, c) {
				return prior
			}
		}
	}
	if unique != "" {
		return types.StringValue(unique)
	}
	return types.StringValue(display)
}

// workItemFieldString renders any field bag value as a string: scalars as written,
// identities by unique name, anything else as compact JSON.
func workItemFieldString(value interface{}) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case map[string]interface{}:
		if unique, display := workItemIdentityNames(v); unique != "" || display != "" {
			if unique != "" {
				return unique
			}
			return display
		}
	}
	b, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%v", value)
	}
	return string(b)
}

// workItemSplitTags splits the ";"-joined System.Tags string.
func workItemSplitTags(raw string) []string {
	var tags []string
	for _, t := range strings.Split(raw, workItemTagSeparator) {
		if t = strings.TrimSpace(t); t != "" {
			tags = append(tags, t)
		}
	}
	return tags
}

// fwFlattenFields populates the scalar, map and computed attributes from the field bag.
// An attribute whose key is absent from the bag is cleared: the service omits a field
// that has no value, so absence is how a removal made outside Terraform shows.
func fwFlattenFields(_ context.Context, m *workItemModel, fields *map[string]interface{}) diag.Diagnostics {
	var diags diag.Diagnostics

	// additional_fields_json: the keys the configuration (or prior state) tracks.
	trackedKeys := make(map[string]interface{})
	priorAdditional := m.AdditionalFieldsJSON
	if !priorAdditional.IsNull() && !priorAdditional.IsUnknown() && priorAdditional.ValueString() != "" {
		if err := json.Unmarshal([]byte(priorAdditional.ValueString()), &trackedKeys); err != nil {
			diags.AddError("Error parsing additional_fields_json", err.Error())
			return diags
		}
	}

	priorDescription, priorAssignedTo := m.Description, m.AssignedTo
	m.Description = types.StringNull()
	m.ParentID = types.Int64Null()
	m.AssignedTo = types.StringNull()
	m.BoardColumn, m.BoardLane = types.StringNull(), types.StringNull()
	m.BoardColumnDone = types.BoolNull()
	m.Reason, m.CreatedBy, m.CreatedDate = types.StringNull(), types.StringNull(), types.StringNull()
	m.ChangedBy, m.ChangedDate = types.StringNull(), types.StringNull()
	m.StateChangeDate, m.RevisedDate = types.StringNull(), types.StringNull()
	m.AuthorizedAs, m.AuthorizedDate, m.TeamProject = types.StringNull(), types.StringNull(), types.StringNull()
	m.CommentCount, m.Watermark = types.Int64Null(), types.Int64Null()
	m.AreaID, m.IterationID = types.Int64Null(), types.Int64Null()

	customFields := make(map[string]attr.Value)
	additionalFields := make(map[string]interface{})
	bag := make(map[string]attr.Value, len(*fields))
	var rawTags *string

	for key, value := range *fields {
		bag[key] = types.StringValue(workItemFieldString(value))
		str := workItemFieldString(value)
		switch key {
		case "System.Title":
			m.Title = types.StringValue(str)
		case "System.WorkItemType":
			m.Type = types.StringValue(str)
		case "System.State":
			m.State = types.StringValue(str)
		case "System.AreaPath":
			m.AreaPath = types.StringValue(str)
		case "System.IterationPath":
			m.IterationPath = types.StringValue(str)
		case "System.Description":
			if value != nil {
				m.Description = types.StringValue(str)
			}
		case "System.Parent":
			if id, ok := workItemFieldInt64(value); ok {
				m.ParentID = types.Int64Value(id)
			}
		case "System.AssignedTo":
			m.AssignedTo = workItemFlattenIdentity(priorAssignedTo, value)
		case "System.BoardColumn":
			m.BoardColumn = types.StringValue(str)
		case "System.BoardLane":
			m.BoardLane = types.StringValue(str)
		case "System.BoardColumnDone":
			if b, ok := value.(bool); ok {
				m.BoardColumnDone = types.BoolValue(b)
			}
		case "System.Reason":
			m.Reason = types.StringValue(str)
		case "System.CreatedBy":
			m.CreatedBy = workItemFlattenIdentity(types.StringNull(), value)
		case "System.CreatedDate":
			m.CreatedDate = types.StringValue(str)
		case "System.ChangedBy":
			m.ChangedBy = workItemFlattenIdentity(types.StringNull(), value)
		case "System.ChangedDate":
			m.ChangedDate = types.StringValue(str)
		case "Microsoft.VSTS.Common.StateChangeDate":
			m.StateChangeDate = types.StringValue(str)
		case "System.RevisedDate":
			m.RevisedDate = types.StringValue(str)
		case "System.AuthorizedAs":
			m.AuthorizedAs = workItemFlattenIdentity(types.StringNull(), value)
		case "System.AuthorizedDate":
			m.AuthorizedDate = types.StringValue(str)
		case "System.TeamProject":
			m.TeamProject = types.StringValue(str)
		case "System.CommentCount":
			if n, ok := workItemFieldInt64(value); ok {
				m.CommentCount = types.Int64Value(n)
			}
		case "System.Watermark":
			if n, ok := workItemFieldInt64(value); ok {
				m.Watermark = types.Int64Value(n)
			}
		case "System.AreaId":
			if n, ok := workItemFieldInt64(value); ok {
				m.AreaID = types.Int64Value(n)
			}
		case "System.IterationId":
			if n, ok := workItemFieldInt64(value); ok {
				m.IterationID = types.Int64Value(n)
			}
		case "System.Tags":
			s := str
			rawTags = &s
		}

		if configured, ok := trackedKeys[key]; ok {
			additionalFields[key] = workItemTrackedValue(configured, value)
		} else if strings.HasPrefix(key, customFieldsPrefix) {
			customFields[strings.ReplaceAll(key, customFieldsPrefix, "")] = types.StringValue(str)
		}
	}

	// An empty description is never returned by the service; keep the configured "".
	if m.Description.IsNull() && !priorDescription.IsNull() && !priorDescription.IsUnknown() && priorDescription.ValueString() == "" {
		m.Description = types.StringValue("")
	}
	if m.AssignedTo.IsNull() && !priorAssignedTo.IsNull() && !priorAssignedTo.IsUnknown() && priorAssignedTo.ValueString() == "" {
		m.AssignedTo = types.StringValue("")
	}
	for _, s := range []*types.String{&m.State, &m.AreaPath, &m.IterationPath} {
		if s.IsUnknown() {
			*s = types.StringNull()
		}
	}

	fieldsMap, d := types.MapValue(types.StringType, bag)
	diags.Append(d...)
	m.Fields = fieldsMap

	diags.Append(workItemFlattenTags(m, rawTags)...)

	// custom_fields: only when the user manages it or the service returned some.
	if len(customFields) > 0 || !m.CustomFields.IsNull() {
		cf, d := types.MapValue(types.StringType, customFields)
		diags.Append(d...)
		if !d.HasError() {
			m.CustomFields = cf
		}
	}

	diags.Append(workItemFlattenAdditionalFields(m, trackedKeys, additionalFields)...)
	return diags
}

// workItemTrackedValue returns the configured spelling of an identity-valued tracked
// field when it names the identity the service returned, otherwise the returned value.
func workItemTrackedValue(configured, returned interface{}) interface{} {
	if s, ok := configured.(string); ok {
		if _, isObject := returned.(map[string]interface{}); isObject {
			if kept := workItemFlattenIdentity(types.StringValue(s), returned); kept.ValueString() == s {
				return s
			}
		}
	}
	return returned
}

func workItemFlattenTags(m *workItemModel, rawTags *string) diag.Diagnostics {
	var diags diag.Diagnostics
	var tags []attr.Value
	if rawTags != nil {
		for _, t := range workItemSplitTags(*rawTags) {
			tags = append(tags, types.StringValue(t))
		}
	}
	// Tags that vanished while the user manages tags read back as an empty set;
	// with tags unmanaged (null) and none returned, null stays null.
	if len(tags) == 0 && m.Tags.IsNull() {
		return diags
	}
	if tags == nil {
		tags = []attr.Value{}
	}
	set, d := types.SetValue(types.StringType, tags)
	diags.Append(d...)
	if !d.HasError() {
		m.Tags = set
	}
	return diags
}

// workItemFlattenAdditionalFields persists the tracked additional fields. The prior
// string is kept when it is the same JSON object, so formatting never shows as a diff;
// tracked keys that all vanished read back as {} so the drift shows.
func workItemFlattenAdditionalFields(m *workItemModel, tracked, present map[string]interface{}) diag.Diagnostics {
	var diags diag.Diagnostics
	if len(present) == 0 {
		if len(tracked) > 0 {
			m.AdditionalFieldsJSON = types.StringValue("{}")
		}
		return diags
	}
	if len(tracked) > 0 && reflect.DeepEqual(tracked, present) {
		return diags
	}
	b, err := json.Marshal(present)
	if err != nil {
		diags.AddError("Error serialising additional_fields_json", err.Error())
		return diags
	}
	m.AdditionalFieldsJSON = types.StringValue(string(b))
	return diags
}

// workItemFlattenRelationsList renders the full relation list the service returned.
func workItemFlattenRelationsList(rels []workitemtracking.WorkItemRelation, diags diag.Diagnostics) (types.List, diag.Diagnostics) {
	vals := make([]attr.Value, 0, len(rels))
	for _, rel := range rels {
		attrs := map[string]attr.Value{}
		if rel.Attributes != nil {
			for k, v := range *rel.Attributes {
				attrs[k] = types.StringValue(workItemFieldString(v))
			}
		}
		attrMap, d := types.MapValue(types.StringType, attrs)
		diags.Append(d...)
		obj, d := types.ObjectValue(relationAttrTypes, map[string]attr.Value{
			"rel":        types.StringValue(converter.ToString(rel.Rel, "")),
			"url":        types.StringValue(converter.ToString(rel.Url, "")),
			"attributes": attrMap,
		})
		diags.Append(d...)
		if !d.HasError() {
			vals = append(vals, obj)
		}
	}
	list, d := types.ListValue(types.ObjectType{AttrTypes: relationAttrTypes}, vals)
	diags.Append(d...)
	return list, diags
}
