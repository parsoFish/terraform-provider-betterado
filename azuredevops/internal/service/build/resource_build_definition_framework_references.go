package build

// resource_build_definition_framework_references.go — the definition's tags and variable group
// references (writable) and the identifiers the service reports for it: uri, type, web_url and
// the YAML validation errors.

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
)

// bdFwReferenceAttributes are the attributes this file owns.
func bdFwReferenceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"tags": schema.SetAttribute{
			Optional:    true,
			ElementType: types.StringType,
			Description: "The tags of the build definition. Removing the attribute removes every tag.",
			Validators:  []validator.Set{setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
		},
		"variable_groups": schema.SetAttribute{
			Optional:    true,
			ElementType: types.Int64Type,
			Description: "The IDs of the variable groups linked to the definition, for example `betterado_variable_group.example.id`. " +
				"Removing the attribute unlinks every group.",
			Validators: []validator.Set{setvalidator.ValueInt64sAre(int64validator.AtLeast(1))},
		},
		"uri": schema.StringAttribute{
			Computed:      true,
			Description:   "The URI of the definition (`vstfs:///Build/Definition/<id>`), as used by security tokens and other APIs.",
			PlanModifiers: []planmodifier.String{bdFwUseStateForUnknown()},
		},
		"type": schema.StringAttribute{
			Computed:      true,
			Description:   "The type of the definition: `build` or `xaml`.",
			PlanModifiers: []planmodifier.String{bdFwUseStateForUnknown()},
		},
		"web_url": schema.StringAttribute{
			Computed:      true,
			Description:   "The portal URL of the definition.",
			PlanModifiers: []planmodifier.String{bdFwUseStateForUnknown()},
		},
		"yaml_errors": schema.ListAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: "The validation errors the service found in the pipeline YAML. Empty when the YAML is valid.",
		},
	}
}

// ── Expand ───────────────────────────────────────────────────────────────────

// expandBdFwReferences sets the definition's variable groups. The definition is replaced as a
// whole by a write, so an unset attribute is sent as an empty list: it removes what an earlier
// revision held. Tags are not part of the write (see syncBdFwTags).
func expandBdFwReferences(ctx context.Context, model buildDefinitionModel, def *build.BuildDefinition) error {
	groups := []build.VariableGroup{}
	if bdFwKnown(model.VariableGroups) {
		var ids []int64
		if diags := model.VariableGroups.ElementsAs(ctx, &ids, false); diags.HasError() {
			return fmt.Errorf("expanding variable_groups: %s", diags)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for _, id := range ids {
			groupID := int(id)
			groups = append(groups, build.VariableGroup{Id: &groupID})
		}
	}
	def.VariableGroups = &groups
	return nil
}

// ── Flatten ──────────────────────────────────────────────────────────────────

// flattenBdFwReferences maps tags, variable groups, uri, type, web_url and yaml_errors.
func flattenBdFwReferences(def *build.BuildDefinition, model *buildDefinitionModel) {
	// tags are reported by the write response too, but the caller reconciles them (syncBdFwTags).
	model.Tags = bdFwOptionalStringSetFromAPI(def.Tags, model.Tags)
	model.VariableGroups = bdFwVariableGroupIDs(def.VariableGroups, model.VariableGroups)
	model.URI = bdFwStringOrNull(def.Uri)
	model.Type = types.StringNull()
	if def.Type != nil {
		model.Type = types.StringValue(string(*def.Type))
	}
	model.WebURL = bdFwDefinitionWebURL(def.Links)
	model.YamlErrors = bdFwYamlErrors(def.Process)
}

// bdFwOptionalStringSetFromAPI maps API strings onto an Optional set: none is null unless the
// prior value was an explicit empty set.
func bdFwOptionalStringSetFromAPI(api *[]string, prior types.Set) types.Set {
	if api == nil || len(*api) == 0 {
		if bdFwKnown(prior) && len(prior.Elements()) == 0 {
			return prior
		}
		return types.SetNull(types.StringType)
	}
	elems := make([]attr.Value, 0, len(*api))
	for _, s := range *api {
		elems = append(elems, types.StringValue(s))
	}
	return types.SetValueMust(types.StringType, elems)
}

// bdFwVariableGroupIDs maps the linked variable groups onto the IDs set: none is null unless
// the prior value was an explicit empty set.
func bdFwVariableGroupIDs(groups *[]build.VariableGroup, prior types.Set) types.Set {
	elems := []attr.Value{}
	if groups != nil {
		for _, g := range *groups {
			if g.Id != nil {
				elems = append(elems, types.Int64Value(int64(*g.Id)))
			}
		}
	}
	if len(elems) == 0 {
		if bdFwKnown(prior) && len(prior.Elements()) == 0 {
			return prior
		}
		return types.SetNull(types.Int64Type)
	}
	return types.SetValueMust(types.Int64Type, elems)
}

// bdFwDefinitionWebURL reads _links.web.href; the SDK decodes the links as a generic map.
func bdFwDefinitionWebURL(links interface{}) types.String {
	lm, ok := links.(map[string]interface{})
	if !ok {
		return types.StringNull()
	}
	web, ok := lm["web"].(map[string]interface{})
	if !ok {
		return types.StringNull()
	}
	if href, ok := web["href"].(string); ok && href != "" {
		return types.StringValue(href)
	}
	return types.StringNull()
}

// bdFwYamlErrors reads process.errors. The SDK decodes Process as interface{}, so the live
// response arrives as a map; the typed *build.YamlProcess is accepted too. No errors is an
// empty list, never null.
func bdFwYamlErrors(process interface{}) types.List {
	errs := []attr.Value{}
	add := func(s string) { errs = append(errs, types.StringValue(s)) }
	switch p := process.(type) {
	case map[string]interface{}:
		if raw, ok := p["errors"].([]interface{}); ok {
			for _, e := range raw {
				if s, ok := e.(string); ok {
					add(s)
				}
			}
		}
	case *build.YamlProcess:
		if p != nil && p.Errors != nil {
			for _, s := range *p.Errors {
				add(s)
			}
		}
	}
	return types.ListValueMust(types.StringType, errs)
}
