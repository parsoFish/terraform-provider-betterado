package notification

import (
	"context"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
)

// Filter types of a subscription filter, as the service names them.
const (
	notifSubFilterTypeExpression = "Expression"
	notifSubFilterTypeActor      = "Actor"
	notifSubFilterTypeArtifact   = "Artifact"
)

// notifSubFilterTypes are the filter types the service accepts on a subscription this resource can
// describe. Role, RoleBased, Block, Unsupported and unknown types are answered with "Unable to find
// FilterMatcher" (verified against the live service).
var notifSubFilterTypes = []string{notifSubFilterTypeActor, notifSubFilterTypeArtifact, notifSubFilterTypeExpression}

// ── structured criteria attribute types ───────────────────────────────────────

func notifSubClauseAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"field_name":       types.StringType,
		"value":            types.StringType,
		"operator":         types.StringType,
		"index":            types.Int64Type,
		"logical_operator": types.StringType,
	}
}

func notifSubGroupAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"start": types.Int64Type,
		"end":   types.Int64Type,
		"level": types.Int64Type,
	}
}

// ── resource schema ───────────────────────────────────────────────────────────

// notifSubFilterSchemaAttributes are the attributes that describe the filter beyond filter_type and
// filter_criteria: the structured form of the criteria, the roles of an Actor filter and the
// artifact of an Artifact (follow) filter.
func notifSubFilterSchemaAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"filter_clause": schema.ListNestedAttribute{
			Optional: true,
			Description: "The structured form of `filter_criteria`: the clauses of the expression filter, in order. " +
				"Cannot be combined with `filter_criteria`, which then reports the same criteria as JSON. Not set on an " +
				"imported subscription: its criteria are read into `filter_criteria`.",
			Validators: []validator.List{listvalidator.SizeAtLeast(1)},
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"field_name": schema.StringAttribute{
					Required:    true,
					Description: "Reference name of the field the clause tests (for example `System.WorkItemType`).",
					Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
				},
				"value": schema.StringAttribute{
					Required:    true,
					Description: "Value the field is compared with.",
				},
				"operator": schema.StringAttribute{
					Optional:    true,
					Computed:    true,
					Description: "Comparison operator (for example `=`, `<>`, `Contains`). Defaults to `=`.",
				},
				"index": schema.Int64Attribute{
					Optional: true,
					Computed: true,
					Description: "Position of the clause, starting at 1. Defaults to the position of the clause in " +
						"the list.",
					Validators: []validator.Int64{int64validator.AtLeast(1)},
				},
				"logical_operator": schema.StringAttribute{
					Optional: true,
					Computed: true,
					Description: "`And` or `Or`, joining the clause to the one before it. Empty for the first " +
						"clause (the default).",
				},
			}},
		},
		"filter_group": schema.ListNestedAttribute{
			Optional: true,
			Description: "Parenthesised groups of clauses of the structured criteria. Requires `filter_clause`. List the " +
				"groups the way the service reports them: innermost groups first, then by `start`.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"start": schema.Int64Attribute{
					Required:    true,
					Description: "Index of the first clause in the group.",
					Validators:  []validator.Int64{int64validator.AtLeast(1)},
				},
				"end": schema.Int64Attribute{
					Required:    true,
					Description: "Index of the last clause in the group.",
					Validators:  []validator.Int64{int64validator.AtLeast(1)},
				},
				"level": schema.Int64Attribute{
					Computed: true,
					Description: "Nesting level of the group, derived by the service: 0 for a group with no group inside " +
						"it, one more than the deepest group inside it otherwise. A written level is ignored.",
				},
			}},
		},
		"filter_max_group_level": schema.Int64Attribute{
			Computed: true,
			Description: "Deepest nesting level of the criteria, derived by the service from `filter_group` (0 without " +
				"groups). A written value is ignored.",
			PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
		},
		"filter_inclusions": schema.SetAttribute{
			Optional:    true,
			Computed:    true,
			ElementType: types.StringType,
			Description: "Roles a subscription of filter type `Actor` includes (for example `Assigned To`). Required " +
				"for filter type `Actor` and not allowed for any other. The service does not check the role names.",
			Validators:    []validator.Set{setvalidator.SizeAtLeast(1), setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
		},
		"filter_exclusions": schema.SetAttribute{
			Optional:    true,
			Computed:    true,
			ElementType: types.StringType,
			Description: "Roles a subscription of filter type `Actor` excludes. Not allowed for any other filter type. " +
				"Removing it from the configuration keeps the current value; set it to an empty set to clear it.",
			Validators:    []validator.Set{setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
		},
		"filter_artifact_id": notifSubArtifactStringAttribute("Identity of the artifact (for a work item, its id) that a " +
			"subscription of filter type `Artifact` follows. Use with `filter_artifact_type`."),
		"filter_artifact_type": notifSubArtifactStringAttribute("Type of the artifact that a subscription of filter type " +
			"`Artifact` follows (for example `WorkItem`). Use with `filter_artifact_id`."),
		"filter_artifact_uri": schema.StringAttribute{
			Computed: true,
			Description: "URI of the artifact that a subscription of filter type `Artifact` follows (for example " +
				"`vstfs:///WorkItemTracking/WorkItem/42`), filled in by the service. It cannot be set: the service refuses a " +
				"request that carries the URI without `filter_artifact_id` and `filter_artifact_type`, even for an existing " +
				"work item, and refuses one that carries both.",
			PlanModifiers: []planmodifier.String{notifSubArtifactURIPlanModifier{}},
		},
	}
}

// notifSubArtifactURIPlanModifier keeps the service-filled URI while the artifact stays the same.
// A different artifact replaces the subscription, so its URI is unknown until the apply.
type notifSubArtifactURIPlanModifier struct{}

func (notifSubArtifactURIPlanModifier) Description(_ context.Context) string {
	return "keeps the prior value while filter_artifact_id and filter_artifact_type are unchanged"
}

func (m notifSubArtifactURIPlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (notifSubArtifactURIPlanModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() || req.StateValue.IsNull() {
		return
	}
	for _, name := range []string{"filter_artifact_id", "filter_artifact_type"} {
		var planned, prior types.String
		resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root(name), &planned)...)
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(name), &prior)...)
		if resp.Diagnostics.HasError() || planned.IsUnknown() || !planned.Equal(prior) {
			return
		}
	}
	resp.PlanValue = req.StateValue
}

func notifSubArtifactStringAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Description: description + " Changing it forces a new subscription.",
		PlanModifiers: []planmodifier.String{
			notifUseStateForUnknown(),
			notifRequiresReplace(),
		},
	}
}

// ── filter details read from the service ──────────────────────────────────────

// notifSubFilterDetails are the filter values beyond the type, the event type and the raw criteria.
// The resource and the data source copy them into their own models.
type notifSubFilterDetails struct {
	Clause, Group                         types.List
	MaxGroupLevel                         types.Int64
	Inclusions, Exclusions                types.Set
	ArtifactID, ArtifactType, ArtifactURI types.String
}

// notifSubFilterDetailsOf reads the details out of the service's filter. Criteria that carry no real
// condition (the service's own empty default clause) are reported as null structured values.
func notifSubFilterDetailsOf(filter *notificationapi.ISubscriptionFilter) notifSubFilterDetails {
	d := notifSubFilterDetails{
		Clause:        types.ListNull(types.ObjectType{AttrTypes: notifSubClauseAttrTypes()}),
		Group:         types.ListNull(types.ObjectType{AttrTypes: notifSubGroupAttrTypes()}),
		MaxGroupLevel: types.Int64Null(),
		Inclusions:    types.SetNull(types.StringType),
		Exclusions:    types.SetNull(types.StringType),
		ArtifactID:    types.StringNull(),
		ArtifactType:  types.StringNull(),
		ArtifactURI:   types.StringNull(),
	}
	if filter == nil {
		return d
	}
	if filter.Criteria != nil && !notifSubCriteriaIsPlaceholder(filter.Criteria) {
		d.Clause, d.Group, d.MaxGroupLevel = notifSubStructuredOf(notifSubCriteriaToCanonical(filter.Criteria))
	}
	d.Inclusions = notifSubStringSet(filter.Inclusions)
	d.Exclusions = notifSubStringSet(filter.Exclusions)
	d.ArtifactID = types.StringPointerValue(filter.ArtifactId)
	d.ArtifactType = types.StringPointerValue(filter.ArtifactType)
	d.ArtifactURI = types.StringPointerValue(filter.ArtifactUri)
	return d
}

func notifSubStringSet(values *[]string) types.Set {
	if values == nil {
		return types.SetNull(types.StringType)
	}
	elements := make([]attr.Value, 0, len(*values))
	for _, v := range *values {
		elements = append(elements, types.StringValue(v))
	}
	return types.SetValueMust(types.StringType, elements)
}

// notifSubStructuredOf turns canonical criteria into the clause list, the group list and the
// maximum group level.
func notifSubStructuredOf(c notifSubCriteriaCanonical) (types.List, types.List, types.Int64) {
	clauses := make([]attr.Value, 0, len(c.Clauses))
	for _, cl := range c.Clauses {
		clauses = append(clauses, types.ObjectValueMust(notifSubClauseAttrTypes(), map[string]attr.Value{
			"field_name":       types.StringValue(cl.FieldName),
			"value":            types.StringValue(cl.Value),
			"operator":         types.StringValue(cl.Operator),
			"index":            types.Int64Value(int64(cl.Index)),
			"logical_operator": types.StringValue(cl.LogicalOperator),
		}))
	}
	groups := make([]attr.Value, 0, len(c.Groups))
	for _, g := range c.Groups {
		groups = append(groups, types.ObjectValueMust(notifSubGroupAttrTypes(), map[string]attr.Value{
			"start": types.Int64Value(int64(g.Start)),
			"end":   types.Int64Value(int64(g.End)),
			"level": types.Int64Value(int64(g.Level)),
		}))
	}
	return types.ListValueMust(types.ObjectType{AttrTypes: notifSubClauseAttrTypes()}, clauses),
		types.ListValueMust(types.ObjectType{AttrTypes: notifSubGroupAttrTypes()}, groups),
		types.Int64Value(int64(c.MaxGroupLevel))
}

// notifSubFlattenFilterDetails copies the filter details into the resource model.
//
// The structured clauses and groups are configuration only: they are read back when the model
// carries them (they were configured) and stay null otherwise, because Terraform plans an
// optional and computed list of objects that is not configured as a change from its prior value.
func notifSubFlattenFilterDetails(filter *notificationapi.ISubscriptionFilter, model *notificationSubscriptionModel) {
	d := notifSubFilterDetailsOf(filter)
	if model.FilterClause.IsNull() || model.FilterClause.IsUnknown() {
		model.FilterClause = types.ListNull(types.ObjectType{AttrTypes: notifSubClauseAttrTypes()})
	} else {
		model.FilterClause = d.Clause
	}
	if model.FilterGroup.IsNull() || model.FilterGroup.IsUnknown() {
		model.FilterGroup = types.ListNull(types.ObjectType{AttrTypes: notifSubGroupAttrTypes()})
	} else {
		model.FilterGroup = d.Group
	}
	model.FilterMaxGroupLevel = d.MaxGroupLevel
	model.FilterInclusions = d.Inclusions
	model.FilterExclusions = d.Exclusions
	model.FilterArtifactID = d.ArtifactID
	model.FilterArtifactType = d.ArtifactType
	model.FilterArtifactURI = d.ArtifactURI
}

// ── expand ────────────────────────────────────────────────────────────────────

// notifSubExpandFilterDetails adds the roles of an Actor filter or the artifact of an Artifact
// filter to the wire filter. Only the values the type uses are sent.
func notifSubExpandFilterDetails(filter *notificationapi.ISubscriptionFilter, model *notificationSubscriptionModel) {
	if filter.Type == nil {
		return
	}
	switch *filter.Type {
	case notifSubFilterTypeActor:
		filter.Inclusions = notifSubKnownStrings(model.FilterInclusions)
		filter.Exclusions = notifSubKnownStrings(model.FilterExclusions)
	case notifSubFilterTypeArtifact:
		// A follow subscription carries no event type: the service refuses one with
		// "Matcher 'FollowsMatcher' is not compatible with EventType".
		filter.EventType = nil
		filter.ArtifactId = notifSubNonEmptyString(model.FilterArtifactID)
		filter.ArtifactType = notifSubNonEmptyString(model.FilterArtifactType)
		// The URI is never sent: the service refuses it alone and refuses it with an id and a type.
	}
}

func notifSubNonEmptyString(v types.String) *string {
	if s := notifSubKnownString(v); s != nil && *s != "" {
		return s
	}
	return nil
}

// notifSubKnownStrings returns the elements of a known set, sorted, or nil when it is null or unknown.
func notifSubKnownStrings(set types.Set) *[]string {
	if set.IsNull() || set.IsUnknown() {
		return nil
	}
	values := make([]string, 0, len(set.Elements()))
	for _, e := range set.Elements() {
		if s, ok := e.(types.String); ok && !s.IsNull() && !s.IsUnknown() {
			values = append(values, s.ValueString())
		}
	}
	sort.Strings(values)
	return &values
}

// notifSubFilterTypeValidator is the filter_type validator.
func notifSubFilterTypeValidator() validator.String {
	return stringvalidator.OneOf(notifSubFilterTypes...)
}

// ── data source ───────────────────────────────────────────────────────────────

// notifSubQueryFlagNames are the query flags GetSubscription accepts, other than "none".
var notifSubQueryFlagNames = []string{
	string(notificationapi.SubscriptionQueryFlagsValues.IncludeInvalidSubscriptions),
	string(notificationapi.SubscriptionQueryFlagsValues.IncludeDeletedSubscriptions),
	string(notificationapi.SubscriptionQueryFlagsValues.IncludeFilterDetails),
	string(notificationapi.SubscriptionQueryFlagsValues.AlwaysReturnBasicInformation),
	string(notificationapi.SubscriptionQueryFlagsValues.IncludeSystemSubscriptions),
}

// notifSubQueryFlags joins the configured query flags the way the service reads them (a
// comma-separated flags value, sorted so the request is stable); nil when none is set.
func notifSubQueryFlags(set types.Set) *notificationapi.SubscriptionQueryFlags {
	names := notifSubKnownStrings(set)
	if names == nil || len(*names) == 0 {
		return nil
	}
	flags := notificationapi.SubscriptionQueryFlags(strings.Join(*names, ","))
	return &flags
}

// notifSubFilterDataSourceAttributes are the read-only filter attributes of the data source.
func notifSubFilterDataSourceAttributes() map[string]dsschema.Attribute {
	computedString := func(description string) dsschema.StringAttribute {
		return dsschema.StringAttribute{Computed: true, Description: description}
	}
	return map[string]dsschema.Attribute{
		"filter_clause": dsschema.ListNestedAttribute{
			Computed:    true,
			Description: "The clauses of the expression filter, in order; null while the subscription has no condition.",
			NestedObject: dsschema.NestedAttributeObject{Attributes: map[string]dsschema.Attribute{
				"field_name":       computedString("Reference name of the field the clause tests."),
				"value":            computedString("Value the field is compared with."),
				"operator":         computedString("Comparison operator."),
				"index":            dsschema.Int64Attribute{Computed: true, Description: "Position of the clause, starting at 1."},
				"logical_operator": computedString("`And` or `Or`, joining the clause to the one before it; empty for the first."),
			}},
		},
		"filter_group": dsschema.ListNestedAttribute{
			Computed:    true,
			Description: "Parenthesised groups of clauses of the criteria.",
			NestedObject: dsschema.NestedAttributeObject{Attributes: map[string]dsschema.Attribute{
				"start": dsschema.Int64Attribute{Computed: true, Description: "Index of the first clause in the group."},
				"end":   dsschema.Int64Attribute{Computed: true, Description: "Index of the last clause in the group."},
				"level": dsschema.Int64Attribute{Computed: true, Description: "Nesting level of the group."},
			}},
		},
		"filter_max_group_level": dsschema.Int64Attribute{Computed: true, Description: "Deepest nesting level of the criteria."},
		"filter_inclusions": dsschema.SetAttribute{
			Computed: true, ElementType: types.StringType,
			Description: "Roles an `Actor` filter includes; null for other filter types.",
		},
		"filter_exclusions": dsschema.SetAttribute{
			Computed: true, ElementType: types.StringType,
			Description: "Roles an `Actor` filter excludes; null for other filter types.",
		},
		"filter_artifact_id":   computedString("Identity of the artifact an `Artifact` filter follows."),
		"filter_artifact_type": computedString("Type of the artifact an `Artifact` filter follows."),
		"filter_artifact_uri":  computedString("URI of the artifact an `Artifact` filter follows."),
	}
}
