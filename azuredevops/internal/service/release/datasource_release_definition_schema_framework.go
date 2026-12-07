package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	resourceschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

// releaseDefinitionDataSourceHeadAttributes are the attributes of the data source that are not a plain read-back of the
// resource: the lookup keys.
var releaseDefinitionDataSourceHeadAttributes = map[string]bool{
	"id":                    true,
	"project_id":            true,
	"release_definition_id": true,
	"name":                  true,
	"path":                  true,
}

// releaseDefinitionDataSourceExcluded are resource attributes that mean nothing for a read: they steer how the resource
// deletes the definition.
var releaseDefinitionDataSourceExcluded = map[string]bool{
	"force_delete": true,
}

// releaseDefinitionDataSourceAttributes builds the attributes of the data source: the lookup keys, and every other
// attribute of the release definition resource as a computed attribute of the same name, type and shape, so a stage,
// trigger or artifact reads back exactly as the resource would hold it.
func releaseDefinitionDataSourceAttributes(ctx context.Context) (map[string]schema.Attribute, error) {
	var resp resource.SchemaResponse
	NewReleaseDefinitionResource().Schema(ctx, resource.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		return nil, fmt.Errorf("reading the release definition resource schema: %s", resp.Diagnostics)
	}
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:    true,
			Description: "The ID of the release definition.",
		},
		"project_id": schema.StringAttribute{
			Required:    true,
			Description: "The ID of the project the release definition belongs to.",
		},
		"release_definition_id": schema.Int64Attribute{
			Optional:    true,
			Computed:    true,
			Description: "The numeric ID of the release definition. One of release_definition_id or name must be set.",
		},
		"name": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Description: "The name of the release definition, matched exactly. One of release_definition_id or name must be set.",
		},
		"path": schema.StringAttribute{
			Optional: true,
			Computed: true,
			Description: "The folder path of the release definition. When looking up by name, only a definition in this folder " +
				"matches, which tells two definitions of the same name in different folders apart.",
		},
	}
	for name, a := range resp.Schema.Attributes {
		if releaseDefinitionDataSourceHeadAttributes[name] || releaseDefinitionDataSourceExcluded[name] {
			continue
		}
		converted, err := releaseDefinitionDataSourceAttribute(a)
		if err != nil {
			return nil, fmt.Errorf("attribute %s: %w", name, err)
		}
		attrs[name] = converted
	}
	return attrs, nil
}

// releaseDefinitionDataSourceNested converts the attributes of a nested object.
func releaseDefinitionDataSourceNested(in map[string]resourceschema.Attribute) (map[string]schema.Attribute, error) {
	out := make(map[string]schema.Attribute, len(in))
	for name, a := range in {
		converted, err := releaseDefinitionDataSourceAttribute(a)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out[name] = converted
	}
	return out, nil
}

// releaseDefinitionDataSourceAttribute turns one resource attribute into the computed attribute of the data source.
// Validators, defaults and plan modifiers are the resource's input rules and are dropped; the description and the
// Sensitive flag are kept. A kind of attribute it does not know is an error rather than a silent omission.
func releaseDefinitionDataSourceAttribute(a resourceschema.Attribute) (schema.Attribute, error) {
	switch v := a.(type) {
	case resourceschema.StringAttribute:
		return schema.StringAttribute{Computed: true, Sensitive: v.Sensitive, Description: v.Description, MarkdownDescription: v.MarkdownDescription}, nil
	case resourceschema.Int64Attribute:
		return schema.Int64Attribute{Computed: true, Sensitive: v.Sensitive, Description: v.Description, MarkdownDescription: v.MarkdownDescription}, nil
	case resourceschema.BoolAttribute:
		return schema.BoolAttribute{Computed: true, Sensitive: v.Sensitive, Description: v.Description, MarkdownDescription: v.MarkdownDescription}, nil
	case resourceschema.ListAttribute:
		return schema.ListAttribute{Computed: true, ElementType: v.ElementType, Sensitive: v.Sensitive, Description: v.Description, MarkdownDescription: v.MarkdownDescription}, nil
	case resourceschema.SetAttribute:
		return schema.SetAttribute{Computed: true, ElementType: v.ElementType, Sensitive: v.Sensitive, Description: v.Description, MarkdownDescription: v.MarkdownDescription}, nil
	case resourceschema.MapAttribute:
		return schema.MapAttribute{Computed: true, ElementType: v.ElementType, Sensitive: v.Sensitive, Description: v.Description, MarkdownDescription: v.MarkdownDescription}, nil
	case resourceschema.ListNestedAttribute:
		nested, err := releaseDefinitionDataSourceNested(v.NestedObject.Attributes)
		if err != nil {
			return nil, err
		}
		return schema.ListNestedAttribute{Computed: true, NestedObject: schema.NestedAttributeObject{Attributes: nested}, Sensitive: v.Sensitive, Description: v.Description, MarkdownDescription: v.MarkdownDescription}, nil
	case resourceschema.MapNestedAttribute:
		nested, err := releaseDefinitionDataSourceNested(v.NestedObject.Attributes)
		if err != nil {
			return nil, err
		}
		return schema.MapNestedAttribute{Computed: true, NestedObject: schema.NestedAttributeObject{Attributes: nested}, Sensitive: v.Sensitive, Description: v.Description, MarkdownDescription: v.MarkdownDescription}, nil
	case resourceschema.SingleNestedAttribute:
		nested, err := releaseDefinitionDataSourceNested(v.Attributes)
		if err != nil {
			return nil, err
		}
		return schema.SingleNestedAttribute{Computed: true, Attributes: nested, Sensitive: v.Sensitive, Description: v.Description, MarkdownDescription: v.MarkdownDescription}, nil
	default:
		return nil, fmt.Errorf("no data source form for the resource attribute kind %T", a)
	}
}
