package work

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// deliveryPlanModel is the Terraform state shape shared by the
// betterado_delivery_plan resource and data source.
type deliveryPlanModel struct {
	ID           types.String `tfsdk:"id"`
	ProjectID    types.String `tfsdk:"project_id"`
	Name         types.String `tfsdk:"name"`
	Description  types.String `tfsdk:"description"`
	Type         types.String `tfsdk:"type"`
	CardSettings types.Object `tfsdk:"card_settings"`
	CreatedBy    types.Object `tfsdk:"created_by"`
	CreatedDate  types.String `tfsdk:"created_date"`
	ModifiedBy   types.Object `tfsdk:"modified_by"`
	ModifiedDate types.String `tfsdk:"modified_date"`
	Revision     types.Int64  `tfsdk:"revision"`
	// UserPermissions is what the caller may do with the plan, as the service reports it.
	UserPermissions types.String `tfsdk:"user_permissions"`
	// TeamBacklogMappings is the plan's teams: the service rejects a plan with none.
	TeamBacklogMappings types.List `tfsdk:"team_backlog_mappings"`
	Criteria            types.List `tfsdk:"criteria"`
	Markers             types.List `tfsdk:"markers"`
	StyleSettings       types.List `tfsdk:"style_settings"`
	TagStyleSettings    types.List `tfsdk:"tag_style_settings"`
}

// deliveryPlanTeamBacklogMappingModel is one entry of team_backlog_mappings.
type deliveryPlanTeamBacklogMappingModel struct {
	TeamID                types.String `tfsdk:"team_id"`
	CategoryReferenceName types.String `tfsdk:"category_reference_name"`
}

// deliveryPlanCardSettingsModel is card_settings: the API's
// properties.cardSettings.fields object (CardFieldSettings).
type deliveryPlanCardSettingsModel struct {
	AssignedToDisplayFormat types.String `tfsdk:"assigned_to_display_format"`
	CoreFields              types.List   `tfsdk:"core_fields"`
	ShowAssignedTo          types.Bool   `tfsdk:"show_assigned_to"`
	ShowChildRollup         types.Bool   `tfsdk:"show_child_rollup"`
	ShowEmptyFields         types.Bool   `tfsdk:"show_empty_fields"`
	ShowID                  types.Bool   `tfsdk:"show_id"`
	ShowParent              types.Bool   `tfsdk:"show_parent"`
	ShowState               types.Bool   `tfsdk:"show_state"`
	ShowTags                types.Bool   `tfsdk:"show_tags"`
}

// deliveryPlanFieldInfoModel is one entry of core_fields (FieldInfo).
type deliveryPlanFieldInfoModel struct {
	DisplayName   types.String `tfsdk:"display_name"`
	FieldType     types.String `tfsdk:"field_type"`
	IsIdentity    types.Bool   `tfsdk:"is_identity"`
	ReferenceName types.String `tfsdk:"reference_name"`
}

// deliveryPlanIdentityModel is created_by and modified_by (the identity that
// created or last modified the plan). The service sends the identity's ID and
// display name only, never a descriptor or an isDeletedInOrigin flag.
type deliveryPlanIdentityModel struct {
	DisplayName types.String `tfsdk:"display_name"`
	ID          types.String `tfsdk:"id"`
}

var (
	deliveryPlanFieldInfoAttrTypes = map[string]attr.Type{
		"display_name":   types.StringType,
		"field_type":     types.StringType,
		"is_identity":    types.BoolType,
		"reference_name": types.StringType,
	}
	deliveryPlanFieldInfoObjectType = types.ObjectType{AttrTypes: deliveryPlanFieldInfoAttrTypes}

	deliveryPlanCardSettingsAttrTypes = map[string]attr.Type{
		"assigned_to_display_format": types.StringType,
		"core_fields":                types.ListType{ElemType: deliveryPlanFieldInfoObjectType},
		"show_assigned_to":           types.BoolType,
		"show_child_rollup":          types.BoolType,
		"show_empty_fields":          types.BoolType,
		"show_id":                    types.BoolType,
		"show_parent":                types.BoolType,
		"show_state":                 types.BoolType,
		"show_tags":                  types.BoolType,
	}

	deliveryPlanTeamBacklogMappingAttrTypes = map[string]attr.Type{
		"team_id":                 types.StringType,
		"category_reference_name": types.StringType,
	}
	deliveryPlanTeamBacklogMappingObjectType = types.ObjectType{AttrTypes: deliveryPlanTeamBacklogMappingAttrTypes}

	deliveryPlanIdentityAttrTypes = map[string]attr.Type{
		"display_name": types.StringType,
		"id":           types.StringType,
	}
)

// ── expand ────────────────────────────────────────────────────────────────────

// deliveryPlanExpandCardSettings turns the planned card_settings into the API
// object. Attributes that are null or unknown are left nil so the server keeps
// (or defaults) them. core_fields is read-only (the service derives it from the
// show_* settings) and is never sent. It returns nil when card_settings carries
// no value.
func deliveryPlanExpandCardSettings(ctx context.Context, obj types.Object) (*azwork.CardFieldSettings, diag.Diagnostics) {
	var diags diag.Diagnostics
	if obj.IsNull() || obj.IsUnknown() {
		return nil, diags
	}
	var m deliveryPlanCardSettingsModel
	diags.Append(obj.As(ctx, &m, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return nil, diags
	}

	out := &azwork.CardFieldSettings{
		ShowAssignedTo:  deliveryPlanBoolPtr(m.ShowAssignedTo),
		ShowChildRollup: deliveryPlanBoolPtr(m.ShowChildRollup),
		ShowEmptyFields: deliveryPlanBoolPtr(m.ShowEmptyFields),
		ShowId:          deliveryPlanBoolPtr(m.ShowID),
		ShowParent:      deliveryPlanBoolPtr(m.ShowParent),
		ShowState:       deliveryPlanBoolPtr(m.ShowState),
		ShowTags:        deliveryPlanBoolPtr(m.ShowTags),
	}
	if !m.AssignedToDisplayFormat.IsNull() && !m.AssignedToDisplayFormat.IsUnknown() {
		format := azwork.IdentityDisplayFormat(m.AssignedToDisplayFormat.ValueString())
		out.AssignedToDisplayFormat = &format
	}

	return out, diags
}

// deliveryPlanExpandTeamBacklogMappings turns the planned team_backlog_mappings
// into the API list. It returns nil when the list carries no value.
func deliveryPlanExpandTeamBacklogMappings(ctx context.Context, list types.List) (*[]azwork.TeamBacklogMapping, diag.Diagnostics) {
	var diags diag.Diagnostics
	if list.IsNull() || list.IsUnknown() {
		return nil, diags
	}
	var elems []deliveryPlanTeamBacklogMappingModel
	diags.Append(list.ElementsAs(ctx, &elems, false)...)
	if diags.HasError() {
		return nil, diags
	}
	out := make([]azwork.TeamBacklogMapping, 0, len(elems))
	for _, e := range elems {
		teamID, err := uuid.Parse(e.TeamID.ValueString())
		if err != nil {
			diags.AddError("Invalid team_id", fmt.Sprintf("team_id %q is not a UUID: %s", e.TeamID.ValueString(), err))
			return nil, diags
		}
		out = append(out, azwork.TeamBacklogMapping{
			TeamId:                &teamID,
			CategoryReferenceName: converter.String(e.CategoryReferenceName.ValueString()),
		})
	}
	return &out, diags
}

// deliveryPlanExpandManaged expands every managed property of the plan.
func deliveryPlanExpandManaged(ctx context.Context, model *deliveryPlanModel) (deliveryPlanManaged, diag.Diagnostics) {
	var diags diag.Diagnostics
	fields, d := deliveryPlanExpandCardSettings(ctx, model.CardSettings)
	diags.Append(d...)
	mappings, d := deliveryPlanExpandTeamBacklogMappings(ctx, model.TeamBacklogMappings)
	diags.Append(d...)
	criteria, d := deliveryPlanExpandClauses(ctx, model.Criteria)
	diags.Append(d...)
	markers, d := deliveryPlanExpandMarkers(ctx, model.Markers)
	diags.Append(d...)
	styles, d := deliveryPlanExpandStyleRules(ctx, model.StyleSettings)
	diags.Append(d...)
	tagStyles, d := deliveryPlanExpandTagRules(ctx, model.TagStyleSettings)
	diags.Append(d...)
	return deliveryPlanManaged{
		CardFields: fields, TeamBacklogMappings: mappings,
		Criteria: criteria, Markers: markers, StyleSettings: styles, TagStyleSettings: tagStyles,
	}, diags
}

func deliveryPlanBoolPtr(v types.Bool) *bool {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	return converter.Bool(v.ValueBool())
}

// ── properties (the plan's free-form properties bag) ──────────────────────────

// deliveryPlanPropertiesMap copies the API's properties value (decoded as
// interface{}) into a fresh map. A plan with no properties yields an empty map.
func deliveryPlanPropertiesMap(properties interface{}) (map[string]interface{}, error) {
	if properties == nil {
		return map[string]interface{}{}, nil
	}
	src, ok := properties.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("delivery plan properties have type %T, expected an object", properties)
	}
	out := make(map[string]interface{}, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out, nil
}

// deliveryPlanManaged is the part of a plan's properties this resource manages.
type deliveryPlanManaged struct {
	CardFields          *azwork.CardFieldSettings
	TeamBacklogMappings *[]azwork.TeamBacklogMapping
	Criteria            *[]azwork.FilterClause
	Markers             *[]azwork.Marker
	StyleSettings       *[]deliveryPlanStyleRule
	TagStyleSettings    *[]deliveryPlanStyleRule
}

// deliveryPlanWritesViewSettings reports whether the plan asks for a property
// the service ignores on create (it answers with its defaults), so an update
// right after create has to write it.
func (m deliveryPlanManaged) writesViewSettings() bool {
	return m.CardFields != nil || m.Criteria != nil || m.Markers != nil || m.StyleSettings != nil ||
		m.TagStyleSettings != nil
}

// deliveryPlanMergeProperties returns a copy of the plan properties with the
// managed properties overlaid. Every property this resource does not manage
// (criteria, markers, style settings, ...) is carried over untouched, so an
// update never wipes what Terraform does not own.
func deliveryPlanMergeProperties(current interface{}, managed deliveryPlanManaged) (map[string]interface{}, error) {
	merged, err := deliveryPlanPropertiesMap(current)
	if err != nil {
		return nil, err
	}

	if managed.CardFields != nil {
		var cardSettings map[string]interface{}
		switch existing := merged["cardSettings"].(type) {
		case nil:
			cardSettings = map[string]interface{}{}
		case map[string]interface{}:
			cardSettings = make(map[string]interface{}, len(existing))
			for k, v := range existing {
				cardSettings[k] = v
			}
		default:
			return nil, fmt.Errorf("delivery plan cardSettings has type %T, expected an object", existing)
		}

		var existingFields map[string]interface{}
		if f, ok := cardSettings["fields"].(map[string]interface{}); ok {
			existingFields = f
		}
		overlay, err := deliveryPlanToMap(managed.CardFields)
		if err != nil {
			return nil, fmt.Errorf("encoding card settings: %w", err)
		}
		mergedFields := make(map[string]interface{}, len(existingFields)+len(overlay))
		for k, v := range existingFields {
			mergedFields[k] = v
		}
		for k, v := range overlay {
			mergedFields[k] = v
		}
		cardSettings["fields"] = mergedFields
		merged["cardSettings"] = cardSettings
	}

	if err := deliveryPlanOverlayList(merged, "teamBacklogMappings", managed.TeamBacklogMappings); err != nil {
		return nil, err
	}
	if err := deliveryPlanOverlayList(merged, "criteria", managed.Criteria); err != nil {
		return nil, err
	}
	if err := deliveryPlanOverlayList(merged, "markers", managed.Markers); err != nil {
		return nil, err
	}
	if err := deliveryPlanOverlayList(merged, "styleSettings", managed.StyleSettings); err != nil {
		return nil, err
	}
	if err := deliveryPlanOverlayList(merged, "tagStyleSettings", managed.TagStyleSettings); err != nil {
		return nil, err
	}
	return merged, nil
}

// deliveryPlanOverlayList sets properties[key] to the generic JSON form of
// list. A nil list leaves the property as it is.
func deliveryPlanOverlayList[T any](properties map[string]interface{}, key string, list *[]T) error {
	if list == nil {
		return nil
	}
	raw, err := json.Marshal(list)
	if err != nil {
		return fmt.Errorf("encoding %s: %w", key, err)
	}
	var generic []interface{}
	if err := json.Unmarshal(raw, &generic); err != nil {
		return fmt.Errorf("encoding %s: %w", key, err)
	}
	properties[key] = generic
	return nil
}

// deliveryPlanToMap converts a SDK object to its JSON object form.
func deliveryPlanToMap(v interface{}) (map[string]interface{}, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out map[string]interface{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// deliveryPlanDecodeProperties reads the managed properties out of a plan's
// properties value. Only the managed keys are decoded: the rest of the bag is
// never interpreted, so a property whose shape the SDK models wrongly cannot
// break a read.
func deliveryPlanDecodeProperties(properties interface{}) (deliveryPlanManaged, error) {
	props, err := deliveryPlanPropertiesMap(properties)
	if err != nil {
		return deliveryPlanManaged{}, err
	}
	var decoded struct {
		CardSettings        *azwork.CardSettings         `json:"cardSettings"`
		TeamBacklogMappings *[]azwork.TeamBacklogMapping `json:"teamBacklogMappings"`
		Criteria            *[]azwork.FilterClause       `json:"criteria"`
		Markers             *[]azwork.Marker             `json:"markers"`
		StyleSettings       *[]deliveryPlanStyleRule     `json:"styleSettings"`
		TagStyleSettings    *[]deliveryPlanStyleRule     `json:"tagStyleSettings"`
	}
	managed := map[string]interface{}{}
	for _, key := range []string{"cardSettings", "teamBacklogMappings", "criteria", "markers", "styleSettings", "tagStyleSettings"} {
		if v, ok := props[key]; ok {
			managed[key] = v
		}
	}
	raw, err := json.Marshal(managed)
	if err != nil {
		return deliveryPlanManaged{}, fmt.Errorf("decoding delivery plan properties: %w", err)
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return deliveryPlanManaged{}, fmt.Errorf("decoding delivery plan properties: %w", err)
	}
	out := deliveryPlanManaged{
		TeamBacklogMappings: decoded.TeamBacklogMappings,
		Criteria:            decoded.Criteria,
		Markers:             decoded.Markers,
		StyleSettings:       decoded.StyleSettings,
		TagStyleSettings:    decoded.TagStyleSettings,
	}
	if decoded.CardSettings != nil {
		out.CardFields = decoded.CardSettings.Fields
	}
	return out, nil
}

// ── flatten ───────────────────────────────────────────────────────────────────

// deliveryPlanFlatten writes the API plan into the model. projectID is kept as
// given: the API response carries no project. It returns an error only when the
// properties bag cannot be decoded.
func deliveryPlanFlatten(ctx context.Context, plan *azwork.Plan, model *deliveryPlanModel) diag.Diagnostics {
	var diags diag.Diagnostics

	if plan.Id != nil {
		model.ID = types.StringValue(plan.Id.String())
	}
	model.Name = deliveryPlanString(plan.Name)
	model.Description = deliveryPlanFlattenDescription(plan.Description, model.Description)
	model.CreatedDate = deliveryPlanTimeString(plan.CreatedDate)
	model.ModifiedDate = deliveryPlanTimeString(plan.ModifiedDate)
	model.Type = types.StringNull()
	if plan.Type != nil {
		model.Type = types.StringValue(string(*plan.Type))
	}
	model.UserPermissions = types.StringNull()
	if plan.UserPermissions != nil {
		model.UserPermissions = types.StringValue(string(*plan.UserPermissions))
	}
	model.Revision = types.Int64Null()
	if plan.Revision != nil {
		model.Revision = types.Int64Value(int64(*plan.Revision))
	}

	managed, err := deliveryPlanDecodeProperties(plan.Properties)
	if err != nil {
		diags.AddError("Error reading delivery plan properties", err.Error())
		return diags
	}
	cardSettings, d := deliveryPlanFlattenCardSettings(ctx, managed.CardFields)
	diags.Append(d...)
	model.CardSettings = cardSettings
	mappings, d := deliveryPlanFlattenTeamBacklogMappings(ctx, managed.TeamBacklogMappings)
	diags.Append(d...)
	model.TeamBacklogMappings = mappings
	// model holds the plan or state the answer is for: it decides the spelling
	// of values the service only respells.
	criteria, d := deliveryPlanFlattenClauses(ctx, managed.Criteria)
	diags.Append(d...)
	model.Criteria = criteria
	markers, d := deliveryPlanFlattenMarkers(ctx, managed.Markers, model.Markers)
	diags.Append(d...)
	model.Markers = markers
	styles, d := deliveryPlanFlattenStyleRules(ctx, managed.StyleSettings, model.StyleSettings)
	diags.Append(d...)
	model.StyleSettings = styles
	tagStyles, d := deliveryPlanFlattenTagRules(ctx, managed.TagStyleSettings)
	diags.Append(d...)
	model.TagStyleSettings = tagStyles

	createdBy, d := deliveryPlanFlattenIdentity(ctx, plan.CreatedByIdentity)
	diags.Append(d...)
	model.CreatedBy = createdBy
	modifiedBy, d := deliveryPlanFlattenIdentity(ctx, plan.ModifiedByIdentity)
	diags.Append(d...)
	model.ModifiedBy = modifiedBy
	return diags
}

func deliveryPlanFlattenCardSettings(ctx context.Context, fields *azwork.CardFieldSettings) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	if fields == nil {
		return types.ObjectNull(deliveryPlanCardSettingsAttrTypes), diags
	}
	m := deliveryPlanCardSettingsModel{
		AssignedToDisplayFormat: types.StringNull(),
		ShowAssignedTo:          deliveryPlanBool(fields.ShowAssignedTo),
		ShowChildRollup:         deliveryPlanBool(fields.ShowChildRollup),
		ShowEmptyFields:         deliveryPlanBool(fields.ShowEmptyFields),
		ShowID:                  deliveryPlanBool(fields.ShowId),
		ShowParent:              deliveryPlanBool(fields.ShowParent),
		ShowState:               deliveryPlanBool(fields.ShowState),
		ShowTags:                deliveryPlanBool(fields.ShowTags),
	}
	if fields.AssignedToDisplayFormat != nil {
		m.AssignedToDisplayFormat = types.StringValue(string(*fields.AssignedToDisplayFormat))
	}
	var d diag.Diagnostics
	m.CoreFields, d = deliveryPlanFlattenFieldInfos(ctx, fields.CoreFields)
	diags.Append(d...)
	if diags.HasError() {
		return types.ObjectNull(deliveryPlanCardSettingsAttrTypes), diags
	}
	obj, d := types.ObjectValueFrom(ctx, deliveryPlanCardSettingsAttrTypes, m)
	diags.Append(d...)
	return obj, diags
}

func deliveryPlanFlattenFieldInfos(ctx context.Context, infos *[]azwork.FieldInfo) (types.List, diag.Diagnostics) {
	if infos == nil {
		return types.ListNull(deliveryPlanFieldInfoObjectType), nil
	}
	elems := make([]deliveryPlanFieldInfoModel, 0, len(*infos))
	for _, info := range *infos {
		e := deliveryPlanFieldInfoModel{
			DisplayName:   deliveryPlanString(info.DisplayName),
			FieldType:     types.StringNull(),
			IsIdentity:    deliveryPlanBool(info.IsIdentity),
			ReferenceName: deliveryPlanString(info.ReferenceName),
		}
		if info.FieldType != nil {
			e.FieldType = types.StringValue(string(*info.FieldType))
		}
		elems = append(elems, e)
	}
	return types.ListValueFrom(ctx, deliveryPlanFieldInfoObjectType, elems)
}

func deliveryPlanFlattenTeamBacklogMappings(ctx context.Context, mappings *[]azwork.TeamBacklogMapping) (types.List, diag.Diagnostics) {
	if mappings == nil {
		return types.ListNull(deliveryPlanTeamBacklogMappingObjectType), nil
	}
	elems := make([]deliveryPlanTeamBacklogMappingModel, 0, len(*mappings))
	for _, m := range *mappings {
		e := deliveryPlanTeamBacklogMappingModel{
			TeamID:                types.StringNull(),
			CategoryReferenceName: deliveryPlanString(m.CategoryReferenceName),
		}
		if m.TeamId != nil {
			e.TeamID = types.StringValue(m.TeamId.String())
		}
		elems = append(elems, e)
	}
	return types.ListValueFrom(ctx, deliveryPlanTeamBacklogMappingObjectType, elems)
}

func deliveryPlanFlattenIdentity(ctx context.Context, ref *webapi.IdentityRef) (types.Object, diag.Diagnostics) {
	if ref == nil {
		return types.ObjectNull(deliveryPlanIdentityAttrTypes), nil
	}
	return types.ObjectValueFrom(ctx, deliveryPlanIdentityAttrTypes, deliveryPlanIdentityModel{
		DisplayName: deliveryPlanString(ref.DisplayName),
		ID:          deliveryPlanString(ref.Id),
	})
}

// deliveryPlanFlattenDescription reads the description. The service answers a
// plan with no description, or an emptied one, with null: a description the plan
// wrote as the empty string keeps that spelling.
func deliveryPlanFlattenDescription(got *string, prior types.String) types.String {
	if got == nil || *got == "" {
		if !prior.IsNull() && !prior.IsUnknown() && prior.ValueString() == "" {
			return prior
		}
		if got == nil {
			return types.StringNull()
		}
	}
	return types.StringValue(*got)
}

// deliveryPlanTimeString renders a service timestamp as RFC 3339 in UTC.
func deliveryPlanTimeString(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

func deliveryPlanString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func deliveryPlanBool(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}

// ── satisfaction check (eventual consistency) ─────────────────────────────────

// deliveryPlanSatisfied reports whether got shows everything the plan asked
// for: the name, and every card setting the plan gave a concrete value. Unknown
// and null planned values are not checked.
func deliveryPlanSatisfied(ctx context.Context, want *deliveryPlanModel, got *azwork.Plan) bool {
	if got == nil || got.Id == nil {
		return false
	}
	if !want.Name.IsNull() && !want.Name.IsUnknown() && deliveryPlanDeref(got.Name) != want.Name.ValueString() {
		return false
	}
	if !want.Description.IsNull() && !want.Description.IsUnknown() && deliveryPlanDeref(got.Description) != want.Description.ValueString() {
		return false
	}
	// The wanted values decide the spelling of what the service respells.
	seen := deliveryPlanModel{
		Description: want.Description, Markers: want.Markers,
		StyleSettings: want.StyleSettings, TagStyleSettings: want.TagStyleSettings,
	}
	if diags := deliveryPlanFlatten(ctx, got, &seen); diags.HasError() {
		return false
	}
	return deliveryPlanValueSatisfied(want.CardSettings, seen.CardSettings) &&
		deliveryPlanValueSatisfied(want.TeamBacklogMappings, seen.TeamBacklogMappings) &&
		deliveryPlanValueSatisfied(want.Criteria, seen.Criteria) &&
		deliveryPlanValueSatisfied(want.Markers, seen.Markers) &&
		deliveryPlanValueSatisfied(want.StyleSettings, seen.StyleSettings) &&
		deliveryPlanValueSatisfied(want.TagStyleSettings, seen.TagStyleSettings)
}

// deliveryPlanValueSatisfied compares a planned value with an observed one,
// skipping anything the plan left null or unknown.
func deliveryPlanValueSatisfied(want, got attr.Value) bool {
	if want == nil || want.IsNull() || want.IsUnknown() {
		return true
	}
	if got == nil || got.IsNull() || got.IsUnknown() {
		return false
	}
	switch w := want.(type) {
	case basetypes.ObjectValue:
		g, ok := got.(basetypes.ObjectValue)
		if !ok {
			return false
		}
		gotAttrs := g.Attributes()
		for name, wv := range w.Attributes() {
			if !deliveryPlanValueSatisfied(wv, gotAttrs[name]) {
				return false
			}
		}
		return true
	case basetypes.ListValue:
		g, ok := got.(basetypes.ListValue)
		if !ok {
			return false
		}
		we, ge := w.Elements(), g.Elements()
		if len(we) != len(ge) {
			return false
		}
		for i := range we {
			if !deliveryPlanValueSatisfied(we[i], ge[i]) {
				return false
			}
		}
		return true
	default:
		return want.Equal(got)
	}
}

func deliveryPlanDeref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
