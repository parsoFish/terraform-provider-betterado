package work

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// teamFieldValuesUUIDPattern matches the canonical form of a UUID.
var teamFieldValuesUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// teamFieldValuesElementTypes is the object type of one area path of the team.
var teamFieldValuesElementTypes = map[string]attr.Type{
	"value":            types.StringType,
	"include_children": types.BoolType,
}

// teamFieldValuesElementType is the element type of the values collection.
var teamFieldValuesElementType = types.ObjectType{AttrTypes: teamFieldValuesElementTypes}

// teamFieldValuesElementModel is one area path the team owns.
type teamFieldValuesElementModel struct {
	Value           types.String `tfsdk:"value"`
	IncludeChildren types.Bool   `tfsdk:"include_children"`
}

// teamFieldValuesResourceModel is the Terraform model of the resource: the area
// paths are an unordered set, the service attaches no meaning to their order.
type teamFieldValuesResourceModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	TeamID             types.String `tfsdk:"team_id"`
	DefaultValue       types.String `tfsdk:"default_value"`
	Values             types.Set    `tfsdk:"values"`
	FieldReferenceName types.String `tfsdk:"field_reference_name"`
}

// teamFieldValuesDataSourceModel is the Terraform model of the data source: the
// area paths come back in the order the service lists them.
type teamFieldValuesDataSourceModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	TeamID             types.String `tfsdk:"team_id"`
	DefaultValue       types.String `tfsdk:"default_value"`
	Values             types.List   `tfsdk:"values"`
	FieldReferenceName types.String `tfsdk:"field_reference_name"`
}

// teamFieldValuesResourceID is the id of the resource: "<project_id>/<team_id>".
func teamFieldValuesResourceID(projectID, teamID string) string {
	return projectID + "/" + teamID
}

// teamFieldValuesParseImportID splits "<project_id>/<team_id>", both UUIDs.
func teamFieldValuesParseImportID(id string) (projectID, teamID string, err error) {
	parts := strings.Split(id, "/")
	if len(parts) != 2 {
		return "", "", fmt.Errorf("invalid import id %q: expected <project_id>/<team_id>", id)
	}
	for _, part := range parts {
		if !teamFieldValuesUUIDPattern.MatchString(part) {
			return "", "", fmt.Errorf("invalid import id %q: %q is not a UUID, expected <project_id>/<team_id>", id, part)
		}
	}
	return parts[0], parts[1], nil
}

// teamFieldValuesElements reads the configured area paths.
func teamFieldValuesElements(ctx context.Context, values types.Set) ([]teamFieldValuesElementModel, diag.Diagnostics) {
	var elements []teamFieldValuesElementModel
	diags := values.ElementsAs(ctx, &elements, false)
	return elements, diags
}

// teamFieldValuesExpand builds the patch the plan asks for. Elements are sorted by
// value so the request does not depend on the set's iteration order.
func teamFieldValuesExpand(ctx context.Context, defaultValue types.String, values types.Set) (*adowork.TeamFieldValuesPatch, diag.Diagnostics) {
	elements, diags := teamFieldValuesElements(ctx, values)
	if diags.HasError() {
		return nil, diags
	}
	sort.Slice(elements, func(i, j int) bool { return elements[i].Value.ValueString() < elements[j].Value.ValueString() })
	wire := make([]adowork.TeamFieldValue, 0, len(elements))
	for _, element := range elements {
		wire = append(wire, adowork.TeamFieldValue{
			Value:           converter.String(element.Value.ValueString()),
			IncludeChildren: converter.Bool(element.IncludeChildren.ValueBool()),
		})
	}
	return &adowork.TeamFieldValuesPatch{
		DefaultValue: converter.String(defaultValue.ValueString()),
		Values:       &wire,
	}, nil
}

// teamFieldValuesWireElements converts what the service returned into the element
// models, keeping the service's order.
func teamFieldValuesWireElements(got *adowork.TeamFieldValues) []teamFieldValuesElementModel {
	if got == nil || got.Values == nil {
		return []teamFieldValuesElementModel{}
	}
	elements := make([]teamFieldValuesElementModel, 0, len(*got.Values))
	for _, wire := range *got.Values {
		elements = append(elements, teamFieldValuesElementModel{
			Value:           types.StringValue(teamFieldValuesString(wire.Value)),
			IncludeChildren: types.BoolValue(wire.IncludeChildren != nil && *wire.IncludeChildren),
		})
	}
	return elements
}

// teamFieldValuesDefault is the default area path of what the service returned,
// null when the team has none.
func teamFieldValuesDefault(got *adowork.TeamFieldValues) types.String {
	if got == nil || got.DefaultValue == nil || *got.DefaultValue == "" {
		return types.StringNull()
	}
	return types.StringValue(*got.DefaultValue)
}

// teamFieldValuesFieldReference is the work item field the team field is, null when
// the service did not say.
func teamFieldValuesFieldReference(got *adowork.TeamFieldValues) types.String {
	if got == nil || got.Field == nil || got.Field.ReferenceName == nil {
		return types.StringNull()
	}
	return types.StringValue(*got.Field.ReferenceName)
}

// teamFieldValuesFlattenResource builds the resource model from what the service
// returned. The ids come from the caller, who asked for them.
func teamFieldValuesFlattenResource(ctx context.Context, projectID, teamID string, got *adowork.TeamFieldValues) (teamFieldValuesResourceModel, diag.Diagnostics) {
	if got == nil {
		var diags diag.Diagnostics
		diags.AddError("Reading the team field values", "the service returned no team field values")
		return teamFieldValuesResourceModel{}, diags
	}
	set, diags := types.SetValueFrom(ctx, teamFieldValuesElementType, teamFieldValuesWireElements(got))
	return teamFieldValuesResourceModel{
		ID:                 types.StringValue(teamFieldValuesResourceID(projectID, teamID)),
		ProjectID:          types.StringValue(projectID),
		TeamID:             types.StringValue(teamID),
		DefaultValue:       teamFieldValuesDefault(got),
		Values:             set,
		FieldReferenceName: teamFieldValuesFieldReference(got),
	}, diags
}

// teamFieldValuesFlattenDataSource builds the data source model.
func teamFieldValuesFlattenDataSource(ctx context.Context, projectID, teamID string, got *adowork.TeamFieldValues) (teamFieldValuesDataSourceModel, diag.Diagnostics) {
	if got == nil {
		var diags diag.Diagnostics
		diags.AddError("Reading the team field values", "the service returned no team field values")
		return teamFieldValuesDataSourceModel{}, diags
	}
	list, diags := types.ListValueFrom(ctx, teamFieldValuesElementType, teamFieldValuesWireElements(got))
	return teamFieldValuesDataSourceModel{
		ID:                 types.StringValue(teamFieldValuesResourceID(projectID, teamID)),
		ProjectID:          types.StringValue(projectID),
		TeamID:             types.StringValue(teamID),
		DefaultValue:       teamFieldValuesDefault(got),
		Values:             list,
		FieldReferenceName: teamFieldValuesFieldReference(got),
	}, diags
}

// teamFieldValuesMatches reports whether what the service returned is what the
// patch asked for: the same default and the same area paths with the same
// include_children, in any order. Area paths compare without regard to case, as
// the service does.
func teamFieldValuesMatches(got *adowork.TeamFieldValues, want *adowork.TeamFieldValuesPatch) bool {
	if got == nil || want == nil {
		return false
	}
	if !strings.EqualFold(teamFieldValuesString(got.DefaultValue), teamFieldValuesString(want.DefaultValue)) {
		return false
	}
	gotValues := teamFieldValuesIndex(got.Values)
	wantValues := teamFieldValuesIndex(want.Values)
	if len(gotValues) != len(wantValues) {
		return false
	}
	for value, includeChildren := range wantValues {
		if live, ok := gotValues[value]; !ok || live != includeChildren {
			return false
		}
	}
	return true
}

// teamFieldValuesIndex maps each area path, lower-cased, to its include_children.
func teamFieldValuesIndex(values *[]adowork.TeamFieldValue) map[string]bool {
	index := map[string]bool{}
	if values == nil {
		return index
	}
	for _, wire := range *values {
		index[strings.ToLower(teamFieldValuesString(wire.Value))] = wire.IncludeChildren != nil && *wire.IncludeChildren
	}
	return index
}

func teamFieldValuesString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// teamFieldValuesPriorOf is the record of what the service returned: the default and
// the area paths, as the patch that puts them back.
func teamFieldValuesPriorOf(got *adowork.TeamFieldValues) adowork.TeamFieldValuesPatch {
	values := []adowork.TeamFieldValue{}
	if got != nil && got.Values != nil {
		values = append(values, *got.Values...)
	}
	defaultValue := ""
	if got != nil {
		defaultValue = teamFieldValuesString(got.DefaultValue)
	}
	return adowork.TeamFieldValuesPatch{DefaultValue: converter.String(defaultValue), Values: &values}
}
