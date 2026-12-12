package permissions

// acl_permissions_schema.go builds the schema of an aclPermissionsSpec: the attributes every type
// has (id, principal, permissions, replace and the computed ones) plus the spec's scope attributes.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/replaceplan"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

const aclPermissionsMapSuffix = "every permission of the namespace mapped to `allow`, `deny` or `notset`."

func (s aclPermissionsSpec) resourceSchema(ctx context.Context) schema.Schema {
	w := s.Words
	idAttribute := schema.StringAttribute{
		Computed:      true,
		Description:   aclPermissionsIDDescription,
		PlanModifiers: []planmodifier.String{ppUseStateForUnknownString()},
	}
	if s.IDVolatile {
		idAttribute.PlanModifiers = nil
	}
	attrs := map[string]schema.Attribute{
		"id": idAttribute,
		"principal": schema.StringAttribute{
			Required:      true,
			PlanModifiers: []planmodifier.String{ppRequiresReplaceString()},
			Validators: []validator.String{
				stringvalidator.RegexMatches(aclPermissionsNotBlankRegex, "must not be empty or consist entirely of whitespace"),
			},
		},
		"permissions": schema.MapAttribute{
			Required:    true,
			ElementType: types.StringType,
			Description: aclPermissionsPermissionsDescription,
			Validators: []validator.Map{
				mapvalidator.SizeAtLeast(1),
				mapvalidator.ValueStringsAre(
					stringvalidator.OneOfCaseInsensitive(
						string(securityhelper.PermissionTypeValues.Allow),
						string(securityhelper.PermissionTypeValues.Deny),
						string(securityhelper.PermissionTypeValues.NotSet),
					),
				),
			},
		},
		"replace": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Default:     ppStaticBool(true),
			Description: replaceplan.Description(w.On),
		},
		"inherit_permissions": schema.BoolAttribute{
			Computed: true,
			Description: fmt.Sprintf("Whether the ACL of %s inherits permissions from its parent %s. "+
				"It is a property of the token, not of the principal; manage it with `betterado_security_acl`.", w.Of, w.Parent),
		},
		"effective_permissions": schema.MapAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: fmt.Sprintf("The permissions the principal ends up with on %s (explicit and inherited, combined): %s", w.On, aclPermissionsMapSuffix),
		},
		"inherited_permissions": schema.MapAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: fmt.Sprintf("The permissions the principal inherits from parent %ss: %s", w.Parent, aclPermissionsMapSuffix),
		},
		"timeouts": timeouts.Attributes(ctx, timeouts.Opts{Create: true, Update: true}),
	}
	for _, scope := range s.Scope {
		attrs[scope.Name] = scope.Attribute
	}
	for name, description := range s.Descriptions {
		attrs[name] = describeResourceAttribute(attrs[name], description)
	}
	return schema.Schema{Description: s.Description, Attributes: attrs}
}

func (s aclPermissionsSpec) dataSourceSchema() datasourceschema.Schema {
	w := s.Words
	attrs := map[string]datasourceschema.Attribute{
		"id": datasourceschema.StringAttribute{
			Computed:    true,
			Description: fmt.Sprintf("`<acl token>/<principal>`, the same ID `%s` uses.", s.typeName()),
		},
		"principal": datasourceschema.StringAttribute{
			Required:    true,
			Description: "The subject descriptor of the user or group.",
			Validators: []validator.String{
				stringvalidator.RegexMatches(aclPermissionsNotBlankRegex, "must not be empty or consist entirely of whitespace"),
			},
		},
		"permissions": datasourceschema.MapAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: fmt.Sprintf("The permissions set on %s itself: %s", w.DataSetOn, aclPermissionsMapSuffix),
		},
		"inherit_permissions": datasourceschema.BoolAttribute{
			Computed:    true,
			Description: fmt.Sprintf("Whether the ACL of %s inherits permissions from its parent %s. Null when %s has no ACL.", w.DataOf, w.Parent, w.DataNull),
		},
		"effective_permissions": datasourceschema.MapAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: fmt.Sprintf("The explicit and inherited permissions combined. Null when %s has no ACL.", w.DataNull),
		},
		"inherited_permissions": datasourceschema.MapAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: fmt.Sprintf("The permissions inherited from parent %ss. Null when %s has no ACL.", w.Parent, w.DataNull),
		},
	}
	for _, scope := range s.Scope {
		attrs[scope.Name] = scope.DataAttribute
	}
	for name, description := range s.DataDescriptions {
		attrs[name] = describeDataAttribute(attrs[name], description)
	}
	return datasourceschema.Schema{Description: s.DataDescription, Attributes: attrs}
}

// describeResourceAttribute returns the attribute with another description.
func describeResourceAttribute(attribute schema.Attribute, description string) schema.Attribute {
	switch a := attribute.(type) {
	case schema.StringAttribute:
		a.Description = description
		return a
	case schema.MapAttribute:
		a.Description = description
		return a
	case schema.BoolAttribute:
		a.Description = description
		return a
	}
	return attribute
}

// describeDataAttribute returns the data source attribute with another description.
func describeDataAttribute(attribute datasourceschema.Attribute, description string) datasourceschema.Attribute {
	switch a := attribute.(type) {
	case datasourceschema.StringAttribute:
		a.Description = description
		return a
	case datasourceschema.MapAttribute:
		a.Description = description
		return a
	case datasourceschema.BoolAttribute:
		a.Description = description
		return a
	}
	return attribute
}
