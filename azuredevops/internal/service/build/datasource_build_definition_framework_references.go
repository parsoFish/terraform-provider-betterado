package build

// datasource_build_definition_framework_references.go — the tags, variable groups, property bag,
// retention rules and service-reported identity attributes (uri, type, web_url, quality, queue_id,
// yaml_errors) of data.betterado_build_definition. The values come from the resource's own
// flatten run without a prior value, so the data source and the resource report them alike; a
// definition that has none of a collection reports it empty, never null.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
)

// bddsDsReferenceAttributes are the attributes this file owns.
func bddsDsReferenceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"tags": schema.SetAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: "The tags of the build definition.",
		},
		"variable_groups": schema.SetAttribute{
			Computed:    true,
			ElementType: types.Int64Type,
			Description: "The IDs of the variable groups linked to the definition.",
		},
		"properties": schema.MapAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: "The definition's property bag: free-form string keys and values stored with the definition.",
		},
		"retention_rule": bddsDsRetentionRuleAttribute(),
		"uri":            schema.StringAttribute{Computed: true, Description: "The URI of the definition (`vstfs:///Build/Definition/<id>`), as used by security tokens and other APIs."},
		"type":           schema.StringAttribute{Computed: true, Description: "The type of the definition: `build` or `xaml`."},
		"web_url":        schema.StringAttribute{Computed: true, Description: "The portal URL of the definition."},
		"quality":        schema.StringAttribute{Computed: true, Description: "The quality of the definition: `definition` for a normal definition or `draft` for a draft."},
		"queue_id":       schema.Int64Attribute{Computed: true, Description: "The ID of the agent queue the definition resolved to (not the agent pool ID, see `agent_pool_id`)."},
		"yaml_errors": schema.ListAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: "The validation errors the service found in the pipeline YAML. Empty when the YAML is valid.",
		},
	}
}

func bddsDsRetentionRuleAttribute() schema.Attribute {
	stringList := func(description string) schema.Attribute {
		return schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: description}
	}
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: "The retention rules of a classic designer pipeline. Empty for a YAML pipeline, whose retention is set in the project's pipeline settings.",
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"branches":                 stringList("The branch filters the rule applies to, each prefixed `+` (include) or `-` (exclude)."),
			"artifacts":                stringList("The artifacts to delete."),
			"artifact_types_to_delete": stringList("The artifact types to delete."),
			"days_to_keep":             schema.Int64Attribute{Computed: true, Description: "The number of days to keep builds."},
			"minimum_to_keep":          schema.Int64Attribute{Computed: true, Description: "The minimum number of builds to keep."},
			"delete_build_record":      schema.BoolAttribute{Computed: true, Description: "Whether the build record itself is deleted, not only its artifacts."},
			"delete_test_results":      schema.BoolAttribute{Computed: true, Description: "Whether the test results of the build are deleted."},
		}},
	}
}

// bddsDsFlattenReferences maps the attributes of this file onto the model.
func bddsDsFlattenReferences(ctx context.Context, def *build.BuildDefinition, model *buildDefinitionDataSourceModel) error {
	// An explicit empty prior makes an absent collection empty rather than null.
	scratch := buildDefinitionModel{
		Tags:           types.SetValueMust(types.StringType, []attr.Value{}),
		VariableGroups: types.SetValueMust(types.Int64Type, []attr.Value{}),
	}
	flattenBdFwReferences(def, &scratch)
	if err := flattenBdFwComputed(def, &scratch); err != nil {
		return err
	}
	rules, err := flattenBdFwRetentionRules(ctx, def.RetentionRules)
	if err != nil {
		return fmt.Errorf("retention_rule: %w", err)
	}

	properties := bdFwDefinitionProperties(def.Properties)
	if properties == nil {
		properties = map[string]string{}
	}
	model.Properties = bdFwMapValue(properties)
	model.Tags, model.VariableGroups = scratch.Tags, scratch.VariableGroups
	model.RetentionRule = rules
	model.URI, model.Type, model.WebURL = scratch.URI, scratch.Type, scratch.WebURL
	model.Quality, model.QueueID, model.YamlErrors = scratch.Quality, scratch.QueueID, scratch.YamlErrors
	return nil
}
